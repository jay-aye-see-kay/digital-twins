package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/scripts/suite/testkey"
)

// version is of what a package's run writes and of its key.
const version = "1"

// target is one mutant, or the unmutated twin, and the packages run on it.
type target struct {
	m       mutant
	overlay string
	runs    []*pkgRun // every package of the suite, by name
	// settled is whether the mutant's own shard decided its scores, and the
	// other packages weren't asked.
	settled bool
}

// scored are the runs that the target's scores are read from.
func (t *target) scored() []*pkgRun {
	if !t.settled {
		return t.runs
	}
	return slices.DeleteFunc(slices.Clone(t.runs), func(r *pkgRun) bool { return r.name != t.m.shard })
}

// pkgRun is one package of the suite on one target.
type pkgRun struct {
	t    *target
	name string // as it names its cell file: the last element of its directory
	pkg  *testkey.Package
	key  string
	cost float64 // CPU seconds, the last time
	done bool
	was  bool // kept from an earlier run
}

// The files of a package's run: its cells, what go test printed, and what both were made from.
func (r *pkgRun) cells(out string) string  { return filepath.Join(out, r.t.m.id, r.name+".jsonl") }
func (r *pkgRun) output(out string) string { return filepath.Join(out, r.t.m.id, r.name+".out") }
func (r *pkgRun) note(out string) string   { return filepath.Join(out, r.t.m.id, r.name+".kept") }

// kept says what a package's cells and output were made from. It is written
// last, and is the only thing that makes them a result.
type kept struct {
	Key    string          `json:"key"`
	Inputs []testkey.Input `json:"inputs"`
	CPU    float64         `json:"cpu"` // seconds, with go's linking
}

// harness is one run of this command.
type harness struct {
	options
	w    *testkey.World
	tree *testkey.Tree
	wall *clock.Clock
	exe  string // the wrapper
	mu   sync.Mutex
	cpu  float64
}

// runAll has the results of every target, from what was kept or by running it.
func runAll(ctx context.Context, o options, env []string, todo []mutant) ([]*target, error) {
	h := &harness{options: o, wall: clock.NewWall()}
	start := h.wall.Now()
	var err error
	if h.w, err = testkey.NewWorld(ctx, env); err != nil {
		return nil, err //nolint:wrapcheck // it says what
	}
	defer h.w.Close()
	// The files are looked at before anything reads them, so that one written
	// to after is known.
	if h.tree, err = testkey.NewTree(h.w); err != nil {
		return nil, err //nolint:wrapcheck // it says what
	}
	h.exe = filepath.Join(h.w.Own, "wrapper")
	if err := os.WriteFile(h.exe, []byte(wrapper), 0o700); err != nil { //nolint:gosec // G306: it is run
		return nil, fmt.Errorf("%w: %w", errNoRun, err)
	}
	targets := make([]*target, len(todo))
	if err := each(2, todo, func(i int, m mutant) (err error) {
		targets[i], err = h.target(ctx, m)
		return err
	}); err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintf(o.log, "built what %d targets are made of in %s\n", len(todo), h.wall.Now().Sub(start).Round(time.Second))

	if err := h.inTwo(ctx, targets); err != nil {
		return nil, err
	}
	n, was := 0, 0
	for _, t := range targets {
		for _, r := range t.scored() {
			n++
			if r.was {
				was++
			}
		}
	}
	_, _ = fmt.Fprintf(o.log, "%d packages, %d of them kept from before; %.0f CPU seconds in %s\n", n, was, h.cpu, h.wall.Now().Sub(start).Round(time.Second))
	return targets, nil
}

