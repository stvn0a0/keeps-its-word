package checker

import (
	"math/rand/v2"
	"slices"

	. "github.com/stvn0a0/keeps-its-word/internal/history"
)

// Plant returns a copy of a history with one promise broken on purpose, to show that Check would notice.
// It reports false when the history has no place where that promise could break.
func Plant(h History, p Promise, rng *rand.Rand) (History, bool) {
	h = History{Events: slices.Clone(h.Events), Saved: slices.Clone(h.Saved)}
	truth := trueOrder(h.Saved)

	// Collect every step where the error fits, then pick one.
	var spots []func()
	for _, group := range bySession(indexed(h.Events)) {
		var lastRead, lastWrite int64
		for _, step := range group {
			e := &h.Events[step.Seq] // indexed() keeps each event's position here
			if e.Status != OK {
				continue
			}
			read, written := lastRead, lastWrite
			switch {
			case e.Kind == Read && p == MonotonicReads && read > 0:
				spots = append(spots, func() { showLess(e, truth, read, rng) })
			case e.Kind == Read && p == ReadOwnWrites && written > 0:
				spots = append(spots, func() { showLess(e, truth, written, rng) })
			case e.Kind == Read && p == UnbrokenOrder && e.Count > 1:
				spots = append(spots, func() { e.Count-- })
			case e.Kind == Write && p == MonotonicWrites && written > 0:
				spots = append(spots, func() { swapPlaces(h, e.N, written) })
			case e.Kind == Write && p == WritesFollowReads && read > 0:
				spots = append(spots, func() { swapPlaces(h, e.N, read) })
			case e.Kind == Write && p == ConfirmedStays:
				spots = append(spots, func() {
					h.Saved = slices.DeleteFunc(h.Saved, func(r Record) bool { return r.N == e.N })
				})
			}
			if e.Kind == Read {
				lastRead = max(lastRead, e.Newest)
			} else {
				lastWrite = max(lastWrite, e.N)
			}
		}
	}
	if p == SavedOnce && len(truth) > 0 {
		spots = append(spots, func() {
			again := truth[rng.IntN(len(truth))]
			again.N = truth[len(truth)-1].N + 1
			h.Saved = append(h.Saved, again)
		})
	}
	if len(spots) == 0 {
		return h, false
	}
	spots[rng.IntN(len(spots))]()
	return h, true
}

// indexed returns copies of the events whose Seq is their position in the list.
func indexed(events []Event) []Event {
	out := slices.Clone(events)
	for i := range out {
		out[i].Seq = i
	}
	return out
}

// showLess makes a read show the true order only up to some place before limit.
func showLess(e *Event, truth order, limit int64, rng *rand.Rand) {
	e.Count = rng.Int64N(truth.upTo(limit-1) + 1)
	e.Newest = 0
	if e.Count > 0 {
		e.Newest = truth[e.Count-1].N
	}
}

// swapPlaces exchanges two records in the true order, and in the replies that reported them.
func swapPlaces(h History, a, b int64) {
	swap := func(n *int64) {
		switch *n {
		case a:
			*n = b
		case b:
			*n = a
		}
	}
	for i := range h.Saved {
		swap(&h.Saved[i].N)
	}
	for i := range h.Events {
		if h.Events[i].Kind == Write {
			swap(&h.Events[i].N)
		}
	}
}
