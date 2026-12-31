package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/agreement/cellfile"
)

var errScore = errors.New("scoring")

// costs are the requests each tier makes after a change; base is the base
// world's, which every tier runs whole, and cells how many the matrix has.
type costs struct{ cells, base, exhaustive, verify, check int }

func (c *costs) add(r cellfile.Record) {
	c.cells++
	if r.Step == 0 {
		c.base += r.Requests
		return
	}
	c.exhaustive += r.Requests
	if r.Verify {
		c.verify += r.Requests
	}
	if r.Check {
		c.check += r.Requests
	}
}

// outcome is what one mutant's run failed.
type outcome struct {
	failed   []cellfile.Record
	alwaysOn []string // failures outside the matrix, which every tier runs
	crashed  bool
	shard    string // the only one that ran, or ""
	costs    costs
}

// failLine is a test go test reports failed.
var failLine = regexp.MustCompile(`^\s*--- FAIL: (\S+) \(`)

// readFile calls f on each record of one package's cell file.
func readFile(path string, f func(cellfile.Record)) error {
	fh, err := os.Open(path) //nolint:gosec // G304: the harness's own output directory
	if err != nil {
		return fmt.Errorf("%w: %w", errScore, err)
	}
	defer func() { _ = fh.Close() }()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var r cellfile.Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return fmt.Errorf("%w: %s: %w", errScore, path, err)
		}
		f(r)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("%w: %s: %w", errScore, path, err)
	}
	return nil
}

// settles is whether a shard's cells decide a mutant's scores by themselves: one
// failed that every tier compares. No cell or test of another shard can then
// change which tiers kill it.
func settles(path string) (bool, error) {
	settled := false
	err := readFile(path, func(r cellfile.Record) { settled = settled || r.Failed && r.Check })
	return settled, err
}

// readTarget reads a target's runs: its failed cells, the failures outside the
// matrix, and what its cells cost.
func readTarget(t *target, out string) (outcome, error) {
	o := outcome{}
	for _, run := range t.scored() {
		err := readFile(run.cells(out), func(r cellfile.Record) {
			o.costs.add(r)
			if r.Failed {
				o.failed = append(o.failed, r)
			}
		})
		if err != nil {
			return o, err
		}
		alwaysOn, crashed, err := readFailures(run.output(out))
		if err != nil {
			return o, fmt.Errorf("%w: %s: %w", errScore, t.m.id, err)
		}
		for _, name := range alwaysOn {
			if !slices.Contains(o.alwaysOn, name) {
				o.alwaysOn = append(o.alwaysOn, name)
			}
		}
		o.crashed = o.crashed || crashed
	}
	slices.Sort(o.alwaysOn)
	return o, nil
}

func readFailures(path string) ([]string, bool, error) {
	fh, err := os.Open(path) //nolint:gosec // G304: the harness's own output directory
	if err != nil {
		return nil, false, fmt.Errorf("%w: %w", errScore, err)
	}
	defer func() { _ = fh.Close() }()
	return failuresOutsideCells(fh)
}

// failuresOutsideCells reads go test's output: the failed tests that are
// leaves (no failed subtest) and not a cell, and whether the binary died (a
// panic or a timeout).
func failuresOutsideCells(r io.Reader) ([]string, bool, error) {
	var failed []string
	crashed := false
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		line := sc.Text()
		if m := failLine.FindStringSubmatch(line); m != nil {
			failed = append(failed, m[1])
		}
		if strings.HasPrefix(line, "panic: ") || strings.Contains(line, "test timed out after") {
			crashed = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, false, fmt.Errorf("%w: %w", errScore, err)
	}
	var out []string
	for _, name := range failed {
		last := name[strings.LastIndex(name, "/")+1:]
		if last == cellfile.CellSubtest || strings.HasPrefix(last, cellfile.CellSubtest+"#") {
			continue
		}
		if slices.ContainsFunc(failed, func(o string) bool { return strings.HasPrefix(o, name+"/") }) {
			continue
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, crashed, nil
}

// row is one mutant's scores.
type row struct {
	m                         mutant
	exhaustive, verify, check bool
	where                     string
	alwaysOn                  []string
	crashed                   bool
	shard                     string // the only one that ran, as it settled the scores, or ""
}

// report is the scores of every mutant.
type report struct {
	costs    costs // the unmutated twin's
	rows     []row
	baseFail []string
}

func scoreTargets(ts []*target, out string) (*report, error) {
	outs := map[string]outcome{}
	var ms []mutant
	for _, t := range ts {
		o, err := readTarget(t, out)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.m.id, err)
		}
		if t.settled {
			o.shard = t.m.shard
		}
		outs[t.m.id] = o
		if t.m.id != baselineID {
			ms = append(ms, t.m)
		}
	}
	return score(ms, outs), nil
}

// score scores each mutant's outcome against the baseline.
func score(ms []mutant, outs map[string]outcome) *report {
	bo := outs[baselineID]
	rep := &report{costs: bo.costs}
	for _, c := range bo.failed {
		rep.baseFail = append(rep.baseFail, fmt.Sprintf("%s step %d %s as %s", c.Test, c.Step, c.Entity, c.Viewer))
	}
	slices.Sort(rep.baseFail)
	rep.baseFail = append(rep.baseFail, bo.alwaysOn...)
	if bo.crashed {
		rep.baseFail = append(rep.baseFail, "it crashed")
	}
	for _, m := range ms {
		rep.rows = append(rep.rows, scoreOne(m, outs[m.id]))
	}
	return rep
}

