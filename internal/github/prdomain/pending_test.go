package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// carolsPending is carol's pending review of pull request 1, with one
// comment on a.txt line 2; its ID is the write's sequence.
func carolsPending(w *story.World) *story.Review {
	return w.Repo("acme/api").PR(1).By("carol").StartReview("draft", story.Inline("a.txt", 2, "hmm"))
}

// The rules of card 034's writes: a pending review is its author's alone, one
// at a time, submitted or deleted once; a file-level comment names a file of
// the diff and no place in it.
//
//nolint:funlen // a table of one case per refusal
func TestPendingReviewRejections(t *testing.T) {
	t.Parallel()

	var (
		pending *story.Review
		thread  int64
	)
	start := func(w *story.World) { pending = carolsPending(w) }
	submit := func(actor string, state prdomain.ReviewState, cs ...prdomain.InlineComment) func() (string, write.Payload) {
		return func() (string, write.Payload) {
			return actor, prdomain.ReviewSubmitted{Repo: "acme/api", Number: 1, Review: pending.ID(), State: state, Comments: cs}
		}
	}
	other := func(actor string, p func(id int64) write.Payload) func() (string, write.Payload) {
		return func() (string, write.Payload) { return actor, p(pending.ID()) }
	}
	file := func(path string) prdomain.InlineComment {
		return prdomain.InlineComment{Path: path, SubjectType: prdomain.OnFile, Body: "the file"}
	}
	for _, c := range []struct {
		name  string
		setup func(w *story.World)
		does  func() (string, write.Payload)
		err   error
	}{
		{"a second pending review", start, func() (string, write.Payload) {
			return "carol", prdomain.ReviewStarted{Repo: "acme/api", Number: 1, Body: "again"}
		}, write.ErrExists},
		{"a direct review beside a pending one", start, func() (string, write.Payload) {
			return "carol", reviewOf(prdomain.Approved, "")
		}, write.ErrExists},
		{"a reply beside a pending review", func(w *story.World) {
			thread = w.Repo("acme/api").PR(1).By("alice").ReviewComment("", story.Inline("a.txt", 1, "look")).Comment(0)
			start(w)
		}, func() (string, write.Payload) {
			return "carol", reviewOf(prdomain.Commented, "", prdomain.InlineComment{ReplyTo: thread, Body: "seen it"})
		}, write.ErrExists},
		{"someone else submits it", start, submit("alice", prdomain.Commented), write.ErrReference},
		{"submitted with comments of its own", start, submit("carol", prdomain.Commented, story.Inline("a.txt", 1, "late")), write.ErrInvalid},
		{"submitted twice", func(w *story.World) { start(w); pending.Submit(prdomain.Commented, "") }, submit("carol", prdomain.Commented), write.ErrInvalid},
		{"the pull request's author approves their pending review", func(w *story.World) {
			pending = w.Repo("acme/api").PR(1).By("bob").StartReview("mine")
		}, submit("bob", prdomain.Approved), write.ErrNotAllowed},
		{"an empty pending review submitted as a comment", func(w *story.World) {
			pending = w.Repo("acme/api").PR(1).By("carol").StartReview("")
		}, submit("carol", prdomain.Commented), write.ErrInvalid},
		{"someone else deletes it", start, other("alice", func(id int64) write.Payload {
			return prdomain.ReviewDeleted{Repo: "acme/api", Number: 1, Review: id}
		}), write.ErrReference},
		{"a submitted review deleted", func(w *story.World) { start(w); pending.Submit(prdomain.Commented, "") }, other("carol", func(id int64) write.Payload {
			return prdomain.ReviewDeleted{Repo: "acme/api", Number: 1, Review: id}
		}), write.ErrNotAllowed},
		{"a pending review dismissed", start, other("alice", func(id int64) write.Payload {
			return prdomain.ReviewDismissed{Repo: "acme/api", Number: 1, Review: id, Message: "no"}
		}), write.ErrReference},
		{"a pending review edited", start, other("carol", func(id int64) write.Payload {
			return prdomain.ReviewEdited{Repo: "acme/api", Number: 1, Review: id, Body: "new"}
		}), write.ErrInvalid},
		{"a reply to a pending comment", start, other("alice", func(id int64) write.Payload {
			return reviewOf(prdomain.Commented, "", prdomain.InlineComment{ReplyTo: id*1000 + 1, Body: "seen it"})
		}), write.ErrReference},
		{"a pending comment deleted alone", start, other("carol", func(id int64) write.Payload {
			return prdomain.ReviewCommentDeleted{Repo: "acme/api", Number: 1, Comment: id*1000 + 1}
		}), write.ErrInvalid},
		{"a pending thread resolved", start, other("alice", func(id int64) write.Payload {
			return prdomain.ReviewThreadResolved{Repo: "acme/api", Number: 1, Thread: id*1000 + 1}
		}), write.ErrReference},
		{"a reaction on a pending review", start, other("carol", func(id int64) write.Payload {
			return prdomain.ReactionAdded{Repo: "acme/api", Number: 1, Subject: prdomain.OnReview, ID: id, Content: prdomain.Eyes}
		}), write.ErrReference},
		// Card 122b: a comment added to a pending review after it started.
		{"a comment added to someone else's pending review", start, other("alice", func(id int64) write.Payload {
			return prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 1, Review: id, Comment: story.Inline("a.txt", 1, "mine")}
		}), write.ErrReference},
		{"a comment added to a submitted review", func(w *story.World) { start(w); pending.Submit(prdomain.Commented, "") }, other("carol", func(id int64) write.Payload {
			return prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 1, Review: id, Comment: story.Inline("a.txt", 1, "late")}
		}), write.ErrInvalid},
		{"a comment added to no review", nil, func() (string, write.Payload) {
			return "carol", prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 1, Review: 999, Comment: story.Inline("a.txt", 1, "where")}
		}, write.ErrReference},
		{"a reply to its own pending comment", start, other("carol", func(id int64) write.Payload {
			return prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 1, Review: id, Comment: prdomain.InlineComment{ReplyTo: id*1000 + 1, Body: "and"}}
		}), write.ErrReference},
		{"a comment added off the diff", start, other("carol", func(id int64) write.Payload {
			return prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 1, Review: id, Comment: story.Inline("README.md", 1, "off")}
		}), write.ErrInvalid},
		{"a comment added with no body", start, other("carol", func(id int64) write.Payload {
			return prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 1, Review: id, Comment: story.Inline("a.txt", 1, "")}
		}), write.ErrInvalid},
		{"a file-level comment on a file not in the diff", nil, func() (string, write.Payload) {
			return "carol", reviewOf(prdomain.Commented, "", file("README.md"))
		}, write.ErrInvalid},
		{"a file-level comment with a line", nil, func() (string, write.Payload) {
			c := file("a.txt")
			c.Line = 1
			return "carol", reviewOf(prdomain.Commented, "", c)
		}, write.ErrInvalid},
		{"an unknown subject type", nil, func() (string, write.Payload) {
			c := story.Inline("a.txt", 1, "x")
			c.SubjectType = "hunk"
			return "carol", reviewOf(prdomain.Commented, "", c)
		}, write.ErrInvalid},
	} {
		w := base()
		if c.setup != nil {
			c.setup(w)
		}
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
		w.Do(c.does())
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// What is allowed: a pending review submitted with a new body and deleted
// ones replaced, a file-level comment answered, a reply from a pending
// review to a published thread, and a thread and a reply added to a pending
// review after it started.
func TestPendingReviewsAllowed(t *testing.T) {
	t.Parallel()

	w := base()
	pr := w.Repo("acme/api").PR(1)
	fileThread := pr.By("alice").ReviewComment("", story.FileComment("a.txt", "the whole file")).Comment(0)
	pr.By("bob").Reply(fileThread, "noted")
	gone := carolsPending(w)
	gone.Delete()
	again := pr.By("carol").StartReview("", prdomain.InlineComment{ReplyTo: fileThread, Body: "agreed"})
	// Card 122b: a thread and a reply added to it after it started.
	again.Add(story.Inline("a.txt", 2, "and here"))
	again.Add(prdomain.InlineComment{ReplyTo: fileThread, Body: "also"})
	again.Submit(prdomain.Approved, "")
	pr.By("carol").StartReview("", story.Inline("a.txt", 3, "unused")) // a new one after the submission
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
}
