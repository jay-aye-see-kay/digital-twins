package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Who may comment on a commit, edit the comment and delete it (card 354;
// believed, as an issue comment's rules): in statusWorld alice owns acme,
// bob has write on acme/api and carol, a member, reads it.
func TestCommitComments(t *testing.T) {
	t.Parallel()
	const repo = "acme/api"
	cases := []struct {
		name string
		// then is what happens after carol's comment, by whom.
		actor string
		then  func(sha string, id int64) write.Payload
		err   error
	}{
		{"a reader comments", "carol", func(sha string, _ int64) write.Payload {
			return prdomain.CommitCommentPosted{Repo: repo, SHA: sha, Body: "x"}
		}, nil},
		{"with no body", "carol", func(sha string, _ int64) write.Payload { return prdomain.CommitCommentPosted{Repo: repo, SHA: sha} }, write.ErrInvalid},
		{"on a commit that isn't there", "carol", func(string, int64) write.Payload {
			return prdomain.CommitCommentPosted{Repo: repo, SHA: "0123456789012345678901234567890123456789", Body: "x"}
		}, write.ErrReference},
		{"on a branch's name", "carol", func(string, int64) write.Payload {
			return prdomain.CommitCommentPosted{Repo: repo, SHA: "main", Body: "x"}
		}, write.ErrReference},
		{"its author edits it", "carol", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentEdited{Repo: repo, Comment: id, Body: "y"}
		}, nil},
		{"an admin edits it", "alice", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentEdited{Repo: repo, Comment: id, Body: "y"}
		}, nil},
		{"a writer may not edit it", "bob", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentEdited{Repo: repo, Comment: id, Body: "y"}
		}, write.ErrNotAllowed},
		{"to no body", "carol", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentEdited{Repo: repo, Comment: id}
		}, write.ErrInvalid},
		{"an edit of none", "carol", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentEdited{Repo: repo, Comment: id + 100, Body: "y"}
		}, write.ErrReference},
		{"its author deletes it", "carol", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentDeleted{Repo: repo, Comment: id}
		}, nil},
		{"a writer deletes it", "bob", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentDeleted{Repo: repo, Comment: id}
		}, nil},
		{"a deletion of none", "bob", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentDeleted{Repo: repo, Comment: id + 100}
		}, write.ErrReference},
	}
	for _, c := range cases {
		w, sha := statusWorld()
		id := w.Repo(repo).CommitComment(sha).By("carol").Says("Why?").ID()
		w.Do(c.actor, c.then(sha, id))
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// TestCommitCommentReactions (card 355): who reads the repository reacts to a
// commit comment, with one of the eight, and takes back only what they made.
func TestCommitCommentReactions(t *testing.T) {
	t.Parallel()
	const repo = "acme/api"
	for _, c := range []struct {
		name, actor string
		then        func(sha string, id int64) write.Payload
		err         error
	}{
		{"a reader reacts to it", "bob", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentReactionAdded{Repo: repo, Comment: id, Content: prdomain.Eyes}
		}, nil},
		{"with no such emoji", "bob", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentReactionAdded{Repo: repo, Comment: id, Content: "bogus"}
		}, write.ErrInvalid},
		{"to a comment that isn't there", "bob", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentReactionAdded{Repo: repo, Comment: id + 100, Content: prdomain.Eyes}
		}, write.ErrReference},
		{"a reaction nobody made is taken back", "bob", func(_ string, id int64) write.Payload {
			return prdomain.CommitCommentReactionRemoved{Repo: repo, Comment: id, Content: prdomain.Eyes}
		}, write.ErrReference},
	} {
		w, sha := statusWorld()
		id := w.Repo(repo).CommitComment(sha).By("carol").Says("Why?").ID()
		w.Do(c.actor, c.then(sha, id))
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// TestCommitCommentsOnce: anyone who reads a public repository comments, and
// a deleted comment is gone for a second deletion.
func TestCommitCommentsOnce(t *testing.T) {
	t.Parallel()
	const repo = "acme/api"
	w, sha := statusWorld()
	w.User("dora")
	w.Do("dora", prdomain.CommitCommentPosted{Repo: repo, SHA: sha, Body: "x"})
	if err := w.Err(); err != nil {
		t.Errorf("an outsider on a public repository: %v", err)
	}
	w, sha = statusWorld()
	// One reaction of an emoji each, taken back by who made it, and gone with the comment.
	twice := w.Repo(repo).CommitComment(sha).By("carol").Says("Why?").By("bob").Reacts(prdomain.Eyes).Unreacts(prdomain.Eyes).Reacts(prdomain.Eyes)
	w.Do("bob", prdomain.CommitCommentReactionAdded{Repo: repo, Comment: twice.ID(), Content: prdomain.Eyes})
	if err := w.Err(); !errors.Is(err, write.ErrExists) {
		t.Errorf("the same reaction twice: %v", err)
	}
	w, sha = statusWorld()
	c := w.Repo(repo).CommitComment(sha).By("carol").Says("Why?").Deletes()
	w.Do("carol", prdomain.CommitCommentDeleted{Repo: repo, Comment: c.ID()})
	if err := w.Err(); !errors.Is(err, write.ErrReference) {
		t.Errorf("a second deletion: %v", err)
	}
}
