package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The draft pair (milestone 4, docs/graphql-pull-requests.md#draft-and-ready):
// convertPullRequestToDraft and markPullRequestReadyForReview, on prdomain's
// pr_converted_to_draft and pr_ready_for_review. The schema
// (specs/github/schema.docs.graphql, ConvertPullRequestToDraftInput and
// MarkPullRequestReadyForReviewInput) takes the pull request's node ID and
// answers the pull request as it is now.
//
// Captured (pr-bumps 117 and 125): the author converts an open pull request
// to a draft, then marks it ready, and each answers isDraft and a bumped
// updatedAt. Who else may is the domain's rule, the author or write
// (believed, docs/domain-pull-requests.md); a refusal is FORBIDDEN in
// GitHub's wording for other mutations (believed). What no capture shows is
// NOT_IMPLEMENTED before anything is appended: a pull request that isn't open
// (closed or merged), one already as asked (a draft converted, a ready one
// marked), an archived repository's, a blocked viewer's, a node of another
// type, and an App's installation token.

// draftSubject is the pull request a pullRequestId names, as the viewer sees
// it: NOT_FOUND for an ID that names none the viewer can see (as lockable's),
// NOT_IMPLEMENTED for another type's node.
func (r *Resolver) draftSubject(ctx context.Context, field, id string) (prproj.Pull, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	switch {
	case err != nil:
		if _, _, perr := ids.ParseNode(id); perr == nil {
			return prproj.Pull{}, notImplementedArg("Mutation." + field + " of a node that isn't a pull request")
		}
		return prproj.Pull{}, nodeMissing(id)
	case kind != ids.PullRequest:
		return prproj.Pull{}, notImplementedArg("Mutation." + field + " of a node that isn't a pull request")
	}
	p, err := r.pulls.PullByID(ctx, viewerOf(ctx), n)
	if err == nil && p.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return prproj.Pull{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return p, nil
}

// draftToggle checks the pull request can be toggled to draft (true) or ready
// (false) in a case a capture or the docs support, appends the event and
// reads the pull request back.
func (r *Resolver) draftToggle(ctx context.Context, mutation, id string, draft bool) (*model.PullRequest, error) {
	field := lowerFirst(mutation)
	if err := r.writeGate(ctx); err != nil {
		return nil, err
	}
	p, err := r.draftSubject(ctx, field, id)
	if err != nil {
		return nil, err
	}
	blocked, err := r.reader.IsBlocked(ctx, p.Repository.Owner.ID, string(viewerOf(ctx)))
	if err != nil {
		return nil, fmt.Errorf("twin: checking repository owner block: %w", err)
	}
	if blocked {
		return nil, notImplementedArg("Mutation." + field + " by a viewer blocked by the repository owner")
	}
	switch {
	case p.State != prdomain.Open:
		return nil, notImplementedArg("Mutation." + field + " of a pull request that isn't open")
	case p.IsDraft == draft:
		return nil, notImplementedArg("Mutation." + field + " of a pull request that is already as asked")
	case p.Repository.Archived:
		return nil, notImplementedArg("Mutation." + field + " in an archived repository")
	}
	var ev eventlog.Payload = prdomain.PRReadyForReview{Repo: p.Repo, Number: p.Number}
	if draft {
		ev = prdomain.PRConvertedToDraft{Repo: p.Repo, Number: p.Number}
	}
	if err := r.command(ctx, "Mutation."+field, ev, issueRefusals(ctx, mutation, id)); err != nil {
		return nil, err
	}
	return r.pullByID(ctx, p.ID)
}

// ConvertPullRequestToDraft makes an open pull request a draft (captured,
// pr-bumps 117).
func (m mutationResolver) ConvertPullRequestToDraft(ctx context.Context, input model.ConvertPullRequestToDraftInput) (*model.ConvertPullRequestToDraftPayload, error) {
	pr, err := m.r.draftToggle(ctx, "ConvertPullRequestToDraft", input.PullRequestID, true)
	if err != nil {
		return nil, err
	}
	return &model.ConvertPullRequestToDraftPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}

// MarkPullRequestReadyForReview marks an open draft ready (captured,
// pr-bumps 125).
func (m mutationResolver) MarkPullRequestReadyForReview(ctx context.Context, input model.MarkPullRequestReadyForReviewInput) (*model.MarkPullRequestReadyForReviewPayload, error) {
	pr, err := m.r.draftToggle(ctx, "MarkPullRequestReadyForReview", input.PullRequestID, false)
	if err != nil {
		return nil, err
	}
	return &model.MarkPullRequestReadyForReviewPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}
