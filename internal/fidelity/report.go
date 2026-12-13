package fidelity

import (
	"cmp"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// Report is a replay of every scenario: what was compared, what diverged,
// and which declarations explained it.
type Report struct {
	Scenarios []ScenarioResult
	Skipped   []Scenario
	Declared  []Declared
	Used      []bool // per declaration: did it explain anything

	Calls      []Call            // every REST request in every recording, writes included
	Milestones []MilestoneResult // where each milestone stands against its scope
}

// ScenarioResult is one scenario's replayed steps.
type ScenarioResult struct {
	Scenario     Scenario
	Steps        []StepResult
	SkippedReads int // reads under the scenario's SkipPaths, not replayed
}

// Score is a count of compared values and how many diverged.
type Score struct {
	Steps, Compared, Diverged, Unexplained int
}

// Fidelity is the share of GitHub's values the twin matched, in percent.
func (s Score) Fidelity() float64 {
	if s.Compared == 0 {
		return 100
	}
	return 100 * float64(s.Compared-min(s.Diverged, s.Compared)) / float64(s.Compared)
}

// with is the score with one more step.
func (s Score) with(r StepResult) Score {
	s.Steps++
	s.Compared += r.Compared
	for _, d := range r.Divergences {
		s.Diverged += d.Values
		if !explained(d) {
			s.Unexplained += d.Values
		}
	}
	return s
}

// explained says whether a divergence is accounted for: declared, or under
// something the twin said it hasn't implemented (honest, if not faithful).
func explained(d Divergence) bool { return d.Explained() }

// Explained says whether the divergence is accounted for (explained).
func (d Divergence) Explained() bool { return d.Cause != "" || d.NotImplemented != "" }

// causeOf is the root cause a divergence is grouped under.
func causeOf(d Divergence) string {
	switch {
	case d.Cause != "":
		return d.Cause
	case d.NotImplemented != "":
		return "not implemented: " + d.NotImplemented
	}
	return ""
}

// Total is the score over every replayed scenario.
func (r *Report) Total() Score { return r.score(func(Step) bool { return true }) }

// Reads is the score over the read steps alone.
func (r *Report) Reads() Score { return r.score(func(s Step) bool { return s.Kind == KindRead }) }

// Writes is the score over the write steps alone. While the twin implements
// no write it is the share of GitHub's answers a 501 happens to match, and
// every other value is explained as "not implemented".
func (r *Report) Writes() Score { return r.score(func(s Step) bool { return s.Kind == KindWrite }) }

func (r *Report) score(keep func(Step) bool) Score {
	var s Score
	for _, sc := range r.Scenarios {
		for _, st := range sc.Steps {
			if keep(st.Step) {
				s = s.with(st)
			}
		}
	}
	return s
}

// scoreOf is the score of one scenario's steps that keep selects.
func scoreOf(sc ScenarioResult, keep func(Step) bool) Score {
	var s Score
	for _, st := range sc.Steps {
		if keep(st.Step) {
			s = s.with(st)
		}
	}
	return s
}

// Unexplained is every divergence no declaration explains.
func (r *Report) Unexplained() []Divergence {
	var out []Divergence
	for _, sc := range r.Scenarios {
		for _, st := range sc.Steps {
			for _, d := range st.Divergences {
				if !explained(d) {
					out = append(out, d)
				}
			}
		}
	}
	return out
}

// Stale is every declaration that explained nothing.
func (r *Report) Stale() []Declared {
	var out []Declared
	for i, d := range r.Declared {
		if !r.Used[i] {
			out = append(out, d)
		}
	}
	return out
}

// WriteText writes the report for a terminal: a table of areas per scenario,
// the root causes, then what's unexplained and what's stale.
func (r *Report) WriteText(w io.Writer) {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	p("Fidelity against real GitHub (recordings/, no token)\n\n")
	for _, sc := range r.Scenarios {
		var total Score
		areas := map[string]*Score{}
		var order []string
		for _, st := range sc.Steps {
			if areas[st.Area] == nil {
				areas[st.Area] = &Score{}
				order = append(order, st.Area)
			}
			*areas[st.Area] = areas[st.Area].with(st)
			total = total.with(st)
		}
		p("%s  %.1f%%  (%d steps, %d values, %d diverged, %d unexplained)\n",
			sc.Scenario.Name, total.Fidelity(), total.Steps, total.Compared, total.Diverged, total.Unexplained)
		writeScenarioWrites(p, sc)
		for _, a := range order {
			s := areas[a]
			p("  %6.1f%%  %4d/%-5d  %s\n", s.Fidelity(), s.Compared-s.Diverged, s.Compared, a)
		}
		p("\n")
	}
	t := r.Total()
	p("total  %.1f%%  (%d steps, %d values, %d diverged, %d unexplained)\n",
		t.Fidelity(), t.Steps, t.Compared, t.Diverged, t.Unexplained)
	r.writeKinds(p)
	p("  writes are sent to the twin as recorded; each one the twin doesn't implement answers 501, so\n" +
		"  its values count as diverged and are explained as not implemented (docs/fidelity.md#writes)\n\n")
	for _, s := range r.Skipped {
		p("not replayed: %s: %s\n", s.Name, s.Skip)
	}
	for _, sc := range r.Scenarios {
		if sc.SkippedReads > 0 {
			p("partly replayed: %s: %d reads not replayed: %s\n", sc.Scenario.Name, sc.SkippedReads, sc.Scenario.SkipWhy)
		}
	}
	r.writeCauses(p)
	p("\nmilestones against their scope (docs/milestones-scope.md):\n")
	for _, m := range r.Milestones {
		m.write(p)
	}
	if un := r.Unexplained(); len(un) > 0 {
		p("\nunexplained (%d), grouped by where and kind:\n", len(un))
		for _, g := range groupUnexplained(un) {
			p("  %4d× %s\n        e.g. %s\n", g.n, g.key, g.example)
		}
	}
	if st := r.Stale(); len(st) > 0 {
		p("\nstale declarations (explain nothing):\n")
		for _, d := range st {
			p("  %s\n", d)
		}
	}
}

type causeGroup struct {
	cause, reason string
	values, divs  int
	scenarios     []string
}

func (r *Report) writeCauses(p func(string, ...any)) {
	groups := map[string]*causeGroup{}
	for _, sc := range r.Scenarios {
		for _, st := range sc.Steps {
			for _, d := range st.Divergences {
				c := causeOf(d)
				if c == "" {
					continue
				}
				g := groups[c]
				if g == nil {
					g = &causeGroup{cause: c, reason: d.Reason}
					groups[c] = g
				}
				g.values += d.Values
				g.divs++
				if !slices.Contains(g.scenarios, sc.Scenario.Name) {
					g.scenarios = append(g.scenarios, sc.Scenario.Name)
				}
			}
		}
	}
	list := make([]*causeGroup, 0, len(groups))
	for _, g := range groups {
		list = append(list, g)
	}
	slices.SortFunc(list, func(a, b *causeGroup) int {
		return cmp.Or(cmp.Compare(b.values, a.values), cmp.Compare(a.cause, b.cause))
	})
	p("\nexplained divergences by root cause (values, divergences, scenarios):\n")
	for _, g := range list {
		p("  %5d %4d  %s [%s]\n", g.values, g.divs, g.cause, strings.Join(g.scenarios, ", "))
	}
}

type unexplainedGroup struct {
	key, example string
	n            int
}

var indexRE = regexp.MustCompile(`\[\d+\]`)

func groupUnexplained(divs []Divergence) []unexplainedGroup {
	groups := map[string]*unexplainedGroup{}
	for _, d := range divs {
		key := fmt.Sprintf("%s %s %s", d.Area, indexRE.ReplaceAllString(d.Where, "[]"), d.Kind)
		g := groups[key]
		if g == nil {
			g = &unexplainedGroup{key: key, example: d.String()}
			groups[key] = g
		}
		g.n++
	}
	out := make([]unexplainedGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b unexplainedGroup) int { return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.key, b.key)) })
	return out
}

// writeKinds prints the reads' and the writes' score under the total.
func (r *Report) writeKinds(p func(string, ...any)) {
	for _, k := range []struct {
		name  string
		score Score
	}{{"reads", r.Reads()}, {"writes", r.Writes()}} {
		p("  %-7s %.1f%%  (%d steps, %d values, %d diverged, %d unexplained)\n",
			k.name, k.score.Fidelity(), k.score.Steps, k.score.Compared, k.score.Diverged, k.score.Unexplained)
	}
}

// writeScenarioWrites prints a scenario's writes' score, if it has writes.
func writeScenarioWrites(p func(string, ...any), sc ScenarioResult) {
	if w := scoreOf(sc, func(s Step) bool { return s.Kind == KindWrite }); w.Steps > 0 {
		p("  writes: %.1f%%  (%d steps, %d values, %d diverged)\n", w.Fidelity(), w.Steps, w.Compared, w.Diverged)
	}
}
