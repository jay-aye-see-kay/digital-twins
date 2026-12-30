package graphql

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The assignee mutations (card 096, docs/domain-issues.md#assignees-and-reactions):
// addAssigneesToAssignable, removeAssigneesFromAssignable and
// replaceActorsForAssignable, on an issue or a pull request, over prdomain's
// assignment writes. Recorded in issues-graphql (085 to 089):
//
//   - the payload's assignable reads the assignees back, in user ID order
//     whatever order the IDs came in (085, 087);
//   - someone without triage is FORBIDDEN "<login> does not have the correct
//     permissions to execute `<Mutation>`" (089), before the users are looked at;
//   - a user ID that finds nothing the viewer can see is NOT_FOUND "Could not
//     resolve to a node with the global id of 'U_...'." (088: admin adding
//     the flagged charlie). A user who exists but can't be assigned is the
//     same (believed: no capture has one that isn't also hidden).
//
// The assignees and agentAssignment inputs, a bot's ID and more than ten
// assignees are not implemented. Adding who is assigned, and removing who
// isn't, change nothing (believed).

// assignable is the issue or pull request an assignableId names, for a
// viewer with triage (FORBIDDEN otherwise, captured: charlie, 089).
func (r *Resolver) assignableOfNode(ctx context.Context, id, mutation string) (commentSubject, error) {
	s, err := r.commentSubjectOfNode(ctx, id)
	if err != nil {
		return commentSubject{}, err
	}
	if !s.in.Permission.AtLeast(orgdomain.Triage) {
		return commentSubject{}, noPermission(viewerOf(ctx), mutation)
	}
	return s, nil
}

// assignee is a user an ID names.
type assignee struct {
	login string
	id    int64
}

// assigneesOfNodes are the users the U_ IDs name, each once, in user ID order
// (the order they are assigned in, as REST's). With assignable they must
// also be users who can be assigned to the repository's issues.
func (r *Resolver) assigneesOfNodes(ctx context.Context, repoID int64, nodeIDs []string, assignable bool) ([]assignee, error) {
	var out []assignee
	for _, id := range nodeIDs {
		kind, n, err := ids.ParseNode(id)
		if err != nil || kind != ids.User {
			return nil, nodeMissing(id)
		}
		a, err := r.reader.AccountByID(ctx, n, orgdb.KindUser)
		if err != nil {
			return nil, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
		}
		if assignable {
			bad, err := r.pulls.Unassignable(ctx, repoID, []string{a.Login})
			if err != nil {
				return nil, fmt.Errorf("twin: %w", err)
			}
			if len(bad) > 0 {
				return nil, nodeMissing(id)
			}
		}
		if !slices.ContainsFunc(out, func(x assignee) bool { return x.id == a.ID }) {
			out = append(out, assignee{a.Login, a.ID})
		}
	}
	slices.SortFunc(out, func(a, b assignee) int { return int(a.id - b.id) })
	return out, nil
}

// assignedNow are the logins assigned to the issue now, in order.
func (r *Resolver) assignedNow(ctx context.Context, issueID int64) ([]string, error) {
	page, err := r.pulls.Assignees(ctx, viewerOf(ctx), issueID, statedb.PageArgs{Size: 1000})
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	out := make([]string, len(page.Items))
	for i, a := range page.Items {
		out[i] = a.Login
	}
	return out, nil
}

// assignedAny says whether login is among the logins, in any case.
func assignedAny(logins []string, login string) bool {
	return slices.ContainsFunc(logins, func(l string) bool { return orgdomain.Fold(l) == orgdomain.Fold(login) })
}

// assignableAnswer is the assignable as the payload gives it, read again.
func assignableAnswer(s commentSubject) (model.Assignable, error) {
	n, err := s.read()
	if err != nil {
		return nil, err
	}
	out, ok := n.(model.Assignable)
	if !ok {
		return nil, fmt.Errorf("%w: %T is not assignable", ErrUnexpected, n)
	}
	return out, nil
}

// notImplementedAssignees is the answer to inputs the twin doesn't model.
func notImplementedAssignees(mutation string, assignees []*model.AssigneeUpdateInput, agent *model.AgentAssignmentInput) error {
	if len(assignees) > 0 || agent != nil {
		return notImplementedArg("Mutation." + lowerFirst(mutation) + " with assignees or an agent assignment")
	}
	return nil
}

// mayAssign refuses writes that assign someone who has blocked the viewer (notBlocked). A
// viewer without triage, an archived repository and somebody who can't be assigned are the
// domain's to refuse, as they are without a block.
func (r *Resolver) mayAssign(ctx context.Context, field string, repo orgdb.Repo, payloads []write.Payload) error {
	if repo.Archived || !repo.Permission.AtLeast(orgdomain.Triage) {
		return nil
	}
	var logins []string
	for _, payload := range payloads {
		switch ev := payload.(type) {
		case prdomain.IssueAssigned:
			logins = append(logins, ev.User)
		case prdomain.IssueOpened:
			logins = append(logins, ev.Assignees...)
		}
	}
	if len(logins) == 0 {
		return nil
	}
	bad, err := r.pulls.Unassignable(ctx, repo.ID, logins)
	if err != nil {
		return fmt.Errorf("twin: %w", err)
	}
	if len(bad) > 0 {
		return nil
	}
	by := make([]blocks.Blocker, len(logins))
	for i, login := range logins {
		a, err := r.reader.User(ctx, login)
		if err != nil {
			return fmt.Errorf("twin: the assignee: %w", err)
		}
		by[i] = blocks.Assignee(a)
	}
	return r.notBlocked(ctx, field, repo, by...)
}

// maxAssigneesMutation is how many assignees an issue holds (GitHub's docs:
// "up to 10"); what GitHub does with more is not recorded.
const maxAssigneesMutation = 10

// AddAssigneesToAssignable assigns users (captured: 085).
func (m mutationResolver) AddAssigneesToAssignable(ctx context.Context, input model.AddAssigneesToAssignableInput) (*model.AddAssigneesToAssignablePayload, error) {
	const mutation = "AddAssigneesToAssignable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if err := notImplementedAssignees(mutation, input.Assignees, input.AgentAssignment); err != nil {
		return nil, err
	}
	s, err := m.r.assignableOfNode(ctx, input.AssignableID, mutation)
	if err != nil {
		return nil, err
	}
	users, err := m.r.assigneesOfNodes(ctx, s.on.RepoID, input.AssigneeIds, true)
	if err != nil {
		return nil, err
	}
	have, err := m.r.assignedNow(ctx, s.issueID)
	if err != nil {
		return nil, err
	}
	var payloads []write.Payload
	for _, u := range users {
		if !assignedAny(have, u.login) {
			payloads = append(payloads, prdomain.IssueAssigned{Repo: s.repo, Number: s.number, User: u.login})
		}
	}
	if len(have)+len(payloads) > maxAssigneesMutation {
		return nil, notImplementedArg("Mutation.addAssigneesToAssignable with more than 10 assignees")
	}
	if err := m.r.mayAssign(ctx, lowerFirst(mutation), s.in, payloads); err != nil {
		return nil, err
	}
	if err := m.r.issueWrites(ctx, "Mutation.addAssigneesToAssignable", commentRefusals(ctx, mutation, input.AssignableID, "with assignees it refuses"), payloads); err != nil {
		return nil, err
	}
	out, err := assignableAnswer(s)
	if err != nil {
		return nil, err
	}
	return &model.AddAssigneesToAssignablePayload{ClientMutationID: input.ClientMutationID, Assignable: out}, nil
}

