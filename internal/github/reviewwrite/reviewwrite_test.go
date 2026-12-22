package reviewwrite_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// TestDraft: a comment joins only a pending review on the pull request's
// head now (card 122b); a submitted review is unrecorded, an earlier head
// not modelled, unless the comment names its own commit (card 134b).
func TestDraft(t *testing.T) {
	t.Parallel()

	p := prproj.Pull{HeadSHA: "abc123"}
	for _, c := range []struct {
		name       string
		r          prproj.Review
		refused    bool
		unrecorded bool
	}{
		{"pending on the head", prproj.Review{State: prproj.ReviewPending, CommitSHA: "ABC123"}, false, false},
		{"submitted", prproj.Review{State: prproj.ReviewCommented, CommitSHA: "abc123"}, true, true},
		{"pending on an earlier head", prproj.Review{State: prproj.ReviewPending, CommitSHA: "def456"}, true, false},
	} {
		verdict(t, c.name, reviewwrite.Draft(p, c.r), c.refused, c.unrecorded)
	}
	verdict(t, "on its own commit, pending on an earlier head", reviewwrite.DraftOnCommit(prproj.Review{State: prproj.ReviewPending, CommitSHA: "def456"}), false, false)
	verdict(t, "on its own commit, submitted", reviewwrite.DraftOnCommit(prproj.Review{State: prproj.ReviewCommented, CommitSHA: "abc123"}), true, true)
}

// TestAppWrite: an App changes only its own comment, in any case, and writes
// nothing to a locked conversation.
func TestAppWrite(t *testing.T) {
	t.Parallel()

	verdict(t, "a new comment", reviewwrite.AppWrite("gate[bot]", "", false), false, false)
	verdict(t, "its own", reviewwrite.AppWrite("gate[bot]", "Gate[bot]", false), false, false)
	verdict(t, "another's", reviewwrite.AppWrite("gate[bot]", "alice", false), true, false)
	verdict(t, "locked", reviewwrite.AppWrite("gate[bot]", "", true), true, false)
	verdict(t, "its own, locked", reviewwrite.AppWrite("gate[bot]", "gate[bot]", true), true, false)
}

// TestAppResolution: an App resolves only a thread it started, in any case.
func TestAppResolution(t *testing.T) {
	t.Parallel()

	by := func(login string) prproj.ReviewComment {
		return prproj.ReviewComment{Author: orgproj.Account{Login: login}}
	}
	verdict(t, "its own", reviewwrite.AppResolution("gate[bot]", by("Gate[bot]")), false, false)
	verdict(t, "another App's", reviewwrite.AppResolution("gate[bot]", by("critic[bot]")), true, false)
	verdict(t, "a person's of the same name", reviewwrite.AppResolution("gate[bot]", by("gate")), true, false)
}

// verdict checks one case of a reviewwrite refusal: refused or not, and
// whether GitHub's answer is what is unrecorded.
func verdict(t *testing.T, name string, u *reviewwrite.Unsupported, refused, unrecorded bool) {
	t.Helper()
	switch {
	case (u != nil) != refused:
		t.Errorf("%s: refused %v, want %v", name, u != nil, refused)
	case u != nil && u.Unrecorded != unrecorded:
		t.Errorf("%s: unrecorded %v, want %v (%s)", name, u.Unrecorded, unrecorded, u.What)
	}
}

// TestResolution: a published thread resolves when unresolved and back
// (card 125); a pending one isn't modelled, one already as asked unrecorded.
func TestResolution(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	published, pending := prproj.ReviewComment{PublishedAt: &at}, prproj.ReviewComment{}
	open, resolved := prproj.Thread{}, prproj.Thread{IsResolved: true}
	verdict(t, "resolve open", reviewwrite.Resolution(open, published, true), false, false)
	verdict(t, "unresolve resolved", reviewwrite.Resolution(resolved, published, false), false, false)
	verdict(t, "resolve resolved", reviewwrite.Resolution(resolved, published, true), true, true)
	verdict(t, "unresolve open", reviewwrite.Resolution(open, published, false), true, true)
	verdict(t, "resolve pending", reviewwrite.Resolution(open, pending, true), true, false)
}

// TestCommentEdit: the author edits a published comment (cards 125, 126);
// a pending comment and an admin's edit of another's aren't modelled, a
// blank body is unrecorded, and anyone else is left to the domain.
func TestCommentEdit(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := prproj.ReviewComment{Author: orgproj.Account{Login: "Alpha"}, PublishedAt: &at}
	pending := c
	pending.PublishedAt = nil
	verdict(t, "author", reviewwrite.CommentEdit("alpha", false, c, "new"), false, false)
	verdict(t, "author with admin", reviewwrite.CommentEdit("alpha", true, c, "new"), false, false)
	verdict(t, "other without admin", reviewwrite.CommentEdit("bravo", false, c, "new"), false, false)
	verdict(t, "other with admin", reviewwrite.CommentEdit("bravo", true, c, "new"), true, false)
	verdict(t, "pending", reviewwrite.CommentEdit("alpha", false, pending, "new"), true, false)
	verdict(t, "blank", reviewwrite.CommentEdit("alpha", false, c, " \n"), true, true)
}

// TestCommentDeletion: a published reply, or a thread's only comment,
// deletes (cards 125, 126); a pending comment, or a first comment with
// replies, isn't modelled.
func TestCommentDeletion(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	root := prproj.ReviewComment{ID: 1, PublishedAt: &at}
	reply := prproj.ReviewComment{ID: 2, ReplyToID: 1, PublishedAt: &at}
	verdict(t, "only comment", reviewwrite.CommentDeletion(root, false), false, false)
	verdict(t, "reply", reviewwrite.CommentDeletion(reply, false), false, false)
	verdict(t, "root with replies", reviewwrite.CommentDeletion(root, true), true, false)
	verdict(t, "pending", reviewwrite.CommentDeletion(prproj.ReviewComment{ID: 3}, false), true, false)
}
