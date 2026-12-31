package fidelity

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
)

// Versions are the REST API versions a recording must cover, the default first.
func Versions() []string { return []string{"2022-11-28", "2026-03-10"} }

// nothingToFix says whether a cause stays when a milestone is done: GitHub's
// own nondeterminism, a property of the test org's accounts, or GitHub's
// world beyond the test org (its first users' histories). Every other
// cause is a bug or a gap the twin could close, so a milestone isn't at 100%
// while one remains (docs/milestones-scope.md).
func nothingToFix(cause string) bool {
	switch cause {
	case causeBudgets, causeClientID, causeWeakETag, cause304Type, causeMergeable,
		causeLatestOrder, causeCountTie, causeFlagged, causeHiddenAccounts, causeGitHubRandom, causeFirstUsers,
		causeStorageSize, causeBestMatch, causeRedacted, causeOutsideAccount:
		return true
	}
	return false
}

// Call is one recorded request: what a recording shows GitHub was asked.
type Call struct{ Method, Path, Version string }

// calls lists a recording's REST requests, writes included, with the API
// version each asked for (the default when it sent none).
func calls(rec *Recording) []Call {
	var out []Call
	for _, st := range rec.Steps {
		if st.Origin != OriginAPI || strings.HasPrefix(st.Request.Path, "/graphql") {
			continue
		}
		v := Versions()[0]
		for _, h := range st.Request.Headers {
			if h[0] == "x-github-api-version" {
				v = h[1]
			}
		}
		out = append(out, Call{st.Request.Method, st.Request.Path, v})
	}
	return out
}

// MilestoneResult is where one milestone stands against its scope
// (docs/milestones-scope.md): what is in scope, how much of it the twin
// implements and the recordings cover, and what is left of the divergences in
// the scenarios that belong to it.
type MilestoneResult struct {
	Milestone int
	Name      string

	Operations                  int            // REST operations in scope
	Implemented                 int            // of them in the operations table
	Recorded                    map[string]int // of them with a recorded call, per API version
	Fields, Mutations           int            // GraphQL fields and mutations in scope
	FieldsDone, MutDone         int            // of them in fields.txt
	FieldsRecorded, MutRecorded int            // selected in recordings
	FieldsNonNull, MutNonNull   int            // selected and returned a non-null value at least once
	GraphQLIgnored              int            // requests not attributable to a valid operation

	Unsupported  int // original requests blocked or pruned, regardless of value counts
	Scenarios    int
	Compared     int
	Matched      int
	NotImpl      int // values the twin says it doesn't implement
	Fixable      int // values under a declared cause the twin could fix
	NothingToFix int // values under a declared cause nothing can fix
	Unexplained  int

	// The values of the write steps among them, and how many matched.
	WriteCompared, WriteMatched int

	// Protocols are the registries', for the milestone they belong to.
	Protocols []ProtocolResult
}

// Remaining is the values still to fix: everything that diverges except what
// nothing can fix.
func (m MilestoneResult) Remaining() int { return m.NotImpl + m.Fixable + m.Unexplained }

// Met says whether the milestone is at 100%: every in-scope operation and
// field implemented, every operation recorded in both API versions, every
// GraphQL coordinate selected in a recording, every request of its registries'
// protocols recorded as a viewer who may and one who may not, and no divergence
// left but ones nothing can fix.
func (m MilestoneResult) Met() bool {
	if m.Operations == 0 || m.Scenarios == 0 || m.Compared == 0 {
		return false
	}
	for _, v := range Versions() {
		if m.Recorded[v] < m.Operations {
			return false
		}
	}
	if slices.ContainsFunc(m.Protocols, func(p ProtocolResult) bool { return !p.recorded() }) {
		return false
	}
	return m.Implemented == m.Operations && m.FieldsDone == m.Fields && m.MutDone == m.Mutations &&
		m.FieldsRecorded == m.Fields && m.MutRecorded == m.Mutations && m.Unsupported == 0 && m.Remaining() == 0
}

// lines reads a list file's non-comment lines.
func lines(file string) (map[string]bool, error) {
	f, err := os.Open(file) //nolint:gosec // G304: a repository file
	if err != nil {
		return nil, fmt.Errorf("milestones: %w", err)
	}
	defer func() { _ = f.Close() }()
	out := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
			out[l] = true
		}
	}
	return out, sc.Err() //nolint:wrapcheck // a scanner over a file
}

// scopeFiles is the scope and what the twin implements.
type scopeFiles struct {
	ops        []scope.Op
	fields     []scope.Field
	opsDone    map[string]bool
	fieldsDone map[string]bool
}

// loadScope reads them, once a process for each root: reading GitHub's descriptions is most of
// a second.
func loadScope(root string) (*scopeFiles, error) {
	if f, ok := scopesRead.Load(root); ok {
		return f.(*scopeFiles), nil //nolint:forcetypeassert // stored below
	}
	f, err := readScope(root)
	if err == nil {
		scopesRead.Store(root, f)
	}
	return f, err
}

var scopesRead sync.Map //nolint:gochecknoglobals // what files say that nobody writes

func readScope(root string) (*scopeFiles, error) {
	var (
		f   scopeFiles
		err error
	)
	if f.ops, err = scope.LoadOperations(root); err != nil {
		return nil, fmt.Errorf("milestones: %w", err)
	}
	if f.fields, err = scope.LoadFields(root); err != nil {
		return nil, fmt.Errorf("milestones: %w", err)
	}
	table, err := optable.Load()
	if err != nil {
		return nil, fmt.Errorf("milestones: %w", err)
	}
	f.opsDone = map[string]bool{}
	for _, id := range table.REST() {
		f.opsDone[id] = true
	}
	if f.fieldsDone, err = lines(filepath.Join(root, "internal/github/graphql/fields.txt")); err != nil {
		return nil, err
	}
	return &f, nil
}

