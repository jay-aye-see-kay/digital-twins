package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The issue mutations (card 092, docs/domain-issues.md): createIssue,
// updateIssue, closeIssue, reopenIssue, lockLockable and unlockLockable (an
// issue's or a pull request's), updateIssueIssueType, deleteIssue and
// transferIssue, on prdomain's issue events. Recorded in issues-graphql:
//
//   - an ID that doesn't decode is NOT_FOUND "Could not resolve to a node
//     with the global id of 'x'" with no full stop, one that decodes and
//     finds nothing the viewer sees the same with one (019, 020, 039, 044);
//   - a blank title is UNPROCESSABLE "Title can't be blank" beside a payload
//     of nulls, not a null payload (018, 033);
//   - someone the domain refuses is FORBIDDEN "<login> does not have the
//     correct permissions to execute `UpdateIssue`" (030, 042, 050), but a
//     delete by anyone but an admin is NOT_FOUND (166, 167);
//   - writing what is already so (the same body, a lock of a locked issue,
//     an unlock of an unlocked one) answers as a write and changes nothing
//     (024, 047, 052).
//
// A write of several causes (updateIssue's title, labels and state) appends
// one event per cause, all or none, in the order the fields are listed here,
// after every ID has been resolved. Believed: what GitHub answers an input the domain
// refuses for any other reason, which is NOT_IMPLEMENTED.

// blankTitle is GitHub's refusal of an empty title (captured).
const blankTitle = "Title can't be blank"

// nodeMissing is node(id:)'s NOT_FOUND for an ID a mutation names: with a
// full stop for an ID that decodes, without for one that doesn't
// (captured).
func nodeMissing(id string) error {
	if _, _, err := ids.ParseNode(id); err == nil {
		return notFound("Could not resolve to a node with the global id of '%s'.", id)
	}
	if _, _, _, err := ids.ParseRepoNode(id); err == nil {
		return notFound("Could not resolve to a node with the global id of '%s'.", id)
	}
	if _, _, err := ids.ParseRefNode(id); err == nil {
		return notFound("Could not resolve to a node with the global id of '%s'.", id)
	}
	return notFound("Could not resolve to a node with the global id of '%s'", id)
}

// besidePayload adds err at the mutation's path, for the errors GitHub gives
// beside a payload of nulls rather than a null payload (UNPROCESSABLE,
// captured); the mutation returns the payload with nil error.
func besidePayload(ctx context.Context, err error) {
	var gerr *gqlerror.Error
	if !errors.As(err, &gerr) {
		gqlgen.AddError(ctx, ownFault(err))
		return
	}
	fc := gqlgen.GetFieldContext(ctx)
	gerr.Path = ast.Path{ast.PathName(fc.Field.Alias)}
	if p := fc.Field.Position; p != nil {
		gerr.Locations = []gqlerror.Location{{Line: p.Line, Column: p.Column}}
	}
	gqlgen.AddError(ctx, gerr)
}

