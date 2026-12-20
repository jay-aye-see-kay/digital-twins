package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// overFirst is base with a second commit on feature that rewrites a.txt's
// last line and adds two more, and the first commit.
func overFirst() (*story.World, string) {
	w := base()
	first := w.Repo("acme/api").RefSHA("refs/heads/feature")
	w.Do("bob", pushed(story.Commit("More").File("a.txt", "one\ntwo\nTHREE\nfour\nfive\n")))
	return w, first
}

// reviewOn is a comment-only review of pull request 1 on commit.
func reviewOn(commit string, cs ...prdomain.InlineComment) prdomain.ReviewSubmitted {
	r := reviewOf(prdomain.Commented, "", cs...)
	r.Commit = commit
	return r
}

// A review on an earlier commit of the pull request (card 134b): the commit
// must be one of the pull request's, its lines are checked against that
// commit's diff, and a reply or a pending review's submission can't name one.
func TestReviewOnAnEarlierCommit(t *testing.T) {
	t.Parallel()

	on := reviewOn
	cases := []struct {
		name string
		p    func(w *story.World, first string) eventlog.Payload
		err  error
	}{
		{"a line of the earlier commit's diff", func(_ *story.World, first string) eventlog.Payload {
			return on(first, story.Inline("a.txt", 3, "x"))
		}, nil},
		{"a line only the head's diff has", func(_ *story.World, first string) eventlog.Payload {
			return on(first, story.Inline("a.txt", 5, "x"))
		}, eventlog.ErrInvalid},
		{"the head itself", func(w *story.World, _ string) eventlog.Payload {
			return on(w.Repo("acme/api").RefSHA("refs/heads/feature"), story.Inline("a.txt", 5, "x"))
		}, nil},
		{"the base's commit isn't one of the pull request's", func(w *story.World, _ string) eventlog.Payload {
			return on(w.Repo("acme/api").RefSHA("refs/heads/main"), story.Inline("a.txt", 1, "x"))
		}, eventlog.ErrInvalid},
		{"a commit that doesn't exist", func(_ *story.World, _ string) eventlog.Payload {
			return on("0123456789012345678901234567890123456789", story.Inline("a.txt", 1, "x"))
		}, eventlog.ErrInvalid},
		{"a reply on an earlier commit", func(w *story.World, first string) eventlog.Payload {
			r := w.Repo("acme/api").PR(1).By("carol").Review(prdomain.Commented, "", story.Inline("a.txt", 1, "x"))
			return on(first, prdomain.InlineComment{ReplyTo: r.Comment(0), Body: "x"})
		}, eventlog.ErrInvalid},
		{"submitting a pending review with a commit", func(w *story.World, first string) eventlog.Payload {
			w.Do("alice", prdomain.ReviewStarted{Repo: "acme/api", Number: 1, Commit: first, Comments: []prdomain.InlineComment{story.Inline("a.txt", 3, "x")}})
			if err := w.Err(); err != nil {
				return prdomain.ReviewStarted{}
			}
			events, _ := w.Events()
			r := reviewOf(prdomain.Commented, "")
			r.Review, r.Commit = events[len(events)-1].Seq, first
			return r
		}, eventlog.ErrInvalid},
	}
	// A pending review started on the earlier commit submits as itself.
	w, first := overFirst()
	w.Do("alice", prdomain.ReviewStarted{Repo: "acme/api", Number: 1, Commit: first, Comments: []prdomain.InlineComment{story.Inline("a.txt", 3, "x")}})
	if events, err := w.Events(); err == nil {
		w.Do("alice", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 1, Review: events[len(events)-1].Seq, State: prdomain.Commented})
	}
	if err := w.Err(); err != nil {
		t.Errorf("a pending review on an earlier commit: %v", err)
	}
	for _, c := range cases {
		w, first := overFirst()
		w.Do("alice", c.p(w, first))
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}