// RemoveAssigneesFromAssignable takes users off (captured: 086).
func (m mutationResolver) RemoveAssigneesFromAssignable(ctx context.Context, input model.RemoveAssigneesFromAssignableInput) (*model.RemoveAssigneesFromAssignablePayload, error) {
	const mutation = "RemoveAssigneesFromAssignable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	s, err := m.r.assignableOfNode(ctx, input.AssignableID, mutation)
	if err != nil {
		return nil, err
	}
	users, err := m.r.assigneesOfNodes(ctx, s.on.RepoID, input.AssigneeIds, false)
	if err != nil {
		return nil, err
	}
	have, err := m.r.assignedNow(ctx, s.issueID)
	if err != nil {
		return nil, err
	}
	var payloads []write.Payload
	for _, u := range users {
		if assignedAny(have, u.login) {
			payloads = append(payloads, prdomain.IssueUnassigned{Repo: s.repo, Number: s.number, User: u.login})
		}
	}
	if err := m.r.issueWrites(ctx, "Mutation.removeAssigneesFromAssignable", commentRefusals(ctx, mutation, input.AssignableID, "with assignees it refuses"), payloads); err != nil {
		return nil, err
	}
	out, err := assignableAnswer(s)
	if err != nil {
		return nil, err
	}
	return &model.RemoveAssigneesFromAssignablePayload{ClientMutationID: input.ClientMutationID, Assignable: out}, nil
}

