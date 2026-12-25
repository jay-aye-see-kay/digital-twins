package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Branch protection's reads (card 167,
// docs/domain-branch-protection.md#reading-and-writing-rules): the rule a
// branch gets, whole and by part. The writes are in
// service_protection_write.go. Every operation starts with s.protected, which
// answers who may ask and every case that isn't a rule, and shows a rule with
// protectionObj or the function of its part.
//
// Only the bodies of an admin's PUT, PATCH and DELETE on a public repository
// are captured (merge-gate, merge-ok, review-decision, git-rest). The rest is
// believed, and the words marked W are the twin's guess (B1).

const (
	msgBranchNotProtected = "Branch not protected" // W
	// W: GitHub's description lists the 403, not its words.
	msgProtectionPlan = "Upgrade to GitHub Pro or make this repository public to enable this feature."
	msgReviewsOff     = "Required pull request reviews not enabled" // W
)

// protected is a branch as the protection operations find it: its repository,
// and the rule it gets.
type protected struct {
	repo   orgproj.Repo
	branch string
	// on is whether it gets a rule: rule is zero without.
	on   bool
	rule prproj.Protection
}

// own says the rule is the branch's own, not a wildcard that matches it.
func (p protected) own() bool { return p.on && p.rule.Pattern == p.branch }

// protected finds a branch for a protection operation, or answers why it
// can't: a repository the viewer can't see, a viewer who isn't an admin, a
// repository whose plan has no protected branches, a branch that isn't there.
// A write passes s.writeGate first, and is refused on an archived repository.
func (s *service) protected(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string, write bool) (protected, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return protected{}, err
	}
	if err := s.administers(ctx, x, r, write); err != nil {
		return protected{}, err
	}
	if write && r.Archived {
		return protected{}, x.fail(http.StatusForbidden, msgArchived)
	}
	if err := s.planProtects(ctx, x, r); err != nil {
		return protected{}, err
	}
	b, err := s.branches(ctx, x, v, r)
	if err != nil {
		return protected{}, err
	}
	if _, ok := b.Store.Tip(branch); !ok {
		return protected{}, x.fail(http.StatusNotFound, msgBranchNotFound)
	}
	p := protected{repo: r, branch: branch}
	if p.rule, p.on, err = s.pulls.Protection(ctx, v, r.ID, branch); err != nil {
		return protected{}, fmt.Errorf("branch %s protection: %w", branch, err)
	}
	return p, nil
}

// mustHaveRule is protected for an operation that needs a rule there.
func (s *service) mustHaveRule(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, branch string, write bool) (protected, error) {
	p, err := s.protected(ctx, x, v, owner, repo, branch, write)
	if err != nil {
		return protected{}, err
	}
	if !p.on {
		return protected{}, x.fail(http.StatusNotFound, msgBranchNotProtected)
	}
	return p, nil
}

// covers answers an App's installation whose grant doesn't cover the
// repository: the 404 for a private one, the integration 403 for one it can
// see. It is administers for an App, and all of a repository's webhooks ask
// of one (a person's scope there is the operation's own check).
func (s *service) covers(ctx context.Context, x *exchange, r orgproj.Repo, g *orgproj.Grant) error {
	covers, err := s.reader.GrantCovers(ctx, g, r)
	switch {
	case err != nil:
		return fmt.Errorf("the token's reach: %w", err)
	case covers:
		return nil
	case r.Private():
		return x.notFound()
	}
	return x.bot()
}

// administers answers a viewer who sees the repository but may not ask about
// its protection. A person needs admin. An App needs the operation's
// administration permission, which installationGate has checked, on a
// repository its installation covers (docs/app-writers.md#three-separate-questions).
func (s *service) administers(ctx context.Context, x *exchange, r orgproj.Repo, write bool) error {
	if g := x.cred.Installation; g != nil {
		return s.covers(ctx, x, r, g)
	}
	if !r.Permission.AtLeast(orgdomain.Admin) {
		if write {
			return x.fail(http.StatusForbidden, msgMergeNeedsAdmin) // B20
		}
		return x.notFound()
	}
	return x.requireScope(x.notFound, repoScopes(r)...)
}

