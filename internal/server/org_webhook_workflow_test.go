package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	acmeHooks = "/orgs/" + world.Org + "/hooks"
	// The base world's owner has no admin:org_hook, so these tokens are made.
	orgHooksToken    = "fake-token-owen-hooks"
	memberHooksToken = "fake-token-alice-hooks"
)

// orgHooks is an organisation's webhook an owner made over REST, beside the
// reviewer App on every repository and one of acme/ledger's own.
type orgHooks struct {
	*repoHooks
	all  *hookApp // the organisation's webhook's receiver
	hook int64
}

func newOrgHooks(t *testing.T, app *hookApp, events string) *orgHooks {
	t.Helper()
	h := &orgHooks{repoHooks: newRepoHooks(t, app, `"push"`), all: newHookApp(t)}
	h.all.secret = "the organisation's own"
	h.f.tell(eventlog.By("owen", orgdomain.TokenIssued{Token: orgHooksToken, Login: "owen", Scopes: []string{"admin:org_hook"}}))
	h.f.tell(eventlog.By("alice", orgdomain.TokenIssued{Token: memberHooksToken, Login: "alice", Scopes: []string{"admin:org_hook"}}))
	deliver(t, h.f, "")
	app.received()
	h.ci.received()
	var made struct{ ID int64 }
	h.org(http.MethodPost, "", fmt.Sprintf(`{"name":"web","config":{"url":%q,"content_type":"json","secret":%q},"events":[%s]}`, h.all.srv.URL+"/all", h.all.secret, events), http.StatusCreated, &made)
	h.hook = made.ID
	return h
}

// org is the owner's call at the organisation's webhooks.
func (h *orgHooks) org(method, path, body string, want int, out any) {
	h.t.Helper()
	r := h.f.do(method, acmeHooks+path, orgHooksToken, body)
	if r.status != want {
		h.t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(r.body), out); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *orgHooks) one(more string) string { return fmt.Sprintf("/%d%s", h.hook, more) }

// TestOrganisationWebhook is an owner who has one server for the whole
// organisation: they make a webhook and it is pinged, is told of a git push to one
// repository and of a push and an issue in another, they read its deliveries and
// ask for one again, and delete it. An App and a repository's own webhook hear of
// the same causes first. A member can do none of it. Offline and believed, not a
// recording:
// https://docs.github.com/en/webhooks/types-of-webhooks#organization-webhooks
// https://docs.github.com/en/webhooks/using-webhooks/creating-webhooks#creating-an-organization-webhook
func TestOrganisationWebhook(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newOrgHooks(t, app, `"push","issues"`)
	seq := h.f.twin.Status().Seq
	deliver(t, h.f, "")
	if got := h.all.received(); !slices.Equal(got, []string{"ping"}) {
		t.Fatalf("on creation the receiver got %q", got)
	}
	h.checkOrgPing(owedAfter(t, h.f, seq-1)[0])

	before := h.f.twin.Status().Seq
	h.commit("alice@acme.test", "ci.yml")
	h.git("push", "--quiet", "origin", "HEAD:refs/heads/ci")
	deliver(t, h.f, "")
	h.three("push", owedAfter(t, h.f, before))
	h.f.tell(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "ci", From: "main", Commits: []prdomain.PushedCommit{{Message: "One", Files: []prdomain.File{{Path: "a.txt", Content: "a"}}}}}))
	h.rest(world.Alice, http.MethodPost, "/repos/acme/api/issues", `{"title":"Red"}`)
	deliver(t, h.f, "")
	if got, want := h.all.received(), []string{"push", "push", "issues opened"}; !slices.Equal(got, want) {
		t.Errorf("the receiver got %q, want %q", got, want)
	}
	if got := h.ci.received(); !slices.Equal(got, []string{"push"}) {
		t.Errorf("the repository's own webhook got %q", got)
	}

	var list []deliveryItem
	h.org(http.MethodGet, h.one("/deliveries"), "", http.StatusOK, &list)
	events := make([]string, len(list))
	about := map[int64]bool{}
	for i, d := range list {
		events[i] = d.Event
		if d.Status != "OK" || d.InstallationID != nil || (d.RepositoryID == nil) != (d.Event == "ping") {
			t.Errorf("listed: %+v", d)
		}
		if d.RepositoryID != nil {
			about[*d.RepositoryID] = true
		}
	}
	if !slices.Equal(events, []string{"issues", "push", "push", "ping"}) || len(about) != 2 {
		t.Fatalf("listed %q of %d repositories", events, len(about))
	}
	var push deliveryItem
	h.org(http.MethodGet, h.one(fmt.Sprintf("/deliveries/%d", list[2].ID)), "", http.StatusOK, &push)
	if push.Request.Headers["X-GitHub-Event"] != "push" || !strings.Contains(string(push.Request.Payload), "refs/heads/ci") {
		t.Errorf("the push: %+v", push)
	}
	again := h.one(fmt.Sprintf("/deliveries/%d/attempts", push.ID))
	h.org(http.MethodPost, again, "", http.StatusAccepted, nil)
	deliver(t, h.f, "")
	if got := h.all.received(); !slices.Equal(got, []string{"push"}) {
		t.Errorf("sent again: %q", got)
	}
	h.org(http.MethodGet, h.one("/deliveries"), "", http.StatusOK, &list)
	if len(list) != 5 || !list[0].Redelivery || list[0].GUID != push.GUID {
		t.Errorf("listed after: %+v", list[0])
	}

	h.refusesAMember(again)

	// Each webhook's deliveries are its own.
	var ci []deliveryItem
	h.owner(http.MethodGet, h.path("/deliveries"), "", http.StatusOK, &ci)
	h.org(http.MethodGet, h.one(fmt.Sprintf("/deliveries/%d", ci[0].ID)), "", http.StatusNotFound, nil)
	h.org(http.MethodPost, h.one(fmt.Sprintf("/deliveries/%d/attempts", ci[0].ID)), "", http.StatusNotFound, nil)

	// Off, it is told nothing, and what it was told can't be sent again (W10).
	h.org(http.MethodPatch, h.one(""), `{"active":false}`, http.StatusOK, nil)
	h.org(http.MethodPost, again, "", http.StatusNotImplemented, nil)
	h.org(http.MethodDelete, h.one(""), "", http.StatusNoContent, nil)
	h.org(http.MethodGet, h.one("/deliveries"), "", http.StatusNotFound, nil)
	h.rest(world.Alice, http.MethodPost, "/repos/acme/api/issues", `{"title":"Redder"}`)
	deliver(t, h.f, "")
	if got := h.all.received(); len(got) != 0 {
		t.Errorf("deleted, the receiver got %q", got)
	}
}