// actorsOf are the users replaceActorsForAssignable's actorIds and
// actorLogins name (a login that is no user is NOT_FOUND, believed).
func (r *Resolver) actorsOf(ctx context.Context, repoID int64, input model.ReplaceActorsForAssignableInput) ([]assignee, error) {
	users, err := r.assigneesOfNodes(ctx, repoID, input.ActorIds, true)
	if err != nil {
		return nil, err
	}
	for _, login := range input.ActorLogins {
		a, err := r.reader.User(ctx, login)
		if err != nil {
			return nil, fail(err, "Could not resolve to a User with the login of '"+login+"'.")
		}
		node := a.NodeID()
		more, err := r.assigneesOfNodes(ctx, repoID, []string{node}, true)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(users, func(x assignee) bool { return x.id == more[0].id }) {
			users = append(users, more[0])
		}
	}
	slices.SortFunc(users, func(a, b assignee) int { return int(a.id - b.id) })
	return users, nil
}

// ReplaceActorsForAssignable makes the assignees exactly these users
// (captured: 087; actorLogins as actorIds, believed). Those assigned and not
// named come off first, then those named and not assigned go on.
func (m mutationResolver) ReplaceActorsForAssignable(ctx context.Context, input model.ReplaceActorsForAssignableInput) (*model.ReplaceActorsForAssignablePayload, error) {
	const mutation = "ReplaceActorsForAssignable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if err := notImplementedAssignees(mutation, input.Assignees, input.AgentAssignment); err != nil {
		return nil, err
	}
	s, err := m.r.assignableOfNode(ctx, input.AssignableID, mutation)
	if err != nil {
		return nil, err
	}
	want, err := m.r.actorsOf(ctx, s.on.RepoID, input)
	if err != nil {
		return nil, err
	}
	if len(want) > maxAssigneesMutation {
		return nil, notImplementedArg("Mutation.replaceActorsForAssignable with more than 10 assignees")
	}
	have, err := m.r.assignedNow(ctx, s.issueID)
	if err != nil {
		return nil, err
	}
	wanted := make([]string, len(want))
	for i, u := range want {
		wanted[i] = u.login
	}
	var payloads []write.Payload
	for _, h := range have {
		if !assignedAny(wanted, h) {
			payloads = append(payloads, prdomain.IssueUnassigned{Repo: s.repo, Number: s.number, User: h})
		}
	}
	for _, u := range want {
		if !assignedAny(have, u.login) {
			payloads = append(payloads, prdomain.IssueAssigned{Repo: s.repo, Number: s.number, User: u.login})
		}
	}
	if err := m.r.mayAssign(ctx, lowerFirst(mutation), s.in, payloads); err != nil {
		return nil, err
	}
	if err := m.r.issueWrites(ctx, "Mutation.replaceActorsForAssignable", commentRefusals(ctx, mutation, input.AssignableID, "with actors it refuses"), payloads); err != nil {
		return nil, err
	}
	out, err := assignableAnswer(s)
	if err != nil {
		return nil, err
	}
	return &model.ReplaceActorsForAssignablePayload{ClientMutationID: input.ClientMutationID, Assignable: out}, nil
}
