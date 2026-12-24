package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The branch protection mutations (card 177,
// docs/domain-branch-protection.md#reading-and-writing-rules):
// createBranchProtectionRule, updateBranchProtectionRule and
// deleteBranchProtectionRule, on the events REST's protection writes append.
// GraphQL is the one API that writes a rule by its pattern. An update works out
// the whole rule as it is to stand, from the rule there is and the input
// (ruleWith), as REST's does.
//
// No capture sends one, so every answer is believed: someone who isn't an
// admin is FORBIDDEN, as for the other mutations; an ID that names nothing the
// viewer sees NOT_FOUND; a pattern in use UNPROCESSABLE, in a third party's
// words; and what no document settles NOT_IMPLEMENTED, by name.

// msgProtectionPlan is REST's 403 for a private repository whose plan has no
// protected branches (W), as FORBIDDEN (B29).
const msgProtectionPlan = "Upgrade to GitHub Pro or make this repository public to enable this feature."

// anyAppID is the appId that lets any source satisfy a required check (the
// schema's word).
const anyAppID = "any"

// ruleInput is a rule's settings as either mutation is sent them, nil for one
// left out. An explicit null is one left out.
type ruleInput = model.UpdateBranchProtectionRuleInput

// settingsOf are a creation's settings, as an update of a rule with nothing on.
func settingsOf(in model.CreateBranchProtectionRuleInput) ruleInput {
	return ruleInput{
		AllowsDeletions: in.AllowsDeletions, AllowsForcePushes: in.AllowsForcePushes, BlocksCreations: in.BlocksCreations,
		BypassForcePushActorIds: in.BypassForcePushActorIds, BypassPullRequestActorIds: in.BypassPullRequestActorIds,
		DismissesStaleReviews: in.DismissesStaleReviews, IsAdminEnforced: in.IsAdminEnforced,
		LockAllowsFetchAndMerge: in.LockAllowsFetchAndMerge, LockBranch: in.LockBranch, PushActorIds: in.PushActorIds,
		RequireLastPushApproval: in.RequireLastPushApproval, RequiredApprovingReviewCount: in.RequiredApprovingReviewCount,
		RequiredDeploymentEnvironments: in.RequiredDeploymentEnvironments, RequiredStatusCheckContexts: in.RequiredStatusCheckContexts,
		RequiredStatusChecks: in.RequiredStatusChecks, RequiresApprovingReviews: in.RequiresApprovingReviews,
		RequiresCodeOwnerReviews: in.RequiresCodeOwnerReviews, RequiresCommitSignatures: in.RequiresCommitSignatures,
		RequiresConversationResolution: in.RequiresConversationResolution, RequiresDeployments: in.RequiresDeployments,
		RequiresLinearHistory: in.RequiresLinearHistory, RequiresStatusChecks: in.RequiresStatusChecks,
		RequiresStrictStatusChecks: in.RequiresStrictStatusChecks, RestrictsPushes: in.RestrictsPushes,
		RestrictsReviewDismissals: in.RestrictsReviewDismissals, ReviewDismissalActorIds: in.ReviewDismissalActorIds,
	}
}

// ruleWrite is one mutation's work on a repository's rule.
type ruleWrite struct {
	r *Resolver
	// field is the mutation's name, for what it refuses by name.
	field string
	repo  orgproj.Repo
}

func (w ruleWrite) refuse(format string, args ...any) error {
	return notImplementedArg("Mutation." + w.field + " " + fmt.Sprintf(format, args...))
}

// unmodelled names what the twin doesn't model of a rule.
func (w ruleWrite) unmodelled(err error) error {
	return notImplementedArg("Mutation." + w.field + ": " + prdomain.ProtectionCase(err))
}

// ruleWith is a rule with what the input sends changed and the rest kept. A
// list sent is the whole list. The review and checks parts, and who may push or
// dismiss, hang off a switch of their own: turned off, it takes what hangs off
// it along, and none of that can be asked for while it is off (part).
func (w ruleWrite) ruleWith(ctx context.Context, rule prdomain.ProtectionRule, in ruleInput) (prdomain.ProtectionRule, error) {
	if isOn(in.RequiresDeployments) || len(in.RequiredDeploymentEnvironments) > 0 {
		return rule, w.refuse("with requiresDeployments or requiredDeploymentEnvironments: the twin has no deployments")
	}
	setTo(&rule.Conversations, in.RequiresConversationResolution)
	setTo(&rule.Signatures, in.RequiresCommitSignatures)
	setTo(&rule.LinearHistory, in.RequiresLinearHistory)
	setTo(&rule.EnforceAdmins, in.IsAdminEnforced)
	setTo(&rule.Lock, in.LockBranch)
	setTo(&rule.ForkSyncing, in.LockAllowsFetchAndMerge)
	setTo(&rule.BlockCreations, in.BlocksCreations)
	setTo(&rule.ForcePushes, in.AllowsForcePushes)
	setTo(&rule.Deletions, in.AllowsDeletions)
	var err error
	if rule.Pushers, err = w.restricted(ctx, rule.Pushers, in.RestrictsPushes, "restrictsPushes", in.PushActorIds, "pushActorIds"); err != nil {
		return rule, err
	}
	if rule.ForcePushers, err = w.granted(ctx, rule.ForcePushers, in.BypassForcePushActorIds); err != nil {
		return rule, err
	}
	if rule.Reviews, err = w.reviews(ctx, rule.Reviews, in); err != nil {
		return rule, err
	}
	rule.Checks, err = w.checks(ctx, rule.Checks, in)
	return rule, err
}

// reviews is the rule's review part, nil for off. Turned on, it needs a count:
// what GitHub takes for one left out isn't documented (B21).
func (w ruleWrite) reviews(ctx context.Context, was *prdomain.ReviewRule, in ruleInput) (*prdomain.ReviewRule, error) {
	on, err := w.part(was != nil, in.RequiresApprovingReviews, "requiresApprovingReviews",
		asks{"requiredApprovingReviewCount", in.RequiredApprovingReviewCount != nil && *in.RequiredApprovingReviewCount != 0},
		asks{"dismissesStaleReviews", isOn(in.DismissesStaleReviews)},
		asks{"requiresCodeOwnerReviews", isOn(in.RequiresCodeOwnerReviews)},
		asks{"requireLastPushApproval", isOn(in.RequireLastPushApproval)},
		asks{"restrictsReviewDismissals", isOn(in.RestrictsReviewDismissals)},
		asks{"reviewDismissalActorIds", len(in.ReviewDismissalActorIds) > 0},
		asks{"bypassPullRequestActorIds", len(in.BypassPullRequestActorIds) > 0})
	if err != nil || !on {
		return nil, err
	}
	var rv prdomain.ReviewRule
	switch {
	case was != nil:
		rv = *was
	case in.RequiredApprovingReviewCount == nil:
		return nil, w.refuse("with requiresApprovingReviews but no requiredApprovingReviewCount")
	}
	setTo(&rv.Approvals, in.RequiredApprovingReviewCount)
	setTo(&rv.DismissStale, in.DismissesStaleReviews)
	setTo(&rv.CodeOwners, in.RequiresCodeOwnerReviews)
	setTo(&rv.LastPush, in.RequireLastPushApproval)
	if rv.Dismissers, err = w.restricted(ctx, rv.Dismissers, in.RestrictsReviewDismissals, "restrictsReviewDismissals", in.ReviewDismissalActorIds, "reviewDismissalActorIds"); err != nil {
		return nil, err
	}
	if rv.Bypassers, err = w.granted(ctx, rv.Bypassers, in.BypassPullRequestActorIds); err != nil {
		return nil, err
	}
	return &rv, nil
}

// checks is the rule's status checks part, nil for off. A check without an
// appId, and any context, gets the App GitHub picks (prproj's PinChecks), as
// REST's do.
func (w ruleWrite) checks(ctx context.Context, was *prdomain.ChecksRule, in ruleInput) (*prdomain.ChecksRule, error) {
	on, err := w.part(was != nil, in.RequiresStatusChecks, "requiresStatusChecks",
		asks{"requiresStrictStatusChecks", isOn(in.RequiresStrictStatusChecks)},
		asks{"requiredStatusCheckContexts", len(in.RequiredStatusCheckContexts) > 0},
		asks{"requiredStatusChecks", len(in.RequiredStatusChecks) > 0})
	if err != nil || !on {
		return nil, err
	}
	var c prdomain.ChecksRule
	if was != nil {
		c = *was
	}
	setTo(&c.Strict, in.RequiresStrictStatusChecks)
	if in.RequiredStatusChecks == nil && in.RequiredStatusCheckContexts == nil {
		return &c, nil
	}
	var asked []rulewrite.Check // nil for none sent, as rulewrite has it
	if in.RequiredStatusChecks != nil {
		asked = make([]rulewrite.Check, len(in.RequiredStatusChecks))
	}
	for i, k := range in.RequiredStatusChecks {
		asked[i] = rulewrite.Check{Context: k.Context, Unsaid: k.AppID == nil}
		if k.AppID != nil && *k.AppID != anyAppID {
			id, err := w.r.appOfNode(ctx, *k.AppID)
			if err != nil {
				return nil, err
			}
			asked[i].AppID = &id
		}
	}
	c.Required, err = rulewrite.Required(in.RequiredStatusCheckContexts, asked, func(names []string) ([]prdomain.RequiredCheck, error) {
		return w.r.pulls.PinChecks(ctx, viewerOf(ctx), w.repo.ID, names)
	})
	switch {
	case errors.Is(err, prproj.ErrPinUnsettled):
		return nil, w.refuse("without knowing %s (give its appId in requiredStatusChecks, or %q)", err, anyAppID)
	case errors.Is(err, rulewrite.ErrListsDiffer):
		return nil, w.refuse("whose requiredStatusCheckContexts and requiredStatusChecks name different checks")
	case err != nil:
		return nil, fmt.Errorf("twin: required checks: %w", err)
	}
	return &c, nil
}

// asks is whether an input asks for something that hangs off a switch: one
// sent as off, or naming nobody, doesn't.
type asks struct {
	input string
	on    bool
}

// part is whether a part of the rule is on once its switch is set, refusing by
// name what asks for something of a part that is off: whether GitHub keeps it,
// drops it or turns the part on isn't documented (B30).
func (w ruleWrite) part(on bool, sent *bool, name string, children ...asks) (bool, error) {
	setTo(&on, sent)
	if on {
		return true, nil
	}
	for _, c := range children {
		if c.on {
			return false, w.refuse("with %s but %s off", c.input, name)
		}
	}
	return false, nil
}

// restricted is a list that keeps everyone else out, nil where its switch is
// off. On without anyone named, nobody is let in.
func (w ruleWrite) restricted(ctx context.Context, was *prdomain.ActorList, sent *bool, name string, nodes []string, list string) (*prdomain.ActorList, error) {
	on, err := w.part(was != nil, sent, name, asks{list, len(nodes) > 0})
	switch {
	case err != nil || !on:
		return nil, err
	case nodes != nil:
		return w.actors(ctx, nodes)
	case was == nil:
		return &prdomain.ActorList{}, nil
	}
	return was, nil
}

// granted is a list that lets its actors past, which naming nobody turns off.
func (w ruleWrite) granted(ctx context.Context, was *prdomain.ActorList, nodes []string) (*prdomain.ActorList, error) {
	if nodes == nil {
		return was, nil
	}
	l, err := w.actors(ctx, nodes)
	return l.Granted(), err
}

// actors are the users, teams and Apps that node IDs name, each kind in the
// order given, as an event has them.
func (w ruleWrite) actors(ctx context.Context, nodes []string) (*prdomain.ActorList, error) {
	l := &prdomain.ActorList{}
	for _, id := range nodes {
		if kind, _, _, err := ids.ParseRepoNode(id); err == nil && kind == ids.Team {
			t, err := w.r.teamByNode(ctx, id)
			if err != nil {
				return nil, err
			}
			if t.Org.ID != w.repo.Owner.ID {
				return nil, w.refuse("naming a team of another organisation")
			}
			l.Teams = append(l.Teams, t.Slug)
			continue
		}
		if kind, _, err := ids.ParseNode(id); err == nil && kind == ids.App {
			n, err := w.r.appOfNode(ctx, id)
			if err != nil {
				return nil, err
			}
			a, err := w.r.reader.AppByID(ctx, n)
			if err != nil {
				return nil, fmt.Errorf("twin: App %d: %w", n, err)
			}
			if err := checkAppWritable(w.field, a); err != nil {
				return nil, err // the rule's list couldn't be read back, as REST's
			}
			l.Apps = append(l.Apps, a.Slug)
			continue
		}
		login, err := w.r.userOfNode(ctx, id) // NOT_FOUND for any other kind too
		if err != nil {
			return nil, err
		}
		l.Users = append(l.Users, login)
	}
	return l, nil
}

// setTo sets a setting to what was sent, if it was.
func setTo[T any](setting, sent *T) {
	if sent != nil {
		*setting = *sent
	}
}

func isOn(b *bool) bool { return b != nil && *b }

// refusals are what a mutation answers the domain refusing its rule, or its
// pattern.
func (w ruleWrite) refusals(ctx context.Context, mutation, pattern string) refusals {
	named := func(err error) error { return w.refuse("with this rule: %s", err) }
	return refusals{
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		exists:     func() error { return unprocessable("Name already protected: %s", pattern) }, // T (B2)
		cases: []refusalCase{
			{err: prdomain.ErrProtectionPlan, answer: func() error { return forbidden(msgProtectionPlan) }},
			{err: prdomain.ErrProtectionUnmodelled, detail: w.unmodelled},
			{err: eventlog.ErrInvalid, detail: named},   // a pattern, a count or a context GitHub's answer to isn't known (B29)
			{err: eventlog.ErrReference, detail: named}, // nothing the input named by ID
		},
	}
}

// writtenRule reads a rule back after a write, for its payload.
func (w ruleWrite) writtenRule(ctx context.Context, id int64) (*model.BranchProtectionRule, error) {
	b, ok, err := w.r.pulls.BranchRuleByID(ctx, viewerOf(ctx), w.repo.ID, id)
	if err != nil {
		return nil, fmt.Errorf("twin: the rule just written: %w", err)
	}
	if !ok {
		return nil, fmt.Errorf("%w: the rule just written, %d, is gone", ErrUnexpected, id)
	}
	return branchRuleModel(b), nil
}

// ruleToWrite is the rule an update or a deletion names and its database ID,
// once the viewer may write it: NOT_FOUND for one that is gone or that they
// can't see, then what createBranchProtectionRule answers of the repository.
func (r *Resolver) ruleToWrite(ctx context.Context, mutation, id string) (ruleWrite, prproj.Protection, int64, error) {
	w := ruleWrite{r: r, field: lowerFirst(mutation)}
	none := func(err error) (ruleWrite, prproj.Protection, int64, error) { return w, prproj.Protection{}, 0, err }
	if err := r.writeGate(ctx); err != nil {
		return none(err)
	}
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.BranchProtectionRule {
		return none(nodeMissing(id))
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	if w.repo, err = r.reader.RepoByID(ctx, viewerOf(ctx), repoID); err != nil {
		return none(fail(err, missing))
	}
	was, ok, err := r.pulls.ProtectionByRule(ctx, viewerOf(ctx), repoID, n)
	if err != nil {
		return none(fail(err, missing))
	}
	if !ok {
		return none(nodeMissing(id))
	}
	if err := r.mayWriteRepo(ctx, mutation, w.repo, id, orgdomain.Admin); err != nil {
		return none(err)
	}
	return w, was, n, nil
}

// CreateBranchProtectionRule makes a rule for the branches a pattern matches,
// there or not yet, with the settings sent on and the rest off.
func (m mutationResolver) CreateBranchProtectionRule(ctx context.Context, input model.CreateBranchProtectionRuleInput) (*model.CreateBranchProtectionRulePayload, error) {
	const mutation = "CreateBranchProtectionRule"
	repo, err := m.r.checkMutationRepo(ctx, mutation, input.RepositoryID, orgdomain.Admin)
	if err != nil {
		return nil, err
	}
	w := ruleWrite{r: m.r, field: lowerFirst(mutation), repo: repo}
	rule, err := w.ruleWith(ctx, prdomain.ProtectionRule{}, settingsOf(input))
	if err != nil {
		return nil, err
	}
	p := prdomain.BranchProtectionRuleCreated{Repo: repo.FullName(), Pattern: input.Pattern, Rule: rule}
	ev, err := m.r.commandEvent(ctx, "Mutation."+w.field, p, w.refusals(ctx, mutation, input.Pattern))
	if err != nil {
		return nil, err
	}
	out, err := w.writtenRule(ctx, ev.Seq)
	if err != nil {
		return nil, err
	}
	return &model.CreateBranchProtectionRulePayload{ClientMutationID: input.ClientMutationID, BranchProtectionRule: out}, nil
}

// UpdateBranchProtectionRule changes the settings it is sent, and the pattern:
// the rule keeps its ID, and so its place among the wildcards. One that leaves
// the rule as it is appends nothing.
func (m mutationResolver) UpdateBranchProtectionRule(ctx context.Context, input model.UpdateBranchProtectionRuleInput) (*model.UpdateBranchProtectionRulePayload, error) {
	const mutation = "UpdateBranchProtectionRule"
	w, was, id, err := m.r.ruleToWrite(ctx, mutation, input.BranchProtectionRuleID)
	if err != nil {
		return nil, err
	}
	pattern := was.Pattern
	setTo(&pattern, input.Pattern)
	if pattern == "" { // which an event would take for the pattern staying
		return nil, w.refuse("with an empty pattern")
	}
	rule, err := w.ruleWith(ctx, was.Rule, input)
	if err != nil {
		return nil, err
	}
	edit, err := rulewrite.Edit(w.repo.FullName(), was, pattern, rule)
	switch {
	case errors.Is(err, prdomain.ErrProtectionUnmodelled):
		return nil, w.unmodelled(err)
	case err != nil:
		return nil, fmt.Errorf("twin: %w", err)
	}
	if edit != nil {
		if err := m.r.command(ctx, "Mutation."+w.field, edit, w.refusals(ctx, mutation, pattern)); err != nil {
			return nil, err
		}
	}
	out, err := w.writtenRule(ctx, id)
	if err != nil {
		return nil, err
	}
	return &model.UpdateBranchProtectionRulePayload{ClientMutationID: input.ClientMutationID, BranchProtectionRule: out}, nil
}

// DeleteBranchProtectionRule removes a rule. Its branches get the next rule
// that matches them, or none.
func (m mutationResolver) DeleteBranchProtectionRule(ctx context.Context, input model.DeleteBranchProtectionRuleInput) (*model.DeleteBranchProtectionRulePayload, error) {
	const mutation = "DeleteBranchProtectionRule"
	w, was, _, err := m.r.ruleToWrite(ctx, mutation, input.BranchProtectionRuleID)
	if err != nil {
		return nil, err
	}
	p := prdomain.BranchProtectionRuleDeleted{Repo: w.repo.FullName(), Pattern: was.Pattern}
	if err := m.r.command(ctx, "Mutation."+w.field, p, w.refusals(ctx, mutation, was.Pattern)); err != nil {
		return nil, err
	}
	return &model.DeleteBranchProtectionRulePayload{ClientMutationID: input.ClientMutationID}, nil
}
