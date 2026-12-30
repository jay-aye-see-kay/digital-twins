package server

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const refusedTest = "what a test push sends when the latest push is one the twin can't tell of isn't documented (open question W200): "

// tested asks for a webhook's test push in a version of the API, and is what it owes.
func (h *repoHooks) tested(id int64, version string) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	r := h.f.doWith(http.MethodPost, fmt.Sprintf("%s/%d/tests", ledgerHooks, id), "", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+world.Token(world.Owner))
		r.Header.Set("X-Github-Api-Version", version)
	})
	if r.status != http.StatusNoContent || r.body != "" {
		h.t.Fatalf("test: %d %s", r.status, r.body)
	}
	if now := h.f.twin.Status().Seq; now != seq+1 {
		h.t.Errorf("a test recorded %d events", now-seq)
	}
	return owedAfter(h.t, h.f, seq)
}

// hookTo makes a webhook of the repository's for events, received by another.
func (h *repoHooks) hookTo(receiver *hookApp, events string) int64 {
	h.t.Helper()
	var made struct{ ID int64 }
	h.owner(http.MethodPost, ledgerHooks, fmt.Sprintf(`{"config":{"url":%q,"content_type":"json","secret":%q},"events":[%s]}`, receiver.srv.URL+"/late", receiver.secret, events), http.StatusCreated, &made)
	return made.ID
}

// pushCI pushes a branch with a commit of alice's, and is what the webhook is owed.
func (h *repoHooks) pushCI() deliveryJSON {
	h.t.Helper()
	h.git("checkout", "--quiet", "-b", "ci")
	h.commit("alice@acme.test", "ci.yml", "build.yml")
	seq := h.f.twin.Status().Seq
	h.git("push", "--quiet", "origin", "ci")
	pushed := slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return d.Hook.ID != h.id })
	if len(pushed) != 1 || pushed[0].Event != "push" {
		h.t.Fatalf("pushed: %q", names(pushed))
	}
	return pushed[0]
}

// TestRepositoryWebhookTestPush is an admin trying a webhook out: they make one after
// the last push and ask for a test, and its receiver alone is sent that push, as the
// pusher's, in either version of the API. A webhook that isn't subscribed to pushes
// is sent nothing, with the same 204. Offline and believed, not a recording:
// https://docs.github.com/en/rest/repos/webhooks#test-the-push-repository-webhook
func TestRepositoryWebhookTestPush(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	h := newRepoHooks(t, app, `"push"`)
	deliver(t, h.f, "")
	h.ci.received()
	pushed := h.pushCI()
	deliver(t, h.f, "")
	h.ci.received()
	app.received()

	// A webhook made since, whose first push is the test.
	late := newHookApp(t)
	late.secret = "made late"
	pushes, others := h.hookTo(late, `"push"`), h.hookTo(late, `"issues"`)
	deliver(t, h.f, "")
	late.received()
	const feed = ledgerAPI + "/events"
	fed := feedNames(readFeed(t, h.f, feed, world.Token(world.Owner)))
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		got := h.tested(pushes, version)
		if len(got) != 1 || got[0].Event != "push" || got[0].Hook.ID != pushes || got[0].State != "owed" || got[0].GUID == pushed.GUID {
			t.Fatalf("%s: a test owes %+v", version, got)
		}
		if got[0].Body != pushed.Body {
			t.Errorf("%s: a test sends\n%s\nand the push was\n%s", version, got[0].Body, pushed.Body)
		}
	}
	if body := decodeBody(t, pushed); body["ref"] != "refs/heads/ci" || asObject(body["sender"])["login"] != world.Alice || asObject(body["pusher"])["name"] != world.Alice {
		t.Errorf("the push: %v by %v", body["ref"], body["sender"])
	}
	if got := h.tested(others, "2022-11-28"); len(got) != 0 {
		t.Errorf("one not subscribed to pushes is sent %q", names(got))
	}
	deliver(t, h.f, "")
	if got := late.received(); !slices.Equal(got, []string{"push", "push"}) {
		t.Errorf("the receiver got %q", got)
	}
	if theirs, apps := h.ci.received(), app.received(); len(theirs) != 0 || len(apps) != 0 {
		t.Errorf("others got %q and %q", theirs, apps)
	}
	if now := feedNames(readFeed(t, h.f, feed, world.Token(world.Owner))); !slices.Equal(now, fed) {
		t.Errorf("the events feed has %q, and had %q", now, fed)
	}

}

