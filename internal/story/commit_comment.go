package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// CommitCommentRef is a comment on a commit (card 354):
// w.Repo("acme/api").CommitComment(sha).By("erin").Says("Nice"). The
// repository's actor writes it unless By says otherwise.
type CommitCommentRef struct {
	repo  *RepoRef
	actor string
	sha   string
	// id is the comment's database ID, once it is said.
	id int64
}

// CommitComment starts a comment on a commit, named by its full SHA.
func (r *RepoRef) CommitComment(sha string) *CommitCommentRef {
	return &CommitCommentRef{repo: r, actor: r.actor, sha: sha}
}

// By sets who writes, edits or deletes it next.
func (c *CommitCommentRef) By(actor string) *CommitCommentRef {
	c.actor = actor
	return c
}

// Says posts the comment.
func (c *CommitCommentRef) Says(body string) *CommitCommentRef {
	c.repo.w.settle()
	c.id = c.repo.w.emitEvent(c.actor, prdomain.CommitCommentPosted{Repo: c.repo.name, SHA: c.sha, Body: body}).Seq
	return c
}

// Edits gives the comment a new body.
func (c *CommitCommentRef) Edits(body string) *CommitCommentRef {
	c.repo.w.settle()
	c.repo.w.emit(c.actor, prdomain.CommitCommentEdited{Repo: c.repo.name, Comment: c.id, Body: body})
	return c
}

// Deletes removes the comment.
func (c *CommitCommentRef) Deletes() *CommitCommentRef {
	c.repo.w.settle()
	c.repo.w.emit(c.actor, prdomain.CommitCommentDeleted{Repo: c.repo.name, Comment: c.id})
	return c
}

// ID is the comment's database ID, 0 before it is said.
func (c *CommitCommentRef) ID() int64 { return c.id }

// Reacts adds the actor's reaction to the comment (card 355).
func (c *CommitCommentRef) Reacts(content prdomain.Content) *CommitCommentRef {
	c.repo.w.settle()
	c.repo.w.emit(c.actor, prdomain.CommitCommentReactionAdded{Repo: c.repo.name, Comment: c.id, Content: content})
	return c
}

// Unreacts takes the actor's reaction back.
func (c *CommitCommentRef) Unreacts(content prdomain.Content) *CommitCommentRef {
	c.repo.w.settle()
	c.repo.w.emit(c.actor, prdomain.CommitCommentReactionRemoved{Repo: c.repo.name, Comment: c.id, Content: content})
	return c
}