// issueRefusals are what an issue mutation answers the domain's refusals:
// FORBIDDEN for who may not (captured), NOT_FOUND for what isn't there as
// the viewer sees it, and NOT_IMPLEMENTED for an input it refuses and for a
// blocked viewer, whose answers weren't recorded.
func issueRefusals(ctx context.Context, mutation, id string) refusals {
	return refusals{
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		reference:  func() error { return nodeMissing(id) },
		invalid: func() error {
			return notImplementedArg("Mutation." + lowerFirst(mutation) + " with an input the twin refuses")
		},
		// The repository's owner blocked the viewer (review fixes for 091:
		// the domain refuses a blocked user's issue_opened; no capture
		// blocked anyone, so GitHub's answer isn't known).
		blocked: func() error {
			return notImplementedArg("Mutation." + lowerFirst(mutation) + " by a user the repository's owner blocked")
		},
	}
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// repoOfNode is the repository a repositoryId names, as the viewer sees it.
func (r *Resolver) repoOfNode(ctx context.Context, id string) (orgproj.Repo, error) {
	kind, n, err := ids.ParseNode(id)
	if err != nil || kind != ids.Repository {
		return orgproj.Repo{}, nodeMissing(id)
	}
	repo, err := r.repoByNode(ctx, id, n)
	if err != nil {
		return orgproj.Repo{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return repo, nil
}

// issueOfNode is the plain issue an issue ID names, as the viewer sees it.
func (r *Resolver) issueOfNode(ctx context.Context, id string) (prproj.Issue, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.Issue {
		return prproj.Issue{}, nodeMissing(id)
	}
	is, err := r.pulls.IssueByID(ctx, viewerOf(ctx), n)
	if err == nil && (is.IsPull() || is.RepoID != repoID) {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return prproj.Issue{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return is, nil
}

// labelOfNode is the name of the repository's label a label ID names.
func (r *Resolver) labelOfNode(ctx context.Context, repo orgproj.Repo, id string) (string, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.Label || repoID != repo.ID {
		return "", nodeMissing(id)
	}
	l, err := r.pulls.RepoLabelByID(ctx, viewerOf(ctx), repo.FullName(), n)
	if err != nil {
		return "", fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return l.Name, nil
}

// milestoneOfNode is the number of the repository's milestone a milestone ID
// names.
func (r *Resolver) milestoneOfNode(ctx context.Context, repo orgproj.Repo, id string) (int, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.Milestone || repoID != repo.ID {
		return 0, nodeMissing(id)
	}
	m, err := r.pulls.RepoMilestoneByID(ctx, viewerOf(ctx), repo.FullName(), n)
	if err != nil {
		return 0, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return m.Number, nil
}

// userOfNode is the login of the user an assignee ID names.
func (r *Resolver) userOfNode(ctx context.Context, id string) (string, error) {
	kind, n, err := ids.ParseNode(id)
	if err != nil || kind != ids.User {
		return "", nodeMissing(id)
	}
	a, err := r.reader.AccountByID(ctx, n, orgproj.KindUser)
	if err != nil {
		return "", fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return a.Login, nil
}

// typeOfNode is the name of the repository owner's issue type a type ID
// names (another organisation's is not found).
func (r *Resolver) typeOfNode(ctx context.Context, repo orgproj.Repo, id string) (string, error) {
	kind, orgID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.IssueType || orgID != repo.Owner.ID {
		return "", nodeMissing(id)
	}
	t, err := r.reader.IssueTypeByID(ctx, orgID, n)
	if err != nil {
		return "", fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return t.Name, nil
}

// labelsOfNodes and usersOfNodes resolve a list of IDs, in order.
func (r *Resolver) labelsOfNodes(ctx context.Context, repo orgproj.Repo, nodeIDs []string) ([]string, error) {
	out := make([]string, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		name, err := r.labelOfNode(ctx, repo, id)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(out, func(s string) bool { return orgdomain.Fold(s) == orgdomain.Fold(name) }) {
			out = append(out, name)
		}
	}
	return out, nil
}

func (r *Resolver) usersOfNodes(ctx context.Context, nodeIDs []string) ([]string, error) {
	out := make([]string, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		login, err := r.userOfNode(ctx, id)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(out, func(s string) bool { return orgdomain.Fold(s) == orgdomain.Fold(login) }) {
			out = append(out, login)
		}
	}
	return out, nil
}

// issueRead is the issue with the database ID read back for a payload.
func (r *Resolver) issueRead(ctx context.Context, id int64) (*model.Issue, error) {
	v := viewerOf(ctx)
	is, err := r.pulls.IssueByID(ctx, v, id)
	if err != nil {
		return nil, fmt.Errorf("twin: the issue just written: %w", err)
	}
	return issueModel(is, v)
}

// CreateIssue opens a plain issue. Labels, assignees, a milestone and a
// type are dropped for a viewer without triage, as GitHub drops them
// (captured on REST, card 089; believed here). Projects, templates, a
// parent, issue fields, a status and agent assignment are not implemented.
func (m mutationResolver) CreateIssue(ctx context.Context, input model.CreateIssueInput) (*model.CreateIssuePayload, error) {
	const mutation = "CreateIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if len(input.ProjectIds) > 0 || len(input.ProjectV2Ids) > 0 || input.IssueTemplate != nil || input.ParentIssueID != nil ||
		len(input.IssueFields) > 0 || input.StatusID != nil || input.AgentAssignment != nil {
		return nil, notImplementedArg("Mutation.createIssue with projects, a template, a parent, issue fields, a status or an agent")
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	p := prdomain.IssueOpened{Repo: repo.FullName(), Title: input.Title, Body: deref(input.Body)}
	if p.Labels, err = m.r.labelsOfNodes(ctx, repo, input.LabelIds); err != nil {
		return nil, err
	}
	if p.Assignees, err = m.r.usersOfNodes(ctx, input.AssigneeIds); err != nil {
		return nil, err
	}
	if input.MilestoneID != nil {
		if p.Milestone, err = m.r.milestoneOfNode(ctx, repo, *input.MilestoneID); err != nil {
			return nil, err
		}
	}
	if input.IssueTypeID != nil {
		if p.Type, err = m.r.typeOfNode(ctx, repo, *input.IssueTypeID); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(input.Title) == "" {
		besidePayload(ctx, unprocessable(blankTitle))
		return &model.CreateIssuePayload{ClientMutationID: input.ClientMutationID}, nil
	}
	if !repo.Permission.AtLeast(orgdomain.Triage) {
		p.Labels, p.Assignees, p.Milestone, p.Type = nil, nil, 0, ""
	}
	if err := m.r.mayAssign(ctx, lowerFirst(mutation), repo, []eventlog.Payload{p}); err != nil {
		return nil, err
	}
	ev, err := m.r.commandEvent(ctx, "Mutation.createIssue", p, issueRefusals(ctx, mutation, input.RepositoryID))
	if err != nil {
		return nil, err
	}
	is, err := m.r.issueRead(ctx, ids.Child(ev.Seq, 1))
	if err != nil {
		return nil, err
	}
	return &model.CreateIssuePayload{ClientMutationID: input.ClientMutationID, Issue: is}, nil
}

// issueWrites appends an issue mutation's events in order, all or none and as
// one request on the clock, mapping a refusal of any of them as the mutation
// does.
func (r *Resolver) issueWrites(ctx context.Context, field string, rf refusals, events []eventlog.Payload) error {
	return r.commandAll(ctx, field, events, slices.Repeat([]refusals{rf}, len(events)))
}

// currentFacets are the issue's labels' names and assignees' logins now.
func (r *Resolver) currentFacets(ctx context.Context, issueID int64) (labels, assignees []string, err error) {
	v := viewerOf(ctx)
	all := projection.PageArgs{Size: 1000}
	ls, err := r.pulls.Labels(ctx, v, issueID, prproj.LabelsByCreated, false, all)
	if err != nil {
		return nil, nil, fmt.Errorf("twin: %w", err)
	}
	for _, l := range ls.Items {
		labels = append(labels, l.Name)
	}
	as, err := r.pulls.Assignees(ctx, v, issueID, all)
	if err != nil {
		return nil, nil, fmt.Errorf("twin: %w", err)
	}
	for _, a := range as.Items {
		assignees = append(assignees, a.Login)
	}
	return labels, assignees, nil
}

// replaceSet is the events that make have into want (folded names):
// removals in have's order, then additions in want's.
func replaceSet(have, want []string, remove, add func(string) eventlog.Payload) []eventlog.Payload {
	in := func(list []string, s string) bool {
		return slices.ContainsFunc(list, func(x string) bool { return orgdomain.Fold(x) == orgdomain.Fold(s) })
	}
	var out []eventlog.Payload
	for _, h := range have {
		if !in(want, h) {
			out = append(out, remove(h))
		}
	}
	for _, w := range want {
		if !in(have, w) {
			out = append(out, add(w))
		}
	}
	return out
}

// mayUpdateIssue refuses an update, a close or a reopen of a plain issue by a viewer blocked,
// where the issue's rules would take it (notBlocked): anyone else is refused as they are
// without a block. edits says it changes the title or body, which the block of the issue's
// author is about too.
func (r *Resolver) mayUpdateIssue(ctx context.Context, mutation string, is prproj.Issue, edits bool) error {
	s := issueStanding(viewerOf(ctx), is)
	if !s.ChangeState() {
		return nil
	}
	var author blocks.Blocker
	if edits && s.Edit() {
		author = blocks.Issue(is)
	}
	return r.notBlocked(ctx, lowerFirst(mutation), is.Repository, author)
}

// UpdateIssue changes what the input sets, each to its cause, leaving out
// what is already so (captured: the same body again doesn't bump, 024).
// labelIds and assigneeIds replace the issue's (captured, 025 and 026); a
// null milestoneId or issueTypeId removes it (027 captured; the type's
// believed); state closes as completed or reopens (031, 032). The newer
// inputs (assignees, labels, issueType, stateInput), projects, issue fields
// and agent assignment are not implemented.
func (m mutationResolver) UpdateIssue(ctx context.Context, input model.UpdateIssueInput) (*model.UpdateIssuePayload, error) {
	const mutation = "UpdateIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if len(input.Assignees) > 0 || len(input.Labels) > 0 || input.IssueType != nil || input.StateInput != nil ||
		len(input.ProjectIds) > 0 || len(input.IssueFieldUpdates) > 0 || input.AgentAssignment != nil {
		return nil, notImplementedArg("Mutation.updateIssue with assignees, labels, issueType or stateInput, projects, issue fields or an agent")
	}
	is, err := m.r.issueOfNode(ctx, input.ID)
	if err != nil {
		return nil, err
	}
	if err := m.r.mayUpdateIssue(ctx, mutation, is, input.Title != nil || input.Body != nil); err != nil {
		return nil, err
	}
	events, err := m.r.issueUpdates(ctx, is, input)
	if err != nil {
		return nil, err
	}
	if input.Title != nil && strings.TrimSpace(*input.Title) == "" {
		besidePayload(ctx, unprocessable(blankTitle))
		return &model.UpdateIssuePayload{ClientMutationID: input.ClientMutationID}, nil
	}
	if err := m.r.mayAssign(ctx, lowerFirst(mutation), is.Repository, events); err != nil {
		return nil, err
	}
	if err := m.r.issueWrites(ctx, "Mutation.updateIssue", issueRefusals(ctx, mutation, input.ID), events); err != nil {
		return nil, err
	}
	out, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	return &model.UpdateIssuePayload{ClientMutationID: input.ClientMutationID, Issue: out}, nil
}

// issueUpdates are the events updateIssue's input makes of the issue as it
// is: an edit, the labels and assignees replaced, the milestone, the state
// and the type, each only if it changes something.
func (r *Resolver) issueUpdates(ctx context.Context, is prproj.Issue, input model.UpdateIssueInput) ([]eventlog.Payload, error) {
	repo, number := is.Repo, is.Number
	var events []eventlog.Payload
	edit := prdomain.IssueEdited{Repo: repo, Number: number}
	if input.Title != nil && *input.Title != is.Title {
		edit.Title = input.Title
	}
	if input.Body != nil && *input.Body != deref(is.Body) {
		edit.Body = input.Body
	}
	if edit.Title != nil || edit.Body != nil {
		events = append(events, edit)
	}
	labels, assignees, err := r.currentFacets(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	if input.LabelIds != nil {
		want, err := r.labelsOfNodes(ctx, is.Repository, input.LabelIds)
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
	if input.State != nil {
		switch {
		case *input.State == model.IssueStateClosed && is.State == prdomain.Open:
			events = append(events, prdomain.IssueClosed{Repo: repo, Number: number})
		case *input.State == model.IssueStateOpen && is.State == prdomain.Closed:
			events = append(events, prdomain.IssueReopened{Repo: repo, Number: number})
		}
	}
	if t, set := input.IssueTypeID.ValueOK(); set {
		ps, err := r.typeUpdate(ctx, is, t)
		if err != nil {
			return nil, err
		}
		events = append(events, ps...)
	}
	return events, nil
}

// milestoneUpdate is the event that puts the issue in the milestone an ID
// names, or takes it out of its milestone for nil; none if it is already so.
func (r *Resolver) milestoneUpdate(ctx context.Context, is prproj.Issue, id *string) ([]eventlog.Payload, error) {
	if id == nil {
		if is.Milestone == nil {
			return nil, nil
		}
		return []eventlog.Payload{prdomain.IssueDemilestoned{Repo: is.Repo, Number: is.Number}}, nil
	}
	n, err := r.milestoneOfNode(ctx, is.Repository, *id)
	if err != nil {
		return nil, err
	}
	if is.Milestone != nil && is.Milestone.Number == n {
		return nil, nil
	}
	return []eventlog.Payload{prdomain.IssueMilestoned{Repo: is.Repo, Number: is.Number, Milestone: n}}, nil
}

// typeUpdate is the event that gives the issue the type an ID names, or
// removes its type for nil; none if it is already so.
func (r *Resolver) typeUpdate(ctx context.Context, is prproj.Issue, id *string) ([]eventlog.Payload, error) {
	if id == nil {
		if is.TypeID == 0 {
			return nil, nil
		}
		return []eventlog.Payload{prdomain.IssueTypeChanged{Repo: is.Repo, Number: is.Number}}, nil
	}
	name, err := r.typeOfNode(ctx, is.Repository, *id)
	if err != nil {
		return nil, err
	}
	if _, _, n, _ := ids.ParseRepoNode(*id); n == is.TypeID {
		return nil, nil
	}
	return []eventlog.Payload{prdomain.IssueTypeChanged{Repo: is.Repo, Number: is.Number, Type: name}}, nil
}

// closeReason is the domain's reason of closeIssue's stateReason: completed
// by default (captured, 035), and duplicate when a duplicate is named
// without one (believed).
func closeReason(r *model.IssueClosedStateReason, duplicate bool) prdomain.StateReason {
	switch {
	case r != nil:
		return prdomain.StateReason(strings.ToLower(string(*r)))
	case duplicate:
		return prdomain.Duplicate
	}
	return prdomain.Completed
}

// CloseIssue closes a plain issue with a reason, or changes a closed one's
// reason, which keeps closedAt (captured, 036). Closing it as it already is
// changes nothing (believed). A duplicate must be another issue of the same
// repository; one elsewhere, and a suggestion's confidence and rationale,
// are not implemented.
func (m mutationResolver) CloseIssue(ctx context.Context, input model.CloseIssueInput) (*model.CloseIssuePayload, error) {
	const mutation = "CloseIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if input.Confidence != nil || input.IsSuggestion != nil || input.Rationale != nil {
		return nil, notImplementedArg("Mutation.closeIssue as a suggestion")
	}
	is, err := m.r.issueOfNode(ctx, input.IssueID)
	if err != nil {
		return nil, err
	}
	if err := m.r.mayUpdateIssue(ctx, mutation, is, false); err != nil {
		return nil, err
	}
	p := prdomain.IssueClosed{Repo: is.Repo, Number: is.Number, Reason: closeReason(input.StateReason, input.DuplicateIssueID != nil)}
	if input.DuplicateIssueID != nil {
		dup, err := m.r.issueOfNode(ctx, *input.DuplicateIssueID)
		if err != nil {
			return nil, err
		}
		if dup.RepoID != is.RepoID {
			return nil, notImplementedArg("Mutation.closeIssue as a duplicate of another repository's issue")
		}
		p.DuplicateOf = dup.Number
	}
	var ev eventlog.Payload = p
	switch {
	case is.State == prdomain.Closed && is.StateReason == p.Reason && is.DuplicateOf == p.DuplicateOf:
		ev = nil
	case is.State == prdomain.Closed:
		// A closed issue's reason changes (card 091's issue_reason_changed).
		ev = prdomain.IssueReasonChanged{Repo: is.Repo, Number: is.Number, Reason: p.Reason, DuplicateOf: p.DuplicateOf}
	}
	if ev != nil {
		if err := m.r.command(ctx, "Mutation.closeIssue", ev, issueRefusals(ctx, mutation, input.IssueID)); err != nil {
			return nil, err
		}
	}
	out, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	return &model.CloseIssuePayload{ClientMutationID: input.ClientMutationID, Issue: out}, nil
}

// UnmarkIssueAsDuplicate takes back a plain issue's duplicate mark: it
// stays closed as a duplicate, of no issue (believed: no capture shows one
// that worked, card 050's used charlie's shadowed issue). An issue or pull
// request not marked as a duplicate of the canonical one, and a pull
// request either side, are not implemented.
func (m mutationResolver) UnmarkIssueAsDuplicate(ctx context.Context, input model.UnmarkIssueAsDuplicateInput) (*model.UnmarkIssueAsDuplicatePayload, error) {
	const mutation = "UnmarkIssueAsDuplicate"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	for _, id := range []string{input.DuplicateID, input.CanonicalID} {
		if kind, _, _, err := ids.ParseRepoNode(id); err == nil && kind == ids.PullRequest {
			return nil, notImplementedArg("Mutation.unmarkIssueAsDuplicate of a pull request")
		}
	}
	is, err := m.r.issueOfNode(ctx, input.DuplicateID)
	if err != nil {
		return nil, err
	}
	canon, err := m.r.issueOfNode(ctx, input.CanonicalID)
	if err != nil {
		return nil, err
	}
	if err := m.r.mayUpdateIssue(ctx, mutation, is, false); err != nil {
		return nil, err
	}
	if is.State != prdomain.Closed || is.StateReason != prdomain.Duplicate || canon.RepoID != is.RepoID || is.DuplicateOf != canon.Number {
		return nil, notImplementedArg("Mutation.unmarkIssueAsDuplicate of an issue not marked as the canonical one's duplicate")
	}
	p := prdomain.IssueReasonChanged{Repo: is.Repo, Number: is.Number, Reason: prdomain.Duplicate}
	if err := m.r.command(ctx, "Mutation.unmarkIssueAsDuplicate", p, issueRefusals(ctx, mutation, input.DuplicateID)); err != nil {
		return nil, err
	}
	out, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	return &model.UnmarkIssueAsDuplicatePayload{ClientMutationID: input.ClientMutationID, Duplicate: out}, nil
}

// ReopenIssue reopens a closed plain issue (captured, 037); an open one is
// left as it is (believed).
func (m mutationResolver) ReopenIssue(ctx context.Context, input model.ReopenIssueInput) (*model.ReopenIssuePayload, error) {
	const mutation = "ReopenIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, err := m.r.issueOfNode(ctx, input.IssueID)
	if err != nil {
		return nil, err
	}
	if err := m.r.mayUpdateIssue(ctx, mutation, is, false); err != nil {
		return nil, err
	}
	if is.State == prdomain.Closed {
		if err := m.r.command(ctx, "Mutation.reopenIssue", prdomain.IssueReopened{Repo: is.Repo, Number: is.Number},
			issueRefusals(ctx, mutation, input.IssueID)); err != nil {
			return nil, err
		}
	}
	out, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	return &model.ReopenIssuePayload{ClientMutationID: input.ClientMutationID, Issue: out}, nil
}

// lockable is the issue or pull request a lockableId names, as the viewer
// sees it, and a read of it as a Lockable for the payload.
type lockable struct {
	repo   string
	number int
	locked bool
	perm   orgdomain.Permission // the viewer's on the repository
	read   func() (model.Lockable, error)
}

func (r *Resolver) lockableOfNode(ctx context.Context, id string) (lockable, error) {
	v := viewerOf(ctx)
	kind, repoID, n, err := ids.ParseRepoNode(id)
	switch {
	case err == nil && kind == ids.Issue:
		is, err := r.issueOfNode(ctx, id)
		if err != nil {
			return lockable{}, err
		}
		return lockable{repo: is.Repo, number: is.Number, locked: is.Locked, perm: is.Repository.Permission, read: func() (model.Lockable, error) {
			return r.issueRead(ctx, is.ID)
		}}, nil
	case err == nil && kind == ids.PullRequest:
		p, err := r.pulls.PullByID(ctx, v, n)
		if err == nil && p.RepoID != repoID {
			err = prproj.ErrNotFound
		}
		if err != nil {
			return lockable{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
		}
		return lockable{repo: p.Repo, number: p.Number, locked: p.Locked, perm: p.Repository.Permission, read: func() (model.Lockable, error) {
			return r.pullByID(ctx, p.ID)
		}}, nil
	}
	return lockable{}, nodeMissing(id)
}

// lockReasonOf is the domain's lock reason of GraphQL's.
func lockReasonOf(r *model.LockReason) prdomain.LockReason {
	if r == nil {
		return ""
	}
	switch *r {
	case model.LockReasonOffTopic:
		return "off-topic"
	case model.LockReasonTooHeated:
		return "too heated"
	case model.LockReasonResolved:
		return "resolved"
	case model.LockReasonSpam:
		return "spam"
	}
	return prdomain.LockReason(*r) // the domain refuses it
}

// LockLockable locks an issue's or a pull request's conversation; a locked
// one keeps its reason (captured, 047).
func (m mutationResolver) LockLockable(ctx context.Context, input model.LockLockableInput) (*model.LockLockablePayload, error) {
	const mutation = "LockLockable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	l, err := m.r.lockableOfNode(ctx, input.LockableID)
	if err != nil {
		return nil, err
	}
	if !l.locked {
		p := prdomain.IssueLocked{Repo: l.repo, Number: l.number, Reason: lockReasonOf(input.LockReason)}
		if err := m.r.command(ctx, "Mutation.lockLockable", p, issueRefusals(ctx, mutation, input.LockableID)); err != nil {
			return nil, err
		}
	} else if err := lockPermission(ctx, l, mutation); err != nil {
		return nil, err
	}
	rec, err := l.read()
	if err != nil {
		return nil, err
	}
	return &model.LockLockablePayload{ClientMutationID: input.ClientMutationID, LockedRecord: rec}, nil
}

// UnlockLockable unlocks one; an unlocked one is left as it is (captured,
// 052).
func (m mutationResolver) UnlockLockable(ctx context.Context, input model.UnlockLockableInput) (*model.UnlockLockablePayload, error) {
	const mutation = "UnlockLockable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	l, err := m.r.lockableOfNode(ctx, input.LockableID)
	if err != nil {
		return nil, err
	}
	if l.locked {
		p := prdomain.IssueUnlocked{Repo: l.repo, Number: l.number}
		if err := m.r.command(ctx, "Mutation.unlockLockable", p, issueRefusals(ctx, mutation, input.LockableID)); err != nil {
			return nil, err
		}
	} else if err := lockPermission(ctx, l, mutation); err != nil {
		return nil, err
	}
	rec, err := l.read()
	if err != nil {
		return nil, err
	}
	return &model.UnlockLockablePayload{ClientMutationID: input.ClientMutationID, UnlockedRecord: rec}, nil
}

// lockPermission refuses a lock of a locked conversation, or an unlock of
// an unlocked one, to someone who couldn't lock or unlock it, as the domain
// refuses a real one (believed; charlie's unlock of a locked issue is
// captured FORBIDDEN, 050).
func lockPermission(ctx context.Context, l lockable, mutation string) error {
	if !l.perm.AtLeast(orgdomain.Write) {
		return noPermission(viewerOf(ctx), mutation)
	}
	return nil
}

// UpdateIssueIssueType gives a plain issue a type, or removes it with a
// null (captured, 117 and 118).
func (m mutationResolver) UpdateIssueIssueType(ctx context.Context, input model.UpdateIssueIssueTypeInput) (*model.UpdateIssueIssueTypePayload, error) {
	const mutation = "UpdateIssueIssueType"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, err := m.r.issueOfNode(ctx, input.IssueID)
	if err != nil {
		return nil, err
	}
	ps, err := m.r.typeUpdate(ctx, is, input.IssueTypeID)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if err := m.r.command(ctx, "Mutation.updateIssueIssueType", p, issueRefusals(ctx, mutation, input.IssueID)); err != nil {
			return nil, err
		}
	}
	out, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	return &model.UpdateIssueIssueTypePayload{ClientMutationID: input.ClientMutationID, Issue: out}, nil
}

// DeleteIssue deletes a plain issue: an admin's (captured), NOT_FOUND to
// anyone else, as for an issue they can't see (captured: bravo, with write,
// 167).
func (m mutationResolver) DeleteIssue(ctx context.Context, input model.DeleteIssueInput) (*model.DeleteIssuePayload, error) {
	const mutation = "DeleteIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, err := m.r.issueOfNode(ctx, input.IssueID)
	if err != nil {
		return nil, err
	}
	rf := issueRefusals(ctx, mutation, input.IssueID)
	rf.notAllowed = func() error { return nodeMissing(input.IssueID) }
	if err := m.r.command(ctx, "Mutation.deleteIssue", prdomain.IssueDeleted{Repo: is.Repo, Number: is.Number}, rf); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	repo, err := m.r.reader.RepoByID(ctx, v, is.RepoID)
	if err != nil {
		return nil, fmt.Errorf("twin: the issue's repository: %w", err)
	}
	out, err := repoModel(repo, v)
	if err != nil {
		return nil, err
	}
	return &model.DeleteIssuePayload{ClientMutationID: input.ClientMutationID, Repository: out}, nil
}

// TransferIssue moves a plain issue to another repository of the same
// owner (captured: admin's, 164; the rest believed, prdomain.IssueTransferred).
// createLabelsIfMissing with a label the target lacks, a private
// repository's issue to a public one, and the domain's other refusals
// (another owner, the same repository) are not implemented: GitHub's
// answers weren't recorded.
func (m mutationResolver) TransferIssue(ctx context.Context, input model.TransferIssueInput) (*model.TransferIssuePayload, error) {
	const mutation = "TransferIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, err := m.r.issueOfNode(ctx, input.IssueID)
	if err != nil {
		return nil, err
	}
	target, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	if is.Repository.Visibility != orgdomain.Public && target.Visibility == orgdomain.Public {
		return nil, notImplementedArg("Mutation.transferIssue from a private repository to a public one")
	}
	if input.CreateLabelsIfMissing != nil && *input.CreateLabelsIfMissing {
		if err := m.r.targetHasLabels(ctx, is, target); err != nil {
			return nil, err
		}
	}
	p := prdomain.IssueTransferred{Repo: is.Repo, Number: is.Number, To: target.FullName()}
	if err := m.r.command(ctx, "Mutation.transferIssue", p, issueRefusals(ctx, mutation, input.IssueID)); err != nil {
		return nil, err
	}
	out, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	return &model.TransferIssuePayload{ClientMutationID: input.ClientMutationID, Issue: out}, nil
}

// targetHasLabels is NOT_IMPLEMENTED if createLabelsIfMissing would create
// a label: the twin doesn't make them.
func (r *Resolver) targetHasLabels(ctx context.Context, is prproj.Issue, target orgproj.Repo) error {
	labels, _, err := r.currentFacets(ctx, is.ID)
	if err != nil {
		return err
	}
	for _, l := range labels {
		_, err := r.pulls.RepoLabel(ctx, viewerOf(ctx), target.FullName(), l)
		switch {
		case errors.Is(err, prproj.ErrNotFound):
			return notImplementedArg("Mutation.transferIssue creating a label the target lacks")
		case err != nil:
			return fmt.Errorf("twin: %w", err)
		}
	}
	return nil
}
