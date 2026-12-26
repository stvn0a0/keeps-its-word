// Command keeps tests a D1 database's consistency promises from six regions at once.
//
//	keeps run -scenario steady -out runs/steady.jsonl
//	keeps check runs/steady.jsonl
package main

import (
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"

	"github.com/stvn0a0/keeps-its-word/internal/checker"
	"github.com/stvn0a0/keeps-its-word/internal/history"
)

func main() {
	if len(os.Args) < 2 {
		fail(fmt.Errorf("usage: keeps run|check|lag|retry|restore"))
	}
	var err error
	switch command, args := os.Args[1], os.Args[2:]; command {
	case "run":
		err = run(args)
	case "check":
		err = check(args)
	case "lag":
		err = lag(args)
	case "retry":
		err = retry(args)
	case "restore":
		err = restore(args)
	default:
		err = fmt.Errorf("unknown command %q", command)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "keeps:", err)
	os.Exit(1)
}

func check(args []string) error {
	flags := flag.NewFlagSet("check", flag.ExitOnError)
	control := flags.Bool("control", false, "the run threw its bookmarks away, so broken promises are expected")
	needed := flags.Int("min-from-copies", 0, "fail unless copies other than the main one answered at least this many reads, all files together")
	flags.Parse(args)
	total := outcome{needed: *needed}
	for _, path := range flags.Args() {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		h, err := history.Load(file)
		file.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		fmt.Printf("%s\n", path)
		one := report(h, *control)
		total.broken += one.broken
		total.old += one.old
		total.missed += one.missed
		total.copies += one.copies
	}
	if *needed > 0 {
		fmt.Printf("%d reads from copies together, at least %d needed\n", total.copies, *needed)
	}
	return total.verdict(*control)
}

// outcome sums up what was found in one or more histories.
type outcome struct {
	broken int // broken promises
	old    int // reads that were out of date
	missed int // rules whose planted errors were not all caught
	copies int // reads answered by a copy other than the main one
	needed int // how many of those there have to be, or 0
}

func (o outcome) verdict(control bool) error {
	switch {
	case control && o.old == 0:
		return errors.New("the control saw no old answers, so it proves nothing")
	case !control && o.broken > 0:
		return fmt.Errorf("%d broken promises", o.broken)
	case !control && o.missed > 0:
		return fmt.Errorf("the checker could not prove itself for %d rules", o.missed)
	case o.copies < o.needed:
		return fmt.Errorf("copies answered %d reads, but at least %d are needed", o.copies, o.needed)
	}
	return nil
}

// report prints what the checker found, then breaks each promise on purpose in a copy of the same history
// to show that the checker would have noticed.
func report(h history.History, control bool) outcome {
	r := checker.Check(h)
	result := outcome{broken: len(r.Broken), old: r.Old, copies: r.FromCopies}
	fmt.Printf("  %d reads (%d from copies, %d out of date), %d confirmed writes, %d without a reply, %d failed reads, %d records saved\n",
		r.Reads, r.FromCopies, r.Old, r.Writes, r.Unknown, r.Failed, len(h.Saved))
	for _, p := range checker.Promises {
		line := fmt.Sprintf("  %-38s broken %3d times", p, r.Count(p))
		if !control {
			caught, planted := selfTest(h, p)
			line += fmt.Sprintf("   planted errors caught: %d of %d", caught, planted)
			if planted == 0 || caught < planted {
				result.missed++
			}
		}
		fmt.Println(line)
	}
	for i, v := range r.Broken {
		if i == 5 {
			fmt.Printf("  ... and %d more\n", len(r.Broken)-i)
			break
		}
		fmt.Println("  -", v)
	}
	return result
}

// selfTest breaks one rule in 100 copies of a history and counts how often the checker notices.
func selfTest(h history.History, p checker.Promise) (caught, planted int) {
	before := checker.Check(h).Count(p)
	for seed := range uint64(100) {
		bad, ok := checker.Plant(h, p, rand.New(rand.NewPCG(seed, 0)))
		if !ok {
			return 0, 0
		}
		planted++
		if checker.Check(bad).Count(p) > before {
			caught++
		}
	}
	return caught, planted
}
