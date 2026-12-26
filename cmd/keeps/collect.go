package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stvn0a0/keeps-its-word/internal/history"
)

// The six regions where D1 keeps copies.
var regions = []string{"wnam", "enam", "weur", "eeur", "apac", "oc"}

// The main copy was created here.
const mainRegion = "wnam"

// worker talks to the program that places clients around the world.
type worker struct {
	url, key string
	http     http.Client
}

func target(flags *flag.FlagSet) func() (*worker, error) {
	url := flags.String("url", os.Getenv("KEEPS_URL"), "address of the Worker (or KEEPS_URL)")
	return func() (*worker, error) {
		key := os.Getenv("KEEPS_KEY")
		if *url == "" || key == "" {
			return nil, errors.New("set -url (or KEEPS_URL) and KEEPS_KEY")
		}
		return &worker{url: strings.TrimSuffix(*url, "/"), key: key, http: http.Client{Timeout: 5 * time.Minute}}, nil
	}
}

func (w *worker) call(action string, body, answer any) error {
	sent, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequest("POST", w.url+"/"+action, bytes.NewReader(sent))
	if err != nil {
		return err
	}
	request.Header.Set("x-keeps-key", w.key)
	reply, err := w.http.Do(request)
	if err != nil {
		return err
	}
	defer reply.Body.Close()
	got, err := io.ReadAll(reply.Body)
	if err != nil {
		return err
	}
	if reply.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s %s", action, reply.Status, got)
	}
	return json.Unmarshal(got, answer)
}

type step struct {
	Region string `json:"region"`
	Kind   string `json:"kind"`
}

type session struct {
	Run       string `json:"run"`
	Session   string `json:"session"`
	Steps     []step `json:"steps"`
	Bookmarks bool   `json:"bookmarks"`
	PadBytes  int    `json:"padBytes,omitempty"`
	RunWrites int    `json:"runWrites"` // planned writes of the whole run, so the Worker knows what a read can cost
	From      *place `json:"from,omitempty"`
}

// place is where a session stopped, so that another client can carry it on.
type place struct {
	FirstStep int     `json:"firstStep"`
	Seq       int     `json:"seq"`
	Bookmark  *string `json:"bookmark"`
}

// scenarios lists how sessions can move, and whether they take their bookmark along.
var scenarios = map[string]struct{ moves, races, bookmarks bool }{
	"steady":       {bookmarks: true},
	"travel":       {moves: true, bookmarks: true},
	"race":         {races: true, bookmarks: true},
	"control":      {moves: true},
	"race-control": {races: true},
}

// plan decides every session's steps before anything runs, so a run can be repeated from its seed.
func plan(scenario, name string, sessions, steps int, rng *rand.Rand) ([]session, error) {
	how, ok := scenarios[scenario]
	if !ok {
		return nil, fmt.Errorf("unknown scenario %q", scenario)
	}
	var all []session
	writes := 0
	for _, home := range regions {
		for i := range sessions {
			s := session{Run: name, Session: fmt.Sprintf("%s-%d", home, i+1), Bookmarks: how.bookmarks}
			for at := range steps {
				next := step{Region: home, Kind: history.Read}
				if rng.IntN(3) == 0 {
					next.Kind = history.Write
				}
				if how.moves {
					next.Region = regions[rng.IntN(len(regions))]
				}
				if how.races {
					// Write next to the main copy, then read far away at once: the copy there has the least time.
					next = step{Region: mainRegion, Kind: history.Write}
					if at%2 == 1 {
						next = step{Region: regions[1+rng.IntN(len(regions)-1)], Kind: history.Read}
					}
				}
				if next.Kind == history.Write {
					writes++
				}
				s.Steps = append(s.Steps, next)
			}
			all = append(all, s)
		}
	}
	for i := range all {
		all[i].RunWrites = writes
	}
	return all, nil
}

// runName names one run. All runs share a table and a folder, so the random end keeps apart two that start in the
// same second.
func runName(kind string, start time.Time) string {
	return fmt.Sprintf("%s-%s-%08x", kind, start.UTC().Format("0102T150405"), rand.Uint32())
}

func run(args []string) error {
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	connect := target(flags)
	scenario := flags.String("scenario", "steady", "steady (sessions stay in one region), travel (they move), race (write near the main copy, read far away), control or race-control (the same without bookmarks)")
	sessions := flags.Int("sessions", 3, "sessions per region")
	steps := flags.Int("steps", 20, "steps per session")
	seed := flags.Uint64("seed", 1, "decides every step")
	pad := flags.Int("pad", 0, "extra kilobytes in every record")
	out := flags.String("out", "", "file for the history")
	flags.Parse(args)
	w, err := connect()
	if err != nil {
		return err
	}
	name := runName(fmt.Sprintf("%s-%d", *scenario, *seed), time.Now())
	planned, err := plan(*scenario, name, *sessions, *steps, rand.New(rand.NewPCG(*seed, 0)))
	if err != nil {
		return err
	}
	if err := w.call("setup", struct{}{}, &struct{}{}); err != nil {
		return err
	}

	// All sessions run at the same time, so their writes really compete.
	histories := make([]history.History, len(planned))
	failures := make([]error, len(planned))
	var wait sync.WaitGroup
	for i, s := range planned {
		s.PadBytes = *pad << 10
		wait.Go(func() { failures[i] = w.call("session", s, &histories[i]) })
	}
	wait.Wait()
	// The runs that go wrong are the interesting ones, so keep what the other sessions saw.
	return errors.Join(errors.Join(failures...), finish(w, name, histories, *out, !scenarios[*scenario].bookmarks))
}

