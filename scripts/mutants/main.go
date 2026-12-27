// Command mutants is the agreement suite's mutation harness and gate
// (docs/mutation.md, mise run mutants).
//
// It builds each mutant (mutants.go) with go test's -overlay, so the source
// tree is never edited and mutants run side by side, and runs the agreement
// suite's packages (internal/github/agreement/...: the whole-suite checks
// and a package per shard) over the exhaustive matrix (-agreement.exhaustive),
// recording every comparison cell (-agreement.cells). Then it scores each tier
// offline: a tier kills a mutant if its selection of the matrix holds a failed
// cell, or the mutant fails something every tier runs. The unmutated twin runs
// too, as the baseline, which must pass.
//
// Two things aren't run. A mutant that names the shard that catches it
// (mutant.shard) runs that one alone, if a cell fails there that every tier
// compares at every seed: nothing another shard finds can change its scores.
// And a package that has run on the same binary, environment and files has its
// result (scripts/suite/testkey), so a second run costs what changed.
//
//	go run ./scripts/mutants [-j N] [-only id,id] [-fresh] [-whole] [-out DIR] [-seeds N] [-scores FILE]
//
// It prints the table, writes it to the scores file (checked in, so a fall
// shows in review), and exits 1 if the gate fails. Run it from the
// repository's root.
//
// It takes most of the machine, so it runs rarely: by the main session, never
// per card and never by a subagent (docs/mutation.md#the-rule-for-cards). It
// refuses to start unless MUTANTS_I_AM_MAIN=1 is set, so a run is a deliberate
// choice.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

var (
	errUsage    = errors.New("usage")
	errMutant   = errors.New("mutant")
	errGate     = errors.New("the mutation gate fails")
	errNotMain  = errors.New("refusing to run: the gate takes most of the machine and only the main session runs it, every 10 to 20 cards, never a subagent (docs/mutation.md#the-rule-for-cards); set MUTANTS_I_AM_MAIN=1 to run it")
	errNoRun    = errors.New("did not run")
	errBaseline = errors.New("the unmutated twin fails the exhaustive matrix")
)

// baselineID is the run with no mutation.
const baselineID = "baseline"

// suite is the agreement suite: its own package, with the whole-suite tests,
// and a package per shard (internal/github/agreement/shards.go).
const suite = "./internal/github/agreement/..."

func main() {
	o := options{suite: suite, mutants: mutants(), log: os.Stdout}
	flag.StringVar(&o.out, "out", ".mutants", "directory for each run's cells and output, and what they were made from")
	flag.IntVar(&o.jobs, "j", max(1, runtime.NumCPU()/2), "packages at once, each about 2 cores and 2 to 3 GB")
	only := flag.String("only", "", "comma-separated ids to run and score (the unmutated twin is \"baseline\"); the scores file isn't written")
	flag.BoolVar(&o.fresh, "fresh", false, "run everything, whatever was kept")
	flag.BoolVar(&o.whole, "whole", false, "run every package for every mutant, and in each find every cell's outcome afresh after every step")
	flag.IntVar(&o.seeds, "seeds", 200, "seeds to score check over")
	flag.StringVar(&o.scores, "scores", "scripts/mutants/scores.txt", "the checked-in scores file to write")
	flag.DurationVar(&o.timeout, "timeout", time.Hour, "go test's -timeout for each package")
	flag.Parse()
	if os.Getenv("MUTANTS_I_AM_MAIN") != "1" {
		fmt.Fprintln(os.Stderr, "mutants:", errNotMain)
		os.Exit(2)
	}
	if *only != "" {
		o.only = strings.Split(*only, ",")
	}
	if err := run(context.Background(), o, os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, "mutants:", err)
		os.Exit(1)
	}
}

type options struct {
	mutants      []mutant
	suite        string // the packages' pattern
	out          string
	jobs         int
	only         []string // nil is everything
	fresh, whole bool
	seeds        int
	scores       string
	timeout      time.Duration
	log          io.Writer
}

func run(ctx context.Context, o options, env []string) error {
	if err := checkMutants(o.mutants); err != nil {
		return err
	}
	var err error
	if o.out, err = filepath.Abs(o.out); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if err := os.MkdirAll(o.out, 0o750); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	todo := slices.Concat([]mutant{{id: baselineID}}, o.mutants)
	if o.only != nil {
		for _, id := range o.only {
			if !slices.ContainsFunc(todo, func(m mutant) bool { return m.id == id }) {
				return fmt.Errorf("%w: -only: no mutant %q", errUsage, id)
			}
		}
		todo = slices.DeleteFunc(todo, func(m mutant) bool { return !slices.Contains(o.only, m.id) })
	}
	targets, err := runAll(ctx, o, env, todo)
	if err != nil {
		return err
	}
	rep, err := scoreTargets(targets, o.out, o.seeds)
	if err != nil {
		return err
	}
	text := rep.String()
	_, _ = fmt.Fprint(o.log, "\n"+text)
	if o.only == nil {
		if err := os.WriteFile(o.scores, []byte(text), 0o600); err != nil {
			return fmt.Errorf("%w: %w", errUsage, err)
		}
	}
	if fails := rep.gate(); len(fails) > 0 {
		return fmt.Errorf("%w:\n  %s", errGate, strings.Join(fails, "\n  "))
	}
	if o.only == nil {
		_, _ = fmt.Fprintln(o.log, "\nThe gate passes.")
	}
	return nil
}

// checkMutants fails on a mutant whose old text isn't in its file exactly
// once, or that repeats an id.
func checkMutants(ms []mutant) error {
	seen := map[string]bool{baselineID: true}
	for _, m := range ms {
		if seen[m.id] {
			return fmt.Errorf("%w: %s: the id is used twice", errMutant, m.id)
		}
		seen[m.id] = true
		src, err := os.ReadFile(m.file)
		if err != nil {
			return fmt.Errorf("%w: %s: %w (run from the repository's root)", errMutant, m.id, err)
		}
		if n := strings.Count(string(src), m.old); n != 1 {
			return fmt.Errorf("%w: %s: its text occurs %d times in %s, want once: update mutants.go", errMutant, m.id, n, m.file)
		}
	}
	return nil
}

// writeOverlay writes the mutated file and go's overlay naming it, and
// returns the overlay's path.
func writeOverlay(out string, m mutant) (string, error) {
	src, err := os.ReadFile(m.file)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", errMutant, m.id, err)
	}
	dir := filepath.Join(out, "src", m.id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("%w: %s: %w", errMutant, m.id, err)
	}
	mutated := filepath.Join(dir, filepath.Base(m.file))
	//nolint:gosec // G703: the path is under the harness's own output directory, named by a mutant id from mutants.go
	if err := os.WriteFile(mutated, []byte(strings.Replace(string(src), m.old, m.new, 1)), 0o600); err != nil {
		return "", fmt.Errorf("%w: %s: %w", errMutant, m.id, err)
	}
	orig, err := filepath.Abs(m.file)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", errMutant, m.id, err)
	}
	ov := filepath.Join(dir, "overlay.json")
	body, err := json.Marshal(map[string]map[string]string{"Replace": {orig: mutated}})
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", errMutant, m.id, err)
	}
	if err := os.WriteFile(ov, body, 0o600); err != nil {
		return "", fmt.Errorf("%w: %s: %w", errMutant, m.id, err)
	}
	return ov, nil
}
