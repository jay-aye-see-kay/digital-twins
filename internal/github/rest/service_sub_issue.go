package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// An issue's sub-issues, its parent, and the issues that block it (card 097,
// docs/domain-issues.md#sub-issues-dependencies-and-pins), over prdomain's
// link events. Captured in issues-rest, both versions (222 to 244 and 558 to
// 578):
//
//   - every answer is an issue as GET gives it, without closed_by and with
//     its repository (the shape of the lists across repositories), and a
//     sub-issues list's items also have parent_issue_url;
//   - adding answers 201 with the issue's URL as Location, and removing a
//     dependency answers the issue after, 200, also when it wasn't a
//     dependency (244); removing a sub-issue answers the parent as it was
//     before (234 and 236 show the summary one sub-issue too many);
//   - the refusals are 422s whose message begins "An error occurred while
//     adding the sub-issue to the parent issue." (a duplicate or one that has
//     a parent, an issue as its own sub-issue) or "...adding the blocking
//     issue to the issue." (a dependency twice), and a caller who can't
//     change the issue (charlie) gets a 404;
//   - an anonymous caller's lists are empty (227, 239), whatever the issue
//     has: the one thing no rule of the viewer's access explains, so it is
//     answered as it was.
//
// Believed, from GitHub's docs: the write needs triage on the issue changed
// (the parent, or the blocked issue), neither issue is a pull request, the two
// are in repositories of one owner, and what the domain refuses beyond the
// captured 422s (a cycle, a limit, an issue blocking itself) isn't answered
// (GitHub's wording isn't known).

const (
	msgSubIssueAdd   = "An error occurred while adding the sub-issue to the parent issue. "
	msgSubIssueDup   = msgSubIssueAdd + "Issue may not contain duplicate sub-issues and Sub issue may only have one parent"
	msgSubIssueSelf  = msgSubIssueAdd + "Sub issue cannot be the same as the parent issue"
	msgBlockedByDup  = "An error occurred while adding the blocking issue to the issue. Validation failed: Target issue has already been taken"
	whatSubIssueFail = "a sub-issue or dependency the domain refuses (a cycle, a limit, other owners)"
)

// linkTarget is the issue a link write changes, for a viewer with triage:
// 404 for one the viewer can't see and for one they can't change (captured:
// charlie, 233 and 242), and not implemented for a pull request.
func (s *service) linkTarget(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Issue, error) {
	if err := s.writeGate(x, v); err != nil {
		return prproj.Issue{}, err
	}
	is, err := s.issue(ctx, x, v, owner, repo, number)
	if err != nil {
		return prproj.Issue{}, err
	}
	if err := x.issueWritable(is.Repository, is.Pull == nil); err != nil {
		return prproj.Issue{}, err
	}
	if err := x.plainIssueWriteHidden(ctx, is); err != nil {
		return prproj.Issue{}, err
	}
	if !is.Repository.Permission.AtLeast(orgdomain.Triage) {
		return prproj.Issue{}, x.notFound()
	}
	if is.Pull != nil {
		return prproj.Issue{}, x.notImplemented("a sub-issue or dependency on a pull request")
	}
	return is, nil
}

// linkedByID is the other issue of a link, named by its database ID in the
// body or the path: not implemented where no issue the viewer can see has
// it (no capture names one that doesn't exist), and for a pull request.
func (s *service) linkedByID(ctx context.Context, x *exchange, v auth.Viewer, id int64, what string) (prproj.Issue, error) {
	is, err := s.pulls.IssueByID(ctx, v, id)
	if errors.Is(err, prproj.ErrNotFound) {
		return prproj.Issue{}, x.unrecorded(what + " that finds no issue")()
	}
	if err != nil {
		return prproj.Issue{}, fmt.Errorf("linked issue: %w", err)
	}
	if is.Pull != nil {
		return prproj.Issue{}, x.notImplemented(what + " that is a pull request")
	}
	return is, nil
}

// linkObj is an issue as the link operations give it: GET's, without
// closed_by and with its repository.
func (s *service) linkObj(ctx context.Context, x *exchange, v auth.Viewer, is prproj.Issue) (*obj, error) {
	o, err := s.issueObj(ctx, x, v, is)
	if err != nil {
		return nil, err
	}
	r, err := s.repoObj(ctx, x, v, is.Repository)
	if err != nil {
		return nil, err
	}
	o.without("closed_by")
	return o.set("repository", r), nil
}

