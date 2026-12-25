package main

import (
	"math/rand/v2"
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