// refusesAMember: a member who isn't an owner, with the scope, is told there is
// nothing there, whatever they ask, and nothing is recorded.
func (h *orgHooks) refusesAMember(again string) {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "", ""},
		{http.MethodPost, "", `{"name":"web","config":{"url":"http://127.0.0.1:1/"}}`},
		{http.MethodGet, h.one(""), ""},
		{http.MethodPatch, h.one(""), `{"active":false}`},
		{http.MethodDelete, h.one(""), ""},
		{http.MethodGet, h.one("/config"), ""},
		{http.MethodPatch, h.one("/config"), `{"secret":"theirs"}`},
		{http.MethodPost, h.one("/pings"), ""},
		{http.MethodGet, h.one("/deliveries"), ""},
		{http.MethodGet, strings.TrimSuffix(again, "/attempts"), ""},
		{http.MethodPost, again, ""},
	} {
		if r := h.f.do(c.method, acmeHooks+c.path, memberHooksToken, c.body); r.status != http.StatusNotFound {
			h.t.Errorf("a member's %s %s: %d %s", c.method, c.path, r.status, r.body)
		}
	}
	if now := h.f.twin.Status().Seq; now != seq {
		h.t.Errorf("a member's calls recorded %d events", now-seq)
	}
}

// three checks that an event was delivered to the App, then the repository's
// webhook, then the organisation's, whose payload is the repository's.
func (h *orgHooks) three(event string, all []deliveryJSON) {
	h.t.Helper()
	ds := slices.DeleteFunc(slices.Clone(all), func(d deliveryJSON) bool { return d.Event != event })
	if len(ds) != 3 || ds[0].App != world.Reviewer || ds[1].Hook.ID != h.id || ds[2].Hook.ID != h.hook || ds[0].ID >= ds[1].ID || ds[1].ID >= ds[2].ID {
		h.t.Fatalf("%s: delivered %q", event, names(all))
	}
	own := ds[2]
	if own.App != "" || own.GUID != ds[0].GUID || own.Hook.Repo != 0 || own.Hook.Org == 0 || own.Body != ds[1].Body ||
		own.Headers["X-GitHub-Hook-Installation-Target-Type"] != "organization" ||
		own.Headers["X-GitHub-Hook-Installation-Target-ID"] != strconv.FormatInt(own.Hook.Org, 10) {
		h.t.Errorf("%s: hook %+v, headers %v", event, own.Hook, own.Headers)
	}
}

