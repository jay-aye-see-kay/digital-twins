package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

type step struct {
	p func(first, second int64) write.Payload
}

type commentRule struct {
	name  string
	setup []step // done by alice, each must succeed
	actor string
	p     func(first, second int64) write.Payload
	err   error
}

func pin(c int64) write.Payload {
	return prdomain.IssueCommentPinned{Repo: "acme/api", Number: 2, Comment: c}
}

func unpin(c int64) write.Payload {
	return prdomain.IssueCommentUnpinned{Repo: "acme/api", Number: 2, Comment: c}
}

func hide(c int64) write.Payload {
	return prdomain.CommentMinimized{Repo: "acme/api", Number: 2, Comment: c, Classifier: prdomain.ClassifierSpam}
}

func show(c int64) write.Payload {
	return prdomain.CommentUnminimized{Repo: "acme/api", Number: 2, Comment: c}
}

// Card 094's rules for a comment pinned and minimized. issueWorld has plain
// issue #2 in acme/api, bob's; alice owns the organisation, bob and dave
// write, carol reads.
func TestIssueCommentPinRules(t *testing.T) {
	t.Parallel()
	runCommentRules(t, []commentRule{
		{"pinning without write", nil, "carol", func(f, _ int64) write.Payload { return pin(f) }, write.ErrNotAllowed},
		{"pinning with write", nil, "bob", func(f, _ int64) write.Payload { return pin(f) }, nil},
		{"pinning a comment that isn't there", nil, "alice", func(int64, int64) write.Payload { return pin(9999) }, write.ErrReference},
		{"pinning the pinned comment", []step{{p: func(f, _ int64) write.Payload { return pin(f) }}}, "alice", func(f, _ int64) write.Payload { return pin(f) }, write.ErrExists},
		{"pinning a second comment", []step{{p: func(f, _ int64) write.Payload { return pin(f) }}}, "alice", func(_, s int64) write.Payload { return pin(s) }, write.ErrInvalid},
		{"unpinning one that isn't pinned", nil, "alice", func(f, _ int64) write.Payload { return unpin(f) }, write.ErrInvalid},
		{"unpinning without write", []step{{p: func(f, _ int64) write.Payload { return pin(f) }}}, "carol", func(f, _ int64) write.Payload { return unpin(f) }, write.ErrNotAllowed},
		{"pinning another once the first is unpinned", []step{
			{p: func(f, _ int64) write.Payload { return pin(f) }}, {p: func(f, _ int64) write.Payload { return unpin(f) }},
		}, "alice", func(_, s int64) write.Payload { return pin(s) }, nil},
		{"pinning after the pinned comment is deleted", []step{
			{p: func(f, _ int64) write.Payload { return pin(f) }},
			{p: func(f, _ int64) write.Payload {
				return prdomain.IssueCommentDeleted{Repo: "acme/api", Number: 2, Comment: f}
			}},
		}, "alice", func(_, s int64) write.Payload { return pin(s) }, nil},
	})
}

func TestIssueCommentMinimizeRules(t *testing.T) {
	t.Parallel()
	runCommentRules(t, []commentRule{
		{"hiding your own comment without write", nil, "carol", func(_, s int64) write.Payload { return hide(s) }, nil}, // carol wrote the second
		{"hiding another's without write", nil, "carol", func(f, _ int64) write.Payload { return hide(f) }, write.ErrNotAllowed},
		{"hiding with write", nil, "bob", func(_, s int64) write.Payload { return hide(s) }, nil},
		{"hiding behind a classifier that doesn't exist", nil, "bob", func(f, _ int64) write.Payload {
			return prdomain.CommentMinimized{Repo: "acme/api", Number: 2, Comment: f, Classifier: "boring"}
		}, write.ErrInvalid},
		{"hiding a hidden comment", []step{{p: func(f, _ int64) write.Payload { return hide(f) }}}, "bob", func(f, _ int64) write.Payload { return hide(f) }, write.ErrExists},
		{"showing a shown comment", nil, "bob", func(f, _ int64) write.Payload { return show(f) }, write.ErrInvalid},
		{"showing a hidden comment", []step{{p: func(f, _ int64) write.Payload { return hide(f) }}}, "bob", func(f, _ int64) write.Payload { return show(f) }, nil},
		{"showing another's without write", []step{{p: func(f, _ int64) write.Payload { return hide(f) }}}, "carol", func(f, _ int64) write.Payload { return show(f) }, write.ErrNotAllowed},
	})
}

func runCommentRules(t *testing.T, cases []commentRule) {
	t.Helper()
	for _, c := range cases {
		w := issueWorld()
		bob := w.Repo("acme/api").Issue(2).By("bob").Comment("The first.")
		carol := w.Repo("acme/api").Issue(2).By("carol").Comment("The second.")
		for _, s := range c.setup {
			w.Do("alice", s.p(bob.ID(), carol.ID()))
		}
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setting up: %v", c.name, err)
		}
		w.Do(c.actor, c.p(bob.ID(), carol.ID()))
		if err := w.Err(); !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}
