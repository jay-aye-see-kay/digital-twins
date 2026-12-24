package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's branches (card 110, docs/domain-git.md#branches): listed,
// read, renamed and merged. Captured in git-rest (298 to 302 and 328 to 337,
// and the same after a second round, 625 to 664) and new-repos.

const (
	msgBranchNotFound   = "Branch not found"
	msgRenameNeedsPush  = "Must have push access to rename git branch."
	msgMergeNeedsAdmin  = "Must have admin rights to Repository."
	msgBaseMissing      = "Base does not exist"
	msgHeadMissing      = "Head does not exist"
	msgMergeConflict    = "Merge conflict"
	msgMovedPermanently = "Moved Permanently"
	docsFollowRedirects = "https://docs.github.com/rest/guides/best-practices-for-using-the-rest-api#follow-redirects"
)

// errNothingToMerge is a merge refused as already merged, which answers 204.
var errNothingToMerge = errors.New("nothing to merge")

// branches are the branches of a repository the viewer can read.
func (s *service) branches(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo) (prproj.Branches, error) {
	b, err := s.pulls.Branches(ctx, v, r.FullName())
	if errors.Is(err, prproj.ErrNotFound) {
		return prproj.Branches{}, x.notFound()
	}
	if err != nil {
		return prproj.Branches{}, fmt.Errorf("branches: %w", err)
	}
	return b, nil
}

// protectedKnown refuses by name to say whether branches are protected where one
// of them has no protection rule but a ruleset holds it (R18).
func (x *exchange) protectedKnown(b prproj.Branches, names ...string) error {
	for _, name := range names {
		if b.RulesetOnly[name] {
			return x.notImplemented("whether GitHub calls a branch protected that only a ruleset holds (" + name + ", R18)")
		}
	}
	return nil
}

// branchProtection summarizes the branch's rule on the branch endpoints.
// Without a checks rule the level is off (git-rest 253 and 298). With
// checks it is non_admins, or everyone when the rule includes admins
// (believed, from GitHub's earlier docs of the field: off, non_admins,
// everyone).
// This summary schema has no strict field.
func (s *service) branchProtection(ctx context.Context, v auth.Viewer, b prproj.Branches, name string) (*obj, error) {
	protected := b.Protected[name]
	var rule prproj.BranchRule
	if protected {
		var err error
		rule, _, err = s.pulls.BranchRule(ctx, v, b.RepoID, name)
		if err != nil {
			return nil, fmt.Errorf("branch %s protection: %w", name, err)
		}
	}
	level := "off"
	if rule.Checks {
		level = "non_admins"
		if rule.EnforceAdmins {
			level = "everyone"
		}
	}
	checks := make([]*obj, 0, len(rule.Required))
	for _, c := range rule.Required {
		var appID any
		if c.App != nil {
			appID = c.App.ID
		}
		checks = append(checks, newObj().set("context", c.Context).set("app_id", appID))
	}
	return newObj().set("enabled", protected).set("required_status_checks",
		newObj().set("checks", checks).set("contexts", rule.Contexts()).set("enforcement_level", level)), nil
}

// ReposListBranches is GET /repos/{owner}/{repo}/branches: the branches by
// name, bytewise, with their tips; protected=true or false keeps only those
// that are or aren't. Captured: protection and protection_url only for an
// admin of a public repository (git-rest 298 for admin, 254 for bravo with
// write, new-repos 18 for admin of a private one), and the usual Link.
func (s *service) ReposListBranches(ctx context.Context, params oas.ReposListBranchesParams) (oas.ReposListBranchesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	var want *bool
	if params.Protected.Set {
		switch params.Protected.Value {
		case "true":
			t := true
			want = &t
		case "false":
			f := false
			want = &f
		default:
			return nil, x.notImplemented("GitHub's answer to protected=" + params.Protected.Value)
		}
	}
	b, err := s.branches(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	names := b.Store.Branches()
	if want != nil {
		if err := x.protectedKnown(b, names...); err != nil {
			return nil, err
		}
		names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return b.Protected[name] != *want })
	}
	showProtection := r.Permission == orgdomain.Admin && !r.Private()
	args := pg.args()
	var objs []*obj
	for i := args.Offset; i < len(names) && i < args.Offset+args.Size; i++ {
		name := names[i]
		o, err := s.shortBranch(ctx, x, v, b, x.repoAPI(r.FullName()), name, showProtection)
		if err != nil {
			return nil, err
		}
		objs = append(objs, o)
	}
	items, err := decodeAll[oas.ShortBranch](objs)
	if err != nil {
		return nil, err
	}
	link := x.link(fmt.Sprintf("/repositories/%d/branches", r.ID), pg, len(names))
	return &oas.ReposListBranchesOKHeaders{Link: optLink(link), Response: items}, nil
}

