package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The ruleset mutations (card 233, docs/rulesets.md#graphql):
// createRepositoryRuleset, updateRepositoryRuleset and deleteRepositoryRuleset,
// on the events REST's writes append. The input is read into REST's
// rulewrite.RulesetChange, whole and faithfully, whether or not the twin has
// built what it asks for: what it hasn't is the domain's refusal, by name.
//
// No capture sends one, so every answer is believed.

// enterpriseKind is the prefix of an enterprise's node ID (from GitHub's
// examples), which is here to be refused: the twin has no enterprises.
const enterpriseKind ids.Kind = "E"

// rulesetInput is what either mutation is sent, nil for a part left out. An
// explicit null is one left out, as the other mutations have it (R110).
type rulesetInput = model.UpdateRepositoryRulesetInput

// rulesetWrite is one mutation's work on a repository's ruleset: a ruleWrite,
// with the ruleset it changes, which is the zero one for a creation.
type rulesetWrite struct {
	ruleWrite
	was prproj.Ruleset
}

// rulesetSource is the repository a ruleset is to be made in, once the viewer
// may write its rulesets, in the order REST answers: the gate, the repository,
// who, archived, the plan.
func (r *Resolver) rulesetSource(ctx context.Context, mutation, id string) (rulesetWrite, error) {
	w := rulesetWrite{r: r, field: lowerFirst(mutation)}
	if err := r.writeGate(ctx); err != nil {
		return w, err
	}
	switch kind, _, err := ids.ParseNode(id); {
	case err != nil: // checkMutationRepo's to answer
	case kind == ids.Organization:
		if _, err := r.ownerOf(ctx, id); err != nil {
			return w, err
		}
		return w, w.refuse("with an organisation as its sourceId: the twin has no organisation's rulesets")
	case kind == enterpriseKind:
		return w, w.refuse("with an enterprise as its sourceId: the twin has no enterprise's rulesets")
	}
	var err error
	if w.repo, err = r.checkMutationRepo(ctx, mutation, id, orgdomain.Admin); err != nil {
		return w, err
	}
	return w, r.planHasRulesets(ctx, w.repo)
}

// rulesetToWrite is the ruleset an update or a deletion names, in the same
// order, and last whether it is there: NOT_FOUND for one that isn't.
func (r *Resolver) rulesetToWrite(ctx context.Context, mutation, id string) (rulesetWrite, error) {
	w := rulesetWrite{r: r, field: lowerFirst(mutation)}
	if err := r.writeGate(ctx); err != nil {
		return w, err
	}
	repoID, n, err := ids.ParseRulesetNode(id)
	if err != nil {
		return w, nodeMissing(id)
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	if w.repo, err = r.reader.RepoByID(ctx, viewerOf(ctx), repoID); err != nil {
		return w, fail(err, missing)
	}
	if err := r.mayWriteRepo(ctx, mutation, w.repo, id, orgdomain.Admin); err != nil {
		return w, err
	}
	if err := r.planHasRulesets(ctx, w.repo); err != nil {
		return w, err
	}
	var ok bool
	if w.was, ok, err = r.pulls.RulesetByID(ctx, viewerOf(ctx), repoID, n); err != nil {
		return w, fail(err, missing)
	}
	if !ok {
		return w, notFound("%s", missing)
	}
	return w, nil
}

// change reads an input as REST reads a body.
func (w rulesetWrite) change(ctx context.Context, in rulesetInput) (rulewrite.RulesetChange, error) {
	out := rulewrite.RulesetChange{Name: in.Name}
	if in.Target != nil {
		out.Target = new(prdomain.RulesetTarget(strings.ToLower(string(*in.Target))))
	}
	if in.Enforcement != nil {
		out.Enforcement = new(prdomain.Enforcement(strings.ToLower(string(*in.Enforcement))))
	}
	if c := in.Conditions; c != nil {
		if *c != (model.RepositoryRuleConditionsInput{RefName: c.RefName}) {
			return out, w.refuse("with a condition of an organisation's rulesets: a repository's has refName alone")
		}
		out.Conditions = &rulewrite.RefConditions{} // which the domain refuses without its refName (R1)
		if c.RefName != nil {
			out.Conditions.Include, out.Conditions.Exclude = c.RefName.Include, c.RefName.Exclude
		}
	}
	if in.BypassActors != nil {
		actors := make([]prdomain.BypassActor, len(in.BypassActors))
		for i, b := range in.BypassActors {
			var err error
			if actors[i], err = w.bypassActor(ctx, *b); err != nil {
				return out, err
			}
			actors[i].Mode = prdomain.BypassMode(strings.ToLower(string(b.BypassMode)))
		}
		out.Bypass = &actors
	}
	if in.Rules != nil {
		rules, err := w.rules(ctx, in.Rules)
		if err != nil {
			return out, err
		}
		out.Rules = &rules
	}
	return out, nil
}

// bypassActor is who a bypass actor is: the one input of its six that is given,
// where false gives nothing (R112).
func (w rulesetWrite) bypassActor(ctx context.Context, b model.RepositoryRulesetBypassActorInput) (prdomain.BypassActor, error) {
	var given []string
	for _, input := range []struct {
		name string
		on   bool
	}{
		{"actorId", b.ActorID != nil},
		{"repositoryRoleDatabaseId", b.RepositoryRoleDatabaseID != nil},
		{"organizationAdmin", isOn(b.OrganizationAdmin)},
		{"deployKey", isOn(b.DeployKey)},
		{"enterpriseOwner", isOn(b.EnterpriseOwner)},
		{"enterpriseRole", isOn(b.EnterpriseRole) || b.EnterpriseRoleDatabaseID != nil},
	} {
		if input.on {
			given = append(given, input.name)
		}
	}
	if len(given) != 1 {
		return prdomain.BypassActor{}, w.refuse("with a bypass actor that is %d of actorId, a role, organizationAdmin and deployKey, not one: %q (R112)", len(given), given)
	}
	switch {
	case b.ActorID != nil:
		return w.actor(ctx, *b.ActorID)
	case b.RepositoryRoleDatabaseID != nil:
		for _, r := range prdomain.RulesetRoles() {
			if r.ID == int64(*b.RepositoryRoleDatabaseID) {
				return prdomain.BypassActor{Role: r.Role}, nil
			}
		}
		return prdomain.BypassActor{}, w.refuse("with the role %d as a bypass actor, which the twin doesn't have (R5)", *b.RepositoryRoleDatabaseID)
	case isOn(b.OrganizationAdmin):
		return prdomain.BypassActor{OrgAdmins: true}, nil
	case isOn(b.DeployKey):
		return prdomain.BypassActor{DeployKeys: true}, nil
	}
	return prdomain.BypassActor{}, w.refuse("with %s: the twin has no enterprise", given[0])
}

// actor is the team, the App or the user a node ID names, and NOT_FOUND for one
// the viewer can't see. One that gets past the ruleset already is taken as it
// stands, whoever can see it.
func (w rulesetWrite) actor(ctx context.Context, id string) (prdomain.BypassActor, error) {
	var out prdomain.BypassActor
	kind, n, _ := ids.ParseNode(id) // no kind for one that isn't of this shape
	owner := w.repo.Owner.ID
	if k, org, team, err := ids.ParseRepoNode(id); err == nil && k == ids.Team {
		kind, owner, n = k, org, team
	}
	for i, had := range w.was.Says.Bypass {
		if n != 0 && w.was.BypassIDs[i] == n && bypassKind(had) == kind && owner == w.repo.Owner.ID {
			return had, nil
		}
	}
	switch kind { //nolint:exhaustive // any other names nobody
	case ids.Team:
		t, err := w.r.teamByNode(ctx, id)
		if err != nil {
			return out, err
		}
		if t.Org.ID != w.repo.Owner.ID {
			return out, w.refuse("naming a team of another organisation (R5)")
		}
		out.Team = t.Slug
	case ids.App:
		n, err := w.r.appOfNode(ctx, id)
		if err != nil {
			return out, err
		}
		a, err := w.r.reader.AppByID(ctx, n)
		if err != nil {
			return out, fmt.Errorf("twin: App %d: %w", n, err)
		}
		out.App = a.Slug
	default:
		var err error
		out.User, err = w.r.userOfNode(ctx, id)
		return out, err
	}
	return out, nil
}

// bypassKind is the kind of node a bypass actor is, "" for a role, the owners
// and deploy keys.
func bypassKind(b prdomain.BypassActor) ids.Kind {
	switch {
	case b.Team != "":
		return ids.Team
	case b.App != "":
		return ids.App
	case b.User != "":
		return ids.User
	}
	return ""
}

func (w rulesetWrite) rules(ctx context.Context, sent []*model.RepositoryRuleInput) (prdomain.RulesetRules, error) {
	list := make([]rulewrite.Rule, len(sent))
	for i, in := range sent {
		typ := strings.ToLower(string(in.Type))
		if in.ID != nil {
			if err := w.sameRule(*in.ID, typ); err != nil {
				return prdomain.RulesetRules{}, err
			}
		}
		var err error
		if list[i], err = w.rule(ctx, typ, in.Parameters); err != nil {
			return prdomain.RulesetRules{}, err
		}
	}
	out, err := rulewrite.Rules(list)
	if errors.Is(err, rulewrite.ErrRuleTwice) {
		return out, w.refuse("with %s (R12)", err)
	}
	if err != nil {
		return out, fmt.Errorf("twin: rules: %w", err)
	}
	return out, nil
}

// sameRule takes the ID of a rule that the ruleset has and keeps, which is by
// its type. What GitHub does with any other isn't known (R111).
func (w rulesetWrite) sameRule(id, typ string) error {
	n, err := ids.ParseInRuleset(id, ids.RepositoryRule)
	if err != nil {
		return nodeMissing(id)
	}
	if n.RepoID != w.was.RepoID || n.RulesetID != w.was.ID || n.Key != typ ||
		!slices.ContainsFunc(rulewrite.RuleList(w.was.Says.Rules), func(r rulewrite.Rule) bool { return r.Type == typ }) {
		return w.refuse("with a rule's id that isn't of the ruleset's own rule of the type %s (R111)", strings.ToUpper(typ))
	}
	return nil
}

func (w rulesetWrite) missingParameter(typ, parameter string) error {
	return w.refuse("with the rule %s without %s (R43)", strings.ToUpper(typ), parameter)
}

// rule is a rule with its parameters. One of a type the twin has no model of
// keeps its type alone, by which the domain refuses it.
func (w rulesetWrite) rule(ctx context.Context, typ string, sent *model.RuleParametersInput) (rulewrite.Rule, error) {
	out := rulewrite.Rule{Type: typ}
	var p model.RuleParametersInput
	if sent != nil {
		p = *sent
	}
	own := model.RuleParametersInput{} // what a rule of this type may be sent
	switch typ {
	case rulewrite.RulePullRequest:
		own.PullRequest = p.PullRequest
	case rulewrite.RuleChecks:
		own.RequiredStatusChecks = p.RequiredStatusChecks
	case rulewrite.RuleUpdate:
		own.Update = p.Update
	case rulewrite.RuleMergeQueue:
		own.MergeQueue = p.MergeQueue
	case rulewrite.RuleDeletion, rulewrite.RuleNonFastForward, rulewrite.RuleLinearHistory, rulewrite.RuleSignatures, rulewrite.RuleCreation:
	default:
		return out, nil
	}
	if p != own {
		return out, w.refuse("with the parameters of another type for the rule %s (R111)", strings.ToUpper(typ))
	}
	var err error
	switch typ {
	case rulewrite.RulePullRequest:
		if p.PullRequest == nil {
			return out, w.missingParameter(typ, "parameters.pullRequest")
		}
		out.PullRequest, err = w.pullRequestRule(ctx, *p.PullRequest)
	case rulewrite.RuleChecks:
		if p.RequiredStatusChecks == nil {
			return out, w.missingParameter(typ, "parameters.requiredStatusChecks")
		}
		out.Checks = ruleChecks(*p.RequiredStatusChecks)
	case rulewrite.RuleUpdate:
		out.Update = &prdomain.UpdateRule{}
		switch {
		case p.Update != nil:
			out.Update.FetchAndMerge = &p.Update.UpdateAllowsFetchAndMerge
		case sent != nil: // left out whole, they may be, as over REST
			err = w.missingParameter(typ, "parameters.update")
		}
	case rulewrite.RuleMergeQueue:
		out.MergeQueue, err = w.mergeQueueRule(p.MergeQueue)
	}
	return out, err
}

func (w rulesetWrite) mergeQueueRule(in *model.MergeQueueParametersInput) (*prdomain.MergeQueueRule, error) {
	if in == nil {
		return nil, w.missingParameter(rulewrite.RuleMergeQueue, "parameters.mergeQueue")
	}
	return &prdomain.MergeQueueRule{
		Method: gitmodel.MergeMethod(strings.ToLower(string(in.MergeMethod))), Grouping: prdomain.GroupingStrategy(in.GroupingStrategy),
		MaxBuild: in.MaxEntriesToBuild, MinMerge: in.MinEntriesToMerge, MinMergeWait: in.MinEntriesToMergeWaitMinutes,
		MaxMerge: in.MaxEntriesToMerge, CheckTimeout: in.CheckResponseTimeoutMinutes,
	}, nil
}

func (w rulesetWrite) pullRequestRule(ctx context.Context, in model.PullRequestParametersInput) (*prdomain.PullRequestRule, error) {
	if len(in.RequiredReviewers) > 0 { // an empty list asks for nobody (R44)
		return nil, w.refuse("with requiredReviewers: the twin has no reviewers by file pattern")
	}
	out := &prdomain.PullRequestRule{
		Reviews: prdomain.ReviewRule{
			Approvals: in.RequiredApprovingReviewCount, DismissStale: in.DismissStaleReviewsOnPush,
			CodeOwners: in.RequireCodeOwnerReview, LastPush: in.RequireLastPushApproval,
		},
		Conversations: in.RequiredReviewThreadResolution, ExtraApproval: in.RequireExtraApprovalForUnattributedChanges,
	}
	if in.AllowedMergeMethods != nil {
		out.Methods = make([]gitmodel.MergeMethod, len(in.AllowedMergeMethods))
	}
	for i, m := range in.AllowedMergeMethods {
		out.Methods[i] = gitmodel.MergeMethod(strings.ToLower(string(m)))
	}
	if in.DismissalRestriction == nil {
		return out, nil
	}
	var err error
	out.Reviews.Dismissers, err = w.dismissers(ctx, *in.DismissalRestriction)
	return out, err
}

// dismissers reads dismissalRestriction: nil when it is off, which is the same
// as leaving it out.
func (w rulesetWrite) dismissers(ctx context.Context, in model.DismissalRestrictionInput) (*prdomain.ActorList, error) {
	switch {
	case !in.Enabled && len(in.AllowedActors) > 0:
		return nil, w.refuse("with a dismissalRestriction's allowedActors when it isn't enabled (R45)")
	case !in.Enabled:
		return nil, nil //nolint:nilnil // no list and no error: no restriction
	}
	out := &prdomain.ActorList{}
	for _, id := range in.AllowedActors {
		a, err := rulesetWrite{ruleWrite: w.ruleWrite}.actor(ctx, id) // whoever gets past the ruleset is no excuse here
		switch {
		case err != nil:
			return nil, err
		case a.App != "":
			return nil, w.refuse("with an App among a ruleset's allowedActors, whose ID may be its installation's or its own (R42)")
		case a.Team != "":
			out.Teams = append(out.Teams, a.Team)
		default:
			out.Users = append(out.Users, a.User)
		}
	}
	return out, nil
}

// ruleChecks are the checks a rule requires. One without an integrationId is
// any source's, as REST's.
func ruleChecks(in model.RequiredStatusChecksParametersInput) *prdomain.RulesetChecks {
	out := &prdomain.RulesetChecks{Strict: in.StrictRequiredStatusChecksPolicy, NotOnCreate: in.DoNotEnforceOnCreate, Required: make([]prdomain.RequiredCheck, len(in.RequiredStatusChecks))}
	for i, c := range in.RequiredStatusChecks {
		out.Required[i].Context = c.Context
		if c.IntegrationID != nil {
			out.Required[i].AppID = new(int64(*c.IntegrationID))
		}
	}
	return out
}

// record appends a ruleset as it is to stand, once its rules could be shown,
// as REST does.
func (w rulesetWrite) record(ctx context.Context, mutation string, p eventlog.Payload, says prdomain.Ruleset) (eventlog.Event, error) {
	for _, rule := range rulewrite.RuleList(says.Rules) {
		if _, err := w.r.ruleParameters(ctx, w.repo, rule); err != nil {
			return eventlog.Event{}, err
		}
	}
	return w.r.commandEvent(ctx, "Mutation."+w.field, p, w.refusals(ctx, mutation, says))
}

// refusals answer the domain refusing a ruleset, in REST's words where it has
// them.
func (w rulesetWrite) refusals(ctx context.Context, mutation string, says prdomain.Ruleset) refusals {
	named := func(err error) error { return w.refuse("with this ruleset: %s", err) }
	return refusals{
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		cases: []refusalCase{
			{err: prdomain.ErrRulesetUnmodelled, detail: func(err error) error { return w.refuse("with %s", prdomain.RulesetCase(err)) }},
			{err: eventlog.ErrExists, answer: func() error { return unprocessable(rulewrite.MsgRulesetName) }},
			{err: prdomain.ErrTooManyRulesets, answer: func() error { return unprocessable(rulewrite.MsgTooManyRulesets) }},
			{err: prdomain.ErrQueueWildcard, answer: func() error { return unprocessable(rulewrite.MsgQueueWildcard) }},
			{err: prdomain.ErrQueueUnavailable, answer: func() error { return unprocessable(rulewrite.MsgQueueUnavailable) }},
			{err: prdomain.ErrBypassAppNotInstalled, detail: func(err error) error {
				slug, ok := rulewrite.BypassAppOf(err, says)
				if !ok {
					return named(err)
				}
				a, err := w.r.reader.AppBySlug(ctx, slug)
				if err != nil {
					return fmt.Errorf("twin: bypass actor: %w", err)
				}
				return unprocessable("%s", rulewrite.MsgBypassApp(a.Name))
			}},
			{err: eventlog.ErrReference, detail: named}, // an App that isn't there, of a required check
			{err: eventlog.ErrInvalid, detail: named},   // a value the documents rule out
		},
	}
}

// written reads a ruleset back after a write, for its payload.
func (w rulesetWrite) written(ctx context.Context, id int64) (*model.RepositoryRuleset, error) {
	rs, ok, err := w.r.pulls.RulesetByID(ctx, viewerOf(ctx), w.repo.ID, id)
	if err != nil {
		return nil, fmt.Errorf("twin: the ruleset just written: %w", err)
	}
	if !ok {
		return nil, fmt.Errorf("%w: the ruleset just written, %d, is gone", ErrUnexpected, id)
	}
	return rulesetModel(rs)
}

// CreateRepositoryRuleset makes a ruleset in a repository. An organisation or an
// enterprise as its source is refused by name.
func (m mutationResolver) CreateRepositoryRuleset(ctx context.Context, input model.CreateRepositoryRulesetInput) (*model.CreateRepositoryRulesetPayload, error) {
	const mutation = "CreateRepositoryRuleset"
	w, err := m.r.rulesetSource(ctx, mutation, input.SourceID)
	if err != nil {
		return nil, err
	}
	change, err := w.change(ctx, rulesetInput{
		Name: &input.Name, Target: input.Target, Enforcement: &input.Enforcement,
		Conditions: input.Conditions, Rules: input.Rules, BypassActors: input.BypassActors,
	})
	if err != nil {
		return nil, err
	}
	p := rulewrite.CreateRuleset(w.repo.FullName(), change)
	ev, err := w.record(ctx, mutation, p, p.Ruleset)
	if err != nil {
		return nil, err
	}
	out, err := w.written(ctx, ev.Seq)
	if err != nil {
		return nil, err
	}
	return &model.CreateRepositoryRulesetPayload{ClientMutationID: input.ClientMutationID, Ruleset: out}, nil
}

// UpdateRepositoryRuleset changes the parts it is sent, each whole, and keeps
// the rest (R15). One that leaves the ruleset as it is appends nothing.
func (m mutationResolver) UpdateRepositoryRuleset(ctx context.Context, input model.UpdateRepositoryRulesetInput) (*model.UpdateRepositoryRulesetPayload, error) {
	const mutation = "UpdateRepositoryRuleset"
	w, err := m.r.rulesetToWrite(ctx, mutation, input.RepositoryRulesetID)
	if err != nil {
		return nil, err
	}
	change, err := w.change(ctx, input)
	if err != nil {
		return nil, err
	}
	edit, err := rulewrite.EditRuleset(w.repo.FullName(), w.was, change)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	if edited, ok := edit.(prdomain.RepositoryRulesetEdited); ok {
		if _, err := w.record(ctx, mutation, edited, edited.Ruleset); err != nil {
			return nil, err
		}
	}
	out, err := w.written(ctx, w.was.ID)
	if err != nil {
		return nil, err
	}
	return &model.UpdateRepositoryRulesetPayload{ClientMutationID: input.ClientMutationID, Ruleset: out}, nil
}

// DeleteRepositoryRuleset removes a ruleset.
func (m mutationResolver) DeleteRepositoryRuleset(ctx context.Context, input model.DeleteRepositoryRulesetInput) (*model.DeleteRepositoryRulesetPayload, error) {
	const mutation = "DeleteRepositoryRuleset"
	w, err := m.r.rulesetToWrite(ctx, mutation, input.RepositoryRulesetID)
	if err != nil {
		return nil, err
	}
	p := prdomain.RepositoryRulesetDeleted{Repo: w.repo.FullName(), ID: w.was.ID}
	if err := m.r.command(ctx, "Mutation."+w.field, p, refusals{}); err != nil {
		return nil, err
	}
	return &model.DeleteRepositoryRulesetPayload{ClientMutationID: input.ClientMutationID}, nil
}
