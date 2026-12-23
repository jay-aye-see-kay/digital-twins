package prdomain

import (
	"errors"
	"fmt"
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
}

// GateRequirement is a context a rule requires: App is the slug,
// case-folded, of the App that must report it, "" for any source.
type GateRequirement struct {
	Context string
	App     string
}

// matches says whether a report satisfies the requirement's context and
// App (the rule isRequired reads, prproj.BranchRule.RequiresStatus and
// RequiresRun).
func (q GateRequirement) matches(r GateReport) bool {
	if q.App != "" && q.App != r.App {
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
	// State is GateExpected, GatePending or GateFailing.
	State GateState
}

// ChecksGate is the checks rule's verdict on a head.
type ChecksGate struct {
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
// report that matches it, so a status and a check run of the same name are
// both required (GitHub's docs, "Troubleshooting required status checks");
// it fails if one fails, else is pending if one is, else expected if none
// matched, else passes. A report no required context matches makes the
// head unstable unless it passes. Without a rule, required is empty.
func Gate(required []GateRequirement, reports []GateReport) ChecksGate {
	var g ChecksGate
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
			g.Blocking = append(g.Blocking, GateBlock{Context: q.Context, State: state})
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
// blocking context, `Required status check "build" is expected.`, `... is
// in progress.` or `... has failed.` (believed, C7). ok is false for a gate
// that doesn't block.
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
// latest status, and each suite's latest run of each name (a run made
// CheckRunStaleAfter before at and still incomplete reads stale).
func (rs *repoState) gateReports(sha string, at time.Time) []GateReport {
	var out []GateReport
	for _, s := range rs.latestStatus[sha] {
		out = append(out, GateReport{Context: s.context, App: s.app, State: StatusGateState(s.state)})
	}
	if rs.check == nil {
		return out
	}
	cs := rs.check
	latest := map[nameKey]int64{}
	for id, run := range cs.runs {
		if cs.suite[run.suite].sha != sha {
			continue
		}
		k := nameKey{run.suite, run.name}
		if id > latest[k] {
			latest[k] = id
		}
	}
	for _, id := range latest {
		run := cs.runs[id]
		status, conclusion := run.status, run.conclusion
		if status != CheckCompleted && !at.Before(run.created.Add(CheckRunStaleAfter)) {
			status, conclusion = CheckCompleted, ConclusionStale
		}
		out = append(out, GateReport{Context: run.name, Run: true, App: run.app, State: RunGateState(status, conclusion)})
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

// checksPass refuses a merge while a context the base branch's checks rule
// requires hasn't passed on the head, unless the merger gets past it (held).
func (d *Domain) checksPass(ev eventlog.Event, a access, pr *pull, layers []Layer) error {
	return d.held(ev, a, layers, BlockChecks, func(ls []Layer) error {
		message, blocked := ChecksBlocked(d.checksGate(a.rs, pr, ls, ev.At))
		if !blocked {
			return nil
		}
		return fmt.Errorf("%w: #%d: %w", eventlog.ErrNotAllowed, pr.number, &requiredCheckError{message: message})
	})
}

// upToDate refuses a merge of a head without the base's tip where the base
// branch's checks rule is strict, unless the merger gets past it (held).
func (d *Domain) upToDate(ev eventlog.Event, a access, pr *pull, layers []Layer) error {
	if AsksOf(layers).Strict && !d.baseInHead(a.rs, pr) {
		return d.heldIf(ev, a, layers, BlockBehind, func(asks Asks) bool { return asks.Strict }, fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrBehind, pr.number))
	}
	return nil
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
