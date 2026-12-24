package fidelity

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
)

// Coverage is where a milestone's in-scope REST operations stand against the
// recordings and a set of planned captures (card 087): which operations have
// a recorded call in each API version, and, of those that don't, which the
// planned captures (dry runs of the capture scripts against the twin) would
// record. `fidelity coverage DIR...` prints it.
type Coverage struct {
	Milestone int
	Ops       []OpCoverage
}

// OpCoverage is one operation's recorded and planned API versions.
type OpCoverage struct {
	ID                string
	Method, Path      string
	Recorded, Planned map[string]bool
}

// Missing is the API versions with neither a recorded nor a planned call.
func (o OpCoverage) Missing() []string {
	var out []string
	for _, v := range Versions() {
		if !o.Recorded[v] && !o.Planned[v] {
			out = append(out, v)
		}
	}
	return out
}

// Unrecorded says whether a version lacks a recorded call.
func (o OpCoverage) Unrecorded() bool {
	for _, v := range Versions() {
		if !o.Recorded[v] {
			return true
		}
	}
	return false
}

// RecordedCalls is every replayed scenario's recorded REST calls under root,
// as `mise run fidelity` counts them.
func RecordedCalls(root string) ([]Call, error) {
	var out []Call
	for _, s := range Scenarios() {
		if s.Skip != "" {
			continue
		}
		rec, err := loadRecording(root, s)
		if err != nil {
			return nil, err
		}
		out = append(out, calls(rec)...)
	}
	return out, nil
}

// CaptureCalls is a raw capture's REST calls, whatever origin they were sent
// to (GitHub, or the twin in a dry run), with each one's API version.
func CaptureCalls(c *Capture) []Call {
	var out []Call
	for _, f := range c.Files {
		if f.Request.Method == "" { // a note: it sends nothing
			continue
		}
		p := pathOf(f.Request.URL)
		if p == "" || strings.HasPrefix(p, "/graphql") {
			continue
		}
		v := Versions()[0]
		for _, h := range f.Request.Headers {
			if strings.EqualFold(h[0], "x-github-api-version") && h[1] != "" {
				v = h[1]
			}
		}
		out = append(out, Call{f.Request.Method, p, v})
	}
	return out
}

// pathOf is a URL's path and query, without its origin. redact.jq writes a
// loopback host as "<client ip>", which isn't a host url.Parse takes.
func pathOf(u string) string {
	_, rest, ok := strings.Cut(u, "://")
	if !ok {
		return ""
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		return rest[i:]
	}
	return "/"
}

// MilestoneCoverage is a milestone's coverage from the recorded and the
// planned calls.
func MilestoneCoverage(root string, milestone int, recorded, planned []Call) (*Coverage, error) {
	ops, err := scope.LoadOperations(root)
	if err != nil {
		return nil, fmt.Errorf("coverage: %w", err)
	}
	return coverageOf(ops, milestone, recorded, planned), nil
}

func coverageOf(ops []scope.Op, milestone int, recorded, planned []Call) *Coverage {
	rec, plan := recordedVersions(ops, recorded), recordedVersions(ops, planned)
	c := &Coverage{Milestone: milestone}
	for _, o := range scope.InScope(ops, milestone) {
		c.Ops = append(c.Ops, OpCoverage{
			ID: o.ID, Method: o.Method, Path: o.Path,
			Recorded: orEmpty(rec[o.ID]), Planned: orEmpty(plan[o.ID]),
		})
	}
	slices.SortFunc(c.Ops, func(a, b OpCoverage) int { return strings.Compare(a.ID, b.ID) })
	return c
}

func orEmpty(m map[string]bool) map[string]bool {
	if m == nil {
		return map[string]bool{}
	}
	return m
}

// Gaps is the operations with a version neither recorded nor planned.
func (c *Coverage) Gaps() []OpCoverage {
	var out []OpCoverage
	for _, o := range c.Ops {
		if len(o.Missing()) > 0 {
			out = append(out, o)
		}
	}
	return out
}

// WriteText prints every operation not recorded in both versions, with what
// the planned captures add, then the gaps.
func (c *Coverage) WriteText(w io.Writer) {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	unrecorded := 0
	for _, o := range c.Ops {
		if o.Unrecorded() {
			unrecorded++
		}
	}
	p("milestone %d: %d REST operations in scope, %d not recorded in both versions\n", c.Milestone, len(c.Ops), unrecorded)
	mark := func(o OpCoverage, v string) string {
		switch {
		case o.Recorded[v]:
			return "recorded"
		case o.Planned[v]:
			return "planned"
		}
		return "MISSING"
	}
	for _, o := range c.Ops {
		if !o.Unrecorded() {
			continue
		}
		cols := make([]string, 0, len(Versions()))
		for _, v := range Versions() {
			cols = append(cols, v+" "+mark(o, v))
		}
		p("  %-58s %s\n", o.ID, strings.Join(cols, ", "))
	}
	gaps := c.Gaps()
	p("%d with a version neither recorded nor planned\n", len(gaps))
	for _, o := range gaps {
		p("  %s %s %s: %s\n", o.ID, o.Method, o.Path, strings.Join(o.Missing(), ", "))
	}
}
