// Command mutants is the agreement suite's mutation harness and gate
// (docs/mutation.md, mise run mutants).
//
// It builds each mutant (mutants.go) with go test's -overlay, so the source
// tree is never edited and mutants run side by side, and runs the agreement
// suite's packages (internal/github/agreement/...: the whole-suite checks
// and a package per shard) once per mutant over the exhaustive matrix
// (-agreement.exhaustive), recording every comparison cell, a file per
// package (-agreement.cells), with whether check skips it because its read
// traces held (card 060). The unmutated twin runs too, as the baseline, which
// must pass. Then it scores each tier offline: a tier kills a mutant if its
// selection of the matrix holds a failed cell, or the mutant fails something
// every tier runs (a step's own checks, another test, a base-world verdict).
// Check's selection at a seed is the cells it doesn't skip and the canary's
// at that seed (cellfile.Canary).
//
//	go run ./scripts/mutants [-j N] [-only id,id] [-score] [-out DIR] [-seeds N] [-scores FILE]
//
// It prints the table, writes it to the scores file (checked in, so a fall
// shows in review), and exits 1 if the gate fails. Run it from the
// repository's root.
//
// It takes about 50 minutes on most of the machine's cores, so it runs
// rarely: by the main session, every 10 to 20 cards, never per card and
// never by a subagent (docs/mutation.md#the-rule-for-cards). It refuses to
// start unless MUTANTS_I_AM_MAIN=1 is set, so a run is a deliberate choice.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
)

var (
	errUsage    = errors.New("usage")
	errMutant   = errors.New("mutant")
	errGate     = errors.New("the mutation gate fails")
	errNotMain  = errors.New("refusing to run: the gate takes about 50 minutes and only the main session runs it, every 10 to 20 cards, never a subagent (docs/mutation.md#the-rule-for-cards); set MUTANTS_I_AM_MAIN=1 to run it")
	errNoRun    = errors.New("did not run")
	errBaseline = errors.New("the unmutated twin fails the exhaustive matrix")
)

// baselineID is the run with no mutation.
const baselineID = "baseline"

func main() {
	out := flag.String("out", ".mutants", "directory for each run's cells and output")
	jobs := flag.Int("j", max(1, runtime.NumCPU()/9), "runs at once (each is the suite's packages side by side, about 9 cores between them)")
	only := flag.String("only", "", "comma-separated ids to run (baseline is \"baseline\"); the others' results are read from -out")
	scoreOnly := flag.Bool("score", false, "run nothing: score what -out holds")
	seeds := flag.Int("seeds", 200, "seeds to score check over")
	scores := flag.String("scores", "scripts/mutants/scores.txt", "the checked-in scores file to write")
	timeout := flag.Duration("timeout", time.Hour, "go test's -timeout for each run")
	flag.Parse()
	if os.Getenv("MUTANTS_I_AM_MAIN") != "1" {
		fmt.Fprintln(os.Stderr, "mutants:", errNotMain)
		os.Exit(2)
	}
	o := options{out: *out, jobs: *jobs, seeds: *seeds, scores: *scores, timeout: *timeout}
	if *only != "" {
		o.only = strings.Split(*only, ",")
	}
	if *scoreOnly {
		o.only = []string{}
	}
	if err := run(context.Background(), o); err != nil {
		fmt.Fprintln(os.Stderr, "mutants:", err)
		os.Exit(1)
	}
}

type options struct {
	// packages are the suite's test packages, by the name each gives its
	// cell file: every one must write one.
	packages []string
	out      string
	jobs     int
	only     []string // nil runs everything; empty runs nothing
	seeds    int
	scores   string
	timeout  time.Duration
}

