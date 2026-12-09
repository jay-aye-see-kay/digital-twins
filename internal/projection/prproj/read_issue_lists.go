package prproj

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The issue lists (card 093, docs/domain-issues.md#lists): a repository's
// (Reader.Issues, read_issue.go), and those across repositories, REST's
// GET /issues, /user/issues and /orgs/{org}/issues and GraphQL's
// User.issues and IssueType.issues (Reader.IssuesAcross). Every read binds
// orgproj.AccessKey through issueFrom, so a list holds only issues of
// repositories the viewer (or the token, narrowed) can read.

// IssueFilters are the conditions only the issue lists set, on an issue i.
// Each login is matched ignoring case; an unknown one keeps none.
type IssueFilters struct {
	// Mentioned keeps the issues whose body or one of whose issue comments
	// mentions the login now (REST's mentioned=, GraphQL's
	// filterBy.mentioned; mentions.go), EverMentioned those that ever did
	// (REST's filter=mentioned).
	Mentioned, EverMentioned string
	// Subscribed keeps the issues the login is subscribed to: believed, its
	// author, an assignee or an issue commenter (subscriptions as a cause
	// are card 101's).
	Subscribed string
	// Type is FilterNone, FilterAny or an issue type's name (the repository
	// owner's). A pull request has no type.
	Type string
	// TypeID keeps the issues of that issue type (IssueType.issues).
	TypeID int64
	// LabelID keeps the issues with that label (Label.issues), MilestoneID
	// those in that milestone (Milestone.issues).
	LabelID, MilestoneID int64
	// PlainOnly leaves out pull requests: GraphQL's issue connections.
	PlainOnly bool
}

// conds are the filters as SQL conditions and their arguments.
func (f IssueFilters) conds() (conds []string, args []any) {
	if f.Mentioned != "" {
		conds = append(conds, `EXISTS (SELECT 1 FROM issue_mentions im JOIN actors a ON a.id = im.user_id WHERE im.issue_id = i.id AND im.current = 1 AND a.login_key = ?)`)
		args = append(args, key(f.Mentioned))
	}
	if f.EverMentioned != "" {
		conds = append(conds, `EXISTS (SELECT 1 FROM issue_mentions im JOIN actors a ON a.id = im.user_id WHERE im.issue_id = i.id AND a.login_key = ?)`)
		args = append(args, key(f.EverMentioned))
	}
	if f.Subscribed != "" {
		conds = append(conds, `EXISTS (SELECT 1 FROM actors a WHERE a.login_key = ? AND (a.id = i.author_id
			OR EXISTS (SELECT 1 FROM issue_assignees ia WHERE ia.issue_id = i.id AND ia.user_id = a.id)
			OR EXISTS (SELECT 1 FROM issue_comments ic WHERE ic.issue_id = i.id AND ic.author_id = a.id)))`)
		args = append(args, key(f.Subscribed))
	}
	switch f.Type {
	case "":
	case FilterNone:
		conds = append(conds, `i.type_id IS NULL`)
	case FilterAny:
		conds = append(conds, `i.type_id IS NOT NULL`)
	default:
		conds = append(conds, `i.type_id IN (SELECT t.id FROM issue_types t JOIN repos tr ON tr.owner_id = t.org_id WHERE tr.id = i.repo_id AND t.name_key = ?)`)
		args = append(args, key(f.Type))
	}
	if f.TypeID != 0 {
		conds, args = append(conds, `i.type_id = ?`), append(args, f.TypeID)
	}
	if f.LabelID != 0 {
		conds, args = append(conds, `EXISTS (SELECT 1 FROM issue_labels il WHERE il.issue_id = i.id AND il.label_id = ?)`), append(args, f.LabelID)
	}
	if f.MilestoneID != 0 {
		conds, args = append(conds, `i.milestone_id = ?`), append(args, f.MilestoneID)
	}
	if f.PlainOnly {
		conds = append(conds, `i.pull_id IS NULL`)
	}
	return conds, args
}

// IssueScope is which repositories a list across repositories reads, among
// those the viewer reads: always only repositories the viewer has a
// permission on (orgproj's repo_permissions: owned, a collaborator's, an
// organisation member's base permission, a team's, an installation's), not
// every public one (GitHub's docs: "owned repositories, member
// repositories, and organization repositories").
type IssueScope struct {
	// OwnedOrCollaborator narrows to repositories the viewer owns or is a
	// direct collaborator on (REST's /user/issues: "owned and member
	// repositories"; captured: the owner of the test org, a collaborator on
	// none of its repositories, listed none, issues-rest 334 and 660).
	OwnedOrCollaborator bool
	// OrgID narrows to an organisation's repositories (/orgs/{org}/issues).
	OrgID int64
	// RepoID narrows to one repository (IssueType.issues(repositoryId:)).
	RepoID int64
	// Author keeps the issues the login opened (User.issues).
	Author string
	// Everyone drops the permission rule: every repository the viewer can
	// read, public ones included (User.issues and IssueType.issues, which
	// GraphQL answers for any user's issues the viewer can see; believed).
	Everyone bool
}

// conds are the scope's conditions, after issueFrom's join.
func (s IssueScope) conds(v Viewer) (conds []string, args []any) {
	conds = append(conds, orgproj.RepoVisible)
	if !s.Everyone {
		conds = append(conds, `rp.repo_id IS NOT NULL`)
	}
	if s.OwnedOrCollaborator {
		conds = append(conds, `EXISTS (SELECT 1 FROM actors va WHERE va.login_key = ? AND (r.owner_id = va.id
			OR EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = r.id AND c.user_id = va.id)))`)
		args = append(args, orgproj.ViewerKey(v))
	}
	if s.OrgID != 0 {
		conds, args = append(conds, `r.owner_id = ?`), append(args, s.OrgID)
	}
	if s.RepoID != 0 {
		conds, args = append(conds, `r.id = ?`), append(args, s.RepoID)
	}
	if s.Author != "" {
		conds, args = append(conds, `i.author_id IN (SELECT id FROM actors WHERE login_key = ?)`), append(args, key(s.Author))
	}
	return conds, args
}

// IssuesAcross lists the issues of every repository in the scope the viewer
// can read, plain issues and pull requests (unless the query says
// PlainOnly), sorted and filtered as Issues does. Cursors' IDs are issue
// IDs.
func (r *Reader) IssuesAcross(ctx context.Context, v Viewer, scope IssueScope, q PullQuery) (projection.Paged[Issue], error) {
	if q.Base != "" || q.Head != "" || q.HeadOwner != "" {
		return projection.Paged[Issue]{}, fmt.Errorf("%w: base, head and head owner filter pull requests, not issues", orgproj.ErrFilter)
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Issue]{}, err
	}
	scoped, scopeArgs := scope.conds(v)
	filters, filterArgs := q.filters()
	spec := projection.Spec[issueRow]{
		Select: issueColumns, From: issueFrom, Where: append(scoped, filters...),
		Args: append(append([]any{orgproj.AccessKey(ctx, v)}, scopeArgs...), filterArgs...), ID: "i.id",
		Descending: q.Descending, Page: q.Page, Scan: scanIssue,
	}
	if spec.Key, spec.CheckKey, err = q.Sort.key(); err != nil {
		return projection.Paged[Issue]{}, err
	}
	page, err := projection.Paginate(ctx, e.db, spec)
	if err != nil {
		return projection.Paged[Issue]{}, fmt.Errorf("list issues: %w", err)
	}
	return mapPaged(page, func(x issueRow) (Issue, error) { return e.issue(ctx, x) })
}
