package agreement

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TestPullTimelineWritesReadBackAcrossAPIs (card 128): a pull request taken
// through every pull request event the twin causes (review requests of a
// user and a team, a review, a comment, a dismissal, pushes and force pushes
// to its head and base, a base change, draft and ready, the merge and the
// head branch's deletion) has the same timeline over REST and GraphQL, for
// each kind of viewer, at each step.
func TestPullTimelineWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	who := []string{"owen", "alice", "erin", "dave", ""}
	timeline := pullTimelineEntities()[0]
	ev := func(actor, typ, payload string) string {
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api"%s}}`+"\n", actor, typ, payload)
	}
	push := func(branch, extra, file string) string {
		return ev("alice", "commits_pushed", fmt.Sprintf(`,"branch":%q%s,"commits":[{"message":"Change %s","files":[{"path":%q,"content":"x\n"}]}]`, branch, extra, file, file))
	}
	en.appendEvents(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl-base", From: "main", Commits: []prdomain.PushedCommit{{Message: "Change base.txt", Files: []prdomain.File{{Path: "base.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl", From: "main", Commits: []prdomain.PushedCommit{{Message: "Change one.txt", Files: []prdomain.File{{Path: "one.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Timeline", Base: "main", Head: "tl"}))
	c := readCast(en)
	subject := c.pulls[len(c.pulls)-1]
	_, number, _ := strings.Cut(subject, "#")
	pr := func(actor, typ, payload string) string { return ev(actor, typ, `,"number":`+number+payload) }
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: RAW(number), Reviewer: "bob"}),
		eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: RAW(number), Team: "engineering"}),
		eventlog.By("alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: RAW(number), Team: "engineering"}),
		eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: RAW(number), State: prdomain.Approved, Body: "ok"}),
		eventlog.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: RAW(number), Body: "a comment"}))
	entityAgrees(t, en, timeline, subject, who...)
	reviews := en.client(t, "", 100).get(viewerNamed("alice"), pullREST(subject, "/reviews"))
	review := int64(num(obj(list(reviews.body)[0])["id"]))
	en.appendEvents(eventlog.By("alice", prdomain.ReviewDismissed{Repo: "acme/api", Number: RAW(number), Review: review, Message: "stale"}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl", Commits: []prdomain.PushedCommit{{Message: "Change two.txt", Files: []prdomain.File{{Path: "two.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl", From: "main", Force: true, Commits: []prdomain.PushedCommit{{Message: "Change three.txt", Files: []prdomain.File{{Path: "three.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: RAW(number), Base: new("tl-base")}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl-base", Commits: []prdomain.PushedCommit{{Message: "Change four.txt", Files: []prdomain.File{{Path: "four.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl-base", From: "main", Force: true, Commits: []prdomain.PushedCommit{{Message: "Change five.txt", Files: []prdomain.File{{Path: "five.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.PRConvertedToDraft{Repo: "acme/api", Number: RAW(number)}),
		eventlog.By("alice", prdomain.PRReadyForReview{Repo: "acme/api", Number: RAW(number)}))
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(eventlog.By("alice", prdomain.PRMerged{Repo: "acme/api", Number: RAW(number), Method: gitmodel.MergeCommit}),
		eventlog.By("alice", prdomain.HeadRefDeleted{Repo: "acme/api", Number: RAW(number)}))
	entityAgrees(t, en, timeline, subject, who...)
}

