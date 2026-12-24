package rest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's rulesets (card 227, docs/rulesets.md#reading-and-writing):
// who sees what, and one as every answer shows it. The writes are in
// service_ruleset_write.go. Nothing about rulesets is captured: all believed.

// rulesetRead says an operation reads rulesets. An App without
// administration:read is refused those by name (installationGate, R13).
func rulesetRead(op string) bool {
	return op == opReposListRulesets || op == opReposGetRuleset
}

// rulesetReader is a repository as someone who reads its rulesets sees it.
type rulesetReader struct {
	repo orgproj.Repo
	// writes says they may write a ruleset too, so they see who gets past one
	// and the disabled ones.
	writes bool
}

// readsRulesets finds the repository for a read, or answers why it can't:
// anyone who can read it may ask, if its plan has rulesets.
func (s *service) readsRulesets(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (rulesetReader, error) {
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return rulesetReader{}, err
	}
	if err := s.planHasRulesets(ctx, x, r); err != nil {
		return rulesetReader{}, err
	}
	out := rulesetReader{repo: r}
	g := x.cred.Installation
	switch {
	case g == nil:
		lacks := func() error { return ErrProblem } // no answer: the read goes on without
		out.writes = r.Permission.AtLeast(orgdomain.Admin) && x.requireScope(lacks, repoScopes(r)...) == nil
	case auth.Permissions{{"administration": string(orgdomain.Write)}}.Permits(g.Permissions):
		if out.writes, err = s.reader.GrantCovers(ctx, g, r); err != nil {
			return rulesetReader{}, fmt.Errorf("the token's reach: %w", err)
		}
	}
	return out, nil
}

// planHasRulesets is planProtects, naming a ruleset where it refuses by name.
func (s *service) planHasRulesets(ctx context.Context, x *exchange, r orgproj.Repo) error {
	return s.planAllows(ctx, x, r, prdomain.RulesetCase)
}

// disabledHidden refuses by name a read that turns on a disabled ruleset, for
// someone who can't write one: whether they see it isn't known (R14).
func (x *exchange) disabledHidden(who rulesetReader, all ...prproj.Ruleset) error {
	if !who.writes && slices.ContainsFunc(all, func(rs prproj.Ruleset) bool { return rs.Says.Enforcement != prdomain.EnforcementActive }) {
		return x.notImplemented("whether someone who can't write a disabled ruleset sees it (R14)")
	}
	return nil
}

// ReposGetRepoRulesets is GET /repos/{owner}/{repo}/rulesets, by ID, each
// without its rules, its conditions and who gets past it. includes_parents
// changes nothing: the twin has no organisation's rulesets.
func (s *service) ReposGetRepoRulesets(ctx context.Context, params oas.ReposGetRepoRulesetsParams) (oas.ReposGetRepoRulesetsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	who, err := s.readsRulesets(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	all, err := s.pulls.Rulesets(ctx, v, who.repo.ID)
	if err != nil {
		return nil, fmt.Errorf("rulesets: %w", err)
	}
	if all, err = x.ofTargets(all, params.Targets.Value); err != nil {
		return nil, err
	}
	if err := x.disabledHidden(who, all...); err != nil {
		return nil, err
	}
	page, err := paged(x, all, params.PerPage.Value, params.Page.Value, fmt.Sprintf("/repositories/%d/rulesets", who.repo.ID))
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, len(page))
	for i, rs := range page {
		objs[i] = x.rulesetItem(who.repo, rs)
	}
	return nil, x.writeJSONText(objs)
}

// ofTargets keeps the rulesets of the targets asked for, a comma-separated
// list, all when it is empty. A word that is no target is refused by name.
func (x *exchange) ofTargets(all []prproj.Ruleset, targets string) ([]prproj.Ruleset, error) {
	if targets == "" {
		return all, nil
	}
	var asked []prdomain.RulesetTarget
	for word := range strings.SplitSeq(targets, ",") {
		t := prdomain.RulesetTarget(strings.TrimSpace(word))
		if !slices.Contains([]prdomain.RulesetTarget{prdomain.TargetBranch, prdomain.TargetTag, prdomain.TargetPush, prdomain.TargetRepository}, t) {
			return nil, x.notImplemented(fmt.Sprintf("GitHub's answer to rulesets of the target %q", word))
		}
		asked = append(asked, t)
	}
	return slices.DeleteFunc(all, func(rs prproj.Ruleset) bool { return !slices.Contains(asked, rs.Says.Target) }), nil
}

