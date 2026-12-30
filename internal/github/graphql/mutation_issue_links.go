package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The sub-issue, dependency and pin mutations (card 097,
// docs/domain-issues.md#sub-issues-dependencies-and-pins): addSubIssue,
// removeSubIssue, reprioritizeSubIssue, addBlockedBy, removeBlockedBy,
// pinIssue and unpinIssue, over prdomain's link writes. Recorded in
// issues-graphql 100 to 112:
//
//   - the payload reads the issues after the change (a sub-issue's parent,
//     the parent's summary and sub-issues in order, what blocks what);
//   - someone without the permission is FORBIDDEN "<login> does not have the
//     correct permissions to execute `<Mutation>`" (104, 112), after the IDs
//     are found;
//   - a duplicate sub-issue, or one that has a parent, and a dependency
//     twice, are VALIDATION errors with a null payload (102, 108).
//
// Believed: triage for the links and write for a pin (REST's rules), a
// removal of what isn't there, a pin of a pinned issue and an unpin of one
// that isn't change nothing and answer as a write; what the check refuses
// beyond these (a cycle, a limit, a fourth pin, an issue as its own
// sub-issue) is NOT_IMPLEMENTED.

// errValidation is wrapped by VALIDATION errors.
var errValidation = fmt.Errorf("%w: validation", errUnprocessable)

// typeValidation is the type GitHub gives the errors of a link it refuses.
const typeValidation = "VALIDATION"

func validation(format string, args ...any) error {
	return newError(errValidation, typeValidation, format, args...)
}

// linkRefusals are what a link mutation answers the check's refusals; exists
// is the mutation's VALIDATION.
func linkRefusals(ctx context.Context, mutation, id string, exists error) refusals {
	return linkRefusalsOf(ctx, mutation, id, "with what the twin refuses (a cycle, a limit, other owners)", exists)
}

// linkRefusalsOf is linkRefusals with what the domain's other refusals say.
func linkRefusalsOf(ctx context.Context, mutation, id, what string, exists error) refusals {
	rf := commentRefusals(ctx, mutation, id, what)
	if exists != nil {
		rf.exists = func() error { return exists }
	}
	return rf
}

// linkIssueOfNode is the plain issue an ID names, for a viewer with at least
// the permission on its repository (FORBIDDEN otherwise).
func (r *Resolver) linkIssueOfNode(ctx context.Context, id, mutation string, need orgdomain.Permission) (prdb.Issue, error) {
	is, err := r.issueOfNode(ctx, id)
	if err != nil {
		return prdb.Issue{}, err
	}
	if !is.Repository.Permission.AtLeast(need) {
		return prdb.Issue{}, noPermission(viewerOf(ctx), mutation)
	}
	return is, nil
}

// parentOf is the issue's parent now, ok false without one.
func (r *Resolver) parentOf(ctx context.Context, issueID int64) (prdb.Issue, bool, error) {
	p, err := r.pulls.ParentIssue(ctx, viewerOf(ctx), issueID)
	if err != nil {
		if errors.Is(err, prdb.ErrNotFound) {
			return prdb.Issue{}, false, nil
		}
		return prdb.Issue{}, false, fmt.Errorf("twin: %w", err)
	}
	return p, true, nil
}

// blockedBy says whether blocker blocks the issue now.
func (r *Resolver) blockedBy(ctx context.Context, issueID, blockerID int64) (bool, error) {
	page, err := r.pulls.Blockers(ctx, viewerOf(ctx), issueID, prdb.DependencyOrder{}, statedb.PageArgs{Size: 1000})
	if err != nil {
		return false, fmt.Errorf("twin: %w", err)
	}
	for _, b := range page.Items {
		if b.ID == blockerID {
			return true, nil
		}
	}
	return false, nil
}

// two reads the issues with these IDs again for a payload.
func (r *Resolver) two(ctx context.Context, a, b int64) (first, second *model.Issue, err error) {
	if first, err = r.issueRead(ctx, a); err != nil {
		return nil, nil, err
	}
	if second, err = r.issueRead(ctx, b); err != nil {
		return nil, nil, err
	}
	return first, second, nil
}

// AddSubIssue makes an issue a sub-issue of another (captured: 100 to 104).
// replaceParent takes it from the parent it has; subIssueUrl is not
// implemented.
func (m mutationResolver) AddSubIssue(ctx context.Context, input model.AddSubIssueInput) (*model.AddSubIssuePayload, error) {
	const mutation = "AddSubIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if input.SubIssueURL != nil || input.SubIssueID == nil {
		return nil, notImplementedArg("Mutation.addSubIssue without subIssueId")
	}
	parent, err := m.r.linkIssueOfNode(ctx, input.IssueID, mutation, orgdomain.Triage)
	if err != nil {
		return nil, err
	}
	sub, err := m.r.linkIssueOfNode(ctx, *input.SubIssueID, mutation, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	if sub.ID == parent.ID {
		return nil, notImplementedArg("Mutation.addSubIssue of an issue to itself")
	}
	dup := validation("Failed to add sub-issue #%d to parent #%d. Issue may not contain duplicate sub-issues and Sub issue may only have one parent", sub.Number, parent.Number)
	p := prdomain.SubIssueAdded{
		Repo: parent.Repo, Number: parent.Number, SubRepo: sub.Repo, SubNumber: sub.Number,
		ReplaceParent: input.ReplaceParent != nil && *input.ReplaceParent,
	}
	if err := m.r.command(ctx, "Mutation.addSubIssue", p, linkRefusals(ctx, mutation, input.IssueID, dup)); err != nil {
		return nil, err
	}
	issue, subIssue, err := m.r.two(ctx, parent.ID, sub.ID)
	if err != nil {
		return nil, err
	}
	return &model.AddSubIssuePayload{ClientMutationID: input.ClientMutationID, Issue: issue, SubIssue: subIssue}, nil
}

// RemoveSubIssue takes a sub-issue out of its parent (captured: 105, 106).
// One that isn't its sub-issue is not implemented (REST's is a 404).
func (m mutationResolver) RemoveSubIssue(ctx context.Context, input model.RemoveSubIssueInput) (*model.RemoveSubIssuePayload, error) {
	const mutation = "RemoveSubIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	parent, err := m.r.linkIssueOfNode(ctx, input.IssueID, mutation, orgdomain.Triage)
	if err != nil {
		return nil, err
	}
	sub, err := m.r.linkIssueOfNode(ctx, input.SubIssueID, mutation, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	if p, ok, err := m.r.parentOf(ctx, sub.ID); err != nil {
		return nil, err
	} else if !ok || p.ID != parent.ID {
		return nil, notImplementedArg("Mutation.removeSubIssue of an issue that isn't its sub-issue")
	}
	p := prdomain.SubIssueRemoved{Repo: parent.Repo, Number: parent.Number, SubRepo: sub.Repo, SubNumber: sub.Number}
	if err := m.r.command(ctx, "Mutation.removeSubIssue", p, linkRefusals(ctx, mutation, input.IssueID, nil)); err != nil {
		return nil, err
	}
	issue, subIssue, err := m.r.two(ctx, parent.ID, sub.ID)
	if err != nil {
		return nil, err
	}
	return &model.RemoveSubIssuePayload{ClientMutationID: input.ClientMutationID, Issue: issue, SubIssue: subIssue}, nil
}

// ReprioritizeSubIssue moves a sub-issue before or after another of the
// parent's (captured: 103, with beforeId; afterId is believed the same).
func (m mutationResolver) ReprioritizeSubIssue(ctx context.Context, input model.ReprioritizeSubIssueInput) (*model.ReprioritizeSubIssuePayload, error) {
	const mutation = "ReprioritizeSubIssue"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if (input.AfterID == nil) == (input.BeforeID == nil) {
		return nil, notImplementedArg("Mutation.reprioritizeSubIssue with neither or both of afterId and beforeId")
	}
	parent, err := m.r.linkIssueOfNode(ctx, input.IssueID, mutation, orgdomain.Triage)
	if err != nil {
		return nil, err
	}
	sub, err := m.r.linkIssueOfNode(ctx, input.SubIssueID, mutation, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	anchorID := input.BeforeID
	if anchorID == nil {
		anchorID = input.AfterID
	}
	other, err := m.r.linkIssueOfNode(ctx, *anchorID, mutation, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	p := prdomain.SubIssueReprioritized{Repo: parent.Repo, Number: parent.Number, SubRepo: sub.Repo, SubNumber: sub.Number}
	key := &prdomain.IssueKey{Repo: other.Repo, Number: other.Number}
	if input.BeforeID != nil {
		p.Before = key
	} else {
		p.After = key
	}
	if err := m.r.command(ctx, "Mutation.reprioritizeSubIssue", p, linkRefusals(ctx, mutation, input.IssueID, nil)); err != nil {
		return nil, err
	}
	issue, err := m.r.issueRead(ctx, parent.ID)
	if err != nil {
		return nil, err
	}
	return &model.ReprioritizeSubIssuePayload{ClientMutationID: input.ClientMutationID, Issue: issue}, nil
}

// AddBlockedBy records that an issue blocks another (captured: 107, 108).
func (m mutationResolver) AddBlockedBy(ctx context.Context, input model.AddBlockedByInput) (*model.AddBlockedByPayload, error) {
	const mutation = "AddBlockedBy"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, err := m.r.linkIssueOfNode(ctx, input.IssueID, mutation, orgdomain.Triage)
	if err != nil {
		return nil, err
	}
	blocker, err := m.r.linkIssueOfNode(ctx, input.BlockingIssueID, mutation, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	dup := validation("An error occurred while adding the blocking issue to the issue. Validation failed: Target issue has already been taken")
	p := prdomain.BlockedByAdded{Repo: is.Repo, Number: is.Number, BlockerRepo: blocker.Repo, BlockerNumber: blocker.Number}
	if err := m.r.command(ctx, "Mutation.addBlockedBy", p, linkRefusals(ctx, mutation, input.IssueID, dup)); err != nil {
		return nil, err
	}
	issue, blocking, err := m.r.two(ctx, is.ID, blocker.ID)
	if err != nil {
		return nil, err
	}
	return &model.AddBlockedByPayload{ClientMutationID: input.ClientMutationID, Issue: issue, BlockingIssue: blocking}, nil
}

// RemoveBlockedBy takes a blocking issue off (captured: 109). One that isn't
// blocking changes nothing (believed, as REST's 244).
func (m mutationResolver) RemoveBlockedBy(ctx context.Context, input model.RemoveBlockedByInput) (*model.RemoveBlockedByPayload, error) {
	const mutation = "RemoveBlockedBy"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, err := m.r.linkIssueOfNode(ctx, input.IssueID, mutation, orgdomain.Triage)
	if err != nil {
		return nil, err
	}
	blocker, err := m.r.linkIssueOfNode(ctx, input.BlockingIssueID, mutation, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	blocks, err := m.r.blockedBy(ctx, is.ID, blocker.ID)
	if err != nil {
		return nil, err
	}
	if blocks {
		p := prdomain.BlockedByRemoved{Repo: is.Repo, Number: is.Number, BlockerRepo: blocker.Repo, BlockerNumber: blocker.Number}
		if err := m.r.command(ctx, "Mutation.removeBlockedBy", p, linkRefusals(ctx, mutation, input.IssueID, nil)); err != nil {
			return nil, err
		}
	}
	issue, blocking, err := m.r.two(ctx, is.ID, blocker.ID)
	if err != nil {
		return nil, err
	}
	return &model.RemoveBlockedByPayload{ClientMutationID: input.ClientMutationID, Issue: issue, BlockingIssue: blocking}, nil
}

// pinIssueChange pins or unpins the issue with write on its repository, doing
// nothing where it is already so (believed), and returns the pin as it was
// before.
func (m mutationResolver) pinIssueChange(ctx context.Context, mutation, id string, pin bool) (prdb.Issue, prdb.PinnedIssue, error) {
	is, err := m.r.linkIssueOfNode(ctx, id, mutation, orgdomain.Write)
	if err != nil {
		return prdb.Issue{}, prdb.PinnedIssue{}, err
	}
	was, pinned, err := m.r.pulls.PinOf(ctx, viewerOf(ctx), is.ID)
	if err != nil {
		return prdb.Issue{}, prdb.PinnedIssue{}, fmt.Errorf("twin: %w", err)
	}
	if pinned == pin {
		return is, was, nil
	}
	var p write.Payload = prdomain.IssueUnpinned{Repo: is.Repo, Number: is.Number}
	if pin {
		p = prdomain.IssuePinned{Repo: is.Repo, Number: is.Number}
	}
	field := "Mutation.unpinIssue"
	if pin {
		field = "Mutation.pinIssue"
	}
	return is, was, m.r.command(ctx, field, p, linkRefusalsOf(ctx, mutation, id, "with a fourth pinned issue", nil))
}

// PinIssue pins an issue to its repository (captured: 110, 112).
func (m mutationResolver) PinIssue(ctx context.Context, input model.PinIssueInput) (*model.PinIssuePayload, error) {
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, _, err := m.pinIssueChange(ctx, "PinIssue", input.IssueID, true)
	if err != nil {
		return nil, err
	}
	issue, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	return &model.PinIssuePayload{ClientMutationID: input.ClientMutationID, Issue: issue}, nil
}

// UnpinIssue takes an issue off its repository's pinned issues (captured:
// 111), answering the pinned issue's ID.
func (m mutationResolver) UnpinIssue(ctx context.Context, input model.UnpinIssueInput) (*model.UnpinIssuePayload, error) {
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	is, was, err := m.pinIssueChange(ctx, "UnpinIssue", input.IssueID, false)
	if err != nil {
		return nil, err
	}
	issue, err := m.r.issueRead(ctx, is.ID)
	if err != nil {
		return nil, err
	}
	out := &model.UnpinIssuePayload{ClientMutationID: input.ClientMutationID, Issue: issue}
	if was.ID != 0 {
		out.ID = new(was.NodeID())
	}
	return out, nil
}