// inTwo runs each mutant's own shard, and everything of a target that names none;
// then the rest of those that their shard didn't settle.
func (h *harness) inTwo(ctx context.Context, targets []*target) error {
	var first []*pkgRun
	for _, t := range targets {
		own := slices.DeleteFunc(slices.Clone(t.runs), func(r *pkgRun) bool { return r.name != t.m.shard })
		if h.whole || t.m.shard == "" {
			own = t.runs
		} else if len(own) == 0 {
			return fmt.Errorf("%w: %s: the suite has no shard %q", errMutant, t.m.id, t.m.shard)
		}
		first = append(first, own...)
	}
	if err := h.runs(ctx, first); err != nil {
		return err
	}
	var rest []*pkgRun
	for _, t := range targets {
		if h.whole || t.m.shard == "" {
			continue
		}
		own := t.runs[slices.IndexFunc(t.runs, func(r *pkgRun) bool { return r.done })]
		var err error
		if t.settled, err = settles(own.cells(h.out)); err != nil {
			return err
		}
		if !t.settled {
			_, _ = fmt.Fprintf(h.log, "%s: its shard, %s, doesn't settle it: running the others\n", t.m.id, t.m.shard)
			rest = append(rest, slices.DeleteFunc(slices.Clone(t.runs), func(r *pkgRun) bool { return r.done })...)
		}
	}
	return h.runs(ctx, rest)
}

// each calls f on every one of xs, n at a time, and joins the errors.
func each[T any](n int, xs []T, f func(int, T) error) error {
	errs := make([]error, len(xs))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(1, n) {
		wg.Go(func() {
			for i := range next {
				errs[i] = f(i, xs[i])
			}
		})
	}
	for i := range xs {
		next <- i
	}
	close(next)
	wg.Wait()
	return errors.Join(errs...)
}

// target compiles what the suite's tests are made of with the mutant in it, and
// so knows which of its packages have run on just that.
func (h *harness) target(ctx context.Context, m mutant) (*target, error) {
	t := &target{m: m}
	var flags []string
	if m.file != "" {
		var err error
		if t.overlay, err = writeOverlay(h.out, m); err != nil {
			return nil, err
		}
		flags = []string{"-overlay=" + t.overlay}
	}
	pkgs, err := h.w.List(ctx, flags, []string{h.suite})
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", errNoRun, m.id, err)
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("%w: %s has no test packages", errNoRun, h.suite)
	}
	if err := os.MkdirAll(filepath.Join(h.out, m.id), 0o750); err != nil {
		return nil, fmt.Errorf("%w: %w", errNoRun, err)
	}
	for _, p := range pkgs {
		r := &pkgRun{t: t, name: filepath.Base(p.Dir), pkg: p, key: h.key(p)}
		var k kept
		if b, err := os.ReadFile(r.note(h.out)); err == nil && json.Unmarshal(b, &k) == nil {
			r.cost = k.CPU
			r.was = !h.fresh && k.Key == r.key && len(h.tree.Changed(k.Inputs)) == 0
			r.done = r.was
		}
		t.runs = append(t.runs, r)
	}
	return t, nil
}

// testArgs are the suite's own flags.
func (h *harness) testArgs() []string {
	args := []string{"-agreement.exhaustive"}
	if h.whole {
		args = append(args, "-agreement.fresh")
	}
	return args
}

// key is what decides a package's cells and output, but for the files it opens.
// Which mutant it is isn't in it: that is in the code.
func (h *harness) key(p *testkey.Package) string {
	sum := testkey.NewHash()
	_, _ = fmt.Fprintf(sum, "mutants %s\npackage %s\nargs %q\n%s", version, p.Path, h.testArgs(), wrapper)
	for _, line := range slices.Concat(h.w.Keyed, p.Code) {
		_, _ = fmt.Fprintln(sum, line)
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		_, _ = fmt.Fprintln(sum, name, h.tree.State(filepath.Join(h.w.Root, name), false))
	}
	return sum.Hex()
}

