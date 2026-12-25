// Command keeps tests a D1 database's consistency promises from six regions at once.
//
//	keeps run -scenario steady -out runs/steady.jsonl
//	keeps check runs/steady.jsonl
package main

import (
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
	flags.Parse(args)
	broken := 0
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
		broken += report(h, *control)
	}
	if broken > 0 && !*control {
		return fmt.Errorf("%d broken promises", broken)
	}
	return nil
}

// report prints what the checker found, then breaks each promise on purpose in a copy of the same history
// to show that the checker would have noticed.
func report(h history.History, control bool) int {
	r := checker.Check(h)
	fmt.Printf("  %d reads (%d from copies, %d out of date), %d confirmed writes, %d without a reply, %d failed reads, %d records saved\n",
		r.Reads, r.FromCopies, r.Old, r.Writes, r.Unknown, r.Failed, len(h.Saved))
	for _, p := range checker.Promises {
		line := fmt.Sprintf("  %-38s broken %3d times", p, r.Count(p))
		if !control {
			line += "   " + selfTest(h, p)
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
	return len(r.Broken)
}

func selfTest(h history.History, p checker.Promise) string {
	const tries = 100
	caught, planted := 0, 0
	for seed := range uint64(tries) {
		bad, ok := checker.Plant(h, p, rand.New(rand.NewPCG(seed, 0)))
		if !ok {
			return "no place to plant an error"
		}
		planted++
		if checker.Check(bad).Count(p) > checker.Check(h).Count(p) {
			caught++
		}
	}
	return fmt.Sprintf("planted errors caught: %d of %d", caught, planted)
}
