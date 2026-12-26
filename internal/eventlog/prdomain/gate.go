package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// The checks merge gate (card 145, docs/domain-checks.md "Derived state"):
// what a branch's rule (events_rule.go) asks of the checks on a pull
// request's head before it merges, and what a failing report the rule
// doesn't ask for does to mergeStateStatus. One rule, Gate, which the
// domain's merge check (PRMerged) and the projection's gate system both
// call, as Decide is for reviewDecision; a test checks the two agree after
// every event. Every rule here is believed (C7): the captures hold only
// the review rule's BLOCKED.

// Why a merge is refused by the checks rule. Each is wrapped with
// eventlog.ErrNotAllowed.
var (
	// ErrChecksRequired means a context the base branch's rule requires
	// hasn't passed on the head: nothing reported it, it is pending or it
	// failed. The refusal carries the gate's message (see MergeRefusal).
	ErrChecksRequired = errors.New("a required status check has not passed")
	// ErrBehind means the base branch's rule is strict and the head doesn't
	// contain the base branch's tip.
	ErrBehind = errors.New("the head branch is not up to date with the base branch")
)

// GateState is how the gate reads a report, or a required context.
type GateState string

// The gate's states. GateExpected is a required context nothing on the head
// reported.
const (
	GatePassing  GateState = "passing"
	GatePending  GateState = "pending"
	GateFailing  GateState = "failing"
	GateExpected GateState = "expected"
)

// StatusGateState is a commit status's state as the gate reads it: success
// passes, pending waits, error and failure fail.
func StatusGateState(s StatusState) GateState {
	switch s {
	case StatusSuccess:
		return GatePassing
	case StatusPending:
		return GatePending
	case StatusError, StatusFailure:
	}
	return GateFailing
}

// RunGateState is a check run's status and conclusion, as read at the time
// the gate is asked (a run left incomplete reads completed and stale), as
// the gate reads them: incomplete waits; success, neutral and skipped pass
// (GitHub's docs on required checks); every other conclusion fails, stale
// included (believed: a stale run is not passing, whichever state the
// rollup can't settle for it).
func RunGateState(status CheckStatus, conclusion CheckConclusion) GateState {
	if status != CheckCompleted {
		return GatePending
	}
	switch conclusion { //nolint:exhaustive // every other conclusion fails
	case ConclusionSuccess, ConclusionNeutral, ConclusionSkipped:
		return GatePassing
	}
	return GateFailing
}

// GateReport is one of a commit's latest reports: the latest status of a
// context, or the latest run of a name in a suite (as the rollup takes
// them).
type GateReport struct {
	// Context is the status's context or the run's name.
	Context string
	// Run says it is a check run (matched by name exactly), not a status
	// (matched ignoring case, as statuses' contexts are).
	Run bool
	// App is the App's slug, case-folded: a run's App, or the App whose
	// bot posted a status; "" for a status a user posted.
	App   string
	State GateState
	// Older says the run is of a workflow run that isn't its workflow's newest on the
	// commit. It meets no requirement and fails none: "required status checks only evaluate
	// the latest check suite for each workflow" (documented). Like any that isn't required, it
	// can leave the head unstable, as the rollup shows it still (believed).
	Older bool
}

// GateRequirement is a context a rule requires: App is the slug,
// case-folded, of the App that must report it, "" for any source.
type GateRequirement struct {
	Context string
	App     string
}

// matches says whether a report satisfies the requirement's context and
// App (the rule isRequired reads, prproj.RequiredChecks). One of an older run does not.
func (q GateRequirement) matches(r GateReport) bool {
	if r.Older || q.App != "" && q.App != r.App {
		return false
	}
	if r.Run {
		return q.Context == r.Context
	}
	return strings.EqualFold(q.Context, r.Context)
}

// GateBlock is a required context that blocks a merge, and why.
type GateBlock struct {
	Context string
	// App is the requirement's.
	App string
	// State is GateExpected, GatePending or GateFailing.
	State GateState
}

// ChecksGate is the checks rule's verdict on a head.
type ChecksGate struct {
	// Required are the contexts the gate asked for, in the rule's order.
	Required []GateRequirement
	// Blocking are the required contexts that haven't passed, in the rule's
	// order: BLOCKED, and a merge refused.
	Blocking []GateBlock
	// Unstable says a report the rule doesn't require isn't passing
	// (pending or failing): UNSTABLE, "Mergeable with non-passing commit
	// status" (the MergeStateStatus enum's description; believed for a
	// pending one).
	Unstable bool
}

// Blocked says a required context hasn't passed.
func (g ChecksGate) Blocked() bool { return len(g.Blocking) > 0 }

