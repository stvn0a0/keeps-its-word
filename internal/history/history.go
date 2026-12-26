// Package history holds what each client saw and what the database kept.
package history

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
)

// Event is one step of one session: a write or a read, and the answer it got.
type Event struct {
	Session string `json:"session"`
	Step    int    `json:"step"` // position in the session, from 1
	Kind    string `json:"kind"` // Write or Read
	Status  string `json:"status"`

	Seq    int   `json:"seq,omitempty"`    // write: the session's own number for the record
	N      int64 `json:"n,omitempty"`      // write: the place in line the database gave it
	Count  int64 `json:"count"`            // read: how many records were visible
	Newest int64 `json:"newest,omitempty"` // read: the largest place in line visible

	Region string  `json:"region"`         // where the client was meant to run
	City   string  `json:"city,omitempty"` // where it ran
	From   string  `json:"from,omitempty"` // region of the copy that answered
	Main   bool    `json:"main"`           // the main copy answered
	Ms     float64 `json:"ms"`
	Error  string  `json:"error,omitempty"`
}

const (
	Write = "write"
	Read  = "read"

	OK      = "ok"
	Unknown = "unknown" // no reply arrived, so the write may or may not have been saved
	Failed  = "failed"  // the database answered with an error
)

// Record is one row the main copy held at the end. The rows sorted by N are the one true order.
type Record struct {
	N       int64  `json:"n"`
	Session string `json:"session"`
	Seq     int    `json:"seq"`
	Try     int    `json:"try,omitempty"` // which attempt saved it, when a write was sent twice
}

// History is everything one run left behind.
type History struct {
	Events []Event
	Saved  []Record
}

type line struct {
	Event *Event  `json:"event,omitempty"`
	Saved *Record `json:"saved,omitempty"`
}

// Save writes one JSON object per line.
func (h History) Save(w io.Writer) error {
	out := json.NewEncoder(w)
	for i := range h.Events {
		if err := out.Encode(line{Event: &h.Events[i]}); err != nil {
			return err
		}
	}
	for i := range h.Saved {
		if err := out.Encode(line{Saved: &h.Saved[i]}); err != nil {
			return err
		}
	}
	return nil
}

// Load reads what Save wrote.
func Load(r io.Reader) (History, error) {
	var h History
	in := bufio.NewScanner(r)
	in.Buffer(nil, 1<<20)
	for number := 1; in.Scan(); number++ {
		var l line
		if err := json.Unmarshal(in.Bytes(), &l); err != nil {
			return h, fmt.Errorf("line %d: %w", number, err)
		}
		switch {
		case l.Event != nil:
			h.Events = append(h.Events, *l.Event)
		case l.Saved != nil:
			h.Saved = append(h.Saved, *l.Saved)
		default:
			return h, fmt.Errorf("line %d: neither an event nor a saved record", number)
		}
	}
	return h, in.Err()
}
