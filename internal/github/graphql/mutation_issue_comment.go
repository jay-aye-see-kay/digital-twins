package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The issue comment mutations (card 094, docs/domain-issues.md#issue-comments):
// addComment on an issue or a pull request, updateIssueComment,
// deleteIssueComment, minimizeComment, unminimizeComment, pinIssueComment
// and unpinIssueComment. Recorded in issues-graphql 48 to 71:
//
//   - a comment on a locked issue by someone without write is UNPROCESSABLE
//     "Unable to create comment because issue is locked", a null payload (48);
//   - someone who may not update, minimize, pin or delete is FORBIDDEN "<login>
//     does not have the correct permissions to execute `<Mutation>`" (61, 64,
//     67), and a comment that isn't there, or isn't visible to the viewer, is
//     NOT_FOUND "Could not resolve to a node with the global id of '<id>'."
//     (62, 63, 69);
//   - a comment's author may delete it (70).
//
// Believed: writing what is already so (minimizing a minimized comment,
// showing a shown one, pinning the pinned one, unpinning one that isn't)
// answers as a write and changes nothing; what the domain refuses for any
// other reason, a blank body or a second pinned comment, is NOT_IMPLEMENTED.

// errNothingToDo marks a refusal that means the comment is already as the
// mutation asks.
var errNothingToDo = errors.New("already so")

// commentOfNode is the issue comment an IC_ node ID names, as the viewer
// sees it.
func (r *Resolver) commentOfNode(ctx context.Context, id string) (prproj.IssueComment, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.IssueComment {
		return prproj.IssueComment{}, nodeMissing(id)
	}
	c, err := r.pulls.IssueCommentByID(ctx, viewerOf(ctx), n)
	if err == nil && c.RepoID != repoID {
		err = prproj.ErrNotFound
	}
	if err != nil {
		return prproj.IssueComment{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return c, nil
}

// appMayComment refuses a comment write by an App's token where it doesn't
// reach the repository, by an App REST can't serve, and on a plain issue: FORBIDDEN without issues=write
// (pull_requests covers a pull request's conversation only), and with it not
// implemented (docs/app-writers.md#refusals; believed). id is the node the
// mutation named. A person's write passes.
func (r *Resolver) appMayComment(ctx context.Context, field, id string, repoID int64, plain bool) error {
	g := auth.CredentialFrom(ctx).Installation
	if g == nil {
		return nil
	}
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
	if err != nil {
		return fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	if err := r.checkRepoReach(ctx, g, repo, id); err != nil {
		return err
	}
	switch {
	case !plain:
		return r.checkCallerWritable(ctx, field, g)
	case !issuesWrite.Permits(g.Permissions):
		return integrationForbidden()
	}
	return notImplementedArg("Mutation." + field + " on a plain issue by an App's installation token")
}

// commentRefusals are what a comment mutation answers the domain's refusals.
func commentRefusals(ctx context.Context, mutation, id, what string) refusals {
	return refusals{
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		reference:  func() error { return nodeMissing(id) },
		invalid:    func() error { return notImplementedArg("Mutation." + lowerFirst(mutation) + " " + what) },
		blocked: func() error {
			return notImplementedArg("Mutation." + lowerFirst(mutation) + " by a user the repository's owner blocked")
		},
	}
}

// commentRead reads a comment again as the viewer sees it, for a payload.
func (r *Resolver) commentRead(ctx context.Context, id int64) (*model.IssueComment, error) {
	c, err := r.pulls.IssueCommentByID(ctx, viewerOf(ctx), id)
	if err != nil {
		return nil, fmt.Errorf("twin: the comment just written: %w", err)
	}
	return issueCommentModel(c), nil
}

// commentSubject is the issue or pull request an addComment names.
type commentSubject struct {
	repo     string
	repoID   int64
	number   int
	issueID  int64
	archived bool
	plain    bool // an issue that isn't a pull request
	// perm is the viewer's permission on its repository.
	perm orgdomain.Permission
	read func() (model.Node, error)
}

func (r *Resolver) commentSubjectOfNode(ctx context.Context, id string) (commentSubject, error) {
	v := viewerOf(ctx)
	kind, repoID, n, err := ids.ParseRepoNode(id)
	switch {
	case err == nil && kind == ids.Issue:
		is, err := r.issueOfNode(ctx, id)
		if err != nil {
			return commentSubject{}, err
		}
		return commentSubject{repo: is.Repo, repoID: is.RepoID, number: is.Number, issueID: is.ID, archived: is.Repository.Archived, plain: true, perm: is.Repository.Permission, read: func() (model.Node, error) {
			return r.issueRead(ctx, is.ID)
		}}, nil
	case err == nil && kind == ids.PullRequest:
		p, err := r.pulls.PullByID(ctx, v, n)
		if err == nil && p.RepoID != repoID {
			err = prproj.ErrNotFound
		}
		if err != nil {
			return commentSubject{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
		}
		return commentSubject{repo: p.Repo, repoID: p.RepoID, number: p.Number, issueID: p.IssueID(), archived: p.Repository.Archived, perm: p.Repository.Permission, read: func() (model.Node, error) {
			return r.pullByID(ctx, p.ID)
		}}, nil
	}
	return commentSubject{}, nodeMissing(id)
}

// AddComment posts a comment on an issue or a pull request (captured: 49, 56
// to 59, 71; the locked refusal, 48). The payload's commentEdge has the new
// comment's cursor in the subject's comments, and its subject is the issue
// or pull request, as it reads now. timelineEdge is the comment's edge in
// the issue's timeline (card 100); a pull request's timeline is milestone 4's,
// so it is not implemented there.
func (m mutationResolver) AddComment(ctx context.Context, input model.AddCommentInput) (*model.AddCommentPayload, error) {
	const mutation = "AddComment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	s, err := m.r.commentSubjectOfNode(ctx, input.SubjectID)
	if err != nil {
		return nil, err
	}
	if err := m.r.appMayComment(ctx, lowerFirst(mutation), input.SubjectID, s.repoID, s.plain); err != nil {
		return nil, err
	}
	rf := commentRefusals(ctx, mutation, input.SubjectID, "with a blank body")
	// A blank body is UNPROCESSABLE with a null payload (captured: issues-graphql
	// 059).
	rf.invalid = func() error { return unprocessable("Body cannot be blank") }
	// The domain refuses a comment on a locked conversation, and on an archived
	// repository, with ErrNotAllowed: only the lock is recorded.
	rf.notAllowed = func() error {
		if s.archived {
			return notImplementedArg("Mutation.addComment on an archived repository")
		}
		return unprocessable("Unable to create comment because issue is locked")
	}
	ev, err := m.r.commandEvent(ctx, "Mutation.addComment", prdomain.IssueCommentPosted{Repo: s.repo, Number: s.number, Body: input.Body}, rf)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	c, err := m.r.pulls.IssueCommentByID(ctx, v, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("twin: the comment just written: %w", err)
	}
	last, err := m.r.pulls.IssueComments(ctx, v, s.issueID, projection.PageArgs{Size: 1, Backward: true})
	if err != nil || len(last.Cursors) != 1 {
		return nil, fmt.Errorf("twin: the new comment's cursor: %w", err)
	}
	subject, err := s.read()
	if err != nil {
		return nil, err
	}
	return &model.AddCommentPayload{
		ClientMutationID: input.ClientMutationID, Subject: subject,
		CommentEdge: &model.IssueCommentEdge{Cursor: last.Cursors[0], Node: issueCommentModel(c)},
	}, nil
}

// UpdateIssueComment changes a comment's body: its author, or an admin
// (captured: bravo's own, 60; charlie refused bravo's, 61).
func (m mutationResolver) UpdateIssueComment(ctx context.Context, input model.UpdateIssueCommentInput) (*model.UpdateIssueCommentPayload, error) {
	const mutation = "UpdateIssueComment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	c, err := m.r.commentOfNode(ctx, input.ID)
	if err != nil {
		return nil, err
	}
	if err := m.r.appMayComment(ctx, lowerFirst(mutation), input.ID, c.RepoID, !c.IsPull()); err != nil {
		return nil, err
	}
	p := prdomain.IssueCommentEdited{Repo: c.Repo, Number: c.Number, Comment: c.ID, Body: input.Body}
	if err := m.r.command(ctx, "Mutation.updateIssueComment", p, commentRefusals(ctx, mutation, input.ID, "with a blank body")); err != nil {
		return nil, err
	}
	out, err := m.r.commentRead(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	return &model.UpdateIssueCommentPayload{ClientMutationID: input.ClientMutationID, IssueComment: out}, nil
}

// DeleteIssueComment deletes a comment: its author (captured: charlie's own,
// 70) or write (bravo's, 68). A deleted comment is NOT_FOUND (69).
func (m mutationResolver) DeleteIssueComment(ctx context.Context, input model.DeleteIssueCommentInput) (*model.DeleteIssueCommentPayload, error) {
	const mutation = "DeleteIssueComment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	c, err := m.r.commentOfNode(ctx, input.ID)
	if err != nil {
		return nil, err
	}
	if err := m.r.appMayComment(ctx, lowerFirst(mutation), input.ID, c.RepoID, !c.IsPull()); err != nil {
		return nil, err
	}
	p := prdomain.IssueCommentDeleted{Repo: c.Repo, Number: c.Number, Comment: c.ID}
	if err := m.r.command(ctx, "Mutation.deleteIssueComment", p, commentRefusals(ctx, mutation, input.ID, "")); err != nil {
		return nil, err
	}
	return &model.DeleteIssueCommentPayload{ClientMutationID: input.ClientMutationID}, nil
}

// minimizableOfNode is the issue comment a minimizeComment or
// unminimizeComment subject names. Other minimizable things (a review
// comment, a commit's, a discussion's, a gist's) are not implemented.
func (r *Resolver) minimizableOfNode(ctx context.Context, mutation, id string) (prproj.IssueComment, error) {
	kind, _, _, err := ids.ParseRepoNode(id)
	if err == nil && kind != ids.IssueComment {
		return prproj.IssueComment{}, notImplementedArg("Mutation." + lowerFirst(mutation) + " on a " + string(kind))
	}
	return r.commentOfNode(ctx, id)
}

// swallow turns the refusal that means "already so" into success.
func swallow(err error) error {
	if errors.Is(err, errNothingToDo) {
		return nil
	}
	return err
}

// MinimizeComment hides an issue comment behind a classifier: its author or
// write (captured: charlie refused bravo's, 64; admin's own of charlie's was
// NOT_FOUND because that account is flagged, 62).
func (m mutationResolver) MinimizeComment(ctx context.Context, input model.MinimizeCommentInput) (*model.MinimizeCommentPayload, error) {
	const mutation = "MinimizeComment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	c, err := m.r.minimizableOfNode(ctx, mutation, input.SubjectID)
	if err != nil {
		return nil, err
	}
	rf := commentRefusals(ctx, mutation, input.SubjectID, "with a classifier the twin refuses")
	rf.exists = func() error { return errNothingToDo }
	p := prdomain.CommentMinimized{Repo: c.Repo, Number: c.Number, Comment: c.ID, Classifier: prdomain.Classifier(strings.ToLower(string(input.Classifier)))}
	if err := swallow(m.r.command(ctx, "Mutation.minimizeComment", p, rf)); err != nil {
		return nil, err
	}
	out, err := m.r.commentRead(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	return &model.MinimizeCommentPayload{ClientMutationID: input.ClientMutationID, MinimizedComment: out}, nil
}

// UnminimizeComment shows a minimized comment again, for the same people.
func (m mutationResolver) UnminimizeComment(ctx context.Context, input model.UnminimizeCommentInput) (*model.UnminimizeCommentPayload, error) {
	const mutation = "UnminimizeComment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	c, err := m.r.minimizableOfNode(ctx, mutation, input.SubjectID)
	if err != nil {
		return nil, err
	}
	rf := commentRefusals(ctx, mutation, input.SubjectID, "")
	rf.invalid = func() error { return errNothingToDo } // it isn't minimized
	p := prdomain.CommentUnminimized{Repo: c.Repo, Number: c.Number, Comment: c.ID}
	if err := swallow(m.r.command(ctx, "Mutation.unminimizeComment", p, rf)); err != nil {
		return nil, err
	}
	out, err := m.r.commentRead(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	return &model.UnminimizeCommentPayload{ClientMutationID: input.ClientMutationID, UnminimizedComment: out}, nil
}

// pinChange makes a pin or an unpin of the comment a node ID names, and
// reads it back. already is how the domain says the comment is as asked.
func (m mutationResolver) pinChange(ctx context.Context, mutation, nodeID, what string, event func(c prproj.IssueComment) eventlog.Payload, already func(*refusals)) (*model.IssueComment, error) {
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	c, err := m.r.commentOfNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	rf := commentRefusals(ctx, mutation, nodeID, what)
	already(&rf)
	if err := swallow(m.r.command(ctx, "Mutation."+lowerFirst(mutation), event(c), rf)); err != nil {
		return nil, err
	}
	return m.r.commentRead(ctx, c.ID)
}

// PinIssueComment pins a comment to its issue: write (captured: admin, 65;
// charlie refused, 67). Pinning the pinned comment changes nothing;
// pinning another while one is pinned is not implemented.
func (m mutationResolver) PinIssueComment(ctx context.Context, input model.PinIssueCommentInput) (*model.PinIssueCommentPayload, error) {
	out, err := m.pinChange(ctx, "PinIssueComment", input.IssueCommentID, "on an issue that has another comment pinned",
		func(c prproj.IssueComment) eventlog.Payload {
			return prdomain.IssueCommentPinned{Repo: c.Repo, Number: c.Number, Comment: c.ID}
		},
		func(rf *refusals) { rf.exists = func() error { return errNothingToDo } })
	if err != nil {
		return nil, err
	}
	return &model.PinIssueCommentPayload{ClientMutationID: input.ClientMutationID, IssueComment: out}, nil
}

// UnpinIssueComment unpins the pinned comment (captured: admin, 66). A
// comment that isn't pinned stays so.
func (m mutationResolver) UnpinIssueComment(ctx context.Context, input model.UnpinIssueCommentInput) (*model.UnpinIssueCommentPayload, error) {
	out, err := m.pinChange(ctx, "UnpinIssueComment", input.IssueCommentID, "",
		func(c prproj.IssueComment) eventlog.Payload {
			return prdomain.IssueCommentUnpinned{Repo: c.Repo, Number: c.Number, Comment: c.ID}
		},
		func(rf *refusals) { rf.invalid = func() error { return errNothingToDo } }) // it isn't pinned
	if err != nil {
		return nil, err
	}
	return &model.UnpinIssueCommentPayload{ClientMutationID: input.ClientMutationID, IssueComment: out}, nil
}
