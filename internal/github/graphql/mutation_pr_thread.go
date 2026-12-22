package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The thread, review comment, viewed file and archive mutations (card 125,
// docs/graphql-pull-requests.md#threads-comments-and-viewed-files):
// resolveReviewThread and unresolveReviewThread (prdomain's
// review_thread_resolved and review_thread_unresolved),
// updatePullRequestReviewComment and deletePullRequestReviewComment
// (review_comment_edited and review_comment_deleted, with the cases refused
// before appending shared with REST's review comment writes, reviewwrite),
// markFileAsViewed and unmarkFileAsViewed (pr_file_viewed and
// pr_file_unviewed), and archivePullRequest, unarchivePullRequest and
// disablePullRequestAutoMerge, which refuse every case.
//
// Captured: alpha, the pull request's author, resolving and unresolving a
// thread (pr-bumps 287 and 295; bump-timing 152): the thread answers
// isResolved, and the pull request's updatedAt doesn't move. Everything else
// is believed, from the schema (specs/github/schema.docs.graphql) and the
// domain's rules: someone the domain refuses is FORBIDDEN in GitHub's words
// for other mutations, a node that names nothing the viewer can see
// NOT_FOUND, and what no capture shows is NOT_IMPLEMENTED before anything is
// appended.

// threadRefusals is a thread or review comment mutation's answer to the
// domain's refusals: FORBIDDEN for a viewer it refuses, NOT_FOUND for what
// isn't there (a thread of someone else's pending review), NOT_IMPLEMENTED
// naming anything else.
func threadRefusals(ctx context.Context, mutation, id string) refusals {
	field := lowerFirst(mutation)
	ni := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + field + ": GitHub's answer to " + what) }
	}
	return refusals{
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		reference:  func() error { return nodeMissing(id) },
		invalid:    ni("a write the domain refuses as invalid"),
		exists:     ni("a write of what is already so"),
		blocked:    ni("a write by a user the repository's owner blocked"),
	}
}

