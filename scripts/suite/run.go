package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"

	"github.com/jay-aye-see-kay/digital-twins/scripts/suite/testkey"
)

// group is how some of the packages are run: the settings that cost least
// (docs/tools-and-shipping.md#how-the-checks-run).
type group struct {
	args []string // of go test, all of which are in the key
	jobs int      // packages at a time
	// report has what TestReplay logs shown, though it passed.
	report bool
}

// The fidelity package, the slowest, runs beside the others on 4 cores, and the
// one replay of the recordings also prints its report.
func groupOf(p *testkey.Package) group {
	if p.Dir == "internal/fidelity" {
		return group{args: []string{"-json", "-cpu=4"}, jobs: 1, report: true}
	}
	return group{args: []string{"-json", "-cpu=2"}, jobs: 4}
}

const timeout = 30 * time.Minute // of a test binary

// suite is one run of this command.
type suite struct {
	options
	w        *testkey.World
	tree     *testkey.Tree
	store    store
	wall     *clock.Clock
	docker   string
	out, err io.Writer

	mu   sync.Mutex // of what follows, and of the store
	kept int
	lost []string // passed, and not kept: why
}

func run(ctx context.Context, o options, caller []string, stdout, stderr io.Writer) error {
	w, err := testkey.NewWorld(ctx, caller)
	if err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	defer w.Close()
	s := &suite{options: o, w: w, store: store{o.results}, wall: clock.NewWall(), out: stdout, err: stderr}
	// The files are looked at before the compiler reads them, so that one written to after
	// is known, whichever of the two it reached.
	if s.tree, err = testkey.NewTree(w); err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	tests, err := w.List(ctx, nil, o.packages)
	if err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	if slices.ContainsFunc(tests, func(p *testkey.Package) bool { return p.AsksDocker }) {
		s.docker = w.Daemon(ctx)
	}
	s.store.trim(s.wall.Now())

	var todo []*testkey.Package
	var saved float64
	for _, p := range tests {
		r, why := s.passed(p)
		if r == nil {
			todo = append(todo, p)
			if o.why {
				_, _ = fmt.Fprintf(stdout, "runs\t%s\t%s\n", p.Path, why)
			}
			continue
		}
		saved += r.Seconds
		_, _ = fmt.Fprintf(stdout, "ok  \t%s\t(cached: %.1fs, %s in %s)\n%s", p.Path, r.Seconds, r.When.Local().Format("Jan 2 15:04"), filepath.Base(r.Where), r.Output) //nolint:gosmopolitan // for whoever is at this machine
	}
	summary := fmt.Sprintf("suite: %d of %d test packages passed on this code before (%.0f s of tests), %d run", len(tests)-len(todo), len(tests), saved, len(todo))
	if o.why {
		_, _ = fmt.Fprintln(stdout, summary)
		return nil
	}
	_, _ = fmt.Fprintln(stderr, summary)
	if o.audit {
		return s.auditAll(ctx, todo)
	}
	err = s.runAll(ctx, todo)
	if len(todo) > 0 {
		_, _ = fmt.Fprintf(stderr, "suite: %d results kept\n", s.kept)
	}
	for _, why := range s.lost {
		_, _ = fmt.Fprintln(stderr, "suite: passed, and will run again:", why)
	}
	return err
}

// key is what decides a package's result, but for the files it opens.
func (s *suite) key(p *testkey.Package, short bool) string {
	h := testkey.NewHash()
	_, _ = fmt.Fprintf(h, "suite %s %s/%s\npackage %s\n", version, runtime.GOOS, runtime.GOARCH, p.Path)
	_, _ = fmt.Fprint(h, wrapper)
	_, _ = fmt.Fprintf(h, "args %q short %t\n", groupOf(p).args, short && p.AsksShort)
	for _, line := range s.w.Keyed {
		_, _ = fmt.Fprintln(h, line)
	}
	if p.AsksDocker {
		_, _ = fmt.Fprintln(h, s.docker)
	}
	// Which language, and which GODEBUG settings, go.mod asks for; and both are read by a go
	// that a test runs.
	for _, name := range []string{"go.mod", "go.sum"} {
		_, _ = fmt.Fprintln(h, name, s.tree.State(filepath.Join(s.w.Root, name), false))
	}
	for _, line := range p.Code {
		_, _ = fmt.Fprintln(h, line)
	}
	return h.Hex()
}

