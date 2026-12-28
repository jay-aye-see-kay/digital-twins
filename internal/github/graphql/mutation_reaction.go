package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/blocks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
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

// appMayReact refuses a reaction by an App's token, made or taken back,
// where it doesn't reach the repository, where it lacks the permission the
// subject asks (issues for an issue's or a pull request's own and a
// conversation comment's, pull_requests for a review's and a review
// comment's: FORBIDDEN), on a plain issue and in a locked conversation (not
// implemented, as its comment there), and by an App REST can't serve
// (docs/app-writers.md#reactions; believed). id is the node the mutation
// named. A person's passes.
func (r *Resolver) appMayReact(ctx context.Context, field, id string, repo orgproj.Repo, kind prdomain.Subject, plain, locked bool) error {
	g := auth.CredentialFrom(ctx).Installation
	if g == nil {
		return nil
	}
	if err := r.checkRepoReach(ctx, g, repo, id); err != nil {
		return err
	}
	needs := issuesWrite
	switch kind { //nolint:exhaustive // the rest take issues
	case prdomain.OnReview, prdomain.OnReviewComment:
		needs = pullsWrite
	case prdomain.OnCommitComment:
		needs = contentsWrite // documented for REST's operation (card 355)
	}
	switch {
	case !needs.Permits(g.Permissions):
		return integrationForbidden()
	case kind == prdomain.OnCommitComment:
		return notImplementedArg("Mutation." + field + " on a commit comment by an App's installation token")
	case plain:
		return notImplementedArg("Mutation." + field + " on a plain issue by an App's installation token")
	}
	if err := appWrite(ctx, field, "", locked); err != nil {
		return err
	}
	return r.checkCallerWritable(ctx, field, g)
}

// addReaction is the mutation viewerCanReact speaks for.
const addReaction = "addReaction"

// appCanReact is viewerCanReact for an App's token: what addReaction would
// answer it on the node, true where it is taken, false where it is refused
// as GitHub would (FORBIDDEN) and in an archived repository, and the
// mutation's own NOT_IMPLEMENTED where the twin doesn't model it.
func (r *Resolver) appCanReact(ctx context.Context, id string, repo orgproj.Repo, kind prdomain.Subject, plain, locked bool) (bool, error) {
	err := r.writeGateOf(ctx, addReaction)
	if err == nil {
		// A record of reach of its own, as an issue comment's mayWrite.
		err = r.appMayReact(withReached(ctx), addReaction, id, repo, kind, plain, locked)
	}
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	return err == nil && !repo.Archived, err
}

// mayReact refuses a reaction, made or taken back, by an App's token that may not
// (appMayReact), by a viewer blocked by the repository's
// owner or by author (notBlocked), and in a locked conversation, where GitHub's docs say
// reactions are disabled for all users and nothing shows its answer (card 352, REST's
// lockedReaction): NOT_IMPLEMENTED.
func (r *Resolver) mayReact(ctx context.Context, mutation, id string, t reactTarget, author blocks.Blocker) error {
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, t.repoID)
	if err != nil {
		return fmt.Errorf("twin: the reaction's repository: %w", err)
	}
	// A commit comment is on no issue, and nothing locks it.
	plain, locked := false, false
	if t.kind != prdomain.OnCommitComment {
		is, err := r.pulls.IssueByID(ctx, v, t.issueID)
		if err != nil {
			return fmt.Errorf("twin: the reaction's conversation: %w", err)
		}
		plain, locked = is.Pull == nil, is.Locked
	}
	if err := r.appMayReact(ctx, lowerFirst(mutation), id, repo, t.kind, plain, locked); err != nil {
		return err
	}
	if repo.Archived {
		return nil // the domain refuses it
	}
	if err := r.notBlocked(ctx, lowerFirst(mutation), repo, author); err != nil {
		return err
	}
	if locked {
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
	if err := m.r.mayReact(ctx, mutation, input.SubjectID, t, t.author); err != nil {
		return nil, err
	}
	rc, had, err := m.r.reactionOf(ctx, t, content)
	if err != nil {
		return nil, err
	}
	if !had {
		var added eventlog.Payload = prdomain.ReactionAdded{Repo: t.repo, Number: t.number, Subject: t.kind, ID: t.id, Content: content}
		if t.kind == prdomain.OnCommitComment {
			added = prdomain.CommitCommentReactionAdded{Repo: t.repo, Comment: t.id, Content: content}
		}
		ev, err := m.r.commandEvent(ctx, "Mutation.addReaction", added, reactionRefusals(ctx, mutation, input.SubjectID))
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
	if err := m.r.mayReact(ctx, mutation, input.SubjectID, t, blocks.Blocker{}); err != nil {
		return nil, err
	}
	var removed eventlog.Payload = prdomain.ReactionRemoved{Repo: t.repo, Number: t.number, Subject: t.kind, ID: t.id, Content: content}
	if t.kind == prdomain.OnCommitComment {
		removed = prdomain.CommitCommentReactionRemoved{Repo: t.repo, Comment: t.id, Content: content}
	}
	err = m.r.command(ctx, "Mutation.removeReaction", removed, reactionRefusals(ctx, mutation, input.SubjectID))
	if err != nil {
		return nil, err
	}
	res, err := m.r.reactionResultOf(ctx, input.SubjectID, rc)
	if err != nil {
		return nil, err
	}
	return &model.RemoveReactionPayload{ClientMutationID: input.ClientMutationID, Reaction: res.reaction, Subject: res.subject, ReactionGroups: res.groups}, nil
}
