package prdomain_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

func t0() time.Time { return time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC) }

// base is alice (owner), bob (write on acme/api), carol (member, base read),
// dave (not a member), the App's bot (write), acme/api (public) with pull
// request 1 from bob's feature branch, and the private acme/secret.
func base() *story.World {
	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.App("builder", "Builder").Install(map[string]string{"pull_requests": "write"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	acme.Repo("secret").Private().AutoInit()
	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Add a").File("a.txt", "one\ntwo\nthree\n"))
	api.OpenPR("bob", "Add a").Head("feature").Number()
	// "bug" is one of the default labels every new repository has.
	return w
}

// pushed is a push of one commit to the feature branch.
func pushed(c *story.CommitSpec) prdomain.CommitsPushed {
	return prdomain.CommitsPushed{Repo: "acme/api", Branch: "feature", Commits: []prdomain.PushedCommit{c.Pushed()}}
}

// reviewOf is a review of pull request 1.
func reviewOf(state prdomain.ReviewState, body string, cs ...prdomain.InlineComment) prdomain.ReviewSubmitted {
	return prdomain.ReviewSubmitted{Repo: "acme/api", Number: 1, State: state, Body: body, Comments: cs}
}

// rejection is an event that must be refused, in a world where setup has
// happened, with the class of refusal.
type rejection struct {
	name  string
	setup func(w *story.World)
	actor string
	p     eventlog.Payload
	err   error
}

func TestRejections(t *testing.T) {
	t.Parallel()

	for _, c := range slices.Concat(rejections1(), rejections2(), rejections3(), rejections4(), rejections5(), rejections6()) {
		w := base()
		if c.setup != nil {
			c.setup(w)
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

func rejections1() []rejection {
	return []rejection{
		{"unknown actor", nil, "ghost", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 1, Body: "x"}, eventlog.ErrReference},
		{"unknown repository", nil, "bob", prdomain.IssueCommentPosted{Repo: "acme/nope", Number: 1, Body: "x"}, eventlog.ErrReference},
		{"a repository the actor can't see is unknown", nil, "dave", prdomain.IssueCommentPosted{Repo: "acme/secret", Number: 1, Body: "x"}, eventlog.ErrReference},
		{"unknown pull request", nil, "bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 9, Body: "x"}, eventlog.ErrReference},
		{"a comment with no body", nil, "bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
	}
}

func rejections2() []rejection {
	return []rejection{
		{"read can't push", nil, "carol", pushed(story.Commit("x").File("x", "x")), eventlog.ErrNotAllowed},
		{"push of nothing", nil, "bob", prdomain.CommitsPushed{Repo: "acme/api", Branch: "feature"}, eventlog.ErrInvalid},
		{"a file with a directory's mode", nil, "bob", prdomain.CommitsPushed{Repo: "acme/api", Branch: "feature", Commits: []prdomain.PushedCommit{
			{Message: "x", Files: []prdomain.File{{Path: "x", Content: "x", Mode: "040000"}}},
		}}, eventlog.ErrInvalid},
		{"a file with a mode git doesn't have", nil, "bob", prdomain.CommitsPushed{Repo: "acme/api", Branch: "feature", Commits: []prdomain.PushedCommit{
			{Message: "x", Files: []prdomain.File{{Path: "x", Content: "x", Mode: "100664"}}},
		}}, eventlog.ErrInvalid},
		{"push with no message", nil, "bob", pushed(story.Commit("")), eventlog.ErrInvalid},
		{"push of a bad branch name", nil, "bob", prdomain.CommitsPushed{Repo: "acme/api", Branch: "a..b", From: "main", Commits: []prdomain.PushedCommit{story.Commit("x").Pushed()}}, eventlog.ErrInvalid},
		{"new branch from nowhere", nil, "bob", prdomain.CommitsPushed{Repo: "acme/api", Branch: "new", Commits: []prdomain.PushedCommit{story.Commit("x").File("x", "x").Pushed()}}, eventlog.ErrInvalid},
		{"delete of a missing file", nil, "bob", pushed(story.Commit("x").Delete("nope.txt")), eventlog.ErrInvalid},
		{"an unsafe path", nil, "bob", pushed(story.Commit("x").File("../x", "x")), eventlog.ErrInvalid},
		{"a date with fractions", nil, "bob", prdomain.CommitsPushed{Repo: "acme/api", Branch: "feature", Commits: []prdomain.PushedCommit{
			{Message: "x", Author: &prdomain.Person{Date: new(t0().Add(time.Millisecond))}}}}, eventlog.ErrInvalid},
		{"an archived repository is read-only", func(w *story.World) { w.Do("alice", orgdomain.RepoArchived{Repo: "acme/api"}) }, "bob", pushed(story.Commit("x").File("x", "x")), eventlog.ErrNotAllowed},
		{"the first push to an empty repository must be to the default branch", func(w *story.World) {
			w.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "empty", Visibility: orgdomain.Public})
			w.Wait(orgdomain.SetupTime)
		}, "alice", prdomain.CommitsPushed{Repo: "acme/empty", Branch: "other", Commits: []prdomain.PushedCommit{story.Commit("x").File("x", "x").Pushed()}}, eventlog.ErrInvalid},
		{"a push before GitHub finishes creating the repository", func(w *story.World) {
			w.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "new", Visibility: orgdomain.Public, AutoInit: true}) // the push is a second later
		}, "alice", prdomain.CommitsPushed{Repo: "acme/new", Branch: "x", From: "main", Commits: []prdomain.PushedCommit{story.Commit("x").File("x", "x").Pushed()}}, eventlog.ErrInvalid},
		{"a first push to an empty repository before GitHub finishes creating it", func(w *story.World) {
			w.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "empty", Visibility: orgdomain.Public})
		}, "alice", prdomain.CommitsPushed{Repo: "acme/empty", Branch: "main", Commits: []prdomain.PushedCommit{story.Commit("x").File("x", "x").Pushed()}}, eventlog.ErrInvalid},
	}
}