// recordedVersions says, per operation, which API versions a recorded call used.
func recordedVersions(ops []scope.Op, recorded []Call) map[string]map[string]bool {
	matcher := scope.NewMatcher(ops)
	seen := map[string]map[string]bool{}
	for _, c := range recorded {
		if o, ok := matcher.Match(c.Method, c.Path); ok {
			if seen[o.ID] == nil {
				seen[o.ID] = map[string]bool{}
			}
			seen[o.ID][c.Version] = true
		}
	}
	return seen
}

// milestones builds the results from the scope, what the twin implements and
// the recorded calls and registry requests, and the scored scenarios.
func milestones(root string, recorded []Call, protocol []ProtocolCall, scenarios []ScenarioResult) ([]MilestoneResult, error) {
	sf, err := loadScope(root)
	if err != nil {
		return nil, err
	}
	seen := recordedVersions(sf.ops, recorded)
	gql, err := RecordedGraphQL(root)
	if err != nil {
		return nil, err
	}
	var out []MilestoneResult
	for m := 1; m <= scope.Milestones; m++ {
		r := MilestoneResult{Milestone: m, Name: scope.Name(m), Recorded: map[string]int{}, GraphQLIgnored: gql.Ignored}
		r = r.countScope(sf, seen, gql)
		for _, sc := range scenarios {
			if sc.Scenario.Milestone == m {
				r.Scenarios++
				r = r.withValues(sc)
			}
		}
		if m == protocolMilestone {
			r.Protocols = protocolResults(protocol, scenarios)
		}
		out = append(out, r)
	}
	return out, nil
}

// countScope counts what the milestone has in scope, implemented and recorded.
func (m MilestoneResult) countScope(sf *scopeFiles, seen map[string]map[string]bool, gql *GraphQLCoverage) MilestoneResult {
	for _, o := range scope.InScope(sf.ops, m.Milestone) {
		m.Operations++
		if sf.opsDone[o.ID] {
			m.Implemented++
		}
		for _, v := range Versions() {
			if seen[o.ID][v] {
				m.Recorded[v]++
			}
		}
	}
	for _, f := range sf.fields {
		if f.Milestone != m.Milestone || f.Status != scope.In {
			continue
		}
		done := sf.fieldsDone[f.Coord]
		if strings.HasPrefix(f.Coord, "Mutation.") {
			m.Mutations++
			if gql.NonNull[f.Coord] {
				m.MutNonNull++
			}
			if gql.Seen[f.Coord] {
				m.MutRecorded++
			}
			if done {
				m.MutDone++
			}
			continue
		}
		m.Fields++
		if gql.NonNull[f.Coord] {
			m.FieldsNonNull++
		}
		if gql.Seen[f.Coord] {
			m.FieldsRecorded++
		}
		if done {
			m.FieldsDone++
		}
	}
	return m
}

// withValues adds a scenario's compared values, split by what explains them.
func (m MilestoneResult) withValues(sc ScenarioResult) MilestoneResult {
	for _, st := range sc.Steps {
		if st.unsupported() {
			m.Unsupported++
		}
		m.Compared += st.Compared
		diverged := 0
		for _, d := range st.Divergences {
			diverged += d.Values
			switch {
			case d.Cause != "" && nothingToFix(d.Cause):
				m.NothingToFix += d.Values
			case d.Cause != "":
				m.Fixable += d.Values
			case d.NotImplemented != "":
				m.NotImpl += d.Values
			default:
				m.Unexplained += d.Values
			}
		}
		if st.Step.Kind == KindWrite {
			m.WriteCompared += st.Compared
			m.WriteMatched += st.Compared - min(diverged, st.Compared)
		}
	}
	m.Matched = m.Compared - m.NotImpl - m.Fixable - m.NothingToFix - m.Unexplained
	return m
}

func (m MilestoneResult) write(p func(string, ...any)) {
	verdict := "not met"
	if m.Met() {
		verdict = "MET"
	}
	p("  %d %s: %s\n", m.Milestone, m.Name, verdict)
	rec := make([]string, 0, len(Versions()))
	for _, v := range Versions() {
		rec = append(rec, fmt.Sprintf("%d in %s", m.Recorded[v], v))
	}
	p("      REST operations   %d in scope: %d implemented, recorded %s\n", m.Operations, m.Implemented, strings.Join(rec, ", "))
	p("      GraphQL           %d fields: %d implemented, %d recorded; %d mutations: %d implemented, %d recorded\n", m.Fields, m.FieldsDone, m.FieldsRecorded, m.Mutations, m.MutDone, m.MutRecorded)
	p("      GraphQL evidence  %d fields and %d mutations returned non-null data at least once\n", m.FieldsNonNull, m.MutNonNull)
	for _, r := range m.Protocols {
		r.write(p)
	}
	if m.Scenarios == 0 {
		p("      values            no scenario belongs to it yet\n")
		return
	}
	p("      requests          %d unsupported or pruned in milestone scenarios\n", m.Unsupported)
	p("      values            %d compared: %d matched, %d not implemented, %d fixable, %d nothing to fix, %d unexplained\n",
		m.Compared, m.Matched, m.NotImpl, m.Fixable, m.NothingToFix, m.Unexplained)
	if m.WriteCompared > 0 {
		p("      of which writes   %d compared: %d matched (%.1f%%)\n",
			m.WriteCompared, m.WriteMatched, 100*float64(m.WriteMatched)/float64(m.WriteCompared))
	}
}
