package rest

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Who can be assigned, and an issue's or pull request's assignees added and
// removed (card 096, docs/domain-issues.md#assignees-and-reactions), as
// command handlers (write.go). Captured in issues-rest (both versions: 168 to
// 183 and 508 to 524) and, on pull requests, in pr-bumps (85 and 93).
//
// The rule for who can be assigned is orgdomain.CanBeAssigned, one for the
// lists, the checks and the writes. The list and the repository check read
// it through orgproj.Reader.RepoUsers, which narrows it to the users the
// viewer may see (GraphQL's assignableUsers does too); the writes read it
// whole (prproj.Reader.Unassignable), as the 422s of an issue's create and
// update do.

const (
	// maxAssignees is how many assignees one add names (GitHub's docs: "up
	// to 10"); what GitHub does with more is not recorded.
	maxAssignees = 10
	// msgNoAssignee is the 404 of the check of a user against an issue
	// (captured: issues-rest 174 and 175).
	msgNoAssignee = "User cannot be assigned to this issue."
)

// canBeAssigned says whether login is in the repository's assignable users
// as the viewer sees them (RepoUsers): the repository check's answer.
func (s *service) canBeAssigned(ctx context.Context, v auth.Viewer, repo, login string) (bool, error) {
	page, err := s.reader.RepoUsers(ctx, v, repo, orgproj.RepoUserQuery{
		Kind: orgproj.Assignable, Logins: []string{login}, Page: projection.PageArgs{Size: 1},
	})
	if err != nil {
		return false, fmt.Errorf("assignable users: %w", err)
	}
	return page.Total > 0, nil
}

// IssuesListAssignees is GET /repos/{owner}/{repo}/assignees: the users who
// can be assigned, in user ID order, for anyone who can read the repository,
// a public one's anonymously too (captured: admin saw admin, alpha and
// bravo; charlie and anyone anonymous bravo, the one public member, 168 to
// 170).
func (s *service) IssuesListAssignees(ctx context.Context, params oas.IssuesListAssigneesParams) (oas.IssuesListAssigneesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, err := s.reader.RepoUsers(ctx, v, r.FullName(), orgproj.RepoUserQuery{Kind: orgproj.Assignable, Page: pg.args()})
	if err != nil {
		return nil, fmt.Errorf("assignable users: %w", err)
	}
	items, err := x.simpleUsers(page.Items)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/assignees", r.ID)
	return &oas.IssuesListAssigneesOKHeaders{Link: optLink(x.link(path, pg, page.Total)), Response: items}, nil
}

// IssuesCheckUserCanBeAssigned is GET /repos/{owner}/{repo}/assignees/{assignee}:
// 204 if the user can be assigned, 404 for one who can't and for one who
// doesn't exist (captured: bravo, charlie and no-such-user, 171 to 173).
func (s *service) IssuesCheckUserCanBeAssigned(ctx context.Context, params oas.IssuesCheckUserCanBeAssignedParams) (oas.IssuesCheckUserCanBeAssignedRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	ok, err := s.canBeAssigned(ctx, v, r.FullName(), params.Assignee)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, x.notFound()
	}
	return &oas.IssuesCheckUserCanBeAssignedNoContent{}, nil
}

// IssuesCheckUserCanBeAssignedToIssue is GET
// /repos/{owner}/{repo}/issues/{issue_number}/assignees/{assignee}: the same
// check for an issue or pull request that exists; 404 "User cannot be
// assigned to this issue." where the user can't (captured: charlie, 175; and
// admin for bravo, 174, which GitHub refused for a reason the captures don't
// show, as bravo's assigning admin, 040).
func (s *service) IssuesCheckUserCanBeAssignedToIssue(ctx context.Context, params oas.IssuesCheckUserCanBeAssignedToIssueParams) (oas.IssuesCheckUserCanBeAssignedToIssueRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.issue(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	ok, err := s.canBeAssigned(ctx, v, is.Repo, params.Assignee)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, x.fail(http.StatusNotFound, msgNoAssignee)
	}
	return &oas.IssuesCheckUserCanBeAssignedToIssueNoContent{}, nil
}

// assigneeTarget is the issue or pull request an assignee write is on, for a
// viewer with triage: 404 for one who can't see it, 403 "Must have admin
// rights to Repository." for one who can and may not (captured: charlie,
// 181, on a public repository's issue).
func (s *service) assigneeTarget(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (prproj.Issue, error) {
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
		return prproj.Issue{}, x.needRepoAdmin()
	}
	return is, nil
}

// assigneeLogins are the logins an add names, each once.
func (x *exchange) assigneeLogins(req oas.OptIssuesAddAssigneesReq) ([]string, error) {
	var logins []string
	for _, a := range req.Value.Assignees {
		login := a.String
		if a.Type != oas.StringIssuesAddAssigneesReqAssigneesItem {
			item := a.IssuesAddAssigneesReqAssigneesItem1
			if item.Suggest.Or(false) {
				return nil, x.notImplemented("a suggested assignee")
			}
			login = item.Login
		}
		logins = append(logins, login)
	}
	return distinct(logins), nil
}