// threadSubject is the review thread a threadId names, its first comment and
// its pull request, as the viewer sees them; the pull request is refused
// where reviewPull refuses it.
func (r *Resolver) threadSubject(ctx context.Context, field, id string) (prproj.Thread, prproj.ReviewComment, prproj.Pull, error) {
	repoID, n, err := repoNode(field, id, ids.ReviewThread, "pull request review thread")
	if err != nil {
		return prproj.Thread{}, prproj.ReviewComment{}, prproj.Pull{}, err
	}
	v := viewerOf(ctx)
	t, err := r.pulls.ThreadByID(ctx, v, n)
	if err == nil && t.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return prproj.Thread{}, prproj.ReviewComment{}, prproj.Pull{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	root, err := r.pulls.ReviewCommentByID(ctx, v, t.ID)
	if err != nil {
		return prproj.Thread{}, prproj.ReviewComment{}, prproj.Pull{}, fmt.Errorf("twin: the thread's first comment: %w", err)
	}
	p, err := r.pulls.PullByID(ctx, v, t.PullRef.ID)
	if err != nil {
		return prproj.Thread{}, prproj.ReviewComment{}, prproj.Pull{}, fmt.Errorf("twin: the thread's pull request: %w", err)
	}
	return t, root, p, r.reviewPull(ctx, field, p)
}

// appResolution is reviewwrite.AppResolution's refusal of an App's token. A
// person's write passes.
func appResolution(ctx context.Context, field string, root prproj.ReviewComment) error {
	if auth.CredentialFrom(ctx).Installation == nil {
		return nil
	}
	if u := reviewwrite.AppResolution(string(viewerOf(ctx)), root); u != nil {
		return unsupportedArg(field, u)
	}
	return nil
}

// resolution resolves (true) or unresolves a thread and reads it back.
func (r *Resolver) resolution(ctx context.Context, mutation, id string, resolve bool) (*model.PullRequestReviewThread, error) {
	field := lowerFirst(mutation)
	if err := r.writeGate(ctx); err != nil {
		return nil, err
	}
	t, root, p, err := r.threadSubject(ctx, field, id)
	if err != nil {
		return nil, err
	}
	if err := appResolution(ctx, field, root); err != nil {
		return nil, err
	}
	if u := reviewwrite.Resolution(t, root, resolve); u != nil {
		return nil, unsupportedArg(field, u)
	}
	var ev eventlog.Payload = prdomain.ReviewThreadUnresolved{Repo: p.Repo, Number: p.Number, Thread: t.ID}
	if resolve {
		ev = prdomain.ReviewThreadResolved{Repo: p.Repo, Number: p.Number, Thread: t.ID}
	}
	if err := r.command(ctx, "Mutation."+field, ev, threadRefusals(ctx, mutation, id)); err != nil {
		return nil, err
	}
	t, err = r.pulls.ThreadByID(ctx, viewerOf(ctx), t.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the thread just written: %w", err)
	}
	return threadModel(t)
}

// ResolveReviewThread marks a thread resolved (captured, pr-bumps 287): the
// pull request's author or someone with write (believed), and an App only a
// thread it started (reviewwrite.AppResolution). A resolution
// reason is Copilot's, which PullRequestReviewThread doesn't read here, so
// sending one is not implemented.
func (m mutationResolver) ResolveReviewThread(ctx context.Context, input model.ResolveReviewThreadInput) (*model.ResolveReviewThreadPayload, error) {
	if err := m.r.nodeGate(ctx, &input.ThreadID); err != nil {
		return nil, err
	}
	if input.ResolutionReason != nil {
		return nil, notImplementedArg("Mutation.resolveReviewThread with a resolutionReason")
	}
	t, err := m.r.resolution(ctx, "ResolveReviewThread", input.ThreadID, true)
	if err != nil {
		return nil, err
	}
	return &model.ResolveReviewThreadPayload{ClientMutationID: input.ClientMutationID, Thread: t}, nil
}

// UnresolveReviewThread marks a resolved thread unresolved (captured,
// pr-bumps 295).
func (m mutationResolver) UnresolveReviewThread(ctx context.Context, input model.UnresolveReviewThreadInput) (*model.UnresolveReviewThreadPayload, error) {
	t, err := m.r.resolution(ctx, "UnresolveReviewThread", input.ThreadID, false)
	if err != nil {
		return nil, err
	}
	return &model.UnresolveReviewThreadPayload{ClientMutationID: input.ClientMutationID, Thread: t}, nil
}

// reviewCommentSubject is the review comment an ID names and its pull
// request, as the viewer sees them (someone else's pending comment is
// NOT_FOUND). An App changes only its own (reviewwrite.AppWrite).
func (r *Resolver) reviewCommentSubject(ctx context.Context, field, id string) (prproj.ReviewComment, prproj.Pull, error) {
	c, p, err := pullChild(ctx, r, field, id, ids.ReviewComment, "pull request review comment", r.pulls.ReviewCommentByID,
		func(c prproj.ReviewComment) (int64, int64) { return c.RepoID, c.PullRef.ID })
	if err != nil {
		return c, p, err
	}
	return c, p, appWrite(ctx, field, c.Author.Login, p.Locked)
}

// UpdatePullRequestReviewComment changes a review comment's body: its author
// only (believed; an admin's edit of someone else's isn't modelled,
// reviewwrite.CommentEdit). The pull request's updatedAt doesn't move
// (captured over REST, pr-bumps).
func (m mutationResolver) UpdatePullRequestReviewComment(ctx context.Context, input model.UpdatePullRequestReviewCommentInput) (*model.UpdatePullRequestReviewCommentPayload, error) {
	const mutation, field = "UpdatePullRequestReviewComment", "updatePullRequestReviewComment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	id := input.PullRequestReviewCommentID
	c, p, err := m.r.reviewCommentSubject(ctx, field, id)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	if u := reviewwrite.CommentEdit(string(v), p.Repository.Permission.AtLeast(orgdomain.Admin), c, input.Body); u != nil {
		return nil, unsupportedArg(field, u)
	}
	ev := prdomain.ReviewCommentEdited{Repo: p.Repo, Number: p.Number, Comment: c.ID, Body: input.Body}
	if err := m.r.command(ctx, "Mutation."+field, ev, threadRefusals(ctx, mutation, id)); err != nil {
		return nil, err
	}
	c, err = m.r.pulls.ReviewCommentByID(ctx, v, c.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the comment just written: %w", err)
	}
	return &model.UpdatePullRequestReviewCommentPayload{ClientMutationID: input.ClientMutationID, PullRequestReviewComment: reviewCommentModel(c)}, nil
}

// hasReplies says the thread of c has more than one comment.
func (r *Resolver) hasReplies(ctx context.Context, c prproj.ReviewComment) (bool, error) {
	thread, err := r.pulls.ThreadComments(ctx, viewerOf(ctx), c.ThreadID, projection.PageArgs{Size: 2})
	if err != nil {
		return false, fmt.Errorf("twin: the comment's thread: %w", err)
	}
	return len(thread.Items) > 1, nil
}

// DeletePullRequestReviewComment deletes a review comment: its author or
// someone with write (believed, as issue comments' captured rule). The
// payload is the comment as it was, and its review as it is now, or as it
// was when deleting its last comment removed it (believed). A thread's first
// comment while it has replies isn't modelled (reviewwrite.CommentDeletion).
func (m mutationResolver) DeletePullRequestReviewComment(ctx context.Context, input model.DeletePullRequestReviewCommentInput) (*model.DeletePullRequestReviewCommentPayload, error) {
	const mutation, field = "DeletePullRequestReviewComment", "deletePullRequestReviewComment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	c, p, err := m.r.reviewCommentSubject(ctx, field, input.ID)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	replies, err := m.r.hasReplies(ctx, c)
	if err != nil {
		return nil, err
	}
	if u := reviewwrite.CommentDeletion(c, replies); u != nil {
		return nil, unsupportedArg(field, u)
	}
	before, err := m.r.pulls.ReviewByID(ctx, v, c.ReviewID)
	if err != nil {
		return nil, fmt.Errorf("twin: the comment's review: %w", err)
	}
	ev := prdomain.ReviewCommentDeleted{Repo: p.Repo, Number: p.Number, Comment: c.ID}
	refused := threadRefusals(ctx, mutation, input.ID)
	// A reply the viewer can't see (another actor's pending one) is refused as
	// one it can.
	refused.cases = []refusalCase{{err: prdomain.ErrThreadReplied, answer: func() error { return unsupportedArg(field, reviewwrite.CommentDeletion(c, true)) }}}
	if err := m.r.command(ctx, "Mutation."+field, ev, refused); err != nil {
		return nil, err
	}
	rv, err := m.r.pulls.ReviewByID(ctx, v, c.ReviewID)
	switch {
	case errors.Is(err, prproj.ErrNotFound):
		rv = before
	case err != nil:
		return nil, fmt.Errorf("twin: the comment's review after: %w", err)
	}
	review, err := reviewModel(rv)
	if err != nil {
		return nil, err
	}
	return &model.DeletePullRequestReviewCommentPayload{
		ClientMutationID: input.ClientMutationID, PullRequestReview: review, PullRequestReviewComment: reviewCommentModel(c),
	}, nil
}

// fileView marks (true) or unmarks the viewer's view of a changed file and
// reads the pull request back. Anyone who can read the pull request may
// (believed: it is the reader's own state); a path that isn't a changed file,
// and a file already as asked, are NOT_IMPLEMENTED (unrecorded).
func (r *Resolver) fileView(ctx context.Context, mutation, pullID, path string, viewed bool) (*model.PullRequest, error) {
	field := lowerFirst(mutation)
	if err := r.writeGate(ctx); err != nil {
		return nil, err
	}
	p, err := r.draftSubject(ctx, field, pullID)
	if err != nil {
		return nil, err
	}
	f, err := r.pulls.FileAt(ctx, viewerOf(ctx), p.ID, path)
	switch {
	case errors.Is(err, prproj.ErrNotFound):
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to a path that isn't one of the pull request's changed files")
	case err != nil:
		return nil, fmt.Errorf("twin: the pull request's changed file: %w", err)
	case viewed && f.ViewedState == string(model.FileViewedStateViewed):
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to marking a file already viewed")
	case !viewed && f.ViewedState == string(model.FileViewedStateUnviewed):
		return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to unmarking a file that isn't marked")
	}
	var ev eventlog.Payload = prdomain.PRFileUnviewed{Repo: p.Repo, Number: p.Number, Path: path}
	if viewed {
		ev = prdomain.PRFileViewed{Repo: p.Repo, Number: p.Number, Path: path}
	}
	if err := r.command(ctx, "Mutation."+field, ev, threadRefusals(ctx, mutation, pullID)); err != nil {
		return nil, err
	}
	return r.pullByID(ctx, p.ID)
}

// MarkFileAsViewed marks a changed file viewed by the viewer, at what it is
// now: its viewerViewedState reads VIEWED, then DISMISSED once a push
// changes the file (believed, from FileViewedState's descriptions).
func (m mutationResolver) MarkFileAsViewed(ctx context.Context, input model.MarkFileAsViewedInput) (*model.MarkFileAsViewedPayload, error) {
	pr, err := m.r.fileView(ctx, "MarkFileAsViewed", input.PullRequestID, input.Path, true)
	if err != nil {
		return nil, err
	}
	return &model.MarkFileAsViewedPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}

// UnmarkFileAsViewed takes back the viewer's mark on a changed file, VIEWED
// or DISMISSED: it reads UNVIEWED.
func (m mutationResolver) UnmarkFileAsViewed(ctx context.Context, input model.UnmarkFileAsViewedInput) (*model.UnmarkFileAsViewedPayload, error) {
	pr, err := m.r.fileView(ctx, "UnmarkFileAsViewed", input.PullRequestID, input.Path, false)
	if err != nil {
		return nil, err
	}
	return &model.UnmarkFileAsViewedPayload{ClientMutationID: input.ClientMutationID, PullRequest: pr}, nil
}

// archiveRefusal is archivePullRequest's and unarchivePullRequest's answer:
// the pull request must be one the viewer can see, and the schema documents
// the triage role or higher (FORBIDDEN, in GitHub's words for other
// mutations: believed). Past that, archiving isn't modelled: no field of the
// schema reads it (PullRequest has no isArchived, only the timeline's
// ARCHIVED_EVENT and UNARCHIVED_EVENT item types, which have no object type),
// and whether it locks, hides or is listed as closed isn't recorded
// (backlog: archived-pull-requests.md).
func (r *Resolver) archiveRefusal(ctx context.Context, mutation, id string) error {
	field := lowerFirst(mutation)
	p, err := r.lifecyclePull(ctx, field, id)
	if err != nil {
		return err
	}
	if !p.Repository.Permission.AtLeast(orgdomain.Triage) {
		return noPermission(viewerOf(ctx), mutation)
	}
	return notImplementedArg("Mutation." + field + " (archiving a pull request isn't modelled: no field reads it, and what it changes isn't recorded)")
}

// ArchivePullRequest refuses every case (archiveRefusal).
func (m mutationResolver) ArchivePullRequest(ctx context.Context, input model.ArchivePullRequestInput) (*model.ArchivePullRequestPayload, error) {
	return nil, m.r.archiveRefusal(ctx, "ArchivePullRequest", input.PullRequestID)
}

// UnarchivePullRequest refuses every case (archiveRefusal): no pull request
// is ever archived in the twin.
func (m mutationResolver) UnarchivePullRequest(ctx context.Context, input model.UnarchivePullRequestInput) (*model.UnarchivePullRequestPayload, error) {
	return nil, m.r.archiveRefusal(ctx, "UnarchivePullRequest", input.PullRequestID)
}

// DisablePullRequestAutoMerge refuses every case: the twin never enables
// auto-merge (enablePullRequestAutoMerge refuses, card 124), so there is
// none to disable, and GitHub's answer to disabling what isn't enabled isn't
// recorded. A pull request the viewer can't see is NOT_FOUND first.
func (m mutationResolver) DisablePullRequestAutoMerge(ctx context.Context, input model.DisablePullRequestAutoMergeInput) (*model.DisablePullRequestAutoMergePayload, error) {
	const field = "disablePullRequestAutoMerge"
	if input.IncludeStack != nil && *input.IncludeStack {
		return nil, notImplementedArg("Mutation." + field + " with includeStack")
	}
	if _, err := m.r.lifecyclePull(ctx, field, input.PullRequestID); err != nil {
		return nil, err
	}
	return nil, notImplementedArg("Mutation." + field + ": GitHub's answer to disabling auto-merge on a pull request without it (the twin never enables it)")
}
