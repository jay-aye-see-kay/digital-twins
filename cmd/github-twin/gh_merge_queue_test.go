package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerMergesIntoAQueueWithGh drives the real CLI against a local twin whose main
// has a merge queue: `gh pr merge` adds a ready pull request to the queue, enables
// auto-merge on one whose check is still to come, which queues it when it does, and says
// so of one queued already.
//
// Source: https://cli.github.com/manual/gh_pr_merge ("When targeting a branch that
// requires a merge queue, no merge strategy is required. If required checks have not yet
// passed, auto-merge will be enabled. If required checks have passed, the pull request
// will be added to the merge queue."). Nothing is captured.
func TestConsumerMergesIntoAQueueWithGh(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "--seed-file", "../../internal/world/base.jsonl", "--clock-step", "0")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	g := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Alice})
	event := func(actor, typ, payload string) string {
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api",%s}}`, actor, typ, payload)
	}
	events := append(make([]string, 0, 5), event("owen", orgdomain.RepoSettingsChanged{RepoSettingsChange: orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}}))
	for _, branch := range []string{"ready", "waits"} {
		events = append(events,
			event("alice", prdomain.CommitsPushed{Branch: branch, From: "main", Commits: []prdomain.PushedCommit{{Message: "Add " + branch, Files: []prdomain.File{{Path: branch + ".txt", Content: "x\n"}}}}}),
			event("alice", prdomain.PROpened{Title: "Add " + branch, Base: "main", Head: branch}))
	}
	g.postFixture("/__control/events", http.StatusOK, strings.Join(events, "\n"))
	type pull struct {
		Number    int
		State     string
		Head      struct{ Ref, SHA string }
		AutoMerge *struct {
			EnabledBy struct{ Login string } `json:"enabled_by"`
		} `json:"auto_merge"`
	}
	var open []pull
	g.restJSON("/repos/acme/api/pulls?state=open&per_page=100", &open)
	made := map[string]pull{}
	for _, p := range open {
		made[p.Head.Ref] = p
	}
	ready, waits := made["ready"], made["waits"]
	passed := func(p pull) string {
		return event("bob", prdomain.StatusPosted{SHA: p.Head.SHA, State: prdomain.StatusSuccess, Context: "ci/build"})
	}
	approved := func(p pull) string {
		return event("bob", prdomain.ReviewSubmitted{Number: p.Number, State: prdomain.Approved})
	}
	g.postFixture("/__control/events", http.StatusOK, strings.Join([]string{
		approved(ready), approved(waits), passed(ready),
		event("owen", "repository_ruleset_created", `"ruleset":{"name":"queue","enforcement":"active","include":["~DEFAULT_BRANCH"],"rules":{"checks":{"required":[{"context":"ci/build"}]},`+
			`"merge_queue":{"method":"squash","grouping":"ALLGREEN","max_build":5,"min_merge":1,"min_merge_wait":5,"max_merge":5,"check_timeout":60}}}`),
	}, "\n"))

	merge := func(p pull, flags ...string) []string {
		return append([]string{"pr", "merge", strconv.Itoa(p.Number), "-R", world.RepoAPI}, flags...)
	}
	queued := func(p pull, want bool) {
		t.Helper()
		var refs []struct{ Ref string }
		g.restJSON(fmt.Sprintf("/repos/acme/api/git/matching-refs/heads/gh-readonly-queue/main/pr-%d-", p.Number), &refs)
		if (len(refs) == 1) != want {
			t.Errorf("#%d queued %v, want %v", p.Number, refs, want)
		}
	}
	ghCase{args: merge(ready)}.verify(g)
	queued(ready, true)
	if _, told, err := g.run(g.gh, merge(ready)...); err != nil || !strings.Contains(told, "already queued to merge") {
		t.Errorf("gh pr merge of one queued: %v\n%s", err, told)
	}

	ghCase{args: merge(waits, "--admin", "--squash"), fails: "Changes must be made through the merge queue"}.verify(g) // no bypass is hers
	ghCase{args: merge(waits, "--squash")}.verify(g)
	queued(waits, false)
	var now pull
	g.restJSON(fmt.Sprintf("/repos/acme/api/pulls/%d", waits.Number), &now)
	if now.AutoMerge == nil || now.AutoMerge.EnabledBy.Login != world.Alice {
		t.Errorf("auto-merge of one that waits: %+v", now)
	}
	g.tell(eventlog.By("bob", prdomain.StatusPosted{Repo: "acme/api", SHA: p.Head.SHA, State: prdomain.StatusSuccess, Context: "ci/build"}))
	queued(waits, true)
}
