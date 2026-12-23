package prdomain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What a ruleset says (card 224, docs/rulesets.md), and which of it the twin
// refuses by name. The events that carry one are in events_ruleset.go, which
// branches it matches in ruleset_conditions.go, and what it may say in
// ruleset_check.go. All of it is believed: nothing about rulesets is captured.

// ErrRulesetUnmodelled is a ruleset that says something the twin doesn't model
// or hasn't built: it is refused whole. It is wrapped with
// eventlog.ErrInvalid, and is the twin's refusal, not GitHub's.
var ErrRulesetUnmodelled = errors.New("ruleset not modelled")

// RulesetCase is what an ErrRulesetUnmodelled is about, for an API to name in
// its own refusal, as ProtectionCase is.
func RulesetCase(err error) string {
	what := err.Error()
	if _, named, ok := strings.Cut(what, ErrRulesetUnmodelled.Error()+": "); ok {
		what = named
	}
	return "rulesets: " + what
}

func unmodelledRuleset(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrRulesetUnmodelled, fmt.Sprintf(format, args...))
}

// Ruleset is all that a ruleset says, as its events carry it.
type Ruleset struct {
	Name string `json:"name"`
	// Target is what kind of ref it is about, "" for TargetBranch (Kept).
	Target      RulesetTarget `json:"target,omitempty"`
	Enforcement Enforcement   `json:"enforcement"`
	// Include and Exclude are its condition on a ref's name
	// (RulesetMatches). An empty Include matches nothing; none at all isn't
	// modelled (R1).
	Include []string     `json:"include,omitzero"`
	Exclude []string     `json:"exclude,omitempty"`
	Rules   RulesetRules `json:"rules"`
	// Bypass is who gets past it, in the order given.
	Bypass []BypassActor `json:"bypass,omitempty"`
}

// RulesetTarget is the kind of ref a ruleset is about.
type RulesetTarget string

// The targets GitHub has.
const (
	TargetBranch     RulesetTarget = "branch"
	TargetTag        RulesetTarget = "tag"
	TargetPush       RulesetTarget = "push"
	TargetRepository RulesetTarget = "repository"
)

// Enforcement is whether a ruleset is in force.
type Enforcement string

// The enforcements GitHub has.
const (
	EnforcementActive   Enforcement = "active"
	EnforcementDisabled Enforcement = "disabled"
	EnforcementEvaluate Enforcement = "evaluate"
)

// RulesetRules are a ruleset's rules, by type: one left out isn't there, and
// what it would forbid is allowed. A parameter GitHub's request may leave out
// is nil when it was: what it reads back as isn't known (R16).
type RulesetRules struct {
	PullRequest *PullRequestRule `json:"pull_request,omitempty"`
	Checks      *RulesetChecks   `json:"checks,omitempty"`
	// Deletion and NonFastForward forbid a deletion and a force push.
	Deletion       bool `json:"deletion,omitempty"`
	NonFastForward bool `json:"non_fast_forward,omitempty"`
	LinearHistory  bool `json:"linear_history,omitempty"`
	Signatures     bool `json:"signatures,omitempty"`
	// Creation forbids making a matching branch, and Update moving one, by a
	// merge too.
	Creation bool        `json:"creation,omitempty"`
	Update   *UpdateRule `json:"update,omitempty"`
	// Unmodelled are the types of the other rules it has, as GitHub's API
	// names them (UnmodelledRuleTypes). A seed gives one its own key, like the
	// rest. A ruleset with any is refused, so no log holds one.
	Unmodelled []string `json:"-"`
}

// PullRequestRule is a pull request required, and what it asks.
type PullRequestRule struct {
	// Reviews has no Bypassers: a ruleset's bypass is its own.
	Reviews       ReviewRule `json:"reviews"`
	Conversations bool       `json:"conversations,omitempty"`
	// Methods are the merge methods allowed, in the order given.
	Methods []gitmodel.MergeMethod `json:"methods,omitzero"`
	// ExtraApproval is require_extra_approval_for_unattributed_changes, which
	// is kept and shown alone: it acts on what Copilot opens, which no event
	// makes.
	ExtraApproval *bool `json:"extra_approval,omitempty"`
	// RequiredReviewers is required_reviewers as GitHub's API has it. One given,
	// empty too, is refused.
	RequiredReviewers []json.RawMessage `json:"required_reviewers,omitzero"`
}

