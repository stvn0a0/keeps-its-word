package main

import (
	"errors"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stvn0a0/keeps-its-word/internal/history"
)

func planned(t *testing.T, scenario string) []session {
	t.Helper()
	all, err := plan(scenario, "test", 2, 10, rand.New(rand.NewPCG(1, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 12 || len(all[0].Steps) != 10 {
		t.Fatalf("%s: got %d sessions of %d steps", scenario, len(all), len(all[0].Steps))
	}
	return all
}

func TestPlanRepeatsFromItsSeed(t *testing.T) {
	if !reflect.DeepEqual(planned(t, "travel"), planned(t, "travel")) {
		t.Error("the same seed gave another plan")
	}
}

func TestControlTakesTheSameStepsWithoutBookmarks(t *testing.T) {
	for with, without := range map[string]string{"travel": "control", "race": "race-control"} {
		a, b := planned(t, with), planned(t, without)
		for i := range a {
			if !a[i].Bookmarks || b[i].Bookmarks || !reflect.DeepEqual(a[i].Steps, b[i].Steps) {
				t.Fatalf("%s and %s should differ only in their bookmarks", with, without)
			}
		}
	}
}

func TestSteadyStaysAtHomeAndRaceAlternates(t *testing.T) {
	for i, s := range planned(t, "steady") {
		for _, step := range s.Steps {
			if step.Region != regions[i/2] {
				t.Fatalf("%s left its region", s.Session)
			}
		}
	}
	for _, s := range planned(t, "race") {
		for i, step := range s.Steps {
			far := step.Region != mainRegion
			if far != (i%2 == 1) || (step.Kind == history.Read) != far {
				t.Fatalf("step %d is %v", i+1, step)
			}
		}
	}
}

// When the true order can't be fetched, what the sessions saw must still end up on disk.
func TestARunIsKeptWithoutTheTrueOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "today's budget is used up", http.StatusTooManyRequests)
	}))
	defer server.Close()
	seen := history.History{Events: []history.Event{{Session: "a", Step: 1, Kind: history.Read, Status: history.OK, Count: 1, Newest: 1}}}
	out := filepath.Join(t.TempDir(), "run.jsonl")
	if err := finish(&worker{url: server.URL}, "test", []history.History{seen}, out, false); err == nil {
		t.Error("a missing true order should be reported")
	}
	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if kept, err := history.Load(file); err != nil || !reflect.DeepEqual(kept.Events, seen.Events) {
		t.Errorf("got %v (%v), want what the session saw", kept.Events, err)
	}
}

func TestVerdict(t *testing.T) {
	cases := []struct {
		name    string
		o       outcome
		control bool
		passes  bool
	}{
		{"clean", outcome{}, false, true},
		{"broken promise", outcome{broken: 1}, false, false},
		{"missed planted error", outcome{missed: 1}, false, false},
		{"control with old answers", outcome{broken: 3, old: 2}, true, true},
		{"control without old answers", outcome{}, true, false},
	}
	for _, c := range cases {
		if err := c.o.verdict(c.control); (err == nil) != c.passes {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
}

// The threshold is for several histories together, so it must add them up.
func TestEnoughReadsFromCopies(t *testing.T) {
	// with writes the three steady histories again, with exactly this many reads from copies, and returns their paths.
	with := func(copies int) []string {
		var paths []string
		for _, name := range []string{"steady-1.jsonl", "steady-2.jsonl", "steady-3.jsonl"} {
			file, err := os.Open(filepath.Join("..", "..", "results", name))
			if err != nil {
				t.Fatal(err)
			}
			h, err := history.Load(file)
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
			for i := range h.Events {
				if e := &h.Events[i]; e.Kind == history.Read {
					e.Main = copies == 0
					copies = max(0, copies-1)
				}
			}
			path := filepath.Join(t.TempDir(), name)
			if file, err = os.Create(path); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(h.Save(file), file.Close()); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, path)
		}
		if copies != 0 {
			t.Fatalf("%d reads too few in these histories", copies)
		}
		return paths
	}
	threshold := []string{"-min-from-copies", "500"}
	if err := check(append(threshold, with(500)...)); err != nil {
		t.Errorf("500 reads from copies: %v", err)
	}
	if check(append(threshold, with(499)...)) == nil {
		t.Error("499 reads from copies should be too few")
	}
	if err := check(with(0)[:1]); err != nil {
		t.Errorf("without a threshold: %v", err)
	}
}

func TestAHistoryWithNothingToBreakFails(t *testing.T) {
	if report(history.History{}, false).verdict(false) == nil {
		t.Error("an empty history should not count as a pass")
	}
}

func TestUnknownScenario(t *testing.T) {
	if _, err := plan("fast", "test", 1, 1, rand.New(rand.NewPCG(1, 0))); err == nil {
		t.Error("an unknown scenario should be refused")
	}
}

func TestCountRetries(t *testing.T) {
	h := history.History{Saved: []history.Record{
		{N: 1, Session: "a", Seq: 1, Try: 1}, {N: 2, Session: "a", Seq: 1, Try: 2}, // both landed
		{N: 3, Session: "b", Seq: 1, Try: 2}, // only the second did
		{N: 4, Session: "c", Seq: 1, Try: 1}, // the key stopped the second
	}}
	if first, twice := countRetries(h); first != 2 || twice != 1 {
		t.Errorf("got %d first tries and %d doubles, want 2 and 1", first, twice)
	}
}
