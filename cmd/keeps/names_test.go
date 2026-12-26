package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stvn0a0/keeps-its-word/internal/history"
)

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