// RulesetChecks is status checks required.
type RulesetChecks struct {
	Strict   bool            `json:"strict,omitempty"`
	Required []RequiredCheck `json:"required,omitempty"`
	// NotOnCreate is do_not_enforce_on_create.
	NotOnCreate *bool `json:"not_on_create,omitempty"`
}

// UpdateRule is updates forbidden. FetchAndMerge, a fork's branch taking its
// upstream's commits, is kept and shown alone, as ProtectionRule.ForkSyncing.
type UpdateRule struct {
	FetchAndMerge *bool `json:"fetch_and_merge,omitempty"`
}

// BypassActor is someone who gets past a ruleset: exactly one of Role,
// OrgAdmins, Team, App, User and DeployKeys, and the mode.
type BypassActor struct {
	// Role is everyone with this role on the repository.
	Role orgdomain.Permission `json:"role,omitempty"`
	// OrgAdmins is the organisation's owners.
	OrgAdmins bool `json:"org_admins,omitempty"`
	// Team and App are slugs, and User a login.
	Team       string     `json:"team,omitempty"`
	App        string     `json:"app,omitempty"`
	User       string     `json:"user,omitempty"`
	DeployKeys bool       `json:"deploy_keys,omitempty"`
	Mode       BypassMode `json:"mode"`
}

// BypassMode is when a bypass actor gets past.
type BypassMode string

// The modes GitHub has.
const (
	BypassAlways      BypassMode = "always"
	BypassPullRequest BypassMode = "pull_request"
	BypassExempt      BypassMode = "exempt"
)

// UnmodelledRuleTypes are the types of GitHub's rules that the twin has no
// model of, as its API names them.
func UnmodelledRuleTypes() []string {
	return []string{
		"branch_name_pattern", "tag_name_pattern", "commit_message_pattern", "commit_author_email_pattern", "committer_email_pattern",
		"merge_queue", "workflows", "required_deployments", "code_scanning", "code_quality", "code_coverage", "copilot_code_review",
		"license_compliance_scanning", "file_path_restriction", "max_file_path_length", "file_extension_restriction", "max_file_size",
	}
}

