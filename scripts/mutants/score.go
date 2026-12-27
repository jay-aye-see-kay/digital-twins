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
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/agreement/cellfile"
)

var errScore = errors.New("scoring")

// place is where a cell sits in the matrix, as far as a tier's selection
// cares: its test, step, entity and viewer kind, and whether verify
// compares it (its variant and page size).
type place struct {
	test   string
	step   int
	entity string
	viewer string
	verify bool
}

// cell is one recorded cell, as far as scoring cares: its place, and how
// check (-short) stands with it after a change (card 060).
type cell struct {
	p place
	// key names it for the canary (cellfile.CellKey).
	key string
	// skip: check skips it, its read traces holding, unless the canary picks
	// it. missed: it failed only in what check doesn't send, a read check
	// answers from its record (cellfile.Record.Missed).
	skip, missed bool
	// requests is what the cell asks, and carried those check answers from
	// its record.
	requests, carried int
}

func cellOf(r cellfile.Record) cell {
	return cell{
		p: placeOf(r), key: cellfile.CellKey(r.Test, r.Step, r.Entity, r.Viewer, r.Subject),
		skip: r.Skip, missed: r.Missed, requests: r.Requests, carried: r.Carried,
	}
}

// baseline is what the unmutated run says about the matrix: its cells.
type baseline struct {
	shipped uint64
	cells   []cell
	seeds   []uint64 // the seeds check is scored at, besides the shipped one
}

// outcome is what one mutant's run failed.
type outcome struct {
	failed   []cell
	alwaysOn []string // failures outside the matrix, which every tier runs
	crashed  bool
	shard    string // the only one that ran, or ""
}

// inCheck says whether -short at seed compares a cell, and sees what made it
// fail if it failed: verify's parts, but after a change only the cells whose
// read traces don't hold, and those the canary picks at seed. A cell that
// failed only in a read check answers from its record isn't seen, unless the
// canary runs it whole.
func inCheck(c cell, seed uint64) bool {
	return inCheckAlways(c) || c.p.verify && c.skip && cellfile.Canary(seed, c.key)
}

// inCheckAlways is inCheck whatever the seed.
func inCheckAlways(c cell) bool {
	return c.p.verify && (c.p.step == 0 || !c.skip && !c.missed)
}

// failLine is a test go test reports failed.
var failLine = regexp.MustCompile(`^\s*--- FAIL: (\S+) \(`)

// readFile calls f on each record of one package's cell file.
func readFile(path string, f func(cellfile.Record) error) error {
	fh, err := os.Open(path) //nolint:gosec // G304: the harness's own output directory
	if err != nil {
		return fmt.Errorf("%w: %w", errScore, err)
	}
	defer func() { _ = fh.Close() }()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	meta := false
	for sc.Scan() {
		var r cellfile.Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return fmt.Errorf("%w: %s: %w", errScore, path, err)
		}
		if r.Kind == cellfile.KindMeta {
			meta = true
		}
		if err := f(r); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("%w: %s: %w", errScore, path, err)
	}
	if !meta {
		return fmt.Errorf("%w: %s has no meta line: the run never started", errScore, path)
	}
	return nil
}

func placeOf(r cellfile.Record) place {
	return place{test: r.Test, step: r.Step, entity: r.Entity, viewer: r.Viewer, verify: r.Verify}
}

// settles is whether a shard's cells decide a mutant's scores by themselves: one
// failed that every tier compares, check at every seed. No cell or test of
// another shard can then change which tiers kill it.
func settles(path string) (bool, error) {
	settled := false
	err := readFile(path, func(r cellfile.Record) error {
		settled = settled || r.Kind == cellfile.KindCell && r.Failed && inCheckAlways(cellOf(r))
		return nil
	})
	return settled, err
}