// shortBranch is a branch as the list endpoint shows it.
func (s *service) shortBranch(ctx context.Context, x *exchange, v auth.Viewer, b prproj.Branches, repoURL, name string, showProtection bool) (*obj, error) {
	if err := x.protectedKnown(b, name); err != nil {
		return nil, err
	}
	tip, _ := b.Store.Tip(name)
	o := newObj().set("name", name).
		set("commit", newObj().set("sha", tip.SHA).set("url", repoURL+"/commits/"+tip.SHA)).
		set("protected", b.Protected[name])
	if showProtection {
		p, err := s.branchProtection(ctx, v, b, name)
		if err != nil {
			return nil, err
		}
		o.set("protection", p).set("protection_url", repoURL+"/branches/"+name+"/protection")
	}
	return o, nil
}

// branchWithProtection is a branch as get-branch and rename-branch show it:
// its tip as a listed commit, its links and its protection (captured:
// git-rest 300 and 329, to a reader too: 301).
func (s *service) branchWithProtection(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, b prproj.Branches, name string) (*oas.BranchWithProtection, error) {
	tip, ok := b.Store.Tip(name)
	if !ok {
		return nil, fmt.Errorf("%w: branch %s", errWrittenMissing, name)
	}
	c, _, err := s.restCommit(ctx, x, v, b.RepoID, tip.SHA)
	if err != nil {
		return nil, err
	}
	p, err := s.branchProtection(ctx, v, b, name)
	if err != nil {
		return nil, err
	}
	self := x.repoAPI(r.FullName()) + "/branches/" + name
	o := newObj().set("name", name).set("commit", c).
		set("_links", newObj().set("html", webURL+r.FullName()+"/tree/"+name).set("self", self)).
		set("protected", b.Protected[name]).set("protection", p).
		set("protection_url", self+"/protection")
	var out oas.BranchWithProtection
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReposGetBranch is GET /repos/{owner}/{repo}/branches/{branch}: the branch,
// a 301 to its new name if it was renamed (captured: git-rest 657; the
// rename's 330 read the old name before the redirect was made), else a 404.
func (s *service) ReposGetBranch(ctx context.Context, params oas.ReposGetBranchParams) (oas.ReposGetBranchRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	b, err := s.branches(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	if _, ok := b.Store.Tip(params.Branch); !ok {
		if to, ok := b.Renamed[params.Branch]; ok {
			x.location = x.repoAPI(r.FullName()) + "/branches/" + to
			return &oas.ReposGetBranchMovedPermanently{
				Message: oas.NewOptString(msgMovedPermanently), DocumentationURL: oas.NewOptString(docsFollowRedirects),
				URL: oas.NewOptString(x.location),
			}, nil
		}
		return nil, x.fail(http.StatusNotFound, msgBranchNotFound)
	}
	if err := x.protectedKnown(b, params.Branch); err != nil {
		return nil, err
	}
	return s.branchWithProtection(ctx, x, v, r, b, params.Branch)
}

// ReposRenameBranch is POST /repos/{owner}/{repo}/branches/{branch}/rename:
// 201 with the branch under its new name. Captured: without push a 403, a
// branch that isn't there a 404. A taken or invalid new name has no capture.
// The default branch, the branch's exact-name protection rule and the open pull requests based on or
// from the branch move with it (card 135, believed); the default or a
// protected branch renamed without admin has no capture of GitHub's answer.
func (s *service) ReposRenameBranch(ctx context.Context, req *oas.ReposRenameBranchReq, params oas.ReposRenameBranchParams) (oas.ReposRenameBranchRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	switch unknown, err := s.pulls.RenameLeavesRuleset(ctx, v, r, params.Branch, req.NewName); {
	case err != nil:
		return nil, fmt.Errorf("the rulesets on %s: %w", req.NewName, err)
	case unknown:
		return nil, x.notImplemented("whether GitHub calls a branch protected that only a ruleset holds (" + req.NewName + ", R18)")
	}
	err = s.command(x, v, prdomain.BranchRenamed{Repo: r.FullName(), Branch: params.Branch, NewName: req.NewName}, refusals{
		cases: append(x.protectedMerge("renaming a branch to a name"), refusalCase{err: prdomain.ErrDefaultBranchNeedsAdmin, answer: func() error {
			return x.notImplemented("GitHub's answer to renaming the default branch without admin")
		}}, refusalCase{err: prdomain.ErrProtectedBranchNeedsAdmin, answer: func() error {
			return x.notImplemented("GitHub's answer to renaming a protected branch without admin")
		}}, refusalCase{err: prdomain.ErrRulesetUnmodelled, detail: func(err error) error {
			return x.notImplemented(prdomain.RulesetCase(err))
		}}),
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgRenameNeedsPush) },
		reference:  func() error { return x.fail(http.StatusNotFound, msgBranchNotFound) },
		exists:     func() error { return x.notImplemented("GitHub's answer to a new name that is taken") },
		invalid:    func() error { return x.notImplemented("GitHub's answer to a new name that isn't a branch name") },
	})
	if err != nil {
		return nil, err
	}
	b, err := s.branches(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	return s.branchWithProtection(ctx, x, v, r, b, req.NewName)
}

// ReposMerge is POST /repos/{owner}/{repo}/merges: 201 with the merge
// commit and its Location. Captured: a head already in the base is a 204
// with nothing made, a head that isn't there a 404, without write a 403
// that asks for admin, and a conflict a 409. A missing base's message is
// believed. A merge the base's rule refuses is refused by name.
func (s *service) ReposMerge(ctx context.Context, req *oas.ReposMergeReq, params oas.ReposMergeParams) (oas.ReposMergeRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	failed := func(err error, status int, msg string) refusalCase {
		return refusalCase{err: err, answer: func() error { return x.fail(status, msg) }}
	}
	cases := append(x.protectedMerge("a merge into a branch"),
		refusalCase{err: prdomain.ErrNothingToMerge, answer: func() error { return errNothingToMerge }},
		failed(prdomain.ErrBaseMissing, http.StatusNotFound, msgBaseMissing),
		failed(prdomain.ErrHeadMissing, http.StatusNotFound, msgHeadMissing),
		failed(prdomain.ErrBranchConflict, http.StatusConflict, msgMergeConflict),
	)
	err = s.command(x, v, prdomain.BranchesMerged{Repo: r.FullName(), Base: req.Base, Head: req.Head, CommitMessage: req.CommitMessage.Value}, refusals{
		cases:      cases,
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgMergeNeedsAdmin) },
	})
	if errors.Is(err, errNothingToMerge) {
		return &oas.ReposMergeNoContent{}, nil
	}
	if err != nil {
		return nil, err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	tip, ok := g.Store.Tip(req.Base)
	if !ok {
		return nil, fmt.Errorf("%w: branch %s", errWrittenMissing, req.Base)
	}
	o, _, err := s.restCommit(ctx, x, v, g.RepoID, tip.SHA)
	if err != nil {
		return nil, err
	}
	x.location = x.repoAPI(r.FullName()) + "/commits/" + tip.SHA
	var out oas.Commit
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// The words of a sync refused, which are the description's of its statuses:
// GitHub's own aren't known (believed).
const (
	msgSyncConflict = "The branch could not be synced because of a merge conflict"
	msgSyncFailed   = "The branch could not be synced for some other reason"
)

// ReposMergeUpstream is POST /repos/{owner}/{repo}/merge-upstream, a fork's
// "Sync fork": 200 with the branch at its upstream's commit. The words of the
// answer are the description's example's, which is a fast-forward; what GitHub
// says when there is nothing to sync, and the merge commit it makes when both
// have moved, aren't documented, so each is refused by name.
func (s *service) ReposMergeUpstream(ctx context.Context, req *oas.ReposMergeUpstreamReq, params oas.ReposMergeUpstreamParams) (oas.ReposMergeUpstreamRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.ForkSynced{Repo: r.FullName(), Branch: req.Branch}, refusals{
		cases: append(x.protectedMerge("syncing a branch"),
			refusalCase{err: prdomain.ErrNothingToMerge, answer: func() error {
				return x.notImplemented("GitHub's answer to syncing a branch that is not behind its upstream")
			}},
			refusalCase{err: prdomain.ErrSyncUnmodelled, answer: func() error {
				return x.notImplemented("GitHub's answer to a sync other than a fast-forward from an upstream the caller can read")
			}},
			refusalCase{err: prdomain.ErrBranchConflict, answer: func() error { return x.fail(http.StatusConflict, msgSyncConflict) }},
			refusalCase{err: prdomain.ErrNoUpstream, answer: func() error { return x.fail(http.StatusUnprocessableEntity, msgSyncFailed) }},
		),
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgMergeNeedsAdmin) },
	})
	if err != nil {
		return nil, err
	}
	parent, err := s.reader.RepoByID(ctx, v, *r.ParentID)
	if err != nil {
		return nil, fmt.Errorf("upstream: %w", err)
	}
	from := parent.Owner.Login + ":" + req.Branch
	return &oas.MergedUpstream{
		Message:   oas.NewOptString("Successfully fetched and fast-forwarded from upstream " + from),
		MergeType: oas.NewOptMergedUpstreamMergeType(oas.MergedUpstreamMergeTypeFastForward), BaseBranch: oas.NewOptString(from),
	}, nil
}
