// Command suite runs the tests that this code hasn't passed yet
// (docs/tools-and-shipping.md#tests-that-passed-arent-run-again). scripts/test.sh runs it.
//
// A test package that passed is kept under a key: what its binary is built from, the
// environment and the programs it was given, and the content of every file it opened. The
// same key in any checkout on the machine is the same result, and isn't run again. Go's own
// cache keys a file by its absolute path and its time, so nothing that opens one is ever
// reused by a second worktree (cmd/go/internal/test, computeTestInputsID).
//
//	go run ./scripts/suite [-short] [-fresh] [-why] [-audit] [packages]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

var (
	errSuite  = errors.New("suite")
	errFailed = errors.New("tests failed")
)

// Settings of this command's own, which no test is given.
const (
	freshEnv   = "SUITE_FRESH"   // run everything, as -fresh does
	resultsEnv = "SUITE_RESULTS" // where the results are kept
)

type options struct {
	short, fresh, why, audit bool
	packages                 []string
	results                  string // the directory of what passed
}

func main() {
	o := options{fresh: os.Getenv(freshEnv) != "", results: os.Getenv(resultsEnv)}
	flag.BoolVar(&o.short, "short", false, "give the tests -short")
	flag.BoolVar(&o.fresh, "fresh", o.fresh, "run every test, whatever has passed before (or "+freshEnv+"=1)")
	flag.BoolVar(&o.why, "why", false, "say what would run, and why, and run nothing")
	flag.BoolVar(&o.audit, "audit", false, "run every test, a package at a time, and say which files of the checkout something read that the key doesn't have; nothing else may use the checkout meanwhile (Linux)")
	flag.Parse()
	o.packages = flag.Args()
	if len(o.packages) == 0 {
		o.packages = []string{"./..."}
	}
	if err := o.locate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := run(context.Background(), o, os.Environ(), os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// locate settles where the results are: one place for every checkout of the machine's user.
func (o *options) locate() error {
	if o.results != "" {
		return nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("%w: %w (set %s)", errSuite, err, resultsEnv)
	}
	o.results = filepath.Join(cache, "digital-twins", "tests")
	return nil
}