// readTarget reads a target's runs: its failed cells and the failures outside
// the matrix, with, for the unmutated twin, every cell.
func readTarget(t *target, out string, b *baseline) (outcome, error) {
	o := outcome{}
	for _, run := range t.scored() {
		err := readFile(run.cells(out), func(r cellfile.Record) error {
			switch {
			case r.Kind == cellfile.KindMeta:
				b.shipped = r.ShippedSeed
				return nil
			case t.m.id == baselineID:
				b.cells = append(b.cells, cellOf(r))
			}
			if r.Failed {
				o.failed = append(o.failed, cellOf(r))
			}
			return nil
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
	checkKills                int // seeds of b.seeds whose -short kills it
	missed                    []uint64
	where                     string
	alwaysOn                  []string
	crashed                   bool
	shard                     string // the only one that ran, as it settled the scores, or ""
}

// report is the scores of every mutant.
type report struct {
	b    *baseline
	rows []row
	// costs are the requests each tier makes after a change; base is the
	// base world's, which every tier runs whole.
	base, exhaustiveCost, verifyCost, checkCost int
	// changed are verify's cells after a change, skipped those check skips
	// (their read traces held), and canaries those it compares anyway.
	changed, skipped, canaries int
	baseFail                   []string
}

func scoreTargets(ts []*target, out string, seeds int) (*report, error) {
	b := &baseline{}
	for s := range uint64(max(seeds, 0)) {
		b.seeds = append(b.seeds, s+1)
	}
	outs := map[string]outcome{}
	var ms []mutant
	for _, t := range ts {
		o, err := readTarget(t, out, b)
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
	return score(b, ms, outs), nil
}

// score scores each mutant's outcome against the baseline.
func score(b *baseline, ms []mutant, outs map[string]outcome) *report {
	rep := &report{b: b}
	rep.costs()
	bo := outs[baselineID]
	for _, c := range bo.failed {
		rep.baseFail = append(rep.baseFail, fmt.Sprintf("%s step %d %s as %s", c.p.test, c.p.step, c.p.entity, c.p.viewer))
	}
	slices.Sort(rep.baseFail)
	rep.baseFail = append(rep.baseFail, bo.alwaysOn...)
	if bo.crashed {
		rep.baseFail = append(rep.baseFail, "it crashed")
	}
	for _, m := range ms {
		rep.rows = append(rep.rows, b.scoreOne(m, outs[m.id]))
	}
	return rep
}

// costs sums the requests of each tier's selection: check's are those it
// sends at the shipped seed, without the reads it answers from a record.
func (r *report) costs() {
	for _, c := range r.b.cells {
		if c.p.step == 0 {
			r.base += c.requests
			continue
		}
		r.exhaustiveCost += c.requests
		if !c.p.verify {
			continue
		}
		r.verifyCost += c.requests
		r.changed++
		switch {
		case !c.skip:
			r.checkCost += c.requests - c.carried
		case cellfile.Canary(r.b.shipped, c.key):
			r.skipped++
			r.canaries++
			r.checkCost += c.requests
		default:
			r.skipped++
		}
	}
}

// scoreOne is which tiers kill a mutant.
func (b *baseline) scoreOne(m mutant, o outcome) row {
	always := len(o.alwaysOn) > 0
	r := row{m: m, alwaysOn: o.alwaysOn, crashed: o.crashed, where: where(o.failed), shard: o.shard}
	r.exhaustive = always || len(o.failed) > 0
	r.verify = always || slices.ContainsFunc(o.failed, func(c cell) bool { return c.p.verify })
	r.check = checkKills(o, always, b.shipped)
	for _, s := range b.seeds {
		if checkKills(o, always, s) {
			r.checkKills++
		} else if len(r.missed) < 5 {
			r.missed = append(r.missed, s)
		}
	}
	return r
}

// checkKills is whether -short at seed kills a mutant.
func checkKills(o outcome, always bool, seed uint64) bool {
	return always || slices.ContainsFunc(o.failed, func(c cell) bool { return inCheck(c, seed) })
}

// where summarises where a mutant's failed cells are.
func where(failed []cell) string {
	if len(failed) == 0 {
		return ""
	}
	steps, viewers := map[string]bool{}, map[string]bool{}
	for _, c := range failed {
		if c.p.step == 0 {
			return "base world"
		}
		steps[fmt.Sprintf("%s:%02d", strings.TrimPrefix(c.p.test, "TestAgreement"), c.p.step)] = true
		viewers[c.p.viewer] = true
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
			out = append(out, fmt.Sprintf("%s: mise run verify kills it, mise run check (seed %d) misses it", x.m.id, r.b.shipped))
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
	n := len(r.b.seeds)
	fmt.Fprintf(&sb, "Agreement mutation scores, written by mise run mutants (scripts/mutants, docs/mutation.md). Don't edit by hand.\n\n")
	fmt.Fprintf(&sb, "The exhaustive matrix is %d cells. Requests after a change, by tier (the base world, %d, runs whole in every tier):\n", len(r.b.cells), r.base)
	fmt.Fprintf(&sb, "  exhaustive %d, verify %d, check at seed %d %d\n", r.exhaustiveCost, r.verifyCost, r.b.shipped, r.checkCost)
	fmt.Fprintf(&sb, "After a change check compares verify's cells but the %d of %d whose read traces held, of which the canary compares %d at seed %d.\n\n", r.skipped, r.changed, r.canaries, r.b.shipped)
	fmt.Fprintf(&sb, "ran: the packages that a mutant ran on, all of them or the one shard that settles its scores: a cell fails there that every tier compares, at every seed. The failing cells and the notes are of what ran.\n\n")
	r.writeSums(&sb)
	rows := slices.Clone(r.rows)
	slices.SortStableFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(classOrder(a.m.class), classOrder(b.m.class)), cmp.Compare(a.m.id, b.m.id))
	})
	w := tabwriter.NewWriter(&sb, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(w, "mutant\tclass\texhaustive\tverify\tcheck s=%d\tcheck %d seeds\tran\tfailing cells\n", r.b.shipped, n)
	for _, x := range rows {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%5.1f%%\t%s\t%s\n", x.m.id, x.m.class, mark(x.exhaustive), mark(x.verify), mark(x.check),
			100*float64(x.checkKills)/float64(n), cmp.Or(x.shard, "all"), cmp.Or(x.where, "none"))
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
		if x.verify && x.checkKills < n {
			notes = append(notes, "check misses it at -agreement.seed "+joinSeeds(x.missed)+" (the first five it misses at)")
		}
		if len(notes) > 0 {
			fmt.Fprintf(&sb, "  %s: %s.\n    %s.\n", x.m.id, x.m.bug, strings.Join(notes, ".\n    "))
		}
	}
	return sb.String()
}

// writeSums writes the kills of the realistic and the adversarial mutants.
func (r *report) writeSums(sb *strings.Builder) {
	n := len(r.b.seeds)
	type count struct {
		n, exh, ver, chk int
		rate             float64
	}
	sums := map[bool]*count{true: {}, false: {}}
	for _, x := range r.rows {
		c := sums[x.m.class != classAdversarial]
		c.n++
		c.exh += b2i(x.exhaustive)
		c.ver += b2i(x.verify)
		c.chk += b2i(x.check)
		c.rate += float64(x.checkKills) / float64(n)
	}
	for _, realistic := range []bool{true, false} {
		c := sums[realistic]
		name := "realistic"
		if !realistic {
			name = "adversarial"
		}
		fmt.Fprintf(sb, "Killed of %d %s: exhaustive %d, verify %d, check at seed %d %d, check over %d seeds %.1f expected\n",
			c.n, name, c.exh, c.ver, r.b.shipped, c.chk, n, c.rate)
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

func joinSeeds(s []uint64) string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = strconv.FormatUint(x, 10)
	}
	return strings.Join(out, ", ")
}
