package fidelity

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A Declared divergence is a known way the twin differs from GitHub, with the
// root cause it shares with others and the reason it's accepted for now. A
// divergence one explains still counts against the fidelity score; it just
// isn't a failure. A declaration that explains nothing is stale, and fails
// the replay test, so the list can't outlive what it describes.
type Declared struct {
	Cause  string // the root cause, which groups divergences in the report
	Reason string // why it's accepted, and where it's tracked

	// What it matches. Empty means any. Where and NotImplemented are globs
	// where * is any run of characters and | separates alternatives.
	Scenario string
	Steps    []int
	// NotSteps are the steps it doesn't apply to, for a scenario-wide cause
	// that later cards narrow step by step (card 090).
	NotSteps       []int
	FromStep       int // the first step it applies to, when a cause starts mid-scenario
	Where          string
	Kind           string
	NotImplemented string
	// Request is a glob on the step's request, "METHOD path?query" as the
	// recording has it, for a cause that belongs to some operations only.
	Request string
	// NotRequest is a glob on the requests it doesn't apply to, for a
	// Request glob that would reach too far (a repository's sub-resources
	// under its own path).
	NotRequest string
	// GitHubSent, when set, matches only where GitHub's value was not an
	// empty string: for a cause that belongs to the values GitHub filled in
	// (a private repository's temp_clone_token), not the "" it sends
	// elsewhere, which the twin must match.
	GitHubSent bool
	// AnyStep says why it names no steps: its cause belongs to the value
	// Where names, at every step that reads one, so no step is the cause's
	// own. Required of a declaration with neither Steps nor FromStep, and
	// refused for a cause about time or order, which always names where it
	// shows (TestDeclarationsNameSteps).
	AnyStep string
}

// Why a declaration names no steps (AnyStep).
const (
	anyPullRead          = "GitHub repeats the header or not on any read of a pull request, in every capture"
	anyBudget            = "every answer that counts a budget counts GitHub's other traffic too"
	anyRepository        = "every repository's size is GitHub's storage, wherever a repository is read"
	anyPrivateRepository = "every read of a private repository gets a fresh credential"
	anyMintedToken       = "every token the capture minted is redacted"
	anyOlderComment      = "every read of a comment in a capture from before the rollout lacks pin"
	anyGitHubCommit      = "every commit GitHub made itself is signed with its key and linked to its account, wherever one is read"
	anyComparison        = "every comparison's permalink holds the abbreviated SHAs"
)

// A StepRef names one step of one scenario.
type StepRef struct {
	Scenario string
	Step     int
}

// Where globs more than one declaration uses.
const (
	// WhereItems is every item of a top-level list, and everything in them.
	WhereItems = "body[*"
	// WhereMergeable is REST's mergeable.
	WhereMergeable = "body.mergeable"

	// whereBudgets is what a rate limit's answer counts: never a limit or a
	// resource's name, which the twin must match.
	whereBudgets  = "body.rate.used|body.rate.remaining|body.rate.reset|body.resources.*.used|body.resources.*.remaining|body.resources.*.reset"
	whereUpdated  = "body.updated_at|header last-modified"
	whereAnyHdr   = "header *"
	whereETag     = "header etag"
	whereClientID = "header x-oauth-client-id"
)

func (d Declared) matches(v Divergence) bool {
	if d.Scenario != "" && d.Scenario != v.Scenario {
		return false
	}
	if len(d.Steps) > 0 && !slices.Contains(d.Steps, v.Step) {
		return false
	}
	if slices.Contains(d.NotSteps, v.Step) {
		return false
	}
	if v.Step < d.FromStep {
		return false
	}
	if d.Kind != "" && d.Kind != v.Kind {
		return false
	}
	if d.Where != "" && !glob(d.Where, v.Where) {
		return false
	}
	if d.Request != "" && !glob(d.Request, v.Request) {
		return false
	}
	if d.NotRequest != "" && glob(d.NotRequest, v.Request) {
		return false
	}
	if d.NotImplemented != "" && (v.NotImplemented == "" || !glob(d.NotImplemented, v.NotImplemented)) {
		return false
	}
	if d.GitHubSent && (v.GitHub == "" || v.GitHub == `""`) {
		return false
	}
	return true
}

func (d Declared) String() string {
	var parts []string
	for _, kv := range [][2]string{
		{"scenario", d.Scenario}, {"request", d.Request}, {"not request", d.NotRequest}, {"where", d.Where}, {"kind", d.Kind}, {"not implemented", d.NotImplemented},
	} {
		if kv[1] != "" {
			parts = append(parts, kv[0]+"="+kv[1])
		}
	}
	if len(d.Steps) > 0 {
		parts = append(parts, fmt.Sprintf("steps=%v", d.Steps))
	}
	if len(d.NotSteps) > 0 {
		parts = append(parts, fmt.Sprintf("not steps=%v", d.NotSteps))
	}
	if d.FromStep > 0 {
		parts = append(parts, fmt.Sprintf("from step %d", d.FromStep))
	}
	if d.GitHubSent {
		parts = append(parts, "GitHub sent a value")
	}
	if !d.Scoped() {
		parts = append(parts, "any step")
	}
	return d.Cause + " (" + strings.Join(parts, " ") + ")"
}

// glob matches s against a pattern where * is any run of characters, | separates
// alternatives, and everything else is literal.
func glob(pattern, s string) bool {
	for alt := range strings.SplitSeq(pattern, "|") {
		if globOne(alt, s) {
			return true
		}
	}
	return false
}

func globOne(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$").MatchString(s)
}

// explain fills Cause and Reason from the first declaration that matches each
// divergence, and returns which declarations matched any. Repeats are left
// to inherit.
func explain(divs []Divergence, decls []Declared) []bool {
	used := make([]bool, len(decls))
	for i := range divs {
		if divs[i].Repeats != "" {
			continue
		}
		for j, d := range decls {
			if d.matches(divs[i]) {
				divs[i].Cause, divs[i].Reason = d.Cause, d.Reason
				used[j] = true
				break
			}
		}
	}
	return used
}

// inherit gives each repeat its first divergence's explanation, if it has
// one. results are one scenario's steps, in order.
func inherit(results []StepResult) {
	first := map[string]Divergence{}
	for i := range results {
		for j := range results[i].Divergences {
			d := &results[i].Divergences[j]
			if d.Repeats == "" {
				first[fmt.Sprintf("step %03d %s", d.Step, d.Where)] = *d
				continue
			}
			if o, ok := first[d.Repeats]; ok {
				d.Cause, d.Reason, d.NotImplemented = o.Cause, o.Reason, o.NotImplemented
			}
		}
	}
}