// planProtects answers for a private repository whose plan has no protected
// branches, by the domain's own rule (prdomain.CheckPlan).
func (s *service) planProtects(ctx context.Context, x *exchange, r orgproj.Repo) error {
	return s.planAllows(ctx, x, r, prdomain.ProtectionCase)
}

// planAllows is planProtects, for a rule or a ruleset, which the same plans have:
// named words what is refused by name.
func (s *service) planAllows(ctx context.Context, x *exchange, r orgproj.Repo, named func(error) string) error {
	info := orgdomain.RepoInfo{FullName: r.FullName(), OwnerIsOrg: r.Owner.Kind == orgproj.KindOrganization, Private: r.Private()}
	if info.Private && info.OwnerIsOrg {
		var err error
		if info.Plan, err = s.reader.OrgPlanName(ctx, r.Owner.Login); err != nil {
			return fmt.Errorf("plan: %w", err)
		}
	}
	err := prdomain.CheckPlan(info)
	switch {
	case errors.Is(err, prdomain.ErrProtectionPlan):
		return x.fail(http.StatusForbidden, msgProtectionPlan)
	case errors.Is(err, prdomain.ErrProtectionUnmodelled):
		return x.notImplemented(named(err))
	case err != nil:
		return fmt.Errorf("plan: %w", err)
	}
	return nil
}

// unmodelledProtection is the named 501 of what the domain refuses about a
// rule: err's own words, from what it names on.
func (x *exchange) unmodelledProtection(err error) error {
	return x.notImplemented(prdomain.ProtectionCase(err))
}

// protectedChange are the answers to a change of a branch that its rule
// refuses, in GitHub's words after prefix (captured: git-rest 255 to 259),
// and to one GitHub's answer to isn't known: a branch it may not make is one
// (B15, and R50 for a contents write a ruleset refuses). A ruleset's words are
// its own, with none of the prefix (docs/rulesets.md#the-words, believed).
func (x *exchange) protectedChange(status int, prefix string) []refusalCase {
	return []refusalCase{
		{err: prdomain.ErrBranchProtected, detail: func(err error) error {
			switch {
			case prdomain.CreationRefused(err):
				return x.notImplemented("GitHub's answer to making a branch its rule refuses (" + prdomain.ProtectionWords(err) + ")")
			case prdomain.RulesetRefused(err):
				return x.fail(status, prdomain.RulesetWords(err))
			}
			return x.failDocs(status, prefix+prdomain.ProtectionWords(err), docsProtectedBranches)
		}},
		{err: prdomain.ErrProtectionUnmodelled, detail: x.unmodelledProtection},
	}
}

// protectedMerge are the same for a merge of branches or a branch renamed, whose
// refusal no document gives the status of (B15): named, with what the rule holds it for.
func (x *exchange) protectedMerge(what string) []refusalCase {
	return []refusalCase{
		{err: prdomain.ErrBranchProtected, detail: func(err error) error {
			return x.notImplemented("GitHub's answer to " + what + " its rule refuses (" + prdomain.ProtectionWords(err) + ")")
		}},
		{err: prdomain.ErrProtectionUnmodelled, detail: x.unmodelledProtection},
	}
}

// protectedCreation are the same for a branch made as a ref: what a rule
// refuses is named, and a ruleset has an answer, which names nothing
// (docs/rulesets.md#the-words, believed).
func (x *exchange) protectedCreation(byRuleset func() error) []refusalCase {
	named := x.protectedMerge("making a branch")
	return append([]refusalCase{{err: prdomain.ErrBranchProtected, detail: func(err error) error {
		if prdomain.RulesetRefused(err) {
			return byRuleset()
		}
		return named[0].detail(err)
	}}}, named[1:]...)
}

// protectionURL is where a branch's protection is read; its parts are under it.
func (x *exchange) protectionURL(p protected) string {
	return x.repoAPI(p.repo.FullName()) + "/branches/" + p.branch + "/protection"
}