// linkIssue is the issue, read again, in the generated type.
func (s *service) linkIssue(ctx context.Context, x *exchange, v auth.Viewer, id int64) (oas.Issue, error) {
	is, err := s.pulls.IssueByID(ctx, v, id)
	if err != nil {
		return oas.Issue{}, fmt.Errorf("issue: %w", err)
	}
	o, err := s.linkObj(ctx, x, v, is)
	if err != nil {
		return oas.Issue{}, err
	}
	var out oas.Issue
	if err := decodeInto(o, &out); err != nil {
		return oas.Issue{}, err
	}
	return out, nil
}

// IssuesAddSubIssue is POST /repos/{owner}/{repo}/issues/{issue_number}/sub_issues:
// someone with triage makes an issue (by its database ID) a sub-issue of
// this one, last in its order, with replace_parent taking it from the parent
// it has. 201 with the parent.
func (s *service) IssuesAddSubIssue(ctx context.Context, req *oas.IssuesAddSubIssueReq, params oas.IssuesAddSubIssueParams) (oas.IssuesAddSubIssueRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	parent, err := s.linkTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	sub, err := s.linkedByID(ctx, x, v, int64(req.SubIssueID), "a sub_issue_id")
	if err != nil {
		return nil, err
	}
	if sub.ID == parent.ID {
		return nil, x.fail(http.StatusUnprocessableEntity, msgSubIssueSelf)
	}
	err = s.command(x, v, prdomain.SubIssueAdded{
		Repo: parent.Repo, Number: parent.Number, SubRepo: sub.Repo, SubNumber: sub.Number, ReplaceParent: req.ReplaceParent.Or(false),
	}, refusals{
		notAllowed: x.notFound,
		exists:     func() error { return x.fail(http.StatusUnprocessableEntity, msgSubIssueDup) },
		invalid:    x.unrecorded(whatSubIssueFail),
		reference:  x.notFound,
	})
	if err != nil {
		return nil, err
	}
	out, err := s.linkIssue(ctx, x, v, parent.ID)
	if err != nil {
		return nil, err
	}
	loc := x.issueAPI(parent.IssueRef)
	return &oas.IssueHeaders{Location: oas.NewOptString(loc), Response: out}, nil
}

// IssuesRemoveSubIssue is DELETE /repos/{owner}/{repo}/issues/{issue_number}/sub_issue:
// someone with triage takes a sub-issue out, 200 with the parent as it was
// before (captured), 404 for one that isn't a sub-issue of it.
func (s *service) IssuesRemoveSubIssue(ctx context.Context, req *oas.IssuesRemoveSubIssueReq, params oas.IssuesRemoveSubIssueParams) (oas.IssuesRemoveSubIssueRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	parent, err := s.linkTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	sub, err := s.linkedByID(ctx, x, v, int64(req.SubIssueID), "a sub_issue_id")
	if err != nil {
		return nil, err
	}
	before, err := s.linkIssue(ctx, x, v, parent.ID)
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.SubIssueRemoved{Repo: parent.Repo, Number: parent.Number, SubRepo: sub.Repo, SubNumber: sub.Number},
		refusals{notAllowed: x.notFound, reference: x.notFound, invalid: x.unrecorded(whatSubIssueFail)})
	if err != nil {
		return nil, err
	}
	return &oas.IssueHeaders{Response: before}, nil
}