// scoreOne is which tiers kill a mutant.
func scoreOne(m mutant, o outcome) row {
	always := len(o.alwaysOn) > 0
	r := row{m: m, alwaysOn: o.alwaysOn, crashed: o.crashed, where: where(o.failed), shard: o.shard}
	r.exhaustive = always || len(o.failed) > 0
	r.verify = always || slices.ContainsFunc(o.failed, func(c cellfile.Record) bool { return c.Verify })
	r.check = always || slices.ContainsFunc(o.failed, func(c cellfile.Record) bool { return c.Check })
	return r
}

// where summarises where a mutant's failed cells are.
func where(failed []cellfile.Record) string {
	if len(failed) == 0 {
		return ""
	}
	steps, viewers := map[string]bool{}, map[string]bool{}
	for _, c := range failed {
		if c.Step == 0 {
			return "base world"
		}
		steps[fmt.Sprintf("%s:%02d", strings.TrimPrefix(c.Test, "TestAgreement"), c.Step)] = true
		viewers[c.Viewer] = true
	}
	vs := slices.Sorted(maps.Keys(viewers))
	v := strings.Join(vs, ", ")
	if len(vs) > 2 {
		v = fmt.Sprintf("%d viewer kinds", len(vs))
	}
	return strings.Join(slices.Sorted(maps.Keys(steps)), " ") + "; " + v
}

// gate is why the gate fails, if it does.
func (r *report) gate() []string {
	var out []string
	if len(r.baseFail) > 0 {
		out = append(out, "the unmutated twin fails the exhaustive matrix: "+strings.Join(first(r.baseFail, 5), "; "))
	}
	for _, x := range r.rows {
		switch {
		case x.verify && !x.check:
			out = append(out, x.m.id+": mise run verify kills it, mise run check misses it")
		case x.m.gap != "" && x.exhaustive:
			out = append(out, x.m.id+": listed as a known gap, but now it is killed: take its gap out of mutants.go")
		case x.m.gap == "" && !x.exhaustive:
			out = append(out, x.m.id+": nothing kills it, not even the exhaustive matrix: find what stopped catching it, or list it as a known gap with its reason in mutants.go")
		}
	}
	return out
}

func first(s []string, n int) []string {
	if len(s) > n {
		return append(s[:n:n], fmt.Sprintf("and %d more", len(s)-n))
	}
	return s
}

func mark(b bool) string {
	if b {
		return "K"
	}
	return "-"
}

// String is the scores file: deterministic, so a change in review is a
// change in what the suite catches.
func (r *report) String() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Agreement mutation scores, written by mise run mutants (scripts/mutants, docs/mutation.md). Don't edit by hand.\n\n")
	fmt.Fprintf(&sb, "The exhaustive matrix is %d cells. Requests after a change, by tier (the base world, %d, runs whole in every tier):\n", r.costs.cells, r.costs.base)
	fmt.Fprintf(&sb, "  exhaustive %d, verify %d, check %d\n\n", r.costs.exhaustive, r.costs.verify, r.costs.check)
	fmt.Fprintf(&sb, "ran: the packages that a mutant ran on, all of them or the one shard that settles its scores: a cell fails there that every tier compares. The failing cells and the notes are of what ran.\n\n")
	r.writeSums(&sb)
	rows := slices.Clone(r.rows)
	slices.SortStableFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(classOrder(a.m.class), classOrder(b.m.class)), cmp.Compare(a.m.id, b.m.id))
	})
	w := tabwriter.NewWriter(&sb, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(w, "mutant\tclass\texhaustive\tverify\tcheck\tran\tfailing cells\n")
	for _, x := range rows {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", x.m.id, x.m.class, mark(x.exhaustive), mark(x.verify), mark(x.check),
			cmp.Or(x.shard, "all"), cmp.Or(x.where, "none"))
	}
	_ = w.Flush()
	sb.WriteString("\nNotes:\n")
	for _, x := range rows {
		var notes []string
		if x.m.gap != "" {
			notes = append(notes, "known gap: "+x.m.gap)
		}
		if len(x.alwaysOn) > 0 {
			notes = append(notes, "failed outside the matrix (every tier): "+strings.Join(first(x.alwaysOn, 3), "; "))
		}
		if x.crashed {
			notes = append(notes, "the run crashed: cells after the crash are not recorded")
		}
		if len(notes) > 0 {
			fmt.Fprintf(&sb, "  %s: %s.\n    %s.\n", x.m.id, x.m.bug, strings.Join(notes, ".\n    "))
		}
	}
	return sb.String()
}

// writeSums writes the kills of the realistic and the adversarial mutants.
func (r *report) writeSums(sb *strings.Builder) {
	type count struct{ n, exh, ver, chk int }
	sums := map[bool]*count{true: {}, false: {}}
	for _, x := range r.rows {
		c := sums[x.m.class != classAdversarial]
		c.n++
		c.exh += b2i(x.exhaustive)
		c.ver += b2i(x.verify)
		c.chk += b2i(x.check)
	}
	for _, realistic := range []bool{true, false} {
		c := sums[realistic]
		name := "realistic"
		if !realistic {
			name = "adversarial"
		}
		fmt.Fprintf(sb, "Killed of %d %s: exhaustive %d, verify %d, check %d\n", c.n, name, c.exh, c.ver, c.chk)
	}
	sb.WriteString("\n")
}

func classOrder(c string) int {
	return slices.Index([]string{classREST, classGraphQL, classProjREST, classProjShared, classAdversarial}, c)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
