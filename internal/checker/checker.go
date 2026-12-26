// Package checker compares what every session saw with the one true order of writes.
//
// All writes go through one main copy, which gives each record its place in line. So the records the
// main copy holds at the end, sorted by place, are the true order, and every promise becomes a simple
// comparison with it.
package checker

import (
	"fmt"
	"sort"

	. "github.com/stvn0a0/keeps-its-word/internal/history"
)

// Promise is one rule a history must follow.
type Promise string

const (
	// The four promises in Cloudflare's documentation.
	MonotonicReads    Promise = "reads never go back in time"
	ReadOwnWrites     Promise = "you see your own writes"
	MonotonicWrites   Promise = "writes keep their order"
	WritesFollowReads Promise = "a write lands after what was read"

	// What has to be true for those to mean anything.
	UnbrokenOrder  Promise = "a read shows the order without gaps"
	ConfirmedStays Promise = "a confirmed write stays saved"
	SavedOnce      Promise = "a write is saved once"
)

// Promises lists all of them, in the order they are reported.
var Promises = []Promise{MonotonicReads, ReadOwnWrites, MonotonicWrites, WritesFollowReads, UnbrokenOrder, ConfirmedStays, SavedOnce}

// Violation is one broken promise and where it happened.
type Violation struct {
	Promise Promise
	Session string
	Step    int
	Text    string
}

func (v Violation) String() string {
	return fmt.Sprintf("%s: session %s, step %d: %s", v.Promise, v.Session, v.Step, v.Text)
}

// Report is the result of checking one history.
type Report struct {
	Reads, Writes, Unknown, Failed int
	FromCopies                     int // reads answered by a copy other than the main one
	Old                            int // reads older than something their session had already seen or written
	Broken                         []Violation
}

// Has tells whether a promise was broken at least once.
func (r Report) Has(p Promise) bool { return r.Count(p) > 0 }

// Count tells how often a promise was broken.
func (r Report) Count(p Promise) int {
	n := 0
	for _, v := range r.Broken {
		if v.Promise == p {
			n++
		}
	}
	return n
}

// order is the true order, with its records sorted by place.
type order []Record

func trueOrder(saved []Record) order {
	o := append(order(nil), saved...)
	sort.Slice(o, func(i, j int) bool { return o[i].N < o[j].N })
	return o
}

// upTo counts the records whose place is at most n.
func (o order) upTo(n int64) int64 {
	return int64(sort.Search(len(o), func(i int) bool { return o[i].N > n }))
}

// newestOf is the place of the last of the first count records, or 0 when there are none.
func (o order) newestOf(count int64) int64 {
	if count == 0 {
		return 0
	}
	return o[count-1].N
}

// writeID names one write, whatever place it got.
type writeID struct {
	session string
	seq     int
}

// Check compares a history with every promise.
func Check(h History) Report {
	var r Report
	truth := trueOrder(h.Saved)
	places := map[writeID][]int64{}
	for _, row := range truth {
		id := writeID{row.Session, row.Seq}
		places[id] = append(places[id], row.N)
	}

	for _, events := range bySession(h.Events) {
		var lastRead, lastWrite int64 // the newest place this session has read, and has written
		for _, e := range events {
			broken := func(p Promise, format string, args ...any) {
				r.Broken = append(r.Broken, Violation{p, e.Session, e.Step, fmt.Sprintf(format, args...)})
			}
			switch {
			case e.Status == Unknown:
				// It may land at any later moment, so its place says nothing about the session's order.
				r.Unknown++
			case e.Status != OK:
				r.Failed++
			case e.Kind == Read:
				r.Reads++
				if !e.Main {
					r.FromCopies++
				}
				expected := truth.upTo(e.Newest)
				if e.Count != expected {
					broken(UnbrokenOrder, "saw %d records up to place %d, but there are %d", e.Count, e.Newest, expected)
				} else if newest := truth.newestOf(expected); e.Newest != newest {
					broken(UnbrokenOrder, "saw %d records up to place %d, but the last of them has place %d", e.Count, e.Newest, newest)
				}
				if e.Newest < lastRead {
					broken(MonotonicReads, "saw up to place %d after having seen place %d", e.Newest, lastRead)
				}
				if e.Newest < lastWrite {
					broken(ReadOwnWrites, "saw up to place %d after writing place %d", e.Newest, lastWrite)
				}
				if e.Newest < max(lastRead, lastWrite) {
					r.Old++
				}
				lastRead = max(lastRead, e.Newest)
			case e.Kind == Write:
				r.Writes++
				if e.N <= lastWrite {
					broken(MonotonicWrites, "got place %d after an earlier write got %d", e.N, lastWrite)
				}
				if e.N <= lastRead {
					broken(WritesFollowReads, "got place %d after reading place %d", e.N, lastRead)
				}
				if !contains(places[writeID{e.Session, e.Seq}], e.N) {
					broken(ConfirmedStays, "write %d was confirmed at place %d, but is not there", e.Seq, e.N)
				}
				lastWrite = max(lastWrite, e.N)
			}
		}
	}

	counted := map[writeID]bool{}
	for _, row := range truth {
		id := writeID{row.Session, row.Seq}
		if n := len(places[id]); n > 1 && !counted[id] {
			counted[id] = true
			r.Broken = append(r.Broken, Violation{SavedOnce, row.Session, 0, fmt.Sprintf("write %d is saved %d times", row.Seq, n)})
		}
	}
	return r
}

func contains(places []int64, n int64) bool {
	for _, p := range places {
		if p == n {
			return true
		}
	}
	return false
}

// bySession groups events by session, sorted by step. Sessions come in alphabetical order.
func bySession(events []Event) [][]Event {
	groups := map[string][]Event{}
	for _, e := range events {
		groups[e.Session] = append(groups[e.Session], e)
	}
	names := make([]string, 0, len(groups))
	for name, g := range groups {
		sort.SliceStable(g, func(i, j int) bool { return g[i].Step < g[j].Step })
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([][]Event, len(names))
	for i, name := range names {
		out[i] = groups[name]
	}
	return out
}
