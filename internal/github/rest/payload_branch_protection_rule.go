package rest

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payload of a branch protection rule (docs/webhooks.md#payloads). Its rule
// is a shape of its own, neither REST's protection object nor GraphQL's
// BranchProtectionRule, made from the same reading of the rule as theirs.

var errRuleLost = errors.New("no such branch protection rule")

// How strong a setting is, as the schema's description of the lock has it: on
// for everyone but admins, or for everyone.
const (
	levelOff       = "off"
	levelNonAdmins = "non_admins"
	levelEveryone  = "everyone"
)

// Why the twin can't make a rule's delivery.
const (
	ruleUnseenEdit   = "whether an edit that changes nothing the payload's rule shows is announced isn't documented (open question W62)"
	ruleForcePushers = "allow_force_pushes_enforcement_level of a rule that lets only some force push: it isn't documented (open question W64)"
	rulePushers      = "authorized_actor_names of a rule that lets a team or an App push: what they are called there isn't documented (open question W65)"
)

// ruleUpdated is when the rule last changed, which every edit moves.
const ruleUpdated = "updated_at"

// offApprovals is required_approving_review_count where no pull request is
// required, from the published samples (open question W65).
const offApprovals = 1

// branchProtectionRulePayload is a rule as it is, or as it was for a deleted
// one, and what an edit changed.
func branchProtectionRulePayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutRule)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	rule, ok, err := s.pulls.BranchRuleByID(ctx, x.viewer, p.Repo, about.ID)
	if err == nil && !ok {
		err = errRuleLost
	}
	if err != nil {
		return nil, fmt.Errorf("payload rule %d: %w", about.ID, err)
	}
	force, err := s.pulls.RuleAllowances(ctx, x.viewer, rule, prdomain.ListForcePushers)
	if err != nil {
		return nil, fmt.Errorf("payload rule %d: %w", about.ID, err)
	}
	switch {
	case len(force) > 0 && !rule.ForcePushes:
		return nil, x.notImplemented(ruleForcePushers)
	case unnamedPushers(rule) || about.Was != nil && unnamedPushers(*about.Was):
		return nil, x.notImplemented(rulePushers)
	}
	is, err := webhookRule(rule)
	if err != nil {
		return nil, err
	}
	o := newObj().set("rule", is)
	if about.Was == nil {
		return o, nil
	}
	was, err := webhookRule(*about.Was)
	if err != nil {
		return nil, err
	}
	changes, seen := ruleChanges(was, is)
	if !seen {
		return nil, x.notImplemented(ruleUnseenEdit)
	}
	return o.setIf(len(changes.keys) > 0, "changes", changes), nil
}

// unnamedPushers says a rule lets someone push whose name in the payload isn't
// known: the samples have a user's login alone.
func unnamedPushers(r prproj.BranchRule) bool {
	return r.Pushers != nil && len(r.Pushers.Teams)+len(r.Pushers.Apps) > 0
}

// webhookRule is a rule in the webhook's shape. The merge queue and required
// deployments are off, as no rule of the twin's can have either, and no
// setting of either API turns on ignore_approvals_from_contributors.
func webhookRule(r prproj.BranchRule) (*obj, error) {
	level := func(on bool) string {
		switch {
		case !on:
			return levelOff
		case r.EnforceAdmins:
			return levelEveryone
		}
		return levelNonAdmins
	}
	// What a rule allows, it allows everyone who can push, admins or not.
	allows := func(on bool) string {
		if on {
			return levelEveryone
		}
		return levelOff
	}
	created, err := localTimestamp(r.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := localTimestamp(r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	pushers := []string{}
	if r.Pushers != nil {
		pushers = append(pushers, r.Pushers.Users...)
	}
	approvals := offApprovals
	if r.Reviews {
		approvals = r.RequiredApprovals
	}
	return newObj().
		set("id", r.ID).set("repository_id", r.RepoID).set("name", r.Pattern).
		set("created_at", created).set(ruleUpdated, updated).
		set("pull_request_reviews_enforcement_level", level(r.Reviews)).
		set("required_approving_review_count", approvals).
		set("dismiss_stale_reviews_on_push", r.DismissStale).
		set("require_code_owner_review", r.CodeOwners).
		set("authorized_dismissal_actors_only", r.RestrictDismissals).
		set("ignore_approvals_from_contributors", false).
		set("required_status_checks", r.Contexts()).
		set("required_status_checks_enforcement_level", level(r.Checks)).
		set("strict_required_status_checks_policy", r.Strict).
		set("signature_requirement_enforcement_level", level(r.Signatures)).
		set("linear_history_requirement_enforcement_level", level(r.LinearHistory)).
		set("lock_branch_enforcement_level", level(r.Lock)).
		set("lock_allows_fork_sync", r.ForkSyncing).
		set("admin_enforced", r.EnforceAdmins).
		set("create_protected", r.BlockCreations).
		set("allow_force_pushes_enforcement_level", allows(r.ForcePushes)).
		set("allow_deletions_enforcement_level", allows(r.Deletions)).
		set("merge_queue_enforcement_level", levelOff).
		set("required_deployments_enforcement_level", levelOff).
		set("required_conversation_resolution_level", level(r.Conversations)).
		set("authorized_actors_only", r.RestrictPushes).
		set("authorized_actor_names", pushers).
		set("require_last_push_approval", r.LastPush), nil
}

// ruleChanges is an edit's changes, in the rule's order: the old value of each
// setting that is another now, of those the schema names (open question W61).
// seen is whether the rule reads differently at all, a setting the schema
// doesn't name included.
func ruleChanges(was, is *obj) (changes *obj, seen bool) {
	named := map[string]bool{
		"pull_request_reviews_enforcement_level": true, "authorized_dismissal_actors_only": true, "require_last_push_approval": true,
		"required_status_checks": true, "required_status_checks_enforcement_level": true,
		"linear_history_requirement_enforcement_level": true, "lock_branch_enforcement_level": true, "lock_allows_fork_sync": true,
		"admin_enforced": true, "authorized_actors_only": true, "authorized_actor_names": true,
	}
	changes = newObj()
	for _, k := range is.keys {
		if k == ruleUpdated || reflect.DeepEqual(was.vals[k], is.vals[k]) {
			continue
		}
		seen = true
		changes.setIf(named[k], k, newObj().set("from", was.vals[k]))
	}
	return changes, seen
}
