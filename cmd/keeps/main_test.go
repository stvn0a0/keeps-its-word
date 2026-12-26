package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stvn0a0/keeps-its-word/internal/history"
)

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
