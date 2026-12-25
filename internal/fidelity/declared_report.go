package fidelity

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Scoped says whether the declaration names the steps it is about (Steps,
// or FromStep for a cause that starts mid-scenario). One that doesn't
// explains whatever its other terms match, at any step, and says why that is
// its cause (AnyStep).
func (d Declared) Scoped() bool { return len(d.Steps) > 0 || d.FromStep > 0 }

// ErrScope means a declaration is scoped wrongly: it names no steps and
// doesn't say why, or it could explain a time or an order at any step.
var ErrScope = errors.New("declaration scoped wrongly")

// CheckScope is the rule for how wide a declaration may be
// (docs/fidelity.md#scoping-a-declaration). One that names its steps can
// only ever explain fewer of them. One that names none must say why its
// cause is at every step (AnyStep), name the values (Where), and have a kind
// that isn't a time's or an order's: a timestamp out of order is what most
// of the twin's bugs look like, so that is always declared step by step.
func (d Declared) CheckScope() error {
	switch {
	case d.Scoped() && d.AnyStep != "":
		return fmt.Errorf("%w: %s names its steps and says why it names none", ErrScope, d)
	case d.Scoped():
		return nil
	case d.AnyStep == "":
		return fmt.Errorf("%w: %s names no steps: give it the steps its reason is about, or say in AnyStep why its cause is at every step", ErrScope, d)
	case d.Where == "":
		return fmt.Errorf("%w: %s names no steps and no values", ErrScope, d)
	case d.Kind == DivOrder || d.Kind == DivTieOrder:
		return fmt.Errorf("%w: %s is about time or order, and names no steps", ErrScope, d)
	}
	return nil
}

// Unscoped is how many declarations name no steps.
func (r *Report) Unscoped() int {
	n := 0
	for _, d := range r.Declared {
		if !d.Scoped() {
			n++
		}
	}
	return n
}

// WriteDeclarations writes every declaration with the steps it explained in
// this replay, so a declaration that names no steps can be given them, and
// one that explains steps its reason isn't about can be seen.
func (r *Report) WriteDeclarations(w io.Writer) {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	for i, d := range r.Declared {
		mark := " "
		if !d.Scoped() {
			mark = "~"
		}
		p("%s %s\n", mark, d)
		if d.AnyStep != "" {
			p("    any step: %s\n", d.AnyStep)
		}
		for _, line := range stepLines(r.Explained[i]) {
			p("    %s\n", line)
		}
	}
	p("\n%d declarations, %d name no steps (~)\n", len(r.Declared), r.Unscoped())
}

// stepLines is one line per scenario, in the order given: its name and steps.
func stepLines(refs []StepRef) []string {
	var lines []string
	last := ""
	for _, ref := range refs {
		if ref.Scenario != last {
			lines = append(lines, ref.Scenario+":")
			last = ref.Scenario
		}
		lines[len(lines)-1] += " " + strconv.Itoa(ref.Step)
	}
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return lines
}