func run(ctx context.Context, o options) error {
	ms := mutants()
	if err := checkMutants(ms); err != nil {
		return err
	}
	if err := os.MkdirAll(o.out, 0o750); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	out, err := filepath.Abs(o.out)
	if err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	todo := slices.Concat([]mutant{{id: baselineID}}, ms)
	if o.only != nil {
		for _, id := range o.only {
			if !slices.ContainsFunc(todo, func(m mutant) bool { return m.id == id }) {
				return fmt.Errorf("%w: -only: no mutant %q", errUsage, id)
			}
		}
		todo = slices.DeleteFunc(todo, func(m mutant) bool { return !slices.Contains(o.only, m.id) })
	}
	if len(todo) > 0 {
		if o.packages, err = suitePackages(ctx); err != nil {
			return err
		}
	}
	if err := runAll(ctx, o, out, todo); err != nil {
		return err
	}
	rep, err := scoreDir(out, ms, o.seeds)
	if err != nil {
		return err
	}
	text := rep.String()
	fmt.Print("\n" + text)
	if err := os.WriteFile(o.scores, []byte(text), 0o600); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if fails := rep.gate(); len(fails) > 0 {
		return fmt.Errorf("%w:\n  %s", errGate, strings.Join(fails, "\n  "))
	}
	fmt.Println("\nThe gate passes.")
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

// runAll runs the agreement package for each of todo, jobs at a time.
func runAll(ctx context.Context, o options, out string, todo []mutant) error {
	if len(todo) == 0 {
		return nil
	}
	wall := clock.NewWall()
	start := wall.Now()
	fmt.Printf("running %d of the agreement suite's exhaustive matrix, %d at a time, into %s\n", len(todo), o.jobs, out)
	errs := make([]error, len(todo))
	var wg sync.WaitGroup
	sem := make(chan struct{}, o.jobs)
	for i, m := range todo {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			began := wall.Now()
			errs[i] = runOne(ctx, o, out, m)
			status := "ran"
			if errs[i] != nil {
				status = errs[i].Error()
			}
			fmt.Printf("  %-34s %5.0fs  %s\n", m.id, wall.Now().Sub(began).Seconds(), status)
		})
	}
	wg.Wait()
	fmt.Printf("ran in %s\n", wall.Now().Sub(start).Round(time.Second))
	return errors.Join(errs...)
}

// runOne runs the agreement suite's packages against one mutant (or the
// baseline), writing each package's cells to DIR/<id>.cells/<package>.jsonl
// and go test's output to DIR/<id>.out.
func runOne(ctx context.Context, o options, out string, m mutant) error {
	cells := cellsDir(out, m.id)
	if err := os.RemoveAll(cells); err != nil {
		return fmt.Errorf("%w: %w", errNoRun, err)
	}
	args := []string{"test", "-count=1", "-timeout=" + o.timeout.String()}
	if m.file != "" {
		ov, err := writeOverlay(out, m)
		if err != nil {
			return err
		}
		args = append(args, "-overlay="+ov)
	}
	args = append(args, suite, "-args", "-agreement.cells="+cells, "-agreement.exhaustive")
	f, err := os.Create(filepath.Join(out, m.id+".out")) //nolint:gosec // G304: the harness's own output directory
	if err != nil {
		return fmt.Errorf("%w: %w", errNoRun, err)
	}
	defer func() { _ = f.Close() }()
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // G204: go test, with arguments the harness builds
	cmd.Stdout, cmd.Stderr = f, f
	runErr := cmd.Run()
	for _, p := range o.packages {
		if _, err := os.Stat(filepath.Join(cells, p+".jsonl")); err != nil {
			return fmt.Errorf("%w: no cells from the package %s (did it build?): see %s", errNoRun, p, f.Name())
		}
	}
	var exit *exec.ExitError
	switch {
	case runErr == nil, errors.As(runErr, &exit) && m.id != baselineID:
		return nil // a mutant's tests failing is what a mutant is for
	case errors.As(runErr, &exit):
		return fmt.Errorf("%w: see %s", errBaseline, f.Name())
	default:
		return fmt.Errorf("%w: %w", errNoRun, runErr)
	}
}

// suite is the agreement suite: its own package, with the whole-suite tests,
// and a package per shard (internal/github/agreement/shards.go).
const suite = "./internal/github/agreement/..."

// suitePackages are the names of the suite's test packages, as each names
// its cell file: the last element of its directory ("agreement", or the
// shard's name).
func suitePackages(ctx context.Context) ([]string, error) {
	b, err := exec.CommandContext(ctx, "go", "list", "-f", "{{if .TestGoFiles}}{{.Dir}}{{end}}", suite).Output()
	if err != nil {
		return nil, fmt.Errorf("%w: go list %s: %w", errNoRun, suite, err)
	}
	var out []string
	for dir := range strings.FieldsSeq(string(b)) {
		out = append(out, filepath.Base(dir))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: go list %s lists no test packages", errNoRun, suite)
	}
	return out, nil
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