// ReposGetRepoRuleset is GET /repos/{owner}/{repo}/rulesets/{ruleset_id}: all of
// it, who gets past it only for someone who may write it, and how the one asking
// gets past.
func (s *service) ReposGetRepoRuleset(ctx context.Context, params oas.ReposGetRepoRulesetParams) (oas.ReposGetRepoRulesetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	who, err := s.readsRulesets(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rs, err := s.rulesetByID(ctx, x, v, who.repo, params.RulesetID)
	if err != nil {
		return nil, err
	}
	if err := x.disabledHidden(who, rs); err != nil {
		return nil, err
	}
	mode, err := s.pulls.RulesetBypass(ctx, v, who.repo, rs)
	if errors.Is(err, prdomain.ErrRulesetUnmodelled) {
		return nil, x.unmodelledRuleset(err)
	}
	if err != nil {
		return nil, fmt.Errorf("ruleset bypass: %w", err)
	}
	o, err := s.rulesetObj(ctx, x, v, who.repo, rs, rulesetShown{bypassActors: who.writes, canBypass: canBypass(mode)})
	return nil, x.writeObj(o, err)
}

// rulesetByID is a repository's ruleset, or the 404.
func (s *service) rulesetByID(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, id int) (prproj.Ruleset, error) {
	rs, ok, err := s.pulls.RulesetByID(ctx, v, r.ID, int64(id))
	if err != nil {
		return prproj.Ruleset{}, fmt.Errorf("ruleset: %w", err)
	}
	if !ok {
		return prproj.Ruleset{}, x.notFound()
	}
	return rs, nil
}

// unmodelledRuleset is the named 501 of what the domain refuses about a ruleset.
func (x *exchange) unmodelledRuleset(err error) error {
	return x.notImplemented(prdomain.RulesetCase(err))
}

// canBypass is a mode as current_user_can_bypass has it.
func canBypass(m prdomain.BypassMode) string {
	switch m {
	case prdomain.BypassPullRequest:
		return "pull_requests_only"
	case prdomain.BypassAlways, prdomain.BypassExempt:
		return string(m)
	}
	return "never"
}

// rulesetItem is a ruleset as the list has it: what the description's example
// has, and its target.
func (x *exchange) rulesetItem(r orgproj.Repo, rs prproj.Ruleset) *obj {
	return x.rulesetTail(x.rulesetHead(r, rs), r, rs)
}

func (x *exchange) rulesetHead(r orgproj.Repo, rs prproj.Ruleset) *obj {
	return newObj().set("id", rs.ID).set(fieldName, rs.Says.Name).set(keyTarget, rs.Says.Target).
		set("source_type", rulesetSourceRepo).set("source", r.FullName()).set(keyEnforcement, rs.Says.Enforcement)
}

func (x *exchange) rulesetTail(o *obj, r orgproj.Repo, rs prproj.Ruleset) *obj {
	href := func(url string) *obj { return newObj().set("href", url) }
	return o.set("node_id", ids.NodeRuleset(rs.RepoID, rs.ID)).
		set("_links", newObj().
			set("self", href(fmt.Sprintf("%s/rulesets/%d", x.repoAPI(r.FullName()), rs.ID))).
			set("html", href(fmt.Sprintf("%s%s/rules/%d", webURL, r.FullName(), rs.ID)))).
		set("created_at", timestamp(rs.CreatedAt)).set("updated_at", timestamp(rs.UpdatedAt))
}

// rulesetShown is what of a ruleset depends on who asks, and where.
type rulesetShown struct {
	bypassActors bool
	// canBypass is current_user_can_bypass, "" to leave it out.
	canBypass string
}

// rulesetObj is a whole ruleset, the one function that shows one. The key order
// is the description's.
func (s *service) rulesetObj(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, rs prproj.Ruleset, show rulesetShown) (*obj, error) {
	o, err := x.rulesetBody(r, rs, show, s.dismissersNamed(ctx, x, v, r))
	if err != nil {
		return nil, err
	}
	return x.rulesetTail(o, r, rs), nil
}

// rulesetBody is a ruleset but for its node ID, its links and its times, which a
// version of one hasn't.
func (x *exchange) rulesetBody(r orgproj.Repo, rs prproj.Ruleset, show rulesetShown, dismissers dismissersOf) (*obj, error) {
	o := x.rulesetHead(r, rs)
	if show.bypassActors {
		actors := make([]*obj, len(rs.Says.Bypass))
		for i, b := range rs.Says.Bypass {
			actors[i] = bypassActorObj(b, rs.BypassIDs[i])
		}
		o.set(keyBypassActors, actors)
	}
	o.setIf(show.canBypass != "", "current_user_can_bypass", show.canBypass)
	rules, err := rulesShown(rs.Says.Rules, dismissers)
	if err != nil {
		return nil, err
	}
	return o.set(keyConditions, newObj().set("ref_name", newObj().
		set("include", append([]string{}, rs.Says.Include...)).set("exclude", append([]string{}, rs.Says.Exclude...)))).
		set(keyRules, rules), nil
}

// The keys of a ruleset that both a body and an answer have, beside its name.
const (
	keyTarget        = "target"
	keyEnforcement   = "enforcement"
	keyBypassActors  = "bypass_actors"
	keyConditions    = "conditions"
	keyRules         = "rules"
	keyParameters    = "parameters"
	fieldType        = "type"
	fieldMergeMethod = "merge_method"
)

// rulesetSourceRepo is the kind of source a repository's ruleset has.
const rulesetSourceRepo = "Repository"

// The types of a bypass actor, and of someone who may dismiss reviews.
const (
	actorRole         = "RepositoryRole"
	actorOrgAdmin     = "OrganizationAdmin"
	actorTeam         = "Team"
	actorApp          = "Integration"
	actorUser         = "User"
	actorDeployKey    = "DeployKey"
	actorInstallation = "IntegrationInstallation"
)

// bypassActorType is a bypass actor's actor_type.
func bypassActorType(b prdomain.BypassActor) string {
	switch {
	case b.Role != "":
		return actorRole
	case b.Team != "":
		return actorTeam
	case b.App != "":
		return actorApp
	case b.User != "":
		return actorUser
	case b.DeployKeys:
		return actorDeployKey
	}
	return actorOrgAdmin
}

// bypassActorObj is a bypass actor. id is its database ID, 0 for a role, whose
// ID is GitHub's, and for the organisation's owners and deploy keys, which are
// no one: their actor_id is left out, as what it reads back as isn't known (R41).
func bypassActorObj(b prdomain.BypassActor, id int64) *obj {
	for _, r := range prdomain.RulesetRoles() {
		if b.Role == r.Role {
			id = r.ID
		}
	}
	return newObj().setIf(id != 0, "actor_id", id).set("actor_type", bypassActorType(b)).set("bypass_mode", b.Mode)
}

// ruleObjs are a ruleset's rules. An optional parameter that wasn't sent is left
// out (R16), and what can't be shown is refused by name.
func (s *service) ruleObjs(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, rules prdomain.RulesetRules) ([]*obj, error) {
	return rulesShown(rules, s.dismissersNamed(ctx, x, v, repo))
}

// dismissersOf shows who may dismiss reviews: by name now, or by the IDs that a
// version has.
type dismissersOf func(prdomain.ActorList) ([]*obj, error)

func (s *service) dismissersNamed(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo) dismissersOf {
	return func(l prdomain.ActorList) ([]*obj, error) { return s.dismissersObjs(ctx, x, v, repo, l) }
}

func rulesShown(rules prdomain.RulesetRules, dismissers dismissersOf) ([]*obj, error) {
	list := rulewrite.RuleList(rules)
	out := make([]*obj, len(list))
	for i, r := range list {
		out[i] = newObj().set(fieldType, r.Type)
		switch r.Type {
		case rulewrite.RulePullRequest:
			parameters, err := pullRequestParameters(*r.PullRequest, dismissers)
			if err != nil {
				return nil, err
			}
			out[i].set(keyParameters, parameters)
		case rulewrite.RuleChecks:
			out[i].set(keyParameters, checksParameters(*r.Checks))
		case rulewrite.RuleUpdate:
			if allows := r.Update.FetchAndMerge; allows != nil {
				out[i].set(keyParameters, newObj().set("update_allows_fetch_and_merge", *allows))
			}
		case rulewrite.RuleMergeQueue:
			out[i].set(keyParameters, queueParameters(*r.MergeQueue))
		}
	}
	return out, nil
}

func queueParameters(q prdomain.MergeQueueRule) *obj {
	return newObj().set("check_response_timeout_minutes", q.CheckTimeout).
		set("grouping_strategy", q.Grouping).
		set("max_entries_to_build", q.MaxBuild).
		set("max_entries_to_merge", q.MaxMerge).
		set(fieldMergeMethod, strings.ToUpper(string(q.Method))).
		set("min_entries_to_merge", q.MinMerge).
		set("min_entries_to_merge_wait_minutes", q.MinMergeWait)
}

func checksParameters(c prdomain.RulesetChecks) *obj {
	checks := make([]*obj, len(c.Required))
	for i, r := range c.Required {
		checks[i] = newObj().set("context", r.Context)
		if r.AppID != nil {
			checks[i].set("integration_id", *r.AppID)
		}
	}
	return newObj().setIf(c.NotOnCreate != nil, "do_not_enforce_on_create", c.NotOnCreate).
		set("required_status_checks", checks).set("strict_required_status_checks_policy", c.Strict)
}

func pullRequestParameters(p prdomain.PullRequestRule, dismissers dismissersOf) (*obj, error) {
	o := newObj().setIf(p.Methods != nil, "allowed_merge_methods", p.Methods).set("dismiss_stale_reviews_on_push", p.Reviews.DismissStale)
	if p.Reviews.Dismissers != nil {
		allowed, err := dismissers(*p.Reviews.Dismissers)
		if err != nil {
			return nil, err
		}
		o.set("dismissal_restriction", newObj().set("allowed_actors", allowed).set("enabled", true))
	}
	return o.set("require_code_owner_review", p.Reviews.CodeOwners).
		setIf(p.ExtraApproval != nil, "require_extra_approval_for_unattributed_changes", p.ExtraApproval).
		set("require_last_push_approval", p.Reviews.LastPush).
		set(fieldApprovals, p.Reviews.Approvals).
		set("required_review_thread_resolution", p.Conversations), nil
}

// dismissersObjs are who may dismiss reviews. An App is refused by name (R42),
// and so is a team the viewer can't see.
func (s *service) dismissersObjs(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, l prdomain.ActorList) ([]*obj, error) {
	out := []*obj{}
	add := func(id int64, kind string) { out = append(out, newObj().set("id", id).set(fieldType, kind)) }
	hidden := func(kind, name string, err error) error {
		if errors.Is(err, orgproj.ErrNotFound) {
			return x.notImplemented(fmt.Sprintf("a ruleset that names a %s the viewer can't see, %q", kind, name))
		}
		return fmt.Errorf("%s %q of a ruleset: %w", kind, name, err)
	}
	for _, login := range l.Users {
		u, err := s.reader.User(ctx, login)
		if err != nil {
			return nil, hidden("user", login, err)
		}
		add(u.ID, actorUser)
	}
	for _, slug := range l.Teams {
		t, err := s.reader.Team(ctx, v, repo.Owner.Login, slug)
		if err != nil {
			return nil, hidden("team", slug, err)
		}
		add(t.ID, actorTeam)
	}
	if len(l.Apps) > 0 {
		return nil, x.dismisserApp()
	}
	return out, nil
}

// dismisserApp refuses by name an App among who may dismiss reviews: whether
// its id is the installation's or the App's isn't known (R42).
func (x *exchange) dismisserApp() error {
	return x.notImplemented("an App among a ruleset's allowed_actors, whose id may be its installation's or its own (R42)")
}