// TestRepositoryWebhookTestPushLater: a test sent after the repository has changed,
// and after the branch pushed has gone.
func TestRepositoryWebhookTestPushLater(t *testing.T) {
	t.Parallel()
	h := newRepoHooks(t, newHookApp(t), `"push"`)
	pushed := h.pushCI()
	// The repository beside the push is as it is now (W203), the push as it was.
	h.owner(http.MethodPatch, ledgerAPI, `{"description":"Sums, tested"}`, http.StatusOK, nil)
	then, now := decodeBody(t, pushed), decodeBody(t, h.tested(h.id, "2022-11-28")[0])
	if asObject(now["repository"])["description"] != "Sums, tested" {
		t.Errorf("the repository: %v", now["repository"])
	}
	delete(then, "repository")
	delete(now, "repository")
	if !reflect.DeepEqual(then, now) {
		t.Errorf("a test sends\n%v\nand the push was\n%v", now, then)
	}

	// A branch deleted is a push too.
	h.git("push", "--quiet", "origin", ":ci")
	if body := decodeBody(t, h.tested(h.id, "2022-11-28")[0]); body["ref"] != "refs/heads/ci" || body["deleted"] != true || body["after"] != noCommit {
		t.Errorf("after a deletion: %v", body)
	}
}

// TestRepositoryWebhookTestPushRefused: where no document says what the latest push
// is, the test is refused by name and nothing recorded, and one the harness records is
// withheld for the same reason.
func TestRepositoryWebhookTestPushRefused(t *testing.T) {
	t.Parallel()
	h := newRepoHooks(t, newHookApp(t), `"push"`)
	made := func(repo string, autoInit bool) {
		h.f.tell(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: repo, Visibility: orgdomain.Private, AutoInit: autoInit}))
	}
	hook := func(repo string) int64 {
		var made struct{ ID int64 }
		h.owner(http.MethodPost, "/repos/acme/"+repo+"/hooks", `{"config":{"url":"http://127.0.0.1:1/"}}`, http.StatusCreated, &made)
		return made.ID
	}
	const several = "which of the refs one write pushed is the latest push isn't documented (open question W201)"
	for _, c := range []struct {
		name, repo string
		do         func()
		want       string
	}{
		{"nothing pushed", "empty", func() { made("empty", false) }, "what a test push sends in a repository nobody has pushed to isn't documented (open question W200)"},
		{"a first commit", "fresh", func() { made("fresh", true) }, refusedTest + "whether a new repository's first branches"},
		{"two branches in one push", "ledger", func() {
			h.git("push", "--quiet", "origin", "main:refs/heads/one", "main:refs/heads/two")
		}, several},
		{"an annotated tag", "ledger", func() {
			h.git("-c", "user.name=Alice", "-c", "user.email=alice@acme.test", "tag", "-a", "v1", "-m", "One")
			h.git("push", "--quiet", "origin", "v1")
		}, refusedTest + "whether before and after are an annotated tag's own object"},
		{"a branch renamed", "ledger", func() {
			h.owner(http.MethodPost, ledgerAPI+"/branches/one/rename", `{"new_name":"uno"}`, http.StatusCreated, nil)
		}, refusedTest + "what renaming a branch sends"},
	} {
		c.do()
		id := h.id
		if c.repo != "ledger" {
			id = hook(c.repo)
		}
		seq := h.f.twin.Status().Seq
		r := h.f.do(http.MethodPost, fmt.Sprintf("/repos/acme/%s/hooks/%d/tests", c.repo, id), world.Token(world.Owner), "")
		if r.status != http.StatusNotImplemented || !strings.Contains(r.body, c.want) || h.f.twin.Status().Seq != seq {
			t.Errorf("%s: %d %s, want a 501 with %q", c.name, r.status, r.body, c.want)
		}
		h.f.tell(eventlog.By("owen", orgdomain.RepoWebhookTested{Repo: "acme/" + c.repo, ID: id}))
		if got := owedAfter(t, h.f, seq); len(got) != 1 || got[0].State != "withheld" || got[0].Hook.ID != id || !strings.HasPrefix(got[0].Reason, c.want) {
			t.Errorf("%s: the harness's owes %+v", c.name, got)
		}
	}
}

// TestRepositoryWebhookTestPushAfterAQueue: a merge queue's branch for a group is
// pushed by its bot, which may be nobody's idea of the latest push.
func TestRepositoryWebhookTestPushAfterAQueue(t *testing.T) {
	t.Parallel()
	h := newQueueHooks(t, world.ReviewerHookURL, `["push"]`)
	h.f.tell(eventlog.By("owen", orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: orgdomain.Webhook{URL: "http://127.0.0.1:1/", ContentType: orgdomain.HookJSON}, Events: []string{"push"}}))
	id := owedAfter(t, h.f, h.f.twin.Status().Seq-1)[0].Hook.ID
	number, head := h.open("queued", "queued.txt")
	h.report(head, "success")
	h.enqueue(world.Alice, number)
	r := h.f.do(http.MethodPost, fmt.Sprintf("%s/hooks/%d/tests", queueAPI, id), world.Token(world.Owner), "")
	if r.status != http.StatusNotImplemented || !strings.Contains(r.body, "the branch of a merge queue's group is the latest push isn't documented (open question W201)") {
		t.Errorf("%d %s", r.status, r.body)
	}
}
