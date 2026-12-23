package graphql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The pull request lifecycle mutations (card 123,
// docs/graphql-pull-requests.md#lifecycle-and-review-requests):
// createPullRequest, updatePullRequest, closePullRequest and
// reopenPullRequest on the events REST's pulls/create and pulls/update
// append (prdomain's pr_opened, pr_edited, pr_closed and pr_reopened, and
// for updatePullRequest's labels, assignees and milestone the issue facet's
// events issues/update appends), and requestReviews, requestReviewsByLogin
// and rerequestReviews on pr_review_requested and pr_review_request_removed,
// the events REST's reviewer writes append.
//
// No capture sends one of these mutations, so every answer here is
// believed, from the schema (specs/github/schema.docs.graphql) and REST's
// captured behaviour of the same writes. Who may not is FORBIDDEN in
// GitHub's wording for other mutations (as the draft pair's); what the twin
// doesn't model, or no capture shows GitHub's answer to, is NOT_IMPLEMENTED
// before anything is appended.

// pullRefusals are a lifecycle mutation's answers to the domain's
// refusals: FORBIDDEN for who may not (believed, as issueRefusals'), and
// NOT_IMPLEMENTED naming the case for the rest (no capture shows them).
func pullRefusals(ctx context.Context, mutation, id string) refusals {
	field := lowerFirst(mutation)
	ni := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	rf := issueRefusals(ctx, mutation, id)
	rf.invalid = ni("an input the domain refuses (a title, branch or state it refuses)")
	rf.reference = ni("a branch, label, milestone or user that isn't there")
	rf.exists = ni("a pull request joining branches an open one already joins, or a change already made")
	return rf
}

// CreatePullRequest opens a pull request from headRefName into baseRefName
// (believed: REST's pulls/create, captured, as the same write). headRefName
// is a branch of the repository, or "owner:branch": the repository's own
// owner names the repository itself, another owner their fork in the
// network (pullwrite.HeadFork). headRepositoryId names the repository
// itself or the head's fork. maintainerCanModify (true by default) is kept
// for a fork's head and ignored for one in the repository itself (believed:
// GitHub offers it only for a fork). Not implemented: an archived
// repository, a blank title, a headRepositoryId that disagrees with
// headRefName or isn't in the network, and every refusal the domain makes.
func (m mutationResolver) CreatePullRequest(ctx context.Context, input model.CreatePullRequestInput) (*model.CreatePullRequestPayload, error) {
	const mutation, field = "CreatePullRequest", "createPullRequest"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	if repo.Archived {
		return nil, notImplementedArg("Mutation." + field + " in an archived repository")
	}
	open := prdomain.PROpened{
		Repo: repo.FullName(), Title: input.Title, Body: deref(input.Body), Base: input.BaseRefName, Head: input.HeadRefName,
		Draft: input.Draft != nil && *input.Draft,
	}
	owner, branch, named := strings.Cut(input.HeadRefName, ":")
	if named {
		open.Head = branch
		if orgdomain.Fold(owner) != orgdomain.Fold(repo.Owner.Login) {
			if open.HeadRepo, err = m.r.headFork(ctx, field, repo, owner); err != nil {
				return nil, err
			}
		}
	}
	if input.HeadRepositoryID != nil {
		if open.HeadRepo, err = m.r.headRepository(ctx, field, repo, *input.HeadRepositoryID, named, open.HeadRepo); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(input.Title) == "" {
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a blank title")
	}
	if open.Cross() {
		open.MaintainerCanModify = input.MaintainerCanModify == nil || *input.MaintainerCanModify
	}
	rf := pullRefusals(ctx, mutation, input.RepositoryID)
	// Who may not open one (a reader of a repository, from its own branch)
	// isn't captured, as REST's pulls/create refuses it unrecorded.
	rf.notAllowed = func() error {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to a caller who may not open a pull request from this head")
	}
	ev, err := m.r.commandEvent(ctx, "Mutation."+field, open, rf)
	if err != nil {
		return nil, err
	}
	pr, err := m.r.pullByID(ctx, ev.Seq)
	if err != nil {
		return nil, err
	}
	return &model.CreatePullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}

// headFork is owner's fork in repo's network, or the mutation's
// NOT_IMPLEMENTED for none or several.
func (r *Resolver) headFork(ctx context.Context, field string, repo orgproj.Repo, owner string) (string, error) {
	found, u, err := pullwrite.HeadFork(ctx, r.reader, viewerOf(ctx), repo, owner)
	if err != nil {
		return "", fmt.Errorf("twin: %w", err)
	}
	if u != nil {
		return "", unsupportedArg(field, u)
	}
	return found, nil
}

// headRepository is the head repository createPullRequest's
// headRepositoryId names ("" for the repository itself): it must agree with
// what headRefName named (fork; named says headRefName had an owner).
func (r *Resolver) headRepository(ctx context.Context, field string, repo orgproj.Repo, id string, named bool, fork string) (string, error) {
	head, err := r.repoOfNode(ctx, id)
	if err != nil {
		return "", err
	}
	disagrees := notImplementedArg("Mutation." + field + " with a headRepositoryId other than the repository headRefName names")
	switch {
	case head.ID == repo.ID:
		if fork != "" {
			return "", disagrees
		}
		return "", nil
	case fork != "":
		if fork != head.FullName() {
			return "", disagrees
		}
		return fork, nil
	case named:
		return "", disagrees
	}
	found, err := r.headFork(ctx, field, repo, head.Owner.Login)
	if err != nil {
		return "", err
	}
	if found != head.FullName() {
		return "", disagrees
	}
	return found, nil
}

// lifecyclePull is the pull request a lifecycle or merge mutation's
// pullRequestId names, refused where an App's token doesn't reach it, and
// where the twin doesn't model the write (an App REST can't serve, an archived
// repository's, a viewer the owner blocked). A locked conversation doesn't
// matter: a lock is on comments.
func (r *Resolver) lifecyclePull(ctx context.Context, field, id string) (prproj.Pull, error) {
	if err := r.writeGate(ctx); err != nil {
		return prproj.Pull{}, err
	}
	p, err := r.draftSubject(ctx, field, id)
	if err != nil {
		return prproj.Pull{}, err
	}
	return p, r.writablePull(ctx, field, p, false)
}

// UpdatePullRequest changes what the input sets, each to its cause,
// leaving out what is already so (believed, as REST's pulls/update and
// updateIssue, captured for issues): the title and body (pr_edited), the
// labels and assignees replaced and the milestone set or removed (the
// issue facet's events, as updateIssue's), then the state (pr_closed,
// pr_reopened; CLOSED on a merged pull request changes nothing, as REST's).
// A new baseRefName goes in the same pr_edited (card 132, believed, as
// REST's pulls/update): the projection derives the base_ref_changed item,
// the commits, files, mergeability and outdated threads; pullwrite.BaseChange
// and the domain name what is refused. All or nothing. Not implemented: a
// change of maintainerCanModify (as REST's), projects, a blank title, and
// reopening a merged pull request.
func (m mutationResolver) UpdatePullRequest(ctx context.Context, input model.UpdatePullRequestInput) (*model.UpdatePullRequestPayload, error) {
	const mutation, field = "UpdatePullRequest", "updatePullRequest"
	if len(input.ProjectIds) > 0 {
		return nil, notImplementedArg("Mutation." + field + " with projects")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	switch {
	case input.BaseRefName != nil && *input.BaseRefName != p.BaseBranch && pullwrite.BaseChange(p, *input.BaseRefName) != nil:
		return nil, unsupportedArg(field, pullwrite.BaseChange(p, *input.BaseRefName))
	case input.MaintainerCanModify != nil && *input.MaintainerCanModify != p.MaintainerCanModify:
		return nil, notImplementedArg("Mutation." + field + " with a change of maintainerCanModify")
	case input.Title != nil && strings.TrimSpace(*input.Title) == "":
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a blank title")
	case input.State != nil && *input.State == model.PullRequestUpdateStateOpen && p.State == prdomain.Merged:
		return nil, notImplementedArg("Mutation." + field + " reopening a merged pull request")
	}
	events, err := m.r.pullUpdates(ctx, p, input)
	if err != nil {
		return nil, err
	}
	rf := pullRefusals(ctx, mutation, input.PullRequestID)
	rfs := make([]refusals, len(events))
	for i := range rfs {
		rfs[i] = rf
		if e, ok := events[i].(prdomain.PREdited); ok && e.Base != nil {
			rfs[i] = baseRefusals(rf, field)
		}
	}
	if err := m.r.commandAll(ctx, "Mutation."+field, events, rfs); err != nil {
		return nil, err
	}
	pr, err := m.r.pullByID(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	actor, err := m.r.viewerActor(ctx)
	if err != nil {
		return nil, err
	}
	return &model.UpdatePullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor}, nil
}

// baseRefusals are updatePullRequest's answers to the domain's refusals of
// an edit that changes the base branch, in REST's words (pullwrite):
// NOT_IMPLEMENTED, as no capture shows GitHub's answer, bar who may not edit
// it, FORBIDDEN as for any edit.
func baseRefusals(rf refusals, field string) refusals {
	ni := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	rf.invalid = ni("a pull request title or " + pullwrite.BaseInvalid)
	rf.reference = ni(pullwrite.BaseMissing)
	rf.exists = ni(pullwrite.BaseDuplicate)
	rf.cases = append(rf.cases, refusalCase{err: prdomain.ErrBaseChangeUnmodelled, answer: func() error {
		return notImplementedArg("Mutation." + field + " with " + pullwrite.BaseUnmodelled)
	}})
	return rf
}

// pullUpdates are the events updatePullRequest's input makes of the pull
// request as it is, in updateIssue's order.
func (r *Resolver) pullUpdates(ctx context.Context, p prproj.Pull, input model.UpdatePullRequestInput) ([]eventlog.Payload, error) {
	repo, number := p.Repo, p.Number
	var events []eventlog.Payload
	edit := prdomain.PREdited{Repo: repo, Number: number}
	if input.Title != nil && *input.Title != p.Title {
		edit.Title = input.Title
	}
	if input.Body != nil && *input.Body != deref(p.Body) {
		edit.Body = input.Body
	}
	if input.BaseRefName != nil && *input.BaseRefName != p.BaseBranch {
		edit.Base = input.BaseRefName
	}
	if edit.Title != nil || edit.Body != nil || edit.Base != nil {
		events = append(events, edit)
	}
	if input.LabelIds != nil || input.AssigneeIds != nil || input.MilestoneID.IsSet() {
		facets, err := r.facetUpdates(ctx, p, input)
		if err != nil {
			return nil, err
		}
		events = append(events, facets...)
	}
	if input.State != nil {
		switch {
		case *input.State == model.PullRequestUpdateStateClosed && p.State == prdomain.Open:
			events = append(events, prdomain.PRClosed{Repo: repo, Number: number})
		case *input.State == model.PullRequestUpdateStateOpen && p.State == prdomain.Closed:
			events = append(events, prdomain.PRReopened{Repo: repo, Number: number})
		}
	}
	return events, nil
}

// facetUpdates are the issue facet's events updatePullRequest's labelIds,
// assigneeIds and milestoneId make, as updateIssue's do.
func (r *Resolver) facetUpdates(ctx context.Context, p prproj.Pull, input model.UpdatePullRequestInput) ([]eventlog.Payload, error) {
	repo, number := p.Repo, p.Number
	is, err := r.pulls.IssueByID(ctx, viewerOf(ctx), p.IssueID())
	if err != nil {
		return nil, fmt.Errorf("twin: the pull request's issue: %w", err)
	}
	labels, assignees, err := r.currentFacets(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	var events []eventlog.Payload
	if input.LabelIds != nil {
		want, err := r.labelsOfNodes(ctx, p.Repository, input.LabelIds)
		if err != nil {
			return nil, err
		}
		events = append(events, replaceSet(labels, want,
			func(l string) eventlog.Payload { return prdomain.IssueUnlabeled{Repo: repo, Number: number, Label: l} },
			func(l string) eventlog.Payload { return prdomain.IssueLabeled{Repo: repo, Number: number, Label: l} })...)
	}
	if input.AssigneeIds != nil {
		want, err := r.usersOfNodes(ctx, input.AssigneeIds)
		if err != nil {
			return nil, err
		}
		events = append(events, replaceSet(assignees, want,
			func(u string) eventlog.Payload { return prdomain.IssueUnassigned{Repo: repo, Number: number, User: u} },
			func(u string) eventlog.Payload { return prdomain.IssueAssigned{Repo: repo, Number: number, User: u} })...)
	}
	if ms, set := input.MilestoneID.ValueOK(); set {
		ps, err := r.milestoneUpdate(ctx, is, ms)
		if err != nil {
			return nil, err
		}
		events = append(events, ps...)
	}
	return events, nil
}

// ClosePullRequest closes an open pull request (pr_closed); a closed one is
// left as it is (believed, as closeIssue's and REST's). A merged one is not
// implemented.
func (m mutationResolver) ClosePullRequest(ctx context.Context, input model.ClosePullRequestInput) (*model.ClosePullRequestPayload, error) {
	pr, err := m.r.toggleState(ctx, "ClosePullRequest", input.PullRequestID, prdomain.Open)
	if err != nil {
		return nil, err
	}
	return &model.ClosePullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}

// ReopenPullRequest reopens a closed pull request (pr_reopened); an open
// one is left as it is (believed, as reopenIssue's). A merged one is not
// implemented.
func (m mutationResolver) ReopenPullRequest(ctx context.Context, input model.ReopenPullRequestInput) (*model.ReopenPullRequestPayload, error) {
	pr, err := m.r.toggleState(ctx, "ReopenPullRequest", input.PullRequestID, prdomain.Closed)
	if err != nil {
		return nil, err
	}
	return &model.ReopenPullRequestPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}

// toggleState closes (from open) or reopens (from closed) the pull
// request, and reads it back.
func (r *Resolver) toggleState(ctx context.Context, mutation, id string, from prdomain.State) (*model.PullRequest, error) {
	field := lowerFirst(mutation)
	p, err := r.lifecyclePull(ctx, field, id)
	if err != nil {
		return nil, err
	}
	if p.State == prdomain.Merged {
		return nil, notImplementedArg("Mutation." + field + " of a merged pull request")
	}
	if p.State == from {
		var ev eventlog.Payload = prdomain.PRClosed{Repo: p.Repo, Number: p.Number}
		if from == prdomain.Closed {
			ev = prdomain.PRReopened{Repo: p.Repo, Number: p.Number}
		}
		if err := r.command(ctx, "Mutation."+field, ev, pullRefusals(ctx, mutation, id)); err != nil {
			return nil, err
		}
	}
	return r.pullByID(ctx, p.ID)
}

// requestsPage is how many review requests a page of reviewRequestsOf
// reads.
const requestsPage = 100

// asked is who is asked to review a pull request now, as the viewer sees it.
type asked struct {
	users []string // logins
	teams []string // slugs
	// anyTeam is whether any team is asked, seen or not.
	anyTeam bool
}

// reviewRequestsOf reads who is asked to review p.
func (r *Resolver) reviewRequestsOf(ctx context.Context, p prproj.Pull) (asked, error) {
	v := viewerOf(ctx)
	var out asked
	page := projection.PageArgs{Size: requestsPage}
	for {
		got, err := r.pulls.ReviewRequests(ctx, v, p.ID, page)
		if err != nil {
			return asked{}, fmt.Errorf("twin: review requests: %w", err)
		}
		for _, q := range got.Items {
			switch {
			case q.Hidden:
			case q.Team != nil:
				out.teams = append(out.teams, q.Team.Slug)
			default:
				out.users = append(out.users, q.Reviewer.Login)
			}
		}
		if !got.HasNext || got.EndCursor == "" {
			break
		}
		page.After = got.EndCursor
	}
	var err error
	if out.anyTeam, err = r.pulls.TeamReviewRequested(ctx, v, p.ID); err != nil {
		return asked{}, fmt.Errorf("twin: team review requests: %w", err)
	}
	return out, nil
}

// folded says whether list holds s, case folded.
func folded(list []string, s string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return orgdomain.Fold(x) == orgdomain.Fold(s) })
}

// reviewRequest is a review request mutation's input, resolved: the users'
// logins and the teams' slugs, each once.
type reviewRequest struct {
	users, teams []string
	union        bool
}

// requestReviews asks the users and teams in req to review p: added to
// who is asked with union, or replacing them without (removals first, in
// the order asked, then additions in the order sent, users before teams).
// Someone asked already and asked again is left as asked (believed: the
// input is a set). Not implemented: naming no one (GitHub's answer isn't
// captured, as REST's), and replacing while a team is asked (whether a
// team the viewer can't see would be taken off isn't known).
func (r *Resolver) requestReviews(ctx context.Context, mutation string, p prproj.Pull, req reviewRequest) error {
	field := lowerFirst(mutation)
	if len(req.users) == 0 && len(req.teams) == 0 {
		return notImplementedArg("Mutation." + field + ": GitHub's answer to a review request naming no reviewer")
	}
	if !p.Repository.Permission.AtLeast(orgdomain.Write) {
		return noPermission(viewerOf(ctx), mutation)
	}
	now, err := r.reviewRequestsOf(ctx, p)
	if err != nil {
		return err
	}
	if !req.union && now.anyTeam {
		return notImplementedArg("Mutation." + field + " replacing review requests while a team is asked")
	}
	var events []eventlog.Payload
	var rfs []refusals
	ni := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	user := refusals{
		notAllowed: ni("asking a user who can't see the repository"),
		invalid:    ni("asking the pull request's author to review it"),
		reference:  ni("asking a reviewer who isn't a user"),
		exists:     ni("asking a user already asked to review"),
		blocked:    ni("a review request by a user the repository's owner blocked"),
	}
	team := refusals{
		notAllowed: ni("asking a team without access to the repository"),
		invalid:    ni("asking a team with review assignment on, whose members GitHub asks in its place"),
		reference:  ni("asking a team the caller can't see"),
		exists:     ni("asking a team already asked to review"),
		blocked:    ni("a review request by a user the repository's owner blocked"),
	}
	if !req.union {
		for _, login := range now.users {
			if !folded(req.users, login) {
				events = append(events, prdomain.PRReviewRequestRemoved{Repo: p.Repo, Number: p.Number, Reviewer: login})
				rfs = append(rfs, refusals{reference: ni("removing a review request that isn't there")})
			}
		}
	}
	for _, login := range req.users {
		if !folded(now.users, login) {
			events = append(events, prdomain.PRReviewRequested{Repo: p.Repo, Number: p.Number, Reviewer: login})
			rfs = append(rfs, user)
		}
	}
	for _, slug := range req.teams {
		if !folded(now.teams, slug) {
			events = append(events, prdomain.PRReviewRequested{Repo: p.Repo, Number: p.Number, Team: slug})
			rfs = append(rfs, team)
		}
	}
	return r.commandAll(ctx, "Mutation."+field, events, rfs)
}

// reviewRequestPayload is the pull request and the actor after a review
// request mutation.
func (r *Resolver) reviewRequestPayload(ctx context.Context, p prproj.Pull) (*model.PullRequest, model.Actor, error) {
	pr, err := r.pullByID(ctx, p.ID)
	if err != nil {
		return nil, nil, err
	}
	actor, err := r.viewerActor(ctx)
	if err != nil {
		return nil, nil, err
	}
	return pr, actor, nil
}

// teamOfNode is the slug of the team a team ID names, which must be of the
// repository's organisation.
func (r *Resolver) teamOfNode(ctx context.Context, field string, repo orgproj.Repo, id string) (string, error) {
	if kind, _, _, err := ids.ParseRepoNode(id); err == nil && kind != ids.Team {
		return "", notImplementedArg("Mutation." + field + " of a reviewer node that isn't a team")
	}
	t, err := r.teamByNode(ctx, id)
	if err != nil {
		return "", err
	}
	if t.Org.ID != repo.Owner.ID {
		return "", notImplementedArg("Mutation." + field + ": GitHub's answer to asking a team of another organisation")
	}
	return t.Slug, nil
}

// distinctFolded is list with each name once, case folded, in order.
func distinctFolded(list []string) []string {
	var out []string
	for _, s := range list {
		if !folded(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// RequestReviews asks users and teams, by node ID, to review a pull request
// (believed: REST's pulls/request-reviewers, captured, as the same write).
// Bots are not implemented.
func (m mutationResolver) RequestReviews(ctx context.Context, input model.RequestReviewsInput) (*model.RequestReviewsPayload, error) {
	const mutation, field = "RequestReviews", "requestReviews"
	if len(input.BotIds) > 0 {
		return nil, notImplementedArg("Mutation." + field + " of a bot")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	req := reviewRequest{union: input.Union != nil && *input.Union}
	users, err := m.r.usersOfNodes(ctx, input.UserIds)
	if err != nil {
		return nil, err
	}
	req.users = users
	if req.teams, err = m.r.teamsOfNodes(ctx, field, p.Repository, input.TeamIds); err != nil {
		return nil, err
	}
	if err := m.r.requestReviews(ctx, mutation, p, req); err != nil {
		return nil, err
	}
	pr, actor, err := m.r.reviewRequestPayload(ctx, p)
	if err != nil {
		return nil, err
	}
	edge, err := m.r.requestedReviewersEdge(ctx, req.users)
	if err != nil {
		return nil, err
	}
	return &model.RequestReviewsPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor, RequestedReviewersEdge: edge}, nil
}

// RequestReviewsByLogin is requestReviews by login and "org/team-slug"
// (believed). A login that is no user, a team of another organisation or
// one the viewer can't see, and bots are not implemented.
func (m mutationResolver) RequestReviewsByLogin(ctx context.Context, input model.RequestReviewsByLoginInput) (*model.RequestReviewsByLoginPayload, error) {
	const mutation, field = "RequestReviewsByLogin", "requestReviewsByLogin"
	if len(input.BotLogins) > 0 {
		return nil, notImplementedArg("Mutation." + field + " of a bot")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	req := reviewRequest{union: input.Union != nil && *input.Union}
	for _, login := range distinctFolded(input.UserLogins) {
		a, err := m.r.reader.User(ctx, login)
		if err != nil {
			return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a reviewer who isn't a user")
		}
		req.users = append(req.users, a.Login)
	}
	for _, s := range distinctFolded(input.TeamSlugs) {
		org, slug, ok := strings.Cut(s, "/")
		if !ok || orgdomain.Fold(org) != orgdomain.Fold(p.Repository.Owner.Login) {
			return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a team slug not of the repository's organisation")
		}
		t, err := m.r.reader.Team(ctx, viewerOf(ctx), org, slug)
		if err != nil {
			return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to asking a team the caller can't see")
		}
		req.teams = append(req.teams, t.Slug)
	}
	if err := m.r.requestReviews(ctx, mutation, p, req); err != nil {
		return nil, err
	}
	pr, actor, err := m.r.reviewRequestPayload(ctx, p)
	if err != nil {
		return nil, err
	}
	edge, err := m.r.requestedReviewersEdge(ctx, req.users)
	if err != nil {
		return nil, err
	}
	return &model.RequestReviewsByLoginPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor, RequestedReviewersEdge: edge}, nil
}

// RerequestReviews asks users and teams who have reviewed to review again: a
// pr_review_requested for each (pullwrite.Rerequest, shared with REST's
// pulls/rerequest-reviewers; believed). A user who hasn't reviewed, a team no
// review was made for, one already asked, bots and naming no one are not implemented.
func (m mutationResolver) RerequestReviews(ctx context.Context, input model.RerequestReviewsInput) (*model.RerequestReviewsPayload, error) {
	const mutation, field = "RerequestReviews", "rerequestReviews"
	switch {
	case len(input.BotIds) > 0:
		return nil, notImplementedArg("Mutation." + field + " of a bot")
	case len(input.UserIds) == 0 && len(input.TeamIds) == 0:
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a rerequest naming no reviewer")
	}
	p, err := m.r.lifecyclePull(ctx, field, input.PullRequestID)
	if err != nil {
		return nil, err
	}
	users, err := m.r.usersOfNodes(ctx, input.UserIds)
	if err != nil {
		return nil, err
	}
	teams, err := m.r.teamsOfNodes(ctx, field, p.Repository, input.TeamIds)
	if err != nil {
		return nil, err
	}
	if !p.Repository.Permission.AtLeast(orgdomain.Write) {
		return nil, noPermission(viewerOf(ctx), mutation)
	}
	now, err := m.r.reviewRequestsOf(ctx, p)
	if err != nil {
		return nil, err
	}
	events, rfs, err := m.r.rerequests(ctx, field, p, now, users, teams)
	if err != nil {
		return nil, err
	}
	if err := m.r.commandAll(ctx, "Mutation."+field, events, rfs); err != nil {
		return nil, err
	}
	pr, actor, err := m.r.reviewRequestPayload(ctx, p)
	if err != nil {
		return nil, err
	}
	edge, err := m.r.requestedReviewersEdge(ctx, users)
	if err != nil {
		return nil, err
	}
	return &model.RerequestReviewsPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr, Actor: actor, RequestedReviewersEdge: edge}, nil
}

// teamsOfNodes are the slugs of the teams that IDs name (teamOfNode), each once.
func (r *Resolver) teamsOfNodes(ctx context.Context, field string, repo orgproj.Repo, nodes []string) ([]string, error) {
	out := make([]string, 0, len(nodes))
	for _, id := range nodes {
		slug, err := r.teamOfNode(ctx, field, repo, id)
		if err != nil {
			return nil, err
		}
		out = append(out, slug)
	}
	return distinctFolded(out), nil
}

// rerequests asks each user, and then each team, to review p again, or refuses
// one who hasn't reviewed it or is asked now.
func (r *Resolver) rerequests(ctx context.Context, field string, p prproj.Pull, now asked, users, teams []string) ([]eventlog.Payload, []refusals, error) {
	events := make([]eventlog.Payload, 0, len(users)+len(teams))
	rfs := make([]refusals, 0, len(users)+len(teams))
	for _, login := range users {
		reviewed, err := r.hasReviewed(ctx, p, login)
		if err != nil {
			return nil, nil, err
		}
		if u := pullwrite.Rerequest(login, reviewed, folded(now.users, login)); u != nil {
			return nil, nil, unsupportedArg(field, u)
		}
		events = append(events, prdomain.PRReviewRequested{Repo: p.Repo, Number: p.Number, Reviewer: login})
		rfs = append(rfs, refusals{
			notAllowed: func() error {
				return notImplementedArg("Mutation." + field + ": GitHub's answer to rerequesting a user who can no longer see the repository")
			},
			blocked: func() error {
				return notImplementedArg("Mutation." + field + ": GitHub's answer to a rerequest by a user the repository's owner blocked")
			},
		})
	}
	for _, slug := range teams {
		reviewed, err := r.pulls.TeamReviewed(ctx, viewerOf(ctx), p.ID, slug)
		if err != nil {
			return nil, nil, fmt.Errorf("twin: reviews for a team: %w", err)
		}
		if u := pullwrite.RerequestTeam(slug, reviewed, folded(now.teams, slug)); u != nil {
			return nil, nil, unsupportedArg(field, u)
		}
		events = append(events, prdomain.PRReviewRequested{Repo: p.Repo, Number: p.Number, Team: slug})
		rfs = append(rfs, refusals{
			notAllowed: func() error {
				return notImplementedArg("Mutation." + field + ": GitHub's answer to rerequesting a team without access to the repository")
			},
			invalid: func() error {
				return notImplementedArg("Mutation." + field + ": GitHub's answer to asking a team with review assignment on, whose members GitHub asks in its place")
			},
			blocked: func() error {
				return notImplementedArg("Mutation." + field + ": GitHub's answer to a rerequest by a user the repository's owner blocked")
			},
		})
	}
	return events, rfs, nil
}

// hasReviewed says whether login has submitted a review of p (any state
// but pending).
func (r *Resolver) hasReviewed(ctx context.Context, p prproj.Pull, login string) (bool, error) {
	got, err := r.pulls.Reviews(ctx, viewerOf(ctx), p.ID, prproj.ReviewQuery{
		Page:   projection.PageArgs{Size: 1},
		States: []prproj.ReviewState{prproj.ReviewApproved, prproj.ReviewChangesRequested, prproj.ReviewCommented, prproj.ReviewDismissed},
		Author: login,
	})
	if err != nil {
		return false, fmt.Errorf("twin: %s's reviews: %w", login, err)
	}
	return len(got.Items) > 0, nil
}