// passed is a result that p has had with everything it is made of and has opened as it is
// now, or why there is none. All that runs with -short runs without, so a pass without it
// is a pass with it (docs/tools-and-shipping.md#tests-that-passed-arent-run-again).
func (s *suite) passed(p *testkey.Package) (*result, string) {
	if s.fresh || s.audit {
		return nil, "asked for"
	}
	keys := []string{s.key(p, false)}
	if s.short && p.AsksShort {
		keys = append(keys, s.key(p, true))
	}
	why := "its code hasn't passed yet"
	for _, key := range keys {
		for i, r := range s.store.load(key) {
			changed := s.tree.Changed(r.Inputs)
			if len(changed) == 0 {
				s.store.used(key, s.wall.Now())
				return &r, ""
			}
			if i == 0 {
				why = "changed since it passed: " + strings.Join(changed[:min(3, len(changed))], ", ")
			}
		}
	}
	return nil, why
}

// logEnv and rootEnv tell the wrapper where the tests' logs go.
const (
	logEnv  = "SUITE_LOGS"
	rootEnv = "SUITE_ROOT"
)

// wrapper is given to go test as -exec: go test then keeps nothing, and the binary logs
// what it opens where this command finds it.
//
// A binary collects garbage when its heap is five times what is live, and not twice, which
// is a tenth to a quarter of its CPU time, until it holds 2.5 GB, where it collects as it must.
const wrapper = `#!/bin/sh
export GOGC="${GOGC-400}" GOMEMLIMIT="${GOMEMLIMIT-2560MiB}"
exec "$@" -test.testlogfile="$SUITE_LOGS${PWD#"$SUITE_ROOT"}/testlog"
`

func (s *suite) logs() string { return filepath.Join(s.w.Own, "logs") }

// runAll runs packages, those of each group side by side.
func (s *suite) runAll(ctx context.Context, todo []*testkey.Package) error {
	var rest, report []*testkey.Package
	for _, p := range todo {
		if groupOf(p).report {
			report = append(report, p)
		} else {
			rest = append(rest, p)
		}
	}
	var wg sync.WaitGroup
	var reported bytes.Buffer
	var reportErr error
	if len(report) > 0 {
		wg.Go(func() { reportErr = s.runGroup(ctx, report, wrapper, &reported) })
	}
	var err error
	if len(rest) > 0 {
		err = s.runGroup(ctx, rest, wrapper, s.out)
	}
	wg.Wait()
	_, _ = s.out.Write(reported.Bytes())
	if err != nil {
		return err
	}
	return reportErr
}

// runGroup runs packages of one group and keeps each that passes.
func (s *suite) runGroup(ctx context.Context, ps []*testkey.Package, wrap string, out io.Writer) error {
	g := groupOf(ps[0])
	exe := filepath.Join(s.w.Own, "wrapper"+strings.Join(g.args, ""))
	if err := os.WriteFile(exe, []byte(wrap), 0o700); err != nil { //nolint:gosec // G306: it is run
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	args := slices.Concat([]string{"test", "-exec=" + exe, "-p=" + strconv.Itoa(g.jobs), "-timeout=" + timeout.String()}, g.args)
	if s.short {
		args = append(args, "-short")
	}
	byPath := map[string]*testkey.Package{}
	for _, p := range ps {
		byPath[p.Path] = p
		args = append(args, p.Path)
		if err := os.MkdirAll(filepath.Join(s.logs(), p.Dir), 0o700); err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
	}
	cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec // G204: go test, of the packages asked for
	cmd.Dir, cmd.Env, cmd.Stderr = s.w.Root, append(slices.Clone(s.w.Env), logEnv+"="+s.logs(), rootEnv+"="+s.w.Root), s.err
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %w", errSuite, err)
	}
	s.follow(stdout, out, g, byPath)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%w: %w", errFailed, err)
	}
	return nil
}