// TestPullTimelineThreadsReadBackAcrossAPIs (card 128b): review threads, a
// pending review with a thread (its author's alone) and a stale approval a
// push dismissed read the same over REST and GraphQL, for each kind of
// viewer, the pending review's author among them.
func TestPullTimelineThreadsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	who := []string{"owen", "alice", "dana", "erin", ""}
	timeline := pullTimelineEntities()[0]
	ev := func(actor, typ, payload string) string {
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api"%s}}`+"\n", actor, typ, payload)
	}
	push := func(file, extra string) string {
		return ev("alice", "commits_pushed", fmt.Sprintf(`,"branch":"stale"%s,"commits":[{"message":"Change %s","files":[{"path":%q,"content":"x\ny\n"}]}]`, extra, file, file))
	}
	en.appendEvents(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "stale", From: "main", Commits: []prdomain.PushedCommit{{Message: "Change one.txt", Files: []prdomain.File{{Path: "one.txt", Content: "x\ny\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Stale", Base: "main", Head: "stale"}))
	c := readCast(en)
	subject := c.pulls[len(c.pulls)-1]
	_, number, _ := strings.Cut(subject, "#")
	pr := func(actor, typ, payload string) string { return ev(actor, typ, `,"number":`+number+payload) }
	en.appendEvents(eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: RAW(number), State: prdomain.Commented, Comments: []prdomain.InlineComment{{Path: "one.txt", Line: 1, Body: "first"}, {Path: "one.txt", Line: 2, Body: "second"}}}),
		eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: RAW(number), State: prdomain.Approved}),
		eventlog.By("dana", prdomain.ReviewStarted{Repo: "acme/api", Number: RAW(number), Comments: []prdomain.InlineComment{{Path: "one.txt", Line: 2, Body: "pending"}}}))
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "stale", Commits: []prdomain.PushedCommit{{Message: "Change two.txt", Files: []prdomain.File{{Path: "two.txt", Content: "x\ny\n"}}}}}))
	entityAgrees(t, en, timeline, subject, who...)
}

// TestAutoMergeReadsBackAcrossAPIs (card 222): auto-merge enabled with each
// method, disabled by hand, a draft and a close, and left on a pull request it
// merged: the request and the timeline agree over both APIs, for each kind of
// viewer.
func TestAutoMergeReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	who := []string{"owen", "alice", "erin", "dave", ""}
	ev := func(actor, typ, payload string) string {
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api"%s}}`+"\n", actor, typ, payload)
	}
	en.appendEvents(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "auto", From: "main", Commits: []prdomain.PushedCommit{{Message: "Auto", Files: []prdomain.File{{Path: "auto.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Auto", Base: "main", Head: "auto"}))
	c := readCast(en)
	subject := c.pulls[len(c.pulls)-1]
	_, number, _ := strings.Cut(subject, "#")
	pr := func(actor, typ, payload string) string { return ev(actor, typ, `,"number":`+number+payload) }
	agree := func() {
		t.Helper()
		entityAgrees(t, en, prEntities()[0], subject, who...)
		entityAgrees(t, en, pullTimelineEntities()[0], subject, who...)
	}
	cl := en.client(t, "", 100)
	rest := func() map[string]any { return obj(cl.get(viewerNamed("alice"), pullREST(subject, "")).body) }
	mutate := func(login, field, input string) {
		t.Helper()
		if g := cl.graphql(viewerNamed(login), fmt.Sprintf(`mutation { %s(input: {pullRequestId: %q%s}) { clientMutationId } }`, field, str(rest()["node_id"]), input)); len(g.errors) > 0 {
			t.Fatalf("%s: %s", field, g.raw)
		}
	}
	mutate("bob", "enablePullRequestAutoMerge", `, mergeMethod: REBASE`)
	if auto := obj(rest()["auto_merge"]); auto["merge_method"] != "rebase" || login(map[string]any{"user": auto["enabled_by"]}) != "bob" {
		t.Errorf("REST's auto_merge: %v", auto)
	}
	agree()
	mutate("alice", "disablePullRequestAutoMerge", "")
	if auto := rest()["auto_merge"]; auto != nil {
		t.Errorf("REST's auto_merge, disabled: %v", auto)
	}
	en.appendEvents(eventlog.By("alice", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: RAW(number), Method: gitmodel.MergeCommit}),
		eventlog.By("alice", prdomain.PRConvertedToDraft{Repo: "acme/api", Number: RAW(number)}),
		eventlog.By("alice", prdomain.PRReadyForReview{Repo: "acme/api", Number: RAW(number)}),
		eventlog.By("alice", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: RAW(number), Method: gitmodel.MergeCommit}),
		eventlog.By("alice", prdomain.PRClosed{Repo: "acme/api", Number: RAW(number)}),
		eventlog.By("alice", prdomain.PRReopened{Repo: "acme/api", Number: RAW(number)}))
	agree()
	en.appendEvents(eventlog.By("alice", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: RAW(number), Method: gitmodel.Squash, CommitTitle: "Auto, squashed", CommitMessage: new("As one.")}))
	agree()
	en.appendEvents(eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: RAW(number), State: prdomain.Approved})) // merges
	if now := rest(); now["merged"] != true {
		t.Fatalf("not merged: %v", now)
	}
	agree()
}
