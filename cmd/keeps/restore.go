package main

import (
	"flag"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/stvn0a0/keeps-its-word/internal/history"
)

type part struct {
	Events []history.Event
	Next   place
}

// restore takes the database back in time while sessions are open, and prints what they see afterwards.
// Cloudflare doesn't document this case, so nothing here counts as a broken promise.
func restore(args []string) error {
	flags := flag.NewFlagSet("restore", flag.ExitOnError)
	connect := target(flags)
	folder := flags.String("worker", "worker", "folder with wrangler.jsonc")
	database := flags.String("database", "keeps-its-word", "the test database. Everything written after the restore point is lost")
	flags.Parse(args)
	w, err := connect()
	if err != nil {
		return err
	}
	if err := w.call("setup", struct{}{}, &struct{}{}); err != nil {
		return err
	}
	name := "restore-" + time.Now().UTC().Format("0102T150405")
	take := func(who, region string, from *place, kinds ...string) (part, error) {
		// One early write, then two before and one after the restore in every region.
		s := session{Run: name, Session: who, Bookmarks: true, From: from, RunWrites: 1 + 3*len(regions)}
		for _, kind := range kinds {
			s.Steps = append(s.Steps, step{Region: region, Kind: kind})
		}
		var got part
		err := w.call("session", s, &got)
		return got, err
	}

	early, err := take("early", mainRegion, nil, history.Write, history.Read)
	if err != nil {
		return err
	}
	if early.Next.Bookmark == nil {
		return fmt.Errorf("the database gave no bookmark to go back to")
	}
	fmt.Println("one record saved, restore point noted")
	time.Sleep(2 * time.Second)

	open := map[string]part{}
	for _, region := range regions {
		got, err := take("open-"+region, region, nil, history.Write, history.Write, history.Read)
		if err != nil {
			return err
		}
		open[region] = got
		show("before", region, got.Events[2:])
	}

	command := exec.Command("npx", "wrangler", "d1", "time-travel", "restore", *database, "--bookmark="+*early.Next.Bookmark)
	command.Dir = *folder
	command.Stdin = strings.NewReader("y\n")
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("restore: %w\n%s", err, output)
	}
	fmt.Println("database restored to the point with one record")

	for _, region := range regions {
		from := open[region].Next
		got, err := take("open-"+region, region, &from, history.Read, history.Write, history.Read)
		if err != nil {
			fmt.Printf("  after   %-5s %v\n", region, err)
			continue
		}
		show("after", region, got.Events)
	}
	for _, region := range regions {
		got, err := take("new-"+region, region, nil, history.Read)
		if err != nil {
			return err
		}
		show("new", region, got.Events)
	}
	return nil
}

func show(when, region string, events []history.Event) {
	for _, e := range events {
		what := fmt.Sprintf("sees %d records, newest %d", e.Count, e.Newest)
		if e.Kind == history.Write {
			what = fmt.Sprintf("writes and gets place %d", e.N)
		}
		if e.Status != history.OK {
			what = e.Kind + " " + e.Status + ": " + e.Error
		}
		fmt.Printf("  %-7s %-5s %s (%s, %.0f ms)\n", when, region, what, e.From, e.Ms)
	}
}
