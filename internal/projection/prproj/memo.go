package prproj

import (
	"context"
	"sync"
)

// Memo keeps what one request has read, for reads it repeats: GraphQL asks
// for a review comment again for every field of it that reads another row
// (pullRequest, pullRequestReview, replyTo, commit, originalCommit,
// reactions, reactionGroups), and each read found the pull request, checked
// visibility, read the comment's page and worked out associations (about a
// tenth of the agreement tests' CPU, card 062).
//
// A read is kept under the projection's ReadState (the last event applied and
// the read clock) as well as its arguments, and a read depends on nothing
// else, so a kept read is only ever returned for a read that would have given
// the same answer: if a clock that runs brings something on, or moves, between two
// fields, the second reads afresh. Only successes are kept. A Memo lives for
// one request: it is put in the request's context (WithMemo) and dropped with
// it, so every request still makes each of its reads at least once.
type Memo struct {
	mu             sync.Mutex
	reviewComments map[memoKey]ReviewComment
	// commits are those PreloadCommits read: Commit keeps none itself.
	commits map[commitKey]Commit
	// workflowNames are those read from workflow files (WorkflowName).
	workflowNames map[nameKey]string
}

type memoKey struct {
	applied, readAt int64
	v               Viewer
	id              int64
}

// commitKey is a commit of the repository whose ID the memoKey has.
type commitKey struct {
	memoKey

	sha string
}

type memoCtxKey struct{}

// WithMemo returns ctx with a new, empty Memo for the reads made with it.
func WithMemo(ctx context.Context) context.Context {
	return context.WithValue(ctx, memoCtxKey{}, &Memo{reviewComments: map[memoKey]ReviewComment{}, commits: map[commitKey]Commit{}, workflowNames: map[nameKey]string{}})
}

// memoOf is ctx's Memo, or nil (which keeps nothing).
func memoOf(ctx context.Context) *Memo {
	m, _ := ctx.Value(memoCtxKey{}).(*Memo)
	return m
}

// memoKey is the key of a read of id as v, in the state the last Read read.
func (r *Reader) memoKey(v Viewer, id int64) memoKey {
	applied, at := r.p.ReadState()
	return memoKey{applied: applied, readAt: at.UnixNano(), v: v, id: id}
}

func (m *Memo) reviewComment(k memoKey) (ReviewComment, bool) {
	if m == nil {
		return ReviewComment{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.reviewComments[k]
	return c, ok
}

func (m *Memo) keepReviewComment(k memoKey, c ReviewComment) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reviewComments[k] = c
}

func (m *Memo) commit(k commitKey) (Commit, bool) {
	if m == nil {
		return Commit{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.commits[k]
	return c, ok
}

func (m *Memo) keepCommit(k commitKey, c Commit) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commits[k] = c
}