// follow reads what go test -json says of packages of one group, until it ends, prints what
// is worth reading of it, and keeps each package that passes.
func (s *suite) follow(stdout io.Reader, out io.Writer, g group, byPath map[string]*testkey.Package) {
	said := map[string][]event{} // of each package that hasn't ended yet
	lines := bufio.NewReader(stdout)
	for {
		line, readErr := lines.ReadBytes('\n')
		var ev event
		if json.Unmarshal(line, &ev) != nil {
			_, _ = out.Write(line) // go test's own words, such as a package it can't find
		}
		switch p := byPath[ev.Package]; {
		case ev.Action == "build-output":
			_, _ = io.WriteString(out, ev.Output)
		case p == nil:
		case ev.Test == "" && ev.Action == "pass":
			shown := ""
			if g.report {
				shown = report(said[p.Path])
			}
			_, _ = fmt.Fprintf(out, "%sok  \t%s\t%.3fs\n", shown, p.Path, ev.Elapsed)
			delete(said, p.Path)
			s.keep(p, shown, ev.Elapsed)
		case ev.Test == "" && ev.Action == "fail":
			_, _ = io.WriteString(out, failures(said[p.Path]))
			delete(said, p.Path)
		default:
			said[p.Path] = append(said[p.Path], ev)
		}
		if readErr != nil {
			break
		}
	}
	for _, path := range slices.Sorted(maps.Keys(said)) { // which go test never ended
		_, _ = io.WriteString(out, failures(said[path]))
	}
}

// write is a line of go test -json (go doc test2json). What a test prints is only ever an
// Output in one: that a package passed is go test's to say, by how its binary ended.
type event struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Output  string  `json:"Output"`
	Elapsed float64 `json:"Elapsed"`
}

// report is what TestReplay logs: what `mise run fidelity` prints.
func report(said []event) string {
	var b strings.Builder
	for _, ev := range said {
		if ev.Test == "TestReplay" && !framing(ev.Output) {
			b.WriteString(ev.Output)
		}
	}
	return b.String()
}

// failures is what a package printed, but for the tests that passed or were left out.
func failures(said []event) string {
	fine := map[string]bool{}
	for _, ev := range said {
		if ev.Action == "pass" || ev.Action == "skip" {
			fine[ev.Test] = true
		}
	}
	var b strings.Builder
	for _, ev := range said {
		if !fine[ev.Test] && !framing(ev.Output) {
			b.WriteString(ev.Output)
		}
	}
	return b.String()
}

// framing is whether a line only says which test the next is of.
func framing(line string) bool {
	return slices.ContainsFunc([]string{"=== RUN", "=== PAUSE", "=== CONT", "=== NAME", "--- PASS"}, func(p string) bool { return strings.HasPrefix(line, p) })
}

// keep notes that a package passed, unless something it is made of or opened was written to
// while it ran: which of the two it saw isn't known.
func (s *suite) keep(p *testkey.Package, output string, seconds float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := func() error {
		log, err := os.ReadFile(filepath.Join(s.logs(), p.Dir, "testlog"))
		if err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
		inputs, err := s.tree.Opened(log, p.Dir)
		if err != nil {
			return fmt.Errorf("%w: %w", errSuite, err)
		}
		paths := slices.Clone(p.Sources)
		for _, in := range inputs {
			if !in.Looked() {
				paths = append(paths, s.tree.Path(in))
			}
		}
		if at := s.tree.Touched(paths); at != "" {
			return fmt.Errorf("%w: %s was written to meanwhile", errSuite, at)
		}
		return s.store.save(s.key(p, s.short), result{Inputs: inputs, Output: output, Seconds: seconds, When: s.wall.Now(), Where: s.w.Root})
	}()
	if err != nil {
		s.lost = append(s.lost, p.Path+": "+err.Error())
		return
	}
	s.kept++
}
