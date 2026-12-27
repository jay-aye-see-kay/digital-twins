package graphql

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The reaction mutations (card 096, docs/domain-issues.md#assignees-and-reactions):
// addReaction and removeReaction on an issue, a pull request, an issue
// comment, a review or a review comment, over prdomain's reaction events.
// Recorded in issues-graphql (091 to 098) and, on a review, pr-bumps (327):
//
//   - anyone who can see the subject reacts (charlie, with only read, 093);
//     the payload has the reaction, the subject and all eight groups, each
//     with its count of reactors, as the mutation leaves them (091, 094);
//   - the same reaction again is a write that changes nothing, and answers
//     (092; its payload's reaction is the first, believed);
//   - taking back one that isn't there is FORBIDDEN "<login> does not have
//     the correct permissions to execute `RemoveReaction`" (097), and taking
//     back one's own succeeds, with the subject's count after it (096, 098);
//   - a content outside the enum is the variable's error (095), which the
//     schema's validation gives.
//
// The removed reaction in removeReaction's payload is believed.

// reactionOf is the viewer's reaction with the content on the subject, if
// they have one.
func (r *Resolver) reactionOf(ctx context.Context, t reactTarget, content prdomain.Content) (rc prproj.Reaction, ok bool, err error) {
	v := viewerOf(ctx)
	page, err := r.pulls.Reactions(ctx, v, t.issueID, t.kind, t.id, prproj.ReactionQuery{Content: content, Page: projection.PageArgs{Size: 100}})
	if err != nil {
		return prproj.Reaction{}, false, fail(err, "Could not resolve to a node.")
	}
	for _, x := range page.Items {
		if string(v) != "" && strings.EqualFold(x.User.Login, string(v)) {
			return x, true, nil
		}
	}
	return prproj.Reaction{}, false, nil
}

// reactionRefusals are what a reaction mutation answers the domain's
// refusals: NOT_FOUND for a subject that can't be seen or is gone, and not
// implemented for what the domain refuses beyond.
func reactionRefusals(ctx context.Context, mutation, id string) refusals {
	return commentRefusals(ctx, mutation, id, "with a reaction it refuses")
}

// reactionResult is what both reaction mutations' payloads hold: the
// reaction, the subject as it reads now and its eight groups.
type reactionResult struct {
	reaction *model.Reaction
	subject  model.Reactable
	groups   []*model.ReactionGroup
}

// reactionResultOf reads the subject again, after the write, and puts the
// reaction with it.
func (r *Resolver) reactionResultOf(ctx context.Context, subjectID string, rc prproj.Reaction) (reactionResult, error) {
	t, err := r.reactTargetOfNode(ctx, subjectID)
	if err != nil {
		return reactionResult{}, err
	}
	groups, err := r.reactionGroups(ctx, t.reactSubject)
	if err != nil {
		return reactionResult{}, err
	}
	rm, err := reactionModel(rc, t.model)
	if err != nil {
		return reactionResult{}, err
	}
	return reactionResult{reaction: rm, subject: t.model, groups: groups}, nil
}

// mayReact refuses a reaction, made or taken back, by a viewer blocked by the repository's
// owner or by author (notBlocked), and in a locked conversation, where GitHub's docs say
// reactions are disabled for all users and nothing shows its answer (card 352, REST's
// lockedReaction): NOT_IMPLEMENTED.
func (r *Resolver) mayReact(ctx context.Context, mutation string, t reactTarget, author blocks.Blocker) error {
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), t.repoID)
	if err != nil {
		return fmt.Errorf("twin: the reaction's repository: %w", err)
	}
	if repo.Archived {
		return nil // the domain refuses it
	}
	if err := r.notBlocked(ctx, lowerFirst(mutation), repo, author); err != nil {
		return err
	}
	is, err := r.pulls.IssueByID(ctx, viewerOf(ctx), t.issueID)
	if err != nil {
		return fmt.Errorf("twin: the reaction's conversation: %w", err)
	}
	if is.Locked {
		return notImplementedArg("Mutation." + lowerFirst(mutation) + ": GitHub's answer to a reaction made or taken back in a locked conversation (its docs: reactions are disabled there for all users)")
	}
	return nil
}

// AddReaction adds the viewer's reaction (captured: 091 to 095).
func (m mutationResolver) AddReaction(ctx context.Context, input model.AddReactionInput) (*model.AddReactionPayload, error) {
	const mutation = "AddReaction"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	t, err := m.r.reactTargetOfNode(ctx, input.SubjectID)
	if err != nil {
		return nil, err
	}
	content, err := reactionContentOf(input.Content)
	if err != nil {
		return nil, err
	}
	if err := m.r.mayReact(ctx, mutation, t, t.author); err != nil {
		return nil, err
	}
	rc, had, err := m.r.reactionOf(ctx, t, content)
	if err != nil {
		return nil, err
	}
	if !had {
		ev, err := m.r.commandEvent(ctx, "Mutation.addReaction",
			prdomain.ReactionAdded{Repo: t.repo, Number: t.number, Subject: t.kind, ID: t.id, Content: content},
			reactionRefusals(ctx, mutation, input.SubjectID))
		if err != nil {
			return nil, err
		}
		if rc, err = m.r.pulls.ReactionByID(ctx, viewerOf(ctx), ev.Seq); err != nil {
			return nil, fmt.Errorf("twin: the reaction just added: %w", err)
		}
	}
	res, err := m.r.reactionResultOf(ctx, input.SubjectID, rc)
	if err != nil {
		return nil, err
	}
	return &model.AddReactionPayload{ClientMutationID: input.ClientMutationID, Reaction: res.reaction, Subject: res.subject, ReactionGroups: res.groups}, nil
}

// RemoveReaction takes the viewer's reaction back (captured: 096, 098); one
// they don't have is FORBIDDEN (097).
func (m mutationResolver) RemoveReaction(ctx context.Context, input model.RemoveReactionInput) (*model.RemoveReactionPayload, error) {
	const mutation = "RemoveReaction"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	t, err := m.r.reactTargetOfNode(ctx, input.SubjectID)
	if err != nil {
		return nil, err
	}
	content, err := reactionContentOf(input.Content)
	if err != nil {
		return nil, err
	}
	rc, had, err := m.r.reactionOf(ctx, t, content)
	if err != nil {
		return nil, err
	}
	if !had {
		return nil, noPermission(viewerOf(ctx), mutation)
	}
	if err := m.r.mayReact(ctx, mutation, t, blocks.Blocker{}); err != nil {
		return nil, err
	}
	err = m.r.command(ctx, "Mutation.removeReaction",
		prdomain.ReactionRemoved{Repo: t.repo, Number: t.number, Subject: t.kind, ID: t.id, Content: content},
		reactionRefusals(ctx, mutation, input.SubjectID))
	if err != nil {
		return nil, err
	}
	res, err := m.r.reactionResultOf(ctx, input.SubjectID, rc)
	if err != nil {
		return nil, err
	}
	return &model.RemoveReactionPayload{ClientMutationID: input.ClientMutationID, Reaction: res.reaction, Subject: res.subject, ReactionGroups: res.groups}, nil
}