// issueAnswer is the issue as the viewer sees it now, as the answer to an
// assignee write, in the generated type. GitHub's answer is the issue
// without the fields its newer representation has, closed_by, issue_field_values,
// status and type, which its reads send (captured: issues-rest 176 and
// 178 against 177, pr-bumps 85 and 93), and with the deprecated assignee in
// the version that dropped it ([b], 516).
func (s *service) issueAnswer(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string, number int) (*oas.Issue, error) {
	is, err := s.issue(ctx, x, v, owner, repo, number)
	if err != nil {
		return nil, err
	}
	o, err := s.issueObj(ctx, x, v, is)
	if err != nil {
		return nil, err
	}
	o.without("closed_by", "issue_field_values", "status", "type")
	if x.version != Version20221128 {
		users, err := s.assignees(ctx, x, v, is.ID)
		if err != nil {
			return nil, err
		}
		var first any
		if len(users) > 0 {
			first = users[0]
		}
		o.set("assignee", first)
	}
	var out oas.Issue
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// assigned are the logins assigned to the issue, by folded login.
func (s *service) assigned(ctx context.Context, v auth.Viewer, is prproj.Issue) (map[string]string, error) {
	page, err := s.pulls.Assignees(ctx, v, is.ID, childPage())
	if err != nil {
		return nil, fmt.Errorf("assignees: %w", err)
	}
	out := map[string]string{}
	for _, a := range page.Items {
		out[orgdomain.Fold(a.Login)] = a.Login
	}
	return out, nil
}

// byUserID orders accounts by user ID, which is the order GitHub gave
// assignees added together (captured: issues-rest 176, [bravo, admin] sent
// and [admin, bravo] kept).
func (s *service) byUserID(ctx context.Context, logins []string) ([]orgproj.Account, error) {
	accounts := make([]orgproj.Account, 0, len(logins))
	for _, l := range logins {
		a, err := s.reader.User(ctx, l)
		if err != nil {
			return nil, fmt.Errorf("assignee %q: %w", l, err)
		}
		accounts = append(accounts, a)
	}
	slices.SortFunc(accounts, func(a, b orgproj.Account) int { return int(a.ID - b.ID) })
	return accounts, nil
}

// IssuesAddAssignees is POST /repos/{owner}/{repo}/issues/{issue_number}/assignees:
// someone with triage adds up to ten assignees to an issue or pull request
// and gets it back, 201 with its Location (captured). Those it has are kept,
// the new ones are kept in user ID order, and the issue's updated_at moves
// as an assignment's does. A user who can't be assigned is a 404 "Not
// Found" for the whole request, nothing added (captured for the flagged
// charlie, who is both unassignable and hidden, 180; believed for another
// unassignable user, whom GitHub's docs say is "silently ignored").
func (s *service) IssuesAddAssignees(ctx context.Context, req oas.OptIssuesAddAssigneesReq, params oas.IssuesAddAssigneesParams) (*oas.Issue, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.assigneeTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	logins, err := x.assigneeLogins(req)
	if err != nil {
		return nil, err
	}
	if len(logins) > maxAssignees {
		return nil, x.notImplemented("GitHub's answer to more than 10 assignees")
	}
	have, err := s.assigned(ctx, v, is)
	if err != nil {
		return nil, err
	}
	var added []string
	for _, l := range logins {
		if _, ok := have[orgdomain.Fold(l)]; !ok {
			added = append(added, l)
		}
	}
	bad, err := s.pulls.Unassignable(ctx, is.RepoID, added)
	if err != nil {
		return nil, fmt.Errorf("assignable: %w", err)
	}
	if len(bad) > 0 {
		none := ""
		x.acceptedScopes = &none // captured: 180's 404 sent "", a missing issue's (182) repo
		return nil, x.notFound()
	}
	if err := s.mayAssign(ctx, x, v, is.Repository, added); err != nil {
		return nil, err
	}
	accounts, err := s.byUserID(ctx, added)
	if err != nil {
		return nil, err
	}
	causes := make([]cause, len(accounts))
	for i, a := range accounts {
		causes[i] = cause{
			payload:  prdomain.IssueAssigned{Repo: is.Repo, Number: is.Number, User: a.Login},
			refusals: refusals{notAllowed: x.needRepoAdmin, reference: x.notFound, exists: x.notFound},
		}
	}
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	out, err := s.issueAnswer(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	x.location = x.issueAPI(is.IssueRef)
	return out, nil
}

// IssuesRemoveAssignees is DELETE /repos/{owner}/{repo}/issues/{issue_number}/assignees:
// someone with triage takes assignees off and gets the issue back, 200
// (captured). A login that isn't assigned changes nothing (believed).
func (s *service) IssuesRemoveAssignees(ctx context.Context, req oas.OptIssuesRemoveAssigneesReq, params oas.IssuesRemoveAssigneesParams) (*oas.Issue, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	is, err := s.assigneeTarget(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
	if err != nil {
		return nil, err
	}
	have, err := s.assigned(ctx, v, is)
	if err != nil {
		return nil, err
	}
	var causes []cause
	for _, l := range distinct(req.Value.Assignees) {
		login, ok := have[orgdomain.Fold(l)]
		if !ok {
			continue
		}
		causes = append(causes, cause{
			payload:  prdomain.IssueUnassigned{Repo: is.Repo, Number: is.Number, User: login},
			refusals: refusals{notAllowed: x.needRepoAdmin, reference: x.notFound},
		})
	}
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	return s.issueAnswer(ctx, x, v, params.Owner, params.Repo, params.IssueNumber)
}