// protectionObj is a rule as GET and PUT show it, the one function that says
// so. The key order is captured (merge-gate 002, git-rest 252), with the
// parts no recording has where the description's PUT example has them. Every
// switch is there, on or off; a part that is off isn't.
func (s *service) protectionObj(ctx context.Context, x *exchange, v auth.Viewer, p protected) (*obj, error) {
	r, url := p.rule.Rule, x.protectionURL(p)
	o := newObj().set("url", url)
	if r.Checks != nil {
		o.set("required_status_checks", requiredChecksObj(url, *r.Checks))
	}
	if r.Pushers != nil {
		part, err := s.restrictionsObj(ctx, x, v, p)
		if err != nil {
			return nil, err
		}
		o.set(restrictionsPart, part)
	}
	if r.Reviews != nil {
		part, err := s.reviewsObj(ctx, x, v, p)
		if err != nil {
			return nil, err
		}
		o.set("required_pull_request_reviews", part)
	}
	enabled := func(on bool) *obj { return newObj().set("enabled", on) }
	return o.
		set("required_signatures", linkedSwitch(url, signaturesPart, r.Signatures)).
		set("enforce_admins", linkedSwitch(url, adminsPart, r.EnforceAdmins)).
		set("required_linear_history", enabled(r.LinearHistory)).
		set("allow_force_pushes", enabled(r.ForcePushes)).
		set("allow_deletions", enabled(r.Deletions)).
		set("block_creations", enabled(r.BlockCreations)).
		set("required_conversation_resolution", enabled(r.Conversations)).
		set("lock_branch", enabled(r.Lock)).
		set("allow_fork_syncing", enabled(r.ForkSyncing)), nil
}

// The switches that have operations of their own, as their path and the key in
// the whole rule name them.
const (
	signaturesPart = "required_signatures"
	adminsPart     = "enforce_admins"
)

// linkedSwitch is one of them: its URL, under the protection's, and whether
// it is on.
func linkedSwitch(protection, part string, on bool) *obj {
	return newObj().set("url", protection+"/"+part).set("enabled", on)
}

// reviewsObj is a rule's review part, as its own operations answer it and
// inside the whole (captured: merge-gate 002, review-decision 072). No capture
// has a list of who may dismiss or bypass: each is where the description has
// it.
func (s *service) reviewsObj(ctx context.Context, x *exchange, v auth.Viewer, p protected) (*obj, error) {
	r := *p.rule.Rule.Reviews
	o := newObj().set("url", x.protectionURL(p)+"/required_pull_request_reviews")
	if r.Dismissers != nil {
		who, err := s.dismissalObj(ctx, x, v, p, *r.Dismissers)
		if err != nil {
			return nil, err
		}
		o.set("dismissal_restrictions", who)
	}
	if r.Bypassers != nil {
		who, err := s.actorsObj(ctx, x, v, p.repo, *r.Bypassers)
		if err != nil {
			return nil, err
		}
		o.set("bypass_pull_request_allowances", who)
	}
	return o.
		set("dismiss_stale_reviews", r.DismissStale).
		set("require_code_owner_reviews", r.CodeOwners).
		set("require_last_push_approval", r.LastPush).
		set(fieldApprovals, r.Approvals), nil
}

// dismissalObj is the review part's list of who may dismiss a review: its
// URLs, one for users and one for teams (D: the description's example, which
// has none for Apps, and its schema), then the lists.
func (s *service) dismissalObj(ctx context.Context, x *exchange, v auth.Viewer, p protected, l prdomain.ActorList) (*obj, error) {
	who, err := s.actorsObj(ctx, x, v, p.repo, l)
	if err != nil {
		return nil, err
	}
	url := x.protectionURL(p) + "/dismissal_restrictions"
	o := newObj().set("url", url).set("users_url", url+"/users").set("teams_url", url+"/teams")
	for _, kind := range who.keys {
		o.set(kind, who.vals[kind])
	}
	return o, nil
}

// actorsObj is one of a rule's actor lists, each kind in the order it was
// given. One the viewer can't see is refused by name, since leaving it out
// would show another rule: a secret team, to an admin of the repository who
// isn't in it, and any team to an App without members:read.
func (s *service) actorsObj(ctx context.Context, x *exchange, v auth.Viewer, repo orgproj.Repo, l prdomain.ActorList) (*obj, error) {
	users, teams, apps := make([]*obj, len(l.Users)), make([]*obj, len(l.Teams)), make([]*obj, len(l.Apps))
	for i, login := range l.Users {
		u, err := s.reader.User(ctx, login)
		if err != nil {
			return nil, hiddenActor(x, "user", login, err)
		}
		users[i] = x.simpleUser(u.Actor)
	}
	for i, slug := range l.Teams {
		t, err := s.reader.Team(ctx, v, repo.Owner.Login, slug)
		if err != nil {
			return nil, hiddenActor(x, "team", slug, err)
		}
		if teams[i], err = s.teamInList(ctx, x, v, t); err != nil {
			return nil, err
		}
	}
	for i, slug := range l.Apps {
		a, err := s.reader.AppBySlug(ctx, slug)
		if err != nil {
			return nil, hiddenActor(x, "App", slug, err)
		}
		if apps[i], err = s.appObj(x, a, nil); err != nil {
			return nil, err
		}
	}
	return newObj().set("users", users).set("teams", teams).set("apps", apps), nil
}

