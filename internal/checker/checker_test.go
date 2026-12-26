package checker

import (
	"bytes"
	"math/rand/v2"
	"reflect"
	"testing"

	. "github.com/stvn0a0/keeps-its-word/internal/history"
)

// honest simulates a database that keeps every promise: one true order, copies that lag behind it, and
// sessions that only accept a copy at least as new as what they have seen.
func honest(rng *rand.Rand, sessions, steps int) History {
	var h History
	seen, seq := make([]int64, sessions), make([]int, sessions)
	name := func(s int) string { return string(rune('a' + s)) }
	for step := 1; step <= steps; step++ {
		for s := range sessions {
			e := Event{Session: name(s), Step: step, Status: OK}
			if rng.IntN(3) == 0 {
				seq[s]++
				n := int64(len(h.Saved)) + 1
				h.Saved = append(h.Saved, Record{N: n, Session: name(s), Seq: seq[s]})
				e.Kind, e.Seq, e.N, seen[s] = Write, seq[s], n, n
			} else {
				newest := seen[s] + rng.Int64N(int64(len(h.Saved))-seen[s]+1)
				e.Kind, e.Count, e.Newest, seen[s] = Read, newest, newest, newest
			}
			h.Events = append(h.Events, e)
		}
	}
	return h
}

func TestHonestHistoriesPass(t *testing.T) {
	for seed := range uint64(300) {
		h := honest(rand.New(rand.NewPCG(seed, 1)), 5, 30)
		if r := Check(h); len(r.Broken) != 0 {
			t.Fatalf("seed %d: %v", seed, r.Broken[0])
		}
	}
}

func write(session string, step, seq int, n int64) Event {
	return Event{Session: session, Step: step, Kind: Write, Status: OK, Seq: seq, N: n}
}

func read(session string, step int, count, newest int64) Event {
	return Event{Session: session, Step: step, Kind: Read, Status: OK, Count: count, Newest: newest}
}

func rec(n int64, session string, seq int) Record { return Record{N: n, Session: session, Seq: seq} }

func hist(events []Event, saved []Record) History { return History{Events: events, Saved: saved} }

func saved(rows ...Record) []Record { return rows }

func TestEachPromise(t *testing.T) {
	two := saved(rec(1, "a", 1), rec(2, "b", 1))
	gaps := saved(rec(2, "a", 1), rec(5, "b", 1)) // other runs hold the places in between
	cases := []struct {
		name string
		h    History
		want []Promise
	}{
		{"read goes back in time", hist([]Event{read("a", 1, 2, 2), read("a", 2, 1, 1)}, two), []Promise{MonotonicReads}},
		{"another session may be behind", hist([]Event{read("a", 1, 2, 2), read("b", 1, 1, 1)}, two), nil},
		{"own write missing", hist([]Event{write("b", 1, 1, 2), read("b", 2, 1, 1)}, two), []Promise{ReadOwnWrites}},
		{"second write placed before the first", hist([]Event{write("a", 1, 1, 2), write("a", 2, 2, 1)},
			saved(rec(1, "a", 2), rec(2, "a", 1))), []Promise{MonotonicWrites}},
		{"write placed before what was read", hist([]Event{read("a", 1, 2, 2), write("a", 2, 1, 1)},
			saved(rec(1, "a", 1), rec(2, "b", 1))), []Promise{WritesFollowReads}},
		{"a gap in what was visible", hist([]Event{read("a", 1, 1, 2)}, two), []Promise{UnbrokenOrder}},
		{"a record nobody saved", hist([]Event{read("a", 1, 3, 3)}, two), []Promise{UnbrokenOrder}},
		{"newest place after the last record", hist([]Event{read("a", 1, 2, 3)}, two), []Promise{UnbrokenOrder}},
		{"newest place in a gap", hist([]Event{read("a", 1, 1, 3)}, gaps), []Promise{UnbrokenOrder}},
		{"newest place without any record", hist([]Event{read("a", 1, 0, 1)}, gaps), []Promise{UnbrokenOrder}},
		{"reads around a gap", hist([]Event{read("a", 1, 0, 0), read("a", 2, 1, 2), read("a", 3, 2, 5)}, gaps), nil},
		{"confirmed write gone", hist([]Event{write("c", 1, 1, 3)}, two), []Promise{ConfirmedStays}},
		{"confirmed write in another place", hist([]Event{write("a", 1, 1, 2)}, two), []Promise{ConfirmedStays}},
		{"saved twice", hist(nil, saved(rec(1, "a", 1), rec(2, "a", 1))), []Promise{SavedOnce}},
		{"write without a reply may be missing", hist([]Event{{Session: "c", Step: 1, Kind: Write, Status: Unknown, Seq: 1}}, two), nil},
		{"failed read proves nothing", hist([]Event{read("a", 1, 2, 2), {Session: "a", Step: 2, Kind: Read, Status: Failed}}, two), nil},
		{"steps are sorted before checking", hist([]Event{read("a", 2, 2, 2), read("a", 1, 1, 1)}, two), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []Promise
			for _, b := range Check(c.h).Broken {
				got = append(got, b.Promise)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// Every planted error must be caught, whatever the history looks like.
func TestPlantedErrorsAreCaught(t *testing.T) {
	for _, promise := range Promises {
		planted := 0
		for seed := range uint64(200) {
			rng := rand.New(rand.NewPCG(seed, 2))
			h := honest(rng, 5, 30)
			before := len(h.Events)
			bad, ok := Plant(h, promise, rng)
			if !ok {
				continue
			}
			planted++
			if !Check(bad).Has(promise) {
				t.Fatalf("%s, seed %d: not caught", promise, seed)
			}
			if len(h.Events) != before || len(Check(h).Broken) != 0 {
				t.Fatalf("%s, seed %d: planting changed the original", promise, seed)
			}
		}
		if planted < 150 {
			t.Errorf("%s: planted in only %d of 200 histories", promise, planted)
		}
	}
}

func TestOldAnswersCountOncePerRead(t *testing.T) {
	// The second read is older than both the session's own write and its first read.
	h := hist([]Event{write("b", 1, 1, 2), read("b", 2, 2, 2), read("b", 3, 0, 0), read("b", 4, 2, 2)},
		saved(rec(1, "a", 1), rec(2, "b", 1)))
	if r := Check(h); r.Old != 1 || len(r.Broken) != 2 {
		t.Errorf("got %d old answers and %d broken promises, want 1 and 2", r.Old, len(r.Broken))
	}
}

func TestSaveAndLoad(t *testing.T) {
	h := honest(rand.New(rand.NewPCG(9, 9)), 3, 20)
	var file bytes.Buffer
	if err := h.Save(&file); err != nil {
		t.Fatal(err)
	}
	back, err := Load(&file)
	if err != nil || !reflect.DeepEqual(h, back) {
		t.Fatalf("loading changed the history (%v)", err)
	}
	if _, err := Load(bytes.NewBufferString("{}\n")); err == nil {
		t.Error("an empty line object should be refused")
	}
}