// IssuesReprioritizeSubIssue is PATCH /repos/{owner}/{repo}/issues/{issue_number}/sub_issues/priority:
// someone with triage moves a sub-issue before or after another of the
// parent's, 200 with the parent (captured: before_id; after_id is believed
// the same).
func (s *service) IssuesReprioritizeSubIssue(ctx context.Context, req *oas.IssuesReprioritizeSubIssueReq, params oas.IssuesReprioritizeSubIssueParams) (oas.IssuesReprioritizeSubIssueRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	parent, err := s.linkTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	sub, err := s.linkedByID(ctx, x, v, int64(req.SubIssueID), "a sub_issue_id")
	if err != nil {
		return nil, err
	}
	p := prdomain.SubIssueReprioritized{Repo: parent.Repo, Number: parent.Number, SubRepo: sub.Repo, SubNumber: sub.Number}
	before, hasBefore := req.BeforeID.Get()
	after, hasAfter := req.AfterID.Get()
	if hasBefore == hasAfter {
		return nil, x.unrecorded("a reprioritize with neither or both of after_id and before_id")()
	}
	anchor := int64(before)
	if hasAfter {
		anchor = int64(after)
	}
	other, err := s.linkedByID(ctx, x, v, anchor, "an after_id or before_id")
	if err != nil {
		return nil, err
	}
	key := &prdomain.IssueKey{Repo: other.Repo, Number: other.Number}
	if hasAfter {
		p.After = key
	} else {
		p.Before = key
	}
	err = s.command(x, v, p, refusals{notAllowed: x.notFound, reference: x.unrecorded("a reprioritize of issues that aren't sub-issues of it"), invalid: x.unrecorded(whatSubIssueFail)})
	if err != nil {
		return nil, err
	}
	out, err := s.linkIssue(ctx, x, v, parent.ID)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// linkList is a list of issues linked to the issue, for the viewer. An
// anonymous caller's is empty (captured).
func (s *service) linkList(ctx context.Context, x *exchange, v auth.Viewer, perPage, page, path string,
	read func(projection.PageArgs) (projection.Paged[prproj.Issue], error), parent *prproj.IssueRef) ([]oas.Issue, oas.OptString, error) {
	pg, err := x.paginate(perPage, page)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	if v == "" {
		return []oas.Issue{}, oas.OptString{}, nil
	}
	p, err := read(pg.args())
	if err != nil {
		return nil, oas.OptString{}, fmt.Errorf("linked issues: %w", err)
	}
	objs := make([]*obj, len(p.Items))
	for i, it := range p.Items {
		if objs[i], err = s.linkObj(ctx, x, v, it); err != nil {
			return nil, oas.OptString{}, err
		}
		if parent != nil {
			objs[i].set("parent_issue_url", x.issueAPI(*parent))
		}
	}
	items, err := decodeAll[oas.Issue](objs)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	return items, optLink(x.link(path, pg, p.Total)), nil
}

// IssuesListSubIssues is GET /repos/{owner}/{repo}/issues/{issue_number}/sub_issues:
// the sub-issues in priority order, each with parent_issue_url (captured).
func (s *service) IssuesListSubIssues(ctx context.Context, params oas.IssuesListSubIssuesParams) (oas.IssuesListSubIssuesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/issues/%d/sub_issues", is.RepoID, is.Number)
	items, link, err := s.linkList(ctx, x, v, params.PerPage.Or(""), params.Page.Or(""), path, func(p projection.PageArgs) (projection.Paged[prproj.Issue], error) {
		return s.pulls.SubIssues(ctx, v, is.ID, p)
	}, &is.IssueRef)
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListSubIssuesOKHeaders{Link: link, Response: items}, nil
}

// IssuesGetParent is GET /repos/{owner}/{repo}/issues/{issue_number}/parent:
// the parent issue, 404 "No parent issue found" without one (captured).
func (s *service) IssuesGetParent(ctx context.Context, params oas.IssuesGetParentParams) (oas.IssuesGetParentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	parent, err := s.pulls.ParentIssue(ctx, v, is.ID)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, x.fail(http.StatusNotFound, "No parent issue found")
	}
	if err != nil {
		return nil, fmt.Errorf("parent: %w", err)
	}
	out, err := s.linkIssue(ctx, x, v, parent.ID)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// IssuesAddBlockedByDependency is POST /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by:
// someone with triage records that another issue (by its database ID) blocks
// this one. 201 with this issue, and the same one twice a 422 (captured).
func (s *service) IssuesAddBlockedByDependency(ctx context.Context, req *oas.IssuesAddBlockedByDependencyReq, params oas.IssuesAddBlockedByDependencyParams) (oas.IssuesAddBlockedByDependencyRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.linkTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	blocker, err := s.linkedByID(ctx, x, v, int64(req.IssueID), "an issue_id")
	if err != nil {
		return nil, err
	}
	err = s.command(x, v, prdomain.BlockedByAdded{Repo: is.Repo, Number: is.Number, BlockerRepo: blocker.Repo, BlockerNumber: blocker.Number}, refusals{
		notAllowed: x.notFound,
		exists:     func() error { return x.fail(http.StatusUnprocessableEntity, msgBlockedByDup) },
		invalid:    x.unrecorded(whatSubIssueFail),
		reference:  x.notFound,
	})
	if err != nil {
		return nil, err
	}
	out, err := s.linkIssue(ctx, x, v, is.ID)
	if err != nil {
		return nil, err
	}
	return &oas.IssueHeaders{Location: oas.NewOptString(x.issueAPI(is.IssueRef)), Response: out}, nil
}

// IssuesRemoveDependencyBlockedBy is DELETE
// /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by/{issue_id}:
// someone with triage takes a blocking issue off, 200 with this issue after,
// also when it wasn't blocking (captured: 244).
func (s *service) IssuesRemoveDependencyBlockedBy(ctx context.Context, params oas.IssuesRemoveDependencyBlockedByParams) (oas.IssuesRemoveDependencyBlockedByRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.linkTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	blocker, err := s.linkedByID(ctx, x, v, int64(params.IssueID), "an issue_id")
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.Blockers(ctx, v, is.ID, prproj.DependencyOrder{}, projection.PageArgs{Size: 1000})
	if err != nil {
		return nil, fmt.Errorf("blockers: %w", err)
	}
	blocking := false
	for _, b := range page.Items {
		blocking = blocking || b.ID == blocker.ID
	}
	if blocking {
		err = s.command(x, v, prdomain.BlockedByRemoved{Repo: is.Repo, Number: is.Number, BlockerRepo: blocker.Repo, BlockerNumber: blocker.Number},
			refusals{notAllowed: x.notFound, reference: x.notFound, invalid: x.unrecorded(whatSubIssueFail)})
		if err != nil {
			return nil, err
		}
	}
	out, err := s.linkIssue(ctx, x, v, is.ID)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// dependencyList is a list of the issues that block the issue, or that it
// blocks, newest first.
func (s *service) dependencyList(ctx context.Context, owner, repo string, number int, perPage, page, kind string,
	read func(is prproj.Issue, v auth.Viewer, p projection.PageArgs) (projection.Paged[prproj.Issue], error)) ([]oas.Issue, oas.OptString, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.issue(ctx, x, v, owner, repo, number)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	path := fmt.Sprintf("/repositories/%d/issues/%d/dependencies/%s", is.RepoID, is.Number, kind)
	return s.linkList(ctx, x, v, perPage, page, path, func(p projection.PageArgs) (projection.Paged[prproj.Issue], error) {
		return read(is, v, p)
	}, nil)
}

// IssuesListDependenciesBlockedBy is GET
// /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by: the
// issues that block this one, newest first (believed: GraphQL's default;
// the captures have one each).
func (s *service) IssuesListDependenciesBlockedBy(ctx context.Context, params oas.IssuesListDependenciesBlockedByParams) (oas.IssuesListDependenciesBlockedByRes, error) {
	items, link, err := s.dependencyList(ctx, params.Owner, params.Repo, params.IssueNumber, params.PerPage.Or(""), params.Page.Or(""), "blocked_by",
		func(is prproj.Issue, v auth.Viewer, p projection.PageArgs) (projection.Paged[prproj.Issue], error) {
			return s.pulls.Blockers(ctx, v, is.ID, prproj.DependencyOrder{}, p)
		})
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListDependenciesBlockedByOKHeaders{Link: link, Response: items}, nil
}

// IssuesListDependenciesBlocking is GET
// /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocking: the
// issues this one blocks, newest first. Left for the test org: in 2026-03-10
// no capture lists it (card 050's budget ran out); [a] lists one, for an
// anonymous caller.
func (s *service) IssuesListDependenciesBlocking(ctx context.Context, params oas.IssuesListDependenciesBlockingParams) (oas.IssuesListDependenciesBlockingRes, error) {
	items, link, err := s.dependencyList(ctx, params.Owner, params.Repo, params.IssueNumber, params.PerPage.Or(""), params.Page.Or(""), "blocking",
		func(is prproj.Issue, v auth.Viewer, p projection.PageArgs) (projection.Paged[prproj.Issue], error) {
			return s.pulls.Blocking(ctx, v, is.ID, prproj.DependencyOrder{}, p)
		})
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListDependenciesBlockingOKHeaders{Link: link, Response: items}, nil
}