// finish adds the true order, saves the history and reports on it. Its error is the verdict that check would give.
func finish(w *worker, name string, histories []history.History, out string, control bool) error {
	var all history.History
	for _, h := range histories {
		all.Events = append(all.Events, h.Events...)
	}
	noOrder := w.call("saved", map[string]string{"run": name}, &all)
	ifExists := os.O_TRUNC
	if out == "" {
		out = filepath.Join("runs", name+".jsonl")
		ifExists = os.O_EXCL // a path nobody chose must not replace an earlier history
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|ifExists, 0o666)
	if err != nil {
		return err
	}
	if err := errors.Join(all.Save(file), file.Close(), noOrder); err != nil {
		return err // without the true order there is nothing to check, but what the sessions saw is kept
	}
	fmt.Println(out)
	return report(all, control).verdict(control)
}

// retry kills clients while their write is on the way, sends the write again, and counts what was saved twice.
func retry(args []string) error {
	flags := flag.NewFlagSet("retry", flag.ExitOnError)
	connect := target(flags)
	each := flags.Int("each", 4, "writes per region and waiting time")
	flags.Parse(args)
	w, err := connect()
	if err != nil {
		return err
	}
	if err := w.call("setup", struct{}{}, &struct{}{}); err != nil {
		return err
	}
	waits := []int{0, 25, 100, 400} // milliseconds between sending the write and dying
	fmt.Println("retry      killed after   first try had been saved   ended up saved twice")
	for _, keyed := range []bool{false, true} {
		for _, after := range waits {
			name := runName(fmt.Sprintf("retry-%t-%d", keyed, after), time.Now())
			var wait sync.WaitGroup
			var lock sync.Mutex
			var all history.History
			var failures []error
			for _, region := range regions {
				for i := range *each {
					wait.Go(func() {
						var h history.History
						err := w.call("crash", map[string]any{"run": name, "session": fmt.Sprintf("%s-%d", region, i+1),
							"region": region, "afterMs": after, "keyed": keyed}, &h)
						lock.Lock()
						defer lock.Unlock()
						failures = append(failures, err)
						all.Events = append(all.Events, h.Events...)
					})
				}
			}
			wait.Wait()
			if err := errors.Join(failures...); err != nil {
				return err
			}
			if err := w.call("saved", map[string]string{"run": name}, &all); err != nil {
				return err
			}
			total := len(regions) * *each
			first, twice := countRetries(all)
			kind := "blind"
			if keyed {
				kind = "with key"
			}
			fmt.Printf("%-9s  %6d ms      %3d of %-3d                 %3d of %d\n", kind, after, first, total, twice, total)
		}
	}
	return nil
}

// countRetries tells how many first tries had been saved after all, and how many writes are saved twice.
func countRetries(h history.History) (first, twice int) {
	rows := map[string]int{}
	for _, r := range h.Saved {
		if r.Try == 1 {
			first++
		}
		rows[r.Session]++
	}
	for _, n := range rows {
		if n > 1 {
			twice++
		}
	}
	return first, twice
}

func lag(args []string) error {
	flags := flag.NewFlagSet("lag", flag.ExitOnError)
	connect := target(flags)
	times := flags.Int("times", 20, "writes per region")
	flags.Parse(args)
	w, err := connect()
	if err != nil {
		return err
	}
	if err := w.call("setup", struct{}{}, &struct{}{}); err != nil {
		return err
	}
	name := runName("lag", time.Now())
	fmt.Println("region  ran in  answered by    typical   slowest   first look was too old")
	missing := 0
	for _, region := range regions { // one region at a time, so the writes don't disturb each other
		var got lagAnswer
		if err := w.call("lag", map[string]any{"run": name, "region": region, "times": *times}, &got); err != nil {
			return err
		}
		fmt.Println(got.row(region, *times))
		missing += *times - len(got.Waits)
	}
	if tried := *times * len(regions); missing == 0 {
		fmt.Printf("All %d writes showed up.\n", tried)
	} else {
		fmt.Printf("%d of %d writes never showed up. The times leave them out.\n", missing, tried)
	}
	return nil
}

// look is what a client saw of one write: when a copy showed it, or when the client gave up on it.
type look struct {
	City, From string
	Main       bool
	Ms         float64
	Stale      int
}

// lagAnswer holds the writes that showed up, and the ones that never did.
type lagAnswer struct{ Waits, Late []look }

// row sums up one region. The times come from the writes that showed up, the counts from all that were tried.
func (got lagAnswer) row(region string, tried int) string {
	missing, givenUp := tried-len(got.Waits), ""
	if len(got.Late) > 0 {
		slowest := slices.MaxFunc(got.Late, func(a, b look) int { return cmp.Compare(a.Ms, b.Ms) })
		givenUp = fmt.Sprintf(" (given up after %.0f ms)", slowest.Ms)
	}
	if len(got.Waits) == 0 {
		city := ""
		if len(got.Late) > 0 {
			city = got.Late[0].City
		}
		return fmt.Sprintf("%-6s  %-6s  none of %d writes showed up%s", region, city, tried, givenUp)
	}
	var ms []float64
	old, from := missing, map[string]bool{} // a write that never showed up was missing at the first look too
	for _, one := range got.Waits {
		ms = append(ms, one.Ms)
		if one.Stale > 0 {
			old++
		}
		label := one.From
		if one.Main {
			label += " (main)"
		}
		from[label] = true
	}
	slices.Sort(ms)
	names := slices.Sorted(maps.Keys(from))
	row := fmt.Sprintf("%-6s  %-6s  %-12s  %5.0f ms  %5.0f ms   %d of %d", region, got.Waits[0].City,
		strings.Join(names, ", "), ms[len(ms)/2], ms[len(ms)-1], old, tried)
	if missing > 0 {
		row += fmt.Sprintf(", and %d never showed up%s", missing, givenUp)
	}
	return row
}