// requiredChecksObj is a rule's status checks part: the contexts by name, and
// each with the App that must report it, null for any source. GET's schema
// also has an enforcement_level, which the description's PUT hasn't and no
// recording shows, so it is left out.
func requiredChecksObj(url string, c prdomain.ChecksRule) *obj {
	contexts, checks := make([]string, len(c.Required)), make([]*obj, len(c.Required))
	for i, r := range c.Required {
		contexts[i], checks[i] = r.Context, newObj().set("context", r.Context).set("app_id", r.AppID)
	}
	url += "/required_status_checks"
	return newObj().set("url", url).set("strict", c.Strict).set("contexts", contexts).
		set("contexts_url", url+"/contexts").set("checks", checks)
}

// writeObj answers with o past the encoder, whose key order is the
// description's (docs/rest-codegen.md#bodies-written-past-the-encoder). err
// is what building o failed with, if it did.
func (x *exchange) writeObj(o *obj, err error) error {
	if err != nil {
		return err
	}
	return x.writeJSONText(o)
}

// writeJSONText is writeObj for any value: a list of objects.
func (x *exchange) writeJSONText(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	x.text = &textBody{contentType: jsonContentType, body: string(raw)}
	return errTextBody
}

// ReposGetBranchProtection is GET
// /repos/{owner}/{repo}/branches/{branch}/protection: the rule the branch
// gets, a wildcard's too, with the branch's URLs (B23).
func (s *service) ReposGetBranchProtection(ctx context.Context, params oas.ReposGetBranchProtectionParams) (oas.ReposGetBranchProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.mustHaveRule(ctx, x, v, params.Owner, params.Repo, params.Branch, false)
	if err != nil {
		return nil, err
	}
	return nil, x.writeObj(s.protectionObj(ctx, x, v, p))
}

// ReposGetPullRequestReviewProtection is GET
// …/protection/required_pull_request_reviews: the rule's review part, or a
// 404 that names it when it is off.
func (s *service) ReposGetPullRequestReviewProtection(ctx context.Context, params oas.ReposGetPullRequestReviewProtectionParams) (jx.Raw, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.mustHaveRule(ctx, x, v, params.Owner, params.Repo, params.Branch, false)
	if err != nil {
		return nil, err
	}
	if p.rule.Rule.Reviews == nil {
		return nil, x.fail(http.StatusNotFound, msgReviewsOff)
	}
	return nil, x.writeObj(s.reviewsObj(ctx, x, v, p))
}

// ReposGetAdminBranchProtection is GET …/protection/enforce_admins: whether
// the rule includes admins, on or off.
func (s *service) ReposGetAdminBranchProtection(ctx context.Context, params oas.ReposGetAdminBranchProtectionParams) (*oas.ProtectedBranchAdminEnforced, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.mustHaveRule(ctx, x, v, params.Owner, params.Repo, params.Branch, false)
	if err != nil {
		return nil, err
	}
	return nil, x.writeObj(linkedSwitch(x.protectionURL(p), adminsPart, p.rule.Rule.EnforceAdmins), nil)
}

// ReposGetCommitSignatureProtection is GET …/protection/required_signatures:
// whether the rule asks for signed commits, on or off.
func (s *service) ReposGetCommitSignatureProtection(ctx context.Context, params oas.ReposGetCommitSignatureProtectionParams) (oas.ReposGetCommitSignatureProtectionRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	p, err := s.mustHaveRule(ctx, x, v, params.Owner, params.Repo, params.Branch, false)
	if err != nil {
		return nil, err
	}
	return nil, x.writeObj(linkedSwitch(x.protectionURL(p), signaturesPart, p.rule.Rule.Signatures), nil)
}