// Gate is the checks rule's verdict on a head's latest reports (believed,
// docs/domain-checks.md "The merge gate"). A required context is every
// report that matches it, of a workflow's runs only the newest's (GateReport.Older), so a status and a check run of the same name are
// both required (GitHub's docs, "Troubleshooting required status checks");
// it fails if one fails, else is pending if one is, else expected if none
// matched, else passes. A report no required context matches makes the
// head unstable unless it passes. Without a rule, required is empty.
func Gate(required []GateRequirement, reports []GateReport) ChecksGate {
	g := ChecksGate{Required: required}
	matched := make([]bool, len(reports))
	for _, q := range required {
		state := GateExpected
		for i, r := range reports {
			if !q.matches(r) {
				continue
			}
			matched[i] = true
			switch {
			case r.State == GateFailing:
				state = GateFailing
			case r.State == GatePending && state != GateFailing:
				state = GatePending
			case state == GateExpected:
				state = GatePassing
			}
		}
		if state != GatePassing {
			g.Blocking = append(g.Blocking, GateBlock{Context: q.Context, App: q.App, State: state})
		}
	}
	for i, r := range reports {
		if !matched[i] && r.State != GatePassing {
			g.Unstable = true
		}
	}
	return g
}

// The words GitHub's merge refuses with (believed, C7: no capture has a
// merge refused by checks): a required context, by its first blocking
// context in the rule's order, and a strict rule's out-of-date head. REST's
// 405 message and GraphQL's UNPROCESSABLE error alike.
const (
	MsgBehind = "Head branch is not up to date with the base branch"
)

// ChecksBlocked is the refusal's message for a gate that blocks: its first
// blocking context, in protection's words (a ruleset's are rulesetChecks'):
// `Required status check "build" is expected.`, `... is in progress.` or `...
// has failed.` (believed, C7). ok is false for a gate that doesn't block.
func ChecksBlocked(g ChecksGate) (message string, ok bool) {
	if !g.Blocked() {
		return "", false
	}
	b := g.Blocking[0]
	what := "has failed"
	switch b.State { //nolint:exhaustive // passing never blocks; failing is the default
	case GateExpected:
		what = "is expected"
	case GatePending:
		what = "is in progress"
	}
	return fmt.Sprintf("Required status check %q %s.", b.Context, what), true
}

// rulesetChecks is what a refusal in a ruleset's shape says of the required
// checks: one that hasn't passed by its name, and several by their number, of
// all that the gate asked for (docs/rulesets.md#the-words). Those that fail and
// those in progress are counted in the same words as the expected ones, and a
// mix of them is in the twin's (R100).
func rulesetChecks(g ChecksGate) string {
	what := map[GateState]string{GateExpected: "expected", GatePending: "in progress", GateFailing: "failing"}
	n := map[GateState]int{}
	for _, b := range g.Blocking {
		n[b.State]++
	}
	first := g.Blocking[0]
	switch {
	case len(g.Blocking) == 1:
		return fmt.Sprintf("Required status check %q is %s.", first.Context, what[first.State])
	case len(n) == 1:
		return fmt.Sprintf("%d of %d required status checks are %s.", len(g.Blocking), len(g.Required), what[first.State])
	}
	var parts []string
	for _, s := range []GateState{GateExpected, GatePending, GateFailing} {
		if n[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[s], what[s]))
		}
	}
	return fmt.Sprintf("%d of %d required status checks have not succeeded: %s.", len(g.Blocking), len(g.Required), strings.Join(parts, ", "))
}

// checksTogether is rulesetChecks of every layer's required checks that hold an
// actor, met or not, each context once (R2). holds says whether a layer's do, or
// refuses by name where that isn't known: so is the number then, where the words
// have one. One of the layers' has to block.
func checksTogether(layers []Layer, gates map[RuleSource]ChecksGate, holds func(Layer) (bool, error)) (string, error) {
	var (
		all   ChecksGate
		doubt error
	)
	for _, l := range layers {
		g := gates[l.Source]
		if len(g.Required) == 0 {
			continue
		}
		on, err := holds(l)
		if err != nil && doubt == nil {
			doubt = err
		}
		if err != nil || !on {
			continue
		}
		all.Required = append(all.Required, g.Required...)
		for _, b := range g.Blocking {
			if !slices.Contains(all.Blocking, b) {
				all.Blocking = append(all.Blocking, b)
			}
		}
	}
	all.Required = RequiredOnce(all.Required)
	if doubt != nil && len(all.Blocking) > 1 {
		return "", doubt
	}
	return rulesetChecks(all), nil
}

// requiredCheckError carries the message from the gate at the merge attempt.
// A later projection read can see different checks or a run that has gone stale.
type requiredCheckError struct{ message string }

func (r *requiredCheckError) Error() string { return r.message }
func (*requiredCheckError) Unwrap() error   { return ErrChecksRequired }

// statusReport is the latest status of a commit's context, for the gate.
type statusReport struct {
	context string // as its latest status names it
	app     string // the App whose bot posted it, folded; "" for a user
	state   StatusState
}