func rejections3() []rejection {
	return []rejection{
		{"read can't open", nil, "carol", prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "main", Head: "feature"}, eventlog.ErrNotAllowed},
		{"a duplicate open pull request", nil, "bob", prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "main", Head: "feature"}, eventlog.ErrExists},
		{"a pull request with no title", nil, "bob", prdomain.PROpened{Repo: "acme/api", Base: "main", Head: "feature"}, eventlog.ErrInvalid},
		{"the same head and base", nil, "bob", prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "main", Head: "main"}, eventlog.ErrInvalid},
		{"a missing head", nil, "bob", prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "main", Head: "gone"}, eventlog.ErrReference},
		{"a missing base", nil, "bob", prdomain.PROpened{Repo: "acme/api", Title: "x", Base: "gone", Head: "feature"}, eventlog.ErrReference},
		{"no commits between", func(w *story.World) {
			w.Repo("acme/api").PR(1).By("alice").Merge(gitmodel.MergeCommit)
		}, "bob", prdomain.PROpened{Repo: "acme/api", Title: "again", Base: "main", Head: "feature"}, eventlog.ErrInvalid},
	}
}

func rejections4() []rejection {
	return []rejection{
		{"a stranger can't edit", nil, "carol", prdomain.PREdited{Repo: "acme/api", Number: 1, Title: new("x")}, eventlog.ErrNotAllowed},
		{"an edit that changes nothing", nil, "bob", prdomain.PREdited{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"a base that doesn't exist", nil, "bob", prdomain.PREdited{Repo: "acme/api", Number: 1, Base: new("gone")}, eventlog.ErrReference},
		{"a stranger can't close", nil, "carol", prdomain.PRClosed{Repo: "acme/api", Number: 1}, eventlog.ErrNotAllowed},
		{"closing a closed one", func(w *story.World) { w.Repo("acme/api").PR(1).By("bob").Close() }, "bob", prdomain.PRClosed{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"reopening an open one", nil, "bob", prdomain.PRReopened{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"reopening a merged one", func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").Merge(gitmodel.Squash) }, "alice", prdomain.PRReopened{Repo: "acme/api", Number: 1}, eventlog.ErrNotAllowed},
		{"reopening one whose head branch is gone", func(w *story.World) {
			pr := w.Repo("acme/api").PR(1).By("bob")
			pr.Close()
			pr.By("alice").DeleteHeadBranch()
		}, "bob", prdomain.PRReopened{Repo: "acme/api", Number: 1}, eventlog.ErrNotAllowed},
		{"reopening one whose head reached its base while it was closed", func(w *story.World) {
			w.Repo("acme/api").PR(1).By("bob").Close()
			w.Do("alice", prdomain.BranchesMerged{Repo: "acme/api", Base: "main", Head: "feature"})
		}, "bob", prdomain.PRReopened{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"merging without write", nil, "carol", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash}, eventlog.ErrNotAllowed},
		{"merging by an unknown method", nil, "alice", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: "fast-forward"}, eventlog.ErrInvalid},
		{"merging a draft", func(w *story.World) { w.Repo("acme/api").PR(1).By("bob").ConvertToDraft() }, "alice", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash}, eventlog.ErrNotAllowed},
		{"merging a conflicting one", func(w *story.World) { conflict(w) }, "alice", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash}, eventlog.ErrNotAllowed},
		{"merging a closed one", func(w *story.World) { w.Repo("acme/api").PR(1).By("bob").Close() }, "alice", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash}, eventlog.ErrNotAllowed},
		{"ready when not a draft", nil, "bob", prdomain.PRReadyForReview{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"draft when already a draft", func(w *story.World) { w.Repo("acme/api").PR(1).By("bob").ConvertToDraft() }, "bob", prdomain.PRConvertedToDraft{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
	}
}

func rejections5() []rejection {
	return []rejection{
		{"labelling without triage", nil, "carol", prdomain.IssueLabeled{Repo: "acme/api", Number: 1, Label: "bug"}, eventlog.ErrNotAllowed},
		{"a label that doesn't exist", nil, "alice", prdomain.IssueLabeled{Repo: "acme/api", Number: 1, Label: "nope"}, eventlog.ErrReference},
		{"a label twice", func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").Label("bug") }, "alice", prdomain.IssueLabeled{Repo: "acme/api", Number: 1, Label: "BUG"}, eventlog.ErrExists},
		{"unlabelling one it hasn't", nil, "alice", prdomain.IssueUnlabeled{Repo: "acme/api", Number: 1, Label: "bug"}, eventlog.ErrReference},
		{"defining a label twice", nil, "alice", prdomain.LabelCreated{Repo: "acme/api", Name: "Bug"}, eventlog.ErrExists},
		{"a label colour that isn't hex", nil, "alice", prdomain.LabelCreated{Repo: "acme/api", Name: "x", Color: "red"}, eventlog.ErrInvalid},
		{"defining a label without triage", nil, "carol", prdomain.LabelCreated{Repo: "acme/api", Name: "x"}, eventlog.ErrNotAllowed},
		{"a milestone that doesn't exist", nil, "alice", prdomain.IssueMilestoned{Repo: "acme/api", Number: 1, Milestone: 3}, eventlog.ErrReference},
		{"leaving a milestone it isn't in", nil, "alice", prdomain.IssueDemilestoned{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"assigning someone who doesn't exist", nil, "alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 1, User: "ghost"}, eventlog.ErrReference},
		{"assigning a bot", nil, "alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 1, User: "builder[bot]"}, eventlog.ErrReference},
		{"assigning someone who can't see the repository", nil, "alice", prdomain.IssueAssigned{Repo: "acme/secret", Number: 1, User: "dave"}, eventlog.ErrReference},
		{"asking the author to review", nil, "alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 1, Reviewer: "bob"}, eventlog.ErrInvalid},
		{"asking for a review without write", nil, "carol", prdomain.PRReviewRequested{Repo: "acme/api", Number: 1, Reviewer: "alice"}, eventlog.ErrNotAllowed},
		{"withdrawing a request that isn't there", nil, "alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 1, Reviewer: "carol"}, eventlog.ErrReference},
		{"locking for a reason that isn't one", nil, "alice", prdomain.IssueLocked{Repo: "acme/api", Number: 1, Reason: "boring"}, eventlog.ErrInvalid},
		{"unlocking an unlocked one", nil, "alice", prdomain.IssueUnlocked{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"a locked conversation takes comments only from write", func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").Lock("") }, "carol", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 1, Body: "x"}, eventlog.ErrNotAllowed},
		{"a locked conversation takes reviews only from write", func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").Lock("") }, "carol", reviewOf(prdomain.Commented, "x"), eventlog.ErrNotAllowed},
		{"deleting a head branch that is already gone", func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").DeleteHeadBranch() }, "alice", prdomain.HeadRefDeleted{Repo: "acme/api", Number: 1}, eventlog.ErrInvalid},
		{"a review rule by a writer", nil, "bob", protect("acme/api", "main", reviewing(1)), eventlog.ErrNotAllowed},
		{"too many required approvals", nil, "alice", protect("acme/api", "main", reviewing(7)), eventlog.ErrInvalid},
	}
}

func rejections6() []rejection {
	return []rejection{
		{"the author can't approve", nil, "bob", reviewOf(prdomain.Approved, ""), eventlog.ErrNotAllowed},
		{"the author can't request changes", nil, "bob", reviewOf(prdomain.ChangesRequested, "x"), eventlog.ErrNotAllowed},
		{"a review state that doesn't exist", nil, "alice", reviewOf("pending", "x"), eventlog.ErrInvalid},
		{"changes requested with nothing to say", nil, "alice", reviewOf(prdomain.ChangesRequested, ""), eventlog.ErrInvalid},
		{"a comment outside the diff", nil, "alice", reviewOf(prdomain.Commented, "", story.Inline("a.txt", 40, "x")), eventlog.ErrInvalid},
		{"a comment on a file not in the diff", nil, "alice", reviewOf(prdomain.Commented, "", story.Inline("README.md", 1, "x")), eventlog.ErrInvalid},
		{"a comment on the old side of an added file", nil, "alice", reviewOf(prdomain.Commented, "", story.InlineLeft("a.txt", 1, "x")), eventlog.ErrInvalid},
		{"a range that runs backwards", nil, "alice", reviewOf(prdomain.Commented, "", story.InlineRange("a.txt", 3, 2, "x")), eventlog.ErrInvalid},
		{"a start side without a start line", nil, "alice", reviewOf(prdomain.Commented, "", prdomain.InlineComment{Path: "a.txt", Line: 2, StartSide: prdomain.Right, Body: "x"}), eventlog.ErrInvalid},
		{"a start side that isn't one", nil, "alice", reviewOf(prdomain.Commented, "", prdomain.InlineComment{Path: "a.txt", StartLine: 1, StartSide: "middle", Line: 2, Body: "x"}), eventlog.ErrInvalid},
		{"a file comment with a start side", nil, "alice", reviewOf(prdomain.Commented, "", prdomain.InlineComment{Path: "a.txt", SubjectType: prdomain.OnFile, StartSide: prdomain.Right, Body: "x"}), eventlog.ErrInvalid},
		{"a range from the old side of an added file", nil, "alice", reviewOf(prdomain.Commented, "", prdomain.InlineComment{Path: "a.txt", StartLine: 1, StartSide: prdomain.Left, Line: 2, Body: "x"}), eventlog.ErrInvalid},
		{"a comment with no line", nil, "alice", reviewOf(prdomain.Commented, "", prdomain.InlineComment{Path: "a.txt", Body: "x"}), eventlog.ErrInvalid},
		{"a reply to a comment that doesn't exist", nil, "alice", reviewOf(prdomain.Commented, "", prdomain.InlineComment{ReplyTo: 99, Body: "x"}), eventlog.ErrReference},
		{"a review comment with no body", nil, "alice", reviewOf(prdomain.Commented, "", prdomain.InlineComment{Path: "a.txt", Line: 1}), eventlog.ErrInvalid},
		{"dismissing a review that doesn't exist", nil, "alice", prdomain.ReviewDismissed{Repo: "acme/api", Number: 1, Review: 5, Message: "x"}, eventlog.ErrReference},
		{"resolving a thread that doesn't exist", nil, "alice", prdomain.ReviewThreadResolved{Repo: "acme/api", Number: 1, Thread: 5}, eventlog.ErrReference},
		{"editing a comment that doesn't exist", nil, "alice", prdomain.IssueCommentEdited{Repo: "acme/api", Number: 1, Comment: 5, Body: "x"}, eventlog.ErrReference},
		{"a reaction on a comment that doesn't exist", nil, "alice", prdomain.ReactionAdded{Repo: "acme/api", Number: 1, Subject: prdomain.OnIssueComment, ID: 5, Content: prdomain.Heart}, eventlog.ErrReference},
		{"a reaction that isn't one", nil, "alice", prdomain.ReactionAdded{Repo: "acme/api", Number: 1, Subject: prdomain.OnIssue, Content: "tada"}, eventlog.ErrInvalid},
		{"a reaction on a pull request with an id", nil, "alice", prdomain.ReactionAdded{Repo: "acme/api", Number: 1, Subject: prdomain.OnIssue, ID: 5, Content: prdomain.Heart}, eventlog.ErrReference},
		{"a reaction twice", func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").React(prdomain.Heart) }, "alice", prdomain.ReactionAdded{Repo: "acme/api", Number: 1, Subject: prdomain.OnIssue, Content: prdomain.Heart}, eventlog.ErrExists},
		{"taking back a reaction that isn't there", nil, "alice", prdomain.ReactionRemoved{Repo: "acme/api", Number: 1, Subject: prdomain.OnIssue, Content: prdomain.Heart}, eventlog.ErrReference},
		{"marking a file viewed that isn't a changed file", nil, "carol", prdomain.PRFileViewed{Repo: "acme/api", Number: 1, Path: "README.md"}, eventlog.ErrReference},
		{"unmarking a file that isn't a changed file", nil, "carol", prdomain.PRFileUnviewed{Repo: "acme/api", Number: 1, Path: "b.txt"}, eventlog.ErrReference},
		{"marking a file of a pull request that doesn't exist", nil, "carol", prdomain.PRFileViewed{Repo: "acme/api", Number: 9, Path: "a.txt"}, eventlog.ErrReference},
	}
}

// scenario is base with comments of each kind: carol's issue comment, alice's
// review with two threads (the first replied to by bob), and an approval by
// alice.
type scenario struct {
	w                *story.World
	mine             int64
	review, approval *story.Review
	reply            *story.Review
}

func newScenario() scenario {
	w := base()
	pr := w.Repo("acme/api").PR(1)
	s := scenario{w: w}
	s.mine = pr.By("carol").Comment("mine").ID()
	s.review = pr.By("alice").Review(prdomain.ChangesRequested, "no", story.Inline("a.txt", 1, "first"), story.Inline("a.txt", 2, "second"))
	s.reply = pr.By("bob").Reply(s.review.Comment(0), "reply")
	s.approval = pr.By("alice").Approve("fine")
	return s
}

// ownership is an event by an actor in the scenario, and whether it is allowed.
type ownership struct {
	name  string
	actor string
	p     func(s scenario) eventlog.Payload
	err   error // nil: allowed
}

const repo = "acme/api"

func ownership1() []ownership {
	return []ownership{
		{"an admin may edit another's comment", "alice", func(s scenario) eventlog.Payload {
			return prdomain.IssueCommentEdited{Repo: repo, Number: 1, Comment: s.mine, Body: "x"}
		}, nil},
		{"a writer may not edit another's comment", "bob", func(s scenario) eventlog.Payload {
			return prdomain.IssueCommentEdited{Repo: repo, Number: 1, Comment: s.mine, Body: "x"}
		}, eventlog.ErrNotAllowed},
		{"a writer may delete another's comment", "bob", func(s scenario) eventlog.Payload {
			return prdomain.IssueCommentDeleted{Repo: repo, Number: 1, Comment: s.mine}
		}, nil},
		{"a reader may not delete another's comment", "carol", func(s scenario) eventlog.Payload {
			return prdomain.IssueCommentDeleted{Repo: repo, Number: 1, Comment: 3}
		}, eventlog.ErrReference},
		{"nobody edits another's review comment", "bob", func(s scenario) eventlog.Payload {
			return prdomain.ReviewCommentEdited{Repo: repo, Number: 1, Comment: s.review.Comment(1), Body: "x"}
		}, eventlog.ErrNotAllowed},
		{"a reader may not delete another's review comment", "carol", func(s scenario) eventlog.Payload {
			return prdomain.ReviewCommentDeleted{Repo: repo, Number: 1, Comment: s.review.Comment(1)}
		}, eventlog.ErrNotAllowed},
		{"a thread's first comment can't go while it has replies", "alice", func(s scenario) eventlog.Payload {
			return prdomain.ReviewCommentDeleted{Repo: repo, Number: 1, Comment: s.review.Comment(0)}
		}, prdomain.ErrThreadReplied},
		{"a reply can be deleted by its author", "bob", func(s scenario) eventlog.Payload {
			return prdomain.ReviewCommentDeleted{Repo: repo, Number: 1, Comment: s.reply.Comment(0)}
		}, nil},
	}
}

func ownership2() []ownership {
	return []ownership{
		{"a reader who isn't the author can't resolve", "carol", func(s scenario) eventlog.Payload {
			return prdomain.ReviewThreadResolved{Repo: repo, Number: 1, Thread: s.review.Comment(0)}
		}, eventlog.ErrNotAllowed},
		{"the pull request's author resolves", "bob", func(s scenario) eventlog.Payload {
			return prdomain.ReviewThreadResolved{Repo: repo, Number: 1, Thread: s.review.Comment(0)}
		}, nil},
		{"a reply's ID is not a thread's when the thread is another's", "bob", func(s scenario) eventlog.Payload {
			return prdomain.ReviewThreadResolved{Repo: repo, Number: 1, Thread: s.reply.Comment(0)}
		}, eventlog.ErrReference},
		{"unresolving what isn't resolved", "bob", func(s scenario) eventlog.Payload {
			return prdomain.ReviewThreadUnresolved{Repo: repo, Number: 1, Thread: s.review.Comment(0)}
		}, eventlog.ErrInvalid},
	}
}

func ownership3() []ownership {
	return []ownership{
		{"dismissing a comment-only review", "alice", func(s scenario) eventlog.Payload {
			return prdomain.ReviewDismissed{Repo: repo, Number: 1, Review: s.reply.ID(), Message: "x"}
		}, eventlog.ErrNotAllowed},
		{"dismissing without a message", "alice", func(s scenario) eventlog.Payload {
			return prdomain.ReviewDismissed{Repo: repo, Number: 1, Review: s.approval.ID()}
		}, eventlog.ErrInvalid},
		{"dismissing without write", "carol", func(s scenario) eventlog.Payload {
			return prdomain.ReviewDismissed{Repo: repo, Number: 1, Review: s.approval.ID(), Message: "x"}
		}, eventlog.ErrNotAllowed},
		{"a writer dismisses an approval", "bob", func(s scenario) eventlog.Payload {
			return prdomain.ReviewDismissed{Repo: repo, Number: 1, Review: s.approval.ID(), Message: "x"}
		}, nil},
	}
}

func TestOwnershipRules(t *testing.T) {
	t.Parallel()

	newScenario().w.Check(t)
	for _, c := range slices.Concat(ownership1(), ownership2(), ownership3()) {
		s := newScenario()
		s.w.Do(c.actor, c.p(s))
		err := s.w.Err()
		switch {
		case c.err == nil && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case c.err != nil && !errors.Is(err, c.err):
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// A dismissed review can't be dismissed again, and a comment can be edited, deleted
// and its reactions go with it.
func TestDismissAndDeleteTwice(t *testing.T) {
	t.Parallel()

	s := newScenario()
	s.approval.Dismiss("stale")
	s.w.Do("alice", prdomain.ReviewDismissed{Repo: "acme/api", Number: 1, Review: s.approval.ID(), Message: "again"})
	if err := s.w.Err(); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("dismissing twice: %v", err)
	}

	s = newScenario()
	pr := s.w.Repo("acme/api").PR(1)
	pr.By("alice").Reply(s.review.Comment(1), "x") // a second comment on the second thread
	pr.By("alice").DeleteReviewComment(s.review.Comment(1))
	if err := s.w.Err(); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("deleting the root of a thread with a reply: %v", err)
	}
}

// Pull requests that are closed or merged still take comments and reviews:
// believed (the doc's P5), and observed for comments.
func TestFinishedPullRequestsStillTakeComments(t *testing.T) {
	t.Parallel()

	w := base()
	pr := w.Repo("acme/api").PR(1)
	pr.By("alice").Merge(gitmodel.Squash)
	pr.By("carol").Comment("after the merge")
	pr.By("carol").Review(prdomain.Commented, "a review after the merge", story.Inline("a.txt", 1, "still in the diff"))
	pr.By("carol").React(prdomain.Heart)
	w.Check(t)

	w = base()
	pr = w.Repo("acme/api").PR(1)
	pr.By("bob").Close()
	pr.By("alice").Approve("closed but fine")
	w.Check(t)
}

func TestIDsOfWhatAnEventCreates(t *testing.T) {
	t.Parallel()

	w := base()
	pr := w.Repo("acme/api").PR(1)
	comment := pr.By("carol").Comment("c")
	review := pr.By("alice").Review(prdomain.Commented, "", story.Inline("a.txt", 1, "a"), story.Inline("a.txt", 2, "b"))
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	seq := func(id int64) eventlog.Event { return events[id-1] }
	if seq(comment.ID()).Type() != prdomain.TypeIssueCommentPosted || seq(review.ID()).Type() != prdomain.TypeReviewSubmitted {
		t.Error("a comment's and a review's database IDs are the sequence of the event that made them")
	}
	if review.Comment(0) != ids.Child(review.ID(), 1) || review.Comment(1) != ids.Child(review.ID(), 2) {
		t.Errorf("review comments: %d, %d", review.Comment(0), review.Comment(1))
	}
}

// The index answers what the projection is checked against: numbers per
// repository, state, commits and changed files.
func TestPullInfo(t *testing.T) {
	t.Parallel()

	w := base()
	w.Repo("acme/secret").Branch("s").From("main").By("alice").Push(story.Commit("s").File("s.txt", "s\n"))
	w.Repo("acme/secret").OpenPR("alice", "Secret").Head("s").Number()
	w.Repo("acme/api").PR(1).By("alice").Merge(gitmodel.Squash)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	var dom *prdomain.Domain
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if dom == nil {
			var ok bool
			if dom, ok = ds[1].(*prdomain.Domain); !ok {
				t.Fatal("the second domain isn't the pull request domain")
			}
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if _, err := l.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}); err != nil {
			t.Fatal(err)
		}
	}
	if got := dom.PullNumbers("ACME/api"); len(got) != 1 || got[0] != 1 {
		t.Errorf("acme/api numbers: %v", got)
	}
	if got := dom.PullNumbers("acme/secret"); len(got) != 1 || got[0] != 1 {
		t.Errorf("numbers are per repository: %v", got)
	}
	info, ok := dom.Pull("acme/api", 1)
	if !ok || info.State != prdomain.Merged || info.Author != "bob" || info.Base != "main" || info.Head != "feature" ||
		len(info.Commits) != 1 || len(info.Files) != 1 || info.Files[0] != "a.txt" || info.HeadSHA != info.Commits[0] {
		t.Errorf("merged pull request: %+v", info)
	}
	if _, ok := dom.Pull("acme/api", 2); ok {
		t.Error("a pull request that doesn't exist")
	}
	// The merge made a commit on main: the squashed one, with the file.
	main, _ := dom.Git("acme/api").Tip("main")
	if main.Files["a.txt"] != "one\ntwo\nthree\n" || main.Message != "Add a (#1)" {
		t.Errorf("main after the squash: %+v", main)
	}
}

// A story saved as JSONL loads again through every domain's strict decoding,
// and saves byte for byte the same.
func TestJSONLRoundTrip(t *testing.T) {
	t.Parallel()

	s := newScenario()
	s.w.Repo("acme/api").Branch("late").From("main").By("bob").Push(
		story.Commit("old").File("o.txt", "o\n").AuthoredAt(time.Date(2019, 1, 2, 3, 4, 5, 0, time.FixedZone("", 5*3600+1800))))
	saved, err := s.w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.Load(bytes.NewReader(saved), nil, domains.All)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	var again bytes.Buffer
	if err := l.Save(&again); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, again.Bytes()) {
		t.Errorf("a second save differs:\n%s\n%s", saved, again.Bytes())
	}
}
