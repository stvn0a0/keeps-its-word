package main

import (
	"errors"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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

// Two runs that start in the same second share a table and a folder, so only their names keep them apart.
func TestRunsInTheSameSecondStayApart(t *testing.T) {
	second := time.Date(2026, 12, 24, 18, 30, 0, 0, time.UTC)
	seen := map[string]bool{}
	for range 100 {
		name := runName("steady-1", second)
		if !strings.HasPrefix(name, "steady-1-1224T183000-") || seen[name] {
			t.Fatalf("%q doesn't start as it should, or came twice", name)
		}
		seen[name] = true
	}
}

func TestAGeneratedPathNeverReplacesAHistory(t *testing.T) {
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"saved": []}`))
	}))
	defer server.Close()
	save := func(session, out string) error {
		seen := history.History{Events: []history.Event{{Session: session, Step: 1, Kind: history.Read, Status: history.OK}}}
		return finish(&worker{url: server.URL}, "same-name", []history.History{seen}, out, false)
	}
	path := filepath.Join("runs", "same-name.jsonl")
	kept := func() string {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		h, err := history.Load(file)
		if err != nil || len(h.Events) != 1 {
			t.Fatalf("got %d events (%v), want one", len(h.Events), err)
		}
		return h.Events[0].Session
	}

	save("first", "")
	if err := save("second", ""); !errors.Is(err, os.ErrExist) || kept() != "first" {
		t.Errorf("the second run ended with %v and left the history of %s", err, kept())
	}
	if save("third", path); kept() != "third" {
		t.Error("a path given with -out should be written again")
	}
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