// noteStatus keeps a status as its context's latest on its commit.
func (rs *repoState) noteStatus(p StatusPosted, app string) {
	if rs.latestStatus == nil {
		rs.latestStatus = map[string]map[string]statusReport{}
	}
	byContext := rs.latestStatus[p.SHA]
	if byContext == nil {
		byContext = map[string]statusReport{}
		rs.latestStatus[p.SHA] = byContext
	}
	byContext[fold(p.Context)] = statusReport{context: p.Context, app: app, state: p.State}
}

// gateReports are a commit's latest reports as read at at: each context's
// latest status, and each suite's latest run of each name, of a workflow run's latest
// attempt alone (a run made CheckRunStaleAfter before at and still incomplete reads stale,
// but for an Actions job).
func (rs *repoState) gateReports(sha string, at time.Time) []GateReport {
	var out []GateReport
	for _, s := range rs.latestStatus[sha] {
		out = append(out, GateReport{Context: s.context, App: s.app, State: StatusGateState(s.state)})
	}
	if rs.check == nil {
		return out
	}
	cs := rs.check
	// By workflow, the suite of its newest run on the commit. IDs rise as runs are requested,
	// and running one again leaves it where it was (believed).
	newest := map[string]int64{}
	for id, s := range cs.suite {
		if s.sha == sha && s.isActions() {
			newest[s.workflow] = max(newest[s.workflow], id)
		}
	}
	report := func(run *checkRun, older bool) {
		status, conclusion := run.status, run.conclusion
		if status != CheckCompleted && run.staleAt(at) {
			status, conclusion = CheckCompleted, ConclusionStale
		}
		out = append(out, GateReport{Context: run.name, Run: true, App: run.app, State: RunGateState(status, conclusion), Older: older})
	}
	for suite, s := range cs.suite {
		if s.sha != sha {
			continue
		}
		if s.isActions() {
			for _, id := range s.jobs {
				report(cs.runs[id], newest[s.workflow] != suite)
			}
			continue
		}
		seen := map[string]bool{}
		for _, id := range slices.Backward(s.runs) {
			if run := cs.runs[id]; !seen[run.name] {
				seen[run.name] = true
				report(run, false)
			}
		}
	}
	return out
}

// gateRequirements are every context the layers require, in their order and
// each rule's.
func (d *Domain) gateRequirements(layers []Layer) []GateRequirement {
	var out []GateRequirement
	for _, l := range layers {
		if l.Rule.Checks == nil {
			continue
		}
		for _, c := range l.Rule.Checks.Required {
			q := GateRequirement{Context: c.Context}
			if c.AppID != nil {
				slug, _ := d.org.AppSlug(*c.AppID)
				q.App = fold(slug)
			}
			out = append(out, q)
		}
	}
	return RequiredOnce(out)
}

// layerChecks is what each layer's required checks make of a commit's reports
// (BranchChange.Checks).
func (d *Domain) layerChecks(layers []Layer, reports []GateReport) map[RuleSource]ChecksGate {
	out := map[RuleSource]ChecksGate{}
	for _, l := range layers {
		out[l.Source] = Gate(d.gateRequirements([]Layer{l}), reports)
	}
	return out
}

// checksGate is the gate on the pull request's head at at, under some layers.
func (d *Domain) checksGate(rs *repoState, pr *pull, layers []Layer, at time.Time) ChecksGate {
	head, _, ok := d.span(rs, pr)
	if !ok {
		return ChecksGate{}
	}
	return Gate(d.gateRequirements(layers), rs.gateReports(head, at))
}

// baseInHead says the pull request's head contains its base branch's tip:
// what a strict rule asks.
func (d *Domain) baseInHead(rs *repoState, pr *pull) bool {
	g := d.git(rs)
	base, ok := g.Tip(pr.base)
	head, _, okHead := d.span(rs, pr)
	if !ok || !okHead {
		return true
	}
	return g.IsAncestor(base.SHA, head)
}

// checksRefusal refuses a merge while a context the layer requires hasn't passed
// on the head.
func (d *Domain) checksRefusal(rs *repoState, pr *pull, l Layer, at time.Time) error {
	message, blocked := ChecksBlocked(d.checksGate(rs, pr, []Layer{l}, at))
	if !blocked {
		return nil
	}
	return fmt.Errorf("%w: #%d: %w", eventlog.ErrNotAllowed, pr.number, &requiredCheckError{message: message})
}

// behindRefusal refuses a merge of a head without the base's tip where the
// layer's checks rule is strict.
func (d *Domain) behindRefusal(rs *repoState, pr *pull, l Layer) error {
	if !l.strict() || d.baseInHead(rs, pr) {
		return nil
	}
	return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrBehind, pr.number)
}

// GateKind is the checks gate as the projection stores it, for the test
// that compares the two: "blocked", "unstable" or "" (neither).
func (g ChecksGate) GateKind() string {
	switch {
	case g.Blocked():
		return "blocked"
	case g.Unstable:
		return "unstable"
	}
	return ""
}
