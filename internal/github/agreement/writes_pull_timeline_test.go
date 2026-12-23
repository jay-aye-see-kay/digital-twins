package agreement

import (
	"fmt"
	"strings"
	"testing"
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
	en.appendEvents(push("tl-base", `,"from":"main"`, "base.txt") + push("tl", `,"from":"main"`, "one.txt") +
		ev("alice", "pr_opened", `,"title":"Timeline","base":"main","head":"tl"`))
	c := readCast(en)
	subject := c.pulls[len(c.pulls)-1]
	_, number, _ := strings.Cut(subject, "#")
	pr := func(actor, typ, payload string) string { return ev(actor, typ, `,"number":`+number+payload) }
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(pr("alice", "pr_review_requested", `,"reviewer":"bob"`) +
		pr("alice", "pr_review_requested", `,"team":"engineering"`) +
		pr("alice", "pr_review_request_removed", `,"team":"engineering"`) +
		pr("bob", "review_submitted", `,"state":"approved","body":"ok"`) +
		pr("bob", "issue_comment_posted", `,"body":"a comment"`))
	entityAgrees(t, en, timeline, subject, who...)
	reviews := en.client(t, "", 100).get(viewerNamed("alice"), pullREST(subject, "/reviews"))
	review := int64(num(obj(list(reviews.body)[0])["id"]))
	en.appendEvents(pr("alice", "review_dismissed", fmt.Sprintf(`,"review":%d,"message":"stale"`, review)) +
		push("tl", ``, "two.txt") +
		push("tl", `,"from":"main","force":true`, "three.txt") +
		pr("alice", "pr_edited", `,"base":"tl-base"`) +
		push("tl-base", ``, "four.txt") +
		push("tl-base", `,"from":"main","force":true`, "five.txt") +
		pr("alice", "pr_converted_to_draft", ``) +
		pr("alice", "pr_ready_for_review", ``))
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(pr("alice", "pr_merged", `,"method":"merge"`) + pr("alice", "head_ref_deleted", ``))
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
	en.appendEvents(push("one.txt", `,"from":"main"`) + ev("alice", "pr_opened", `,"title":"Stale","base":"main","head":"stale"`))
	c := readCast(en)
	subject := c.pulls[len(c.pulls)-1]
	_, number, _ := strings.Cut(subject, "#")
	pr := func(actor, typ, payload string) string { return ev(actor, typ, `,"number":`+number+payload) }
	en.appendEvents(pr("bob", "review_submitted", `,"state":"commented","comments":[{"path":"one.txt","line":1,"body":"first"},{"path":"one.txt","line":2,"body":"second"}]`) +
		pr("bob", "review_submitted", `,"state":"approved"`) +
		pr("dana", "review_started", `,"comments":[{"path":"one.txt","line":2,"body":"pending"}]`))
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(push("two.txt", ""))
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
	en.appendEvents(ev("owen", "repo_settings_changed", `,"allow_auto_merge":true`) +
		ev("alice", "commits_pushed", `,"branch":"auto","from":"main","commits":[{"message":"Auto","files":[{"path":"auto.txt","content":"x\n"}]}]`) +
		ev("alice", "pr_opened", `,"title":"Auto","base":"main","head":"auto"`))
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
	en.appendEvents(pr("alice", "auto_merge_enabled", `,"method":"merge"`) + pr("alice", "pr_converted_to_draft", "") +
		pr("alice", "pr_ready_for_review", "") + pr("alice", "auto_merge_enabled", `,"method":"merge"`) + pr("alice", "pr_closed", "") + pr("alice", "pr_reopened", ""))
	agree()
	en.appendEvents(pr("alice", "auto_merge_enabled", `,"method":"squash","commit_title":"Auto, squashed","commit_message":"As one."`))
	agree()
	en.appendEvents(pr("bob", "review_submitted", `,"state":"approved"`)) // merges
	if now := rest(); now["merged"] != true {
		t.Fatalf("not merged: %v", now)
	}
	agree()
}
