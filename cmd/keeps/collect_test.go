package main

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stvn0a0/keeps-its-word/internal/checker"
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

// A run must end the way check would for the same history, and leave that history behind either way.
func TestARunEndsWithItsVerdict(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "results", "steady-1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	clean, err := history.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	old, ok := checker.Plant(clean, checker.ReadOwnWrites, rand.New(rand.NewPCG(1, 0)))
	if !ok {
		t.Fatal("no place for a planted error")
	}
	cases := []struct {
		name    string
		h       history.History
		control bool
		passes  bool
	}{
		{"clean", clean, false, true},
		{"broken promise", old, false, false},
		{"nothing to plant errors in", history.History{Events: clean.Events[:1], Saved: clean.Saved}, false, false},
		{"control with old answers", old, true, true},
		{"control without old answers", clean, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"saved": c.h.Saved})
			}))
			defer server.Close()
			out := filepath.Join(t.TempDir(), "run.jsonl")
			err := finish(&worker{url: server.URL}, "test", []history.History{{Events: c.h.Events}}, out, c.control)
			if (err == nil) != c.passes {
				t.Errorf("the run ended with %v", err)
			}
			file, err := os.Open(out)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if kept, err := history.Load(file); err != nil || !reflect.DeepEqual(kept, c.h) {
				t.Errorf("the history was not kept as it was (%v)", err)
			}
		})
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

func TestAHistoryWithNothingToBreakFails(t *testing.T) {
	if report(history.History{}, false).verdict(false) == nil {
		t.Error("an empty history should not count as a pass")
	}
}

// The Worker sets rows aside for every read, and a read goes through all records of the run.
func TestEverySessionKnowsTheWritesOfTheRun(t *testing.T) {
	for scenario := range scenarios {
		all, writes := planned(t, scenario), 0
		for _, s := range all {
			for _, step := range s.Steps {
				if step.Kind == history.Write {
					writes++
				}
			}
		}
		for _, s := range all {
			if s.RunWrites != writes || writes == 0 {
				t.Fatalf("%s: %s says %d writes, want %d", scenario, s.Session, s.RunWrites, writes)
			}
		}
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

// Writes that never showed up are the slowest of all, so they must not drop out of the numbers.
func TestLagCountsWhatNeverShowedUp(t *testing.T) {
	saw := func(ms float64, stale int) look { return look{City: "KIX", From: "APAC", Ms: ms, Stale: stale} }
	late := func(ms float64) look { return look{City: "KIX", Ms: ms} }
	cases := []struct {
		name string
		got  lagAnswer
		want string
	}{
		{"all showed up", lagAnswer{Waits: []look{saw(30, 1), saw(10, 0), saw(20, 0), saw(12, 0)}},
			"apac    KIX     APAC             20 ms     30 ms   1 of 4"},
		{"some never did", lagAnswer{Waits: []look{saw(30, 1), saw(10, 0)}, Late: []look{late(4100), late(5200)}},
			"apac    KIX     APAC             30 ms     30 ms   3 of 4, and 2 never showed up (given up after 5200 ms)"},
		{"none did", lagAnswer{Late: []look{late(4100), late(5200), late(4000), late(4000)}},
			"apac    KIX     none of 4 writes showed up (given up after 5200 ms)"},
		{"an older Worker only leaves them out", lagAnswer{Waits: []look{saw(30, 1), saw(10, 0)}},
			"apac    KIX     APAC             30 ms     30 ms   3 of 4, and 2 never showed up"},
		{"an older Worker that saw nothing", lagAnswer{},
			"apac            none of 4 writes showed up"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if row := c.got.row("apac", 4); row != c.want {
				t.Errorf("got\n%s\nwant\n%s", row, c.want)
			}
		})
	}
}