// UnmarshalJSON takes a rule the twin has no model of as Unmodelled, so that it
// is refused by name, and any other unknown key as the mistake it is.
func (r *RulesetRules) UnmarshalJSON(data []byte) error {
	var given map[string]json.RawMessage
	if err := json.Unmarshal(data, &given); err != nil {
		return fmt.Errorf("rules: %w", err)
	}
	var unmodelled []string
	for _, typ := range UnmodelledRuleTypes() {
		if _, ok := given[typ]; ok {
			unmodelled = append(unmodelled, typ)
			delete(given, typ)
		}
	}
	rest, err := json.Marshal(given)
	if err != nil {
		return fmt.Errorf("rules: %w", err)
	}
	type plain RulesetRules // without this method
	var out plain
	dec := json.NewDecoder(bytes.NewReader(rest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return fmt.Errorf("rules: %w", err)
	}
	out.Unmodelled = unmodelled
	*r = RulesetRules(out)
	return nil
}

// Kept is the ruleset as it is kept once written: with its target.
// Everything that stores or compares one asks it.
func (r Ruleset) Kept() Ruleset {
	if r.Target == "" {
		r.Target = TargetBranch
	}
	return r
}

// refusedPart is something a ruleset may say that the twin refuses.
type refusedPart struct {
	what string
	in   func(Ruleset) bool
}

// refusedParts is ErrRulesetUnmodelled's one list: what isn't modelled, then
// the rules that are and whose effect no card has built yet. A card that builds
// one takes its line off, and nothing else. (A value no document settles is
// refused where it is checked, by its open question.)
func refusedParts() []refusedPart {
	out := []refusedPart{
		{"the target tag", func(r Ruleset) bool { return r.Target == TargetTag }},
		{"the target push", func(r Ruleset) bool { return r.Target == TargetPush }},
		{"the target repository", func(r Ruleset) bool { return r.Target == TargetRepository }},
		{"the enforcement evaluate", func(r Ruleset) bool { return r.Enforcement == EnforcementEvaluate }},
		{"the bypass mode exempt", func(r Ruleset) bool {
			return slices.ContainsFunc(r.Bypass, func(b BypassActor) bool { return b.Mode == BypassExempt })
		}},
		{"a deploy key as a bypass actor", func(r Ruleset) bool {
			return slices.ContainsFunc(r.Bypass, func(b BypassActor) bool { return b.DeployKeys })
		}},
		{"required_reviewers", func(r Ruleset) bool {
			return r.Rules.PullRequest != nil && r.Rules.PullRequest.RequiredReviewers != nil
		}},
	}
	rule := func(typ string, in func(RulesetRules) bool) {
		out = append(out, refusedPart{"the rule " + typ, func(r Ruleset) bool { return in(r.Rules) }})
	}
	rule("pull_request", func(r RulesetRules) bool { return r.PullRequest != nil })
	rule("required_status_checks", func(r RulesetRules) bool { return r.Checks != nil })
	rule("required_linear_history", func(r RulesetRules) bool { return r.LinearHistory })
	rule("required_signatures", func(r RulesetRules) bool { return r.Signatures })
	rule("update", func(r RulesetRules) bool { return r.Update != nil })
	return append(out, refusedPart{"bypass actors on a ruleset with rules", func(r Ruleset) bool {
		return len(r.Bypass) > 0 && !r.Rules.none()
	}})
}

// none says there are no rules.
func (r RulesetRules) none() bool {
	return r.PullRequest == nil && r.Checks == nil && r.Update == nil && len(r.Unmodelled) == 0 &&
		!r.Deletion && !r.NonFastForward && !r.LinearHistory && !r.Signatures && !r.Creation
}

// refused is ErrRulesetUnmodelled for the first thing a ruleset says that the
// twin refuses, active or disabled: a disabled one could be switched on.
func (r Ruleset) refused() error {
	if len(r.Rules.Unmodelled) > 0 {
		return unmodelledRuleset("the rule %s", r.Rules.Unmodelled[0])
	}
	for _, p := range refusedParts() {
		if p.in(r) {
			return unmodelledRuleset("%s", p.what)
		}
	}
	return nil
}

// clone is a copy that shares nothing.
func (r Ruleset) clone() Ruleset {
	r.Include, r.Exclude, r.Bypass = slices.Clone(r.Include), slices.Clone(r.Exclude), slices.Clone(r.Bypass)
	if p := r.Rules.PullRequest; p != nil {
		c := *p
		c.Methods, c.ExtraApproval = slices.Clone(p.Methods), clonePtr(p.ExtraApproval)
		if d := p.Reviews.Dismissers; d != nil {
			c.Reviews.Dismissers = &ActorList{Users: slices.Clone(d.Users), Teams: slices.Clone(d.Teams), Apps: slices.Clone(d.Apps)}
		}
		r.Rules.PullRequest = &c
	}
	if p := r.Rules.Checks; p != nil {
		c := *p
		c.Required, c.NotOnCreate = slices.Clone(p.Required), clonePtr(p.NotOnCreate)
		for i := range c.Required {
			c.Required[i].AppID = clonePtr(c.Required[i].AppID)
		}
		r.Rules.Checks = &c
	}
	if p := r.Rules.Update; p != nil {
		r.Rules.Update = &UpdateRule{FetchAndMerge: clonePtr(p.FetchAndMerge)}
	}
	return r
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// dismissers is who the pull request rule lets dismiss a review, nil for no
// restriction.
func (r Ruleset) dismissers() *ActorList {
	if r.Rules.PullRequest == nil {
		return nil
	}
	return r.Rules.PullRequest.Reviews.Dismissers
}
