package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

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

// administers answers a viewer who sees the repository but may not ask about
// its protection. A person needs admin. An App needs the operation's
// administration permission, which installationGate has checked, on a
// repository its installation covers (docs/app-writers.md#three-separate-questions).
func (s *service) administers(ctx context.Context, x *exchange, r orgproj.Repo, write bool) error {
	if g := x.cred.Installation; g != nil {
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
		return x.unmodelledProtection(err)
	case err != nil:
		return fmt.Errorf("plan: %w", err)
	}
	return nil
}

// unmodelledProtection is the named 501 of what the domain refuses about a
// rule: err's own words, from what it names on.
func (x *exchange) unmodelledProtection(err error) error {
	what := err.Error()
	if _, named, ok := strings.Cut(what, prdomain.ErrProtectionUnmodelled.Error()+": "); ok {
		what = named
	}
	return x.notImplemented("branch protection: " + what)
}

// protectionURL is where a branch's protection is read; its parts are under it.
func (x *exchange) protectionURL(p protected) string {
	return x.repoAPI(p.repo.FullName()) + "/branches/" + p.branch + "/protection"
}

// protectionObj is a rule as GET and PUT show it, the one function that says
// so. The key order is captured (merge-gate 002, git-rest 252), with the
// parts no recording has where the description's PUT example has them. Every
// switch is there, on or off; a part that is off isn't.
func (x *exchange) protectionObj(p protected) (*obj, error) {
	r, url := p.rule.Rule, x.protectionURL(p)
	if r.Pushers != nil {
		return nil, x.unshown(prdomain.ListPushers)
	}
	o := newObj().set("url", url)
	if r.Checks != nil {
		o.set("required_status_checks", requiredChecksObj(url, *r.Checks))
	}
	if r.Reviews != nil {
		part, err := x.reviewsObj(p)
		if err != nil {
			return nil, err
		}
		o.set("required_pull_request_reviews", part)
	}
	enabled := func(on bool) *obj { return newObj().set("enabled", on) }
	linked := func(part string, on bool) *obj { return newObj().set("url", url+"/"+part).set("enabled", on) }
	return o.
		set("required_signatures", linked("required_signatures", r.Signatures)).
		set("enforce_admins", linked("enforce_admins", r.EnforceAdmins)).
		set("required_linear_history", enabled(r.LinearHistory)).
		set("allow_force_pushes", enabled(r.ForcePushes)).
		set("allow_deletions", enabled(r.Deletions)).
		set("block_creations", enabled(r.BlockCreations)).
		set("required_conversation_resolution", enabled(r.Conversations)).
		set("lock_branch", enabled(r.Lock)).
		set("allow_fork_syncing", enabled(r.ForkSyncing)), nil
}

// reviewsObj is a rule's review part, as its own operations answer it and
// inside the whole (captured: merge-gate 002, review-decision 072).
func (x *exchange) reviewsObj(p protected) (*obj, error) {
	r := *p.rule.Rule.Reviews
	switch {
	case r.Dismissers != nil:
		return nil, x.unshown(prdomain.ListDismissers)
	case r.Bypassers != nil:
		return nil, x.unshown(prdomain.ListBypassers)
	}
	return newObj().
		set("url", x.protectionURL(p)+"/required_pull_request_reviews").
		set("dismiss_stale_reviews", r.DismissStale).
		set("require_code_owner_reviews", r.CodeOwners).
		set("require_last_push_approval", r.LastPush).
		set("required_approving_review_count", r.Approvals), nil
}

// unshown is a rule with an actor list REST shows and the twin doesn't yet.
// No rule has one while the domain refuses them, so the card that lets one in
// has to show it.
func (x *exchange) unshown(list string) error {
	return x.notImplemented("showing branch protection's " + list)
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
	raw, err := json.Marshal(o)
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
	return nil, x.writeObj(x.protectionObj(p))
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
	return nil, x.writeObj(x.reviewsObj(p))
}