// runs has the results of packages by running those that have none, the longest first.
func (h *harness) runs(ctx context.Context, rs []*pkgRun) error {
	rs = slices.DeleteFunc(slices.Clone(rs), func(r *pkgRun) bool { return r.done })
	slices.SortStableFunc(rs, func(a, b *pkgRun) int { return cmp.Compare(b.cost, a.cost) })
	if len(rs) > 0 {
		_, _ = fmt.Fprintf(h.log, "running %d packages, %d at a time, into %s\n", len(rs), h.jobs, h.out)
	}
	return each(h.jobs, rs, func(_ int, r *pkgRun) error {
		began := h.wall.Now()
		cpu, err := h.run(ctx, r)
		status := "ran"
		if err != nil {
			status = err.Error()
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.cpu += cpu
		_, _ = fmt.Fprintf(h.log, "  %-34s %-15s %5.0fs %5.0f CPU  %s\n", r.t.m.id, r.name, h.wall.Now().Sub(began).Seconds(), cpu, status)
		return err
	})
}

// wrapper is given to go test as -exec: it has the binary log what it opens, and
// collect garbage as late as scripts/suite has it.
const wrapper = `#!/bin/sh
export GOGC="${GOGC-400}" GOMEMLIMIT="${GOMEMLIMIT-2560MiB}"
exec "$@" -test.testlogfile="$MUTANTS_LOG"
`

// run runs one package on one target and keeps its result, unless it crashed or
// something it is made of was written to meanwhile.
func (h *harness) run(ctx context.Context, r *pkgRun) (cpu float64, err error) {
	for _, old := range []string{r.note(h.out), r.cells(h.out)} {
		if err := os.RemoveAll(old); err != nil {
			return 0, fmt.Errorf("%w: %w", errNoRun, err)
		}
	}
	log := filepath.Join(h.w.Own, r.t.m.id+"-"+r.name+".log")
	args := []string{"test", "-count=1", "-vet=off", "-exec=" + h.exe, "-timeout=" + h.timeout.String()}
	if r.t.overlay != "" {
		args = append(args, "-overlay="+r.t.overlay)
	}
	args = append(append(args, r.pkg.Path, "-args", "-agreement.cells="+filepath.Dir(r.cells(h.out))), h.testArgs()...)
	f, err := os.Create(r.output(h.out))
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errNoRun, err)
	}
	defer func() { _ = f.Close() }()
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // G204: go test, with arguments the harness builds
	cmd.Dir, cmd.Env = h.w.Root, append(slices.Clone(h.w.Env), "MUTANTS_LOG="+log)
	cmd.Stdout, cmd.Stderr = f, f
	runErr := cmd.Run()
	if s := cmd.ProcessState; s != nil {
		cpu = (s.UserTime() + s.SystemTime()).Seconds()
	}
	var exit *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exit) {
		return cpu, fmt.Errorf("%w: %w", errNoRun, runErr)
	}
	if _, err := os.Stat(r.cells(h.out)); err != nil {
		return cpu, fmt.Errorf("%w: no cells (did it build?): see %s", errNoRun, f.Name())
	}
	r.done = true
	if runErr != nil && r.t.m.id == baselineID {
		return cpu, fmt.Errorf("%w: see %s", errBaseline, f.Name())
	}
	return cpu, h.keep(r, log, cpu)
}

func (h *harness) keep(r *pkgRun, log string, cpu float64) error {
	if _, crashed, err := readFailures(r.output(h.out)); err != nil || crashed {
		return err
	}
	b, err := os.ReadFile(log) //nolint:gosec // G304: this command's own
	if err != nil {
		return fmt.Errorf("%w: %w", errNoRun, err)
	}
	inputs, err := h.tree.Opened(b, r.pkg.Dir)
	if err != nil {
		return fmt.Errorf("%w: %w", errNoRun, err)
	}
	paths := slices.Clone(r.pkg.Sources)
	for _, in := range inputs {
		if !in.Looked() {
			paths = append(paths, h.tree.Path(in))
		}
	}
	if at := h.tree.Touched(paths); at != "" {
		return fmt.Errorf("%w: %s was written to meanwhile: which of the two ran isn't known", errNoRun, at)
	}
	b, err = json.Marshal(kept{Key: r.key, Inputs: inputs, CPU: cpu})
	if err != nil {
		return fmt.Errorf("%w: %w", errNoRun, err)
	}
	if err := os.WriteFile(r.note(h.out), b, 0o600); err != nil {
		return fmt.Errorf("%w: %w", errNoRun, err)
	}
	return nil
}