func (h *orgHooks) checkOrgPing(d deliveryJSON) {
	h.t.Helper()
	ping := decodeBody(h.t, d)
	var read map[string]any
	h.org(http.MethodGet, h.one(""), "", http.StatusOK, &read)
	hook := asObject(ping["hook"])
	if ping["hook_id"] != float64(h.hook) || len(hook) != len(read) || fmt.Sprint(hook) != fmt.Sprint(read) {
		h.t.Errorf("ping's hook %v, want REST's %v", hook, read)
	}
	if _, ok := ping["repository"]; ok || asObject(ping["organization"])["login"] != world.Org || asObject(ping["sender"])["login"] != world.Owner {
		h.t.Errorf("ping: %s", d.Body)
	}
	if strings.Contains(d.Body, h.all.secret) {
		h.t.Error("a payload shows the secret")
	}
}

// TestOrganisationWebhookAudience: which events an organisation's webhook gets
// that others don't, and the reverse.
func TestOrganisationWebhookAudience(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	h := newOrgHooks(t, app, `"*"`)
	repo := func(p eventlog.Payload) func() {
		return func() { h.f.tell(eventlog.By("owen", p)) }
	}
	steps := []struct {
		name string
		step func()
		want []string
	}{
		{"a repository made", repo(orgdomain.RepoCreated{Owner: "acme", Name: "fresh", Visibility: orgdomain.Private}), []string{"label created withheld", "repository created owed"}},
		// "GitHub Apps and repository webhooks will not receive this event."
		{"and deleted", repo(orgdomain.RepoDeleted{Repo: "acme/fresh"}), []string{"repository deleted owed"}},
		{"a user's repository", func() {
			h.f.tell(eventlog.By("frank", orgdomain.RepoCreated{Owner: "frank", Name: "own", Visibility: orgdomain.Public}))
		}, []string{}},
		// Told to the App whose check it is alone (documented).
		{"a check asked for again", func() {
			h.f.tell(eventlog.By("reviewer[bot]", prdomain.CheckRunCreated{Repo: "acme/ledger", HeadSHA: h.tip("main"), Name: "lint", Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionFailure}))
			seq := h.f.twin.Status().Seq
			h.f.tell(eventlog.By("owen", prdomain.CheckRunRerequested{Repo: "acme/ledger", Run: seq}))
		}, []string{"check_run created owed", "check_run completed owed", "check_suite completed owed"}},
		// The organisation's own events, which no repository's webhook gets.
		{"a user blocked", repo(orgdomain.UserBlocked{Blocker: "acme", User: "frank"}), []string{"star deleted withheld", "org_block blocked owed"}},
		{"a team given a repository", repo(orgdomain.TeamRepoAdded{Org: "acme", Team: "platform", Repo: "acme/ledger", Permission: orgdomain.Read}), []string{"team added_to_repository owed", "team_add owed"}},
		{"made inactive", func() { h.org(http.MethodPatch, h.one(""), `{"active":false}`, http.StatusOK, nil) }, []string{}},
		{"made active", func() { h.org(http.MethodPatch, h.one(""), `{"active":true}`, http.StatusOK, nil) }, []string{"ping withheld"}},
		{"pinged", func() { h.org(http.MethodPost, h.one("/pings"), "", http.StatusNoContent, nil) }, []string{"ping owed"}},
	}
	// The webhook takes every event, so the table checks those it names, and
	// leaves another family's, of the same causes, to that family's tests.
	watched := map[string]bool{}
	for _, c := range steps {
		watch(watched, c.want)
	}
	for _, c := range steps {
		seq := h.f.twin.Status().Seq
		c.step()
		owed := ofEvents(owedAfter(t, h.f, seq), watched)
		for _, d := range owed {
			if d.Event == "repository" && d.Action == "deleted" && asObject(decodeBody(t, d)["repository"])["full_name"] != "acme/fresh" {
				t.Errorf("deleted: %s", d.Body)
			}
		}
		if got := names(slices.DeleteFunc(slices.Clone(owed), func(d deliveryJSON) bool { return d.Hook.Org == 0 })); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if slices.ContainsFunc(owed, func(d deliveryJSON) bool { return d.Event == "repository" && d.Action == "deleted" && d.Hook.Org == 0 }) {
			t.Errorf("%s: told to others: %q", c.name, names(owed))
		}
	}
}
