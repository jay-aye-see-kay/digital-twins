package gitserve_test

import (
	"bytes"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestQueueInAClone: a pull request in a merge queue has its group's branch in a
// clone, at the commit REST gives, on the base's tip; and a push to its head is
// refused until it is out (card 255, docs/merge-queue.md; all believed).
func TestQueueInAClone(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	g := serveConfig(t, twin.Config{Seed: bytes.NewReader(twintest.Base(t))}, t.TempDir(), true)
	g.ruleset("queue", "~DEFAULT_BRANCH", `{"checks":{"required":[{"context":"ci"}]},"merge_queue":{"method":"squash","grouping":"ALLGREEN","max_build":5,"min_merge":1,"min_merge_wait":5,"max_merge":5,"check_timeout":60}}`)
	alice := world.Token(world.Alice)
	p := g.pusher()
	base := p.git("rev-parse", "HEAD")
	head := p.commit("queued.txt")
	p.taken(alice, "topic", head, "main:refs/heads/topic")
	status, v := g.do(http.MethodPost, "/repos/acme/api/pulls", alice, []byte(`{"title":"Queued","head":"topic","base":"main"}`))
	if status != http.StatusCreated {
		t.Fatalf("the pull request: %d %v", status, v)
	}
	number := fmt.Sprint(obj(v, "number"))
	event := func(typ string) {
		t.Helper()
		body := fmt.Sprintf(`{"actor":"alice","type":%q,"payload":{"repo":"acme/api","number":%s}}`, typ, number)
		if status, v := g.do(http.MethodPost, "/__control/events", "", []byte(body)); status != http.StatusOK {
			t.Fatalf("%s: %d %v", typ, status, v)
		}
	}
	if status, v := g.do(http.MethodPost, "/repos/acme/api/pulls/"+number+"/reviews", world.Token(world.Bob), []byte(`{"event":"APPROVE"}`)); status != http.StatusOK {
		t.Fatalf("the approval: %d %v", status, v)
	}
	if status, v := g.do(http.MethodPost, "/repos/acme/api/statuses/"+head, alice, []byte(`{"context":"ci","state":"success"}`)); status != http.StatusCreated {
		t.Fatalf("the check: %d %v", status, v)
	}
	event("pr_enqueued")

	branch := "gh-readonly-queue/main/pr-" + number + "-" + base
	group := str(g.rest("/repos/acme/api/git/ref/heads/"+branch, alice), "object", "sha")
	if got := refs(t, p.mirror("acme/api", alice))["refs/heads/"+branch]; got != group || group == "" {
		t.Errorf("the group's branch is at %q in a clone, %q over REST", got, group)
	}
	p.git("fetch", "--quiet", p.remote("acme/api", alice), branch)
	if got := p.git("log", "-1", "--format=%P %s", group); got != base+" Add queued.txt (#"+number+")" {
		t.Errorf("the group's commit in a clone is %q", got)
	}
	if files := p.git("diff", "--name-only", base, group); files != "queued.txt" {
		t.Errorf("the group changes %q", files)
	}

	more := p.commit("more.txt")
	p.refused(alice, []string{gh006 + "topic.",
		"remote: error: A pull request for this branch has been added to a merge queue. Branches that are queued for merging cannot be updated. To modify this branch, dequeue the associated pull request.",
		rejected("main -> topic", declined)}, "main:topic")
	event("pr_dequeued")
	if got, there := refs(t, p.mirror("acme/api", alice))["refs/heads/"+branch]; there {
		t.Errorf("the group's branch is still there, at %s", got)
	}
	p.taken(alice, "topic", more, "main:topic")
}
