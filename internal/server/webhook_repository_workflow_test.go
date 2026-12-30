package server

import (
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	repoEvents = `["repository","public","fork","create","delete","star","watch"]`
	freshAPI   = "/repos/acme/fresh"
)

// repoLife is acme with the reviewer App on every repository, told of what
// happens to each.
type repoLife struct{ *pullHooks }

func newRepoLife(t *testing.T, hookURL string) repoLife {
	t.Helper()
	h := repoLife{newPullHooks(t, hookURL)}
	h.f.tell(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"repository", "public", "fork", "create", "delete", "star", "watch"}}))
	h.token = issuerOn(t, h.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	return h
}

// told is what a step owes of the seven.
func (h repoLife) told(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return ofEvents(owedAfter(h.t, h.f, seq), listedEvents(h.t, repoEvents))
}

func (h repoLife) as(login, method, path, body string) func() {
	return func() { h.t.Helper(); h.rest(login, method, path, body) }
}

// commits pushes a repository's first commit, once GitHub has set it up.
func (h repoLife) commits(repo string) func() {
	return func() {
		h.t.Helper()
		h.f.do(http.MethodPost, "/__control/clock", "", `{"advance":"5s"}`)
		h.f.tell(eventlog.By("owen", prdomain.CommitsPushed{Repo: repo, Branch: "main", Commits: []prdomain.PushedCommit{{Message: "One", Files: []prdomain.File{{Path: "a.txt", Content: "a"}}}}}))
	}
}

// gets is a repository as the installation reads it now, without what only a
// repository read by itself has.
func (h repoLife) gets(fullName string) map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, "/repos/"+fullName, h.token, ""), http.StatusOK, &out)
	for _, own := range []string{"permissions", "organization", "network_count", "subscribers_count", "temp_clone_token", "security_and_analysis", "parent", "source"} {
		delete(out, own)
	}
	return out
}

// repoWords are a payload's own words: all that isn't its envelope.
func repoWords(body map[string]any) map[string]any {
	out := maps.Clone(body)
	for _, envelope := range []string{"action", "repository", "organization", "sender", "installation", "forkee"} {
		delete(out, envelope)
	}
	for k, v := range asObject(out["changes"]) {
		out[k] = asObject(v)["from"]
	}
	delete(out, "changes")
	return out
}

// TestRepositoryEventWebhooks: a repository's life as an App is told of it: made,
// given branches and tags, edited, made public, starred, forked, archived and
// deleted. The repository in each payload, and the fork, are what its token
// reads over REST at that moment. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#repository
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#create
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#fork
func TestRepositoryEventWebhooks(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newRepoLife(t, app.srv.URL)
	const post, patch, put, remove = http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete
	type own = map[string]any
	ref := func(kind, name string) own { return own{"ref": name, "ref_type": kind, "pusher_type": "user"} }
	made := func(kind, name, base string, description any) own {
		o := ref(kind, name)
		o["master_branch"], o["description"] = base, description
		return o
	}
	makes := func(name string) func() {
		return func() {
			t.Helper()
			sha := asObject(h.rest(world.Owner, http.MethodGet, freshAPI+"/git/ref/heads/main", "")["object"])["sha"]
			h.rest(world.Owner, post, freshAPI+"/git/refs", fmt.Sprintf(`{"ref":%q,"sha":%q}`, name, sha))
		}
	}
	// A delivery is of its event's moment, and REST is read once the write is answered, which a
	// repository's set-up puts later.
	h.f.tell(eventlog.By("twin", consistdomain.ConsistencySet{RepoSetupDelay: new(0)}))
	var all []string
	for _, step := range []struct {
		name string
		do   func()
		want []string
		own  []own // of each that is sent
	}{
		{"made", h.as(world.Owner, post, "/orgs/acme/repos", `{"name":"fresh","private":true}`), []string{"repository created"}, []own{{}}},
		{"its first commit", h.commits("acme/fresh"), []string{"create "}, []own{made("branch", "main", "main", nil)}},
		{"described", h.as(world.Owner, patch, freshAPI, `{"description":"New","homepage":"https://acme.test"}`), []string{"repository edited"}, []own{{"description": nil, "homepage": nil}}},
		{"a branch", makes("refs/heads/feat/one"), []string{"create "}, []own{made("branch", "feat/one", "main", "New")}},
		{"a tag", makes("refs/tags/v1"), []string{"create "}, []own{made("tag", "v1", "main", "New")}},
		{"another default branch", h.as(world.Owner, patch, freshAPI, `{"default_branch":"feat/one","description":"Newer"}`), []string{"repository edited"}, []own{{"default_branch": "main", "description": "New"}}},
		{"another setting", h.as(world.Owner, patch, freshAPI, `{"has_issues":false,"allow_auto_merge":true}`), []string{}, nil},
		{"the same again", h.as(world.Owner, patch, freshAPI, `{"description":"Newer"}`), []string{}, nil},
		{"its first topics", h.as(world.Owner, put, freshAPI+"/topics", `{"names":["go","api"]}`), []string{"repository edited W114"}, nil},
		{"others", h.as(world.Owner, put, freshAPI+"/topics", `{"names":["go"]}`), []string{"repository edited"}, []own{{"topics": []any{"api", "go"}}}},
		{"none", h.as(world.Owner, put, freshAPI+"/topics", `{"names":[]}`), []string{"repository edited"}, []own{{"topics": []any{"go"}}}},
		{"made public", h.as(world.Owner, patch, freshAPI, `{"private":false}`), []string{"repository publicized", "public "}, []own{{}, {}}},
		{"starred", h.as(world.Bob, put, "/user/starred/acme/fresh", ""), []string{"star created", "watch started"}, []own{{"starred_at": "then"}, {}}},
		{"forked", h.as(world.Bob, post, freshAPI+"/forks", ""), []string{"fork "}, []own{{}}},
		{"the fork deleted", func() { h.f.tell(eventlog.By("bob", orgdomain.RepoDeleted{Repo: "bob/fresh"})) }, []string{}, nil},
		{"no longer starred", h.as(world.Bob, remove, "/user/starred/acme/fresh", ""), []string{"star deleted"}, []own{{"starred_at": nil}}},
		{"archived", h.as(world.Owner, patch, freshAPI, `{"archived":true}`), []string{"repository archived"}, []own{{}}},
		{"and not", h.as(world.Owner, patch, freshAPI, `{"archived":false}`), []string{"repository unarchived"}, []own{{}}},
		{"the tag deleted", h.as(world.Owner, remove, freshAPI+"/git/refs/tags/v1", ""), []string{"delete "}, []own{ref("tag", "v1")}},
		{"a branch deleted", h.as(world.Owner, remove, freshAPI+"/git/refs/heads/main", ""), []string{"delete "}, []own{ref("branch", "main")}},
		{"made private", h.as(world.Owner, patch, freshAPI, `{"private":true}`), []string{"repository privatized"}, []own{{}}},
		// "GitHub Apps and repository webhooks will not receive this event."
		{"deleted", func() { h.f.tell(eventlog.By("owen", orgdomain.RepoDeleted{Repo: "acme/fresh"})) }, []string{}, nil},
	} {
		got := h.told(step.do)
		if !slices.Equal(withheldFor(got), step.want) {
			t.Fatalf("%s: owed %q, want %q", step.name, withheldFor(got), step.want)
		}
		got = slices.DeleteFunc(got, func(d deliveryJSON) bool { return d.State == "withheld" })
		for i, d := range got {
			all = append(all, strings.TrimSpace(d.Event+" "+d.Action))
			body := decodeBody(t, d)
			if reading := h.gets("acme/fresh"); !reflect.DeepEqual(asObject(body["repository"]), reading) {
				t.Errorf("%s: %s has\n%v\nand REST\n%v", step.name, d.Event, body["repository"], reading)
			}
			if d.Event == "fork" {
				if reading := h.gets("bob/fresh"); !reflect.DeepEqual(asObject(body["forkee"]), reading) || reading["fork"] != true {
					t.Errorf("%s: forkee is\n%v\nand REST's\n%v", step.name, body["forkee"], reading)
				}
			}
			if want := step.own[i]; want["starred_at"] == "then" {
				want["starred_at"] = asObject(body["repository"])["updated_at"] // the star bumps it
			}
			if words := repoWords(body); !reflect.DeepEqual(words, step.own[i]) {
				t.Errorf("%s: %s says %v, want %v", step.name, d.Event, words, step.own[i])
			}
		}
	}

	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool { return strings.HasPrefix(name, "installation") })
	if !out.Settled || !slices.Equal(sent, all) {
		t.Errorf("the App got %q (settled %v)\nwant %q", sent, out.Settled, all)
	}
}

// TestRepositoryEventWebhookAudience: create, delete and fork take Contents and the
// rest Metadata. An App without can't subscribe, by name, and one whose
// installation holds less, or doesn't cover the repository, gets nothing. The
// repository's own webhook gets what it subscribed to.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#create
func TestRepositoryEventWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	register := func(slug, events, may string) string {
		return eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: RAW(may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: RAW(events)})
	}
	const both, metadata, contents = `{"metadata":"read","contents":"read"}`, `{"metadata":"read"}`, `{"contents":"read"}`
	for event, tc := range map[string]struct{ may, needs string }{
		"create": {metadata, "contents: read"}, "delete": {metadata, "contents: read"}, "fork": {metadata, "contents: read"},
		"repository": {contents, "metadata: read"}, "public": {contents, "metadata: read"},
		"star": {contents, "metadata: read"}, "watch": {contents, "metadata: read"},
	} {
		r := h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: "unable", Name: "unable", Owner: "acme", URL: "https://acme.test/unable", Permissions: RAW(tc.may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/unable", ContentType: orgdomain.HookJSON}, Events: []string{event}}))
		if r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, event) || !strings.Contains(r.body, tc.needs) {
			t.Errorf("%s with %s: %d %s", event, tc.may, r.status, r.body)
		}
	}
	for _, app := range []struct{ slug, events, granted, on string }{
		{"everywhere", repoEvents, both, `"repository_selection":"all"`},
		{"elsewhere", repoEvents, both, `"repository_selection":"selected","repositories":["api"]`},
		{"held-back", repoEvents, metadata, `"repository_selection":"all"`},
		{"not-asking", `[]`, both, `"repository_selection":"all"`},
	} {
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: app.slug, Name: app.slug, Owner: "acme", URL: "https://acme.test/" + app.slug, Permissions: map[string]string{"contents": "read", "metadata": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + app.slug, ContentType: orgdomain.HookJSON}, Events: RAW(app.events)}))
		h.f.tell(ownerEvent("app_installed", fmt.Sprintf(`{"app":%q,"org":"acme",%s,"permissions":%s}`, app.slug, app.on, app.granted)))
	}
	watched := listedEvents(t, repoEvents)
	watched["ping"] = true // the repository's own webhook, made
	for _, step := range []struct {
		name string
		line []eventlog.Draft
		want []string
	}{
		{"made", eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "fresh", Visibility: orgdomain.Public}), []string{"everywhere repository created owed", "held-back repository created owed"}},
		{"its first branch", eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/fresh", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "One", Files: []prdomain.File{{Path: "a.txt", Content: "a"}}}}}), []string{"everywhere create owed"}},
		{"with a webhook of its own", eventlog.By("owen", orgdomain.RepoWebhookCreated{Repo: "acme/fresh", Webhook: orgdomain.Webhook{URL: "http://127.0.0.1:9/own", ContentType: orgdomain.HookJSON}, Events: []string{"fork", "star"}}), []string{"ping owed"}},
		{"forked", []eventlog.Draft{eventlog.By("bob", orgdomain.RepoForked{Source: "acme/fresh", Owner: "bob", Name: "fresh"})}, []string{"everywhere fork owed", "fork owed"}},
		{"starred", []eventlog.Draft{eventlog.By("bob", orgdomain.RepoStarred{Repo: "acme/fresh"})}, []string{
			"everywhere star created owed", "everywhere watch started owed", "held-back star created owed", "held-back watch started owed", "star created owed",
		}},
	} {
		seq := h.f.twin.Status().Seq
		h.f.do(http.MethodPost, "/__control/clock", "", `{"advance":"5s"}`) // a new repository is set up by then
		h.f.tell(step.line...)
		got := slices.DeleteFunc(names(ofEvents(owedAfter(t, h.f, seq), watched)), func(name string) bool { return strings.HasPrefix(name, "reviewer ") })
		slices.Sort(got)
		if !slices.Equal(got, step.want) {
			t.Errorf("%s: told %q, want %q", step.name, got, step.want)
		}
	}
}

// TestRepositoryEventWebhooksWithheld: what no document settles is owed by name. Not a
// recording.
func TestRepositoryEventWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newRepoLife(t, world.ReviewerHookURL)
	event := func(typ, payload string) func() {
		return func() { t.Helper(); h.f.tell(ownerEvent(typ, payload)) }
	}
	by := func(login, typ, payload string) func() {
		return func() {
			t.Helper()
			h.f.tell(fmt.Sprintf(`{"actor":%q,"type":%q,"payload":%s}`, login, typ, payload))
		}
	}
	const star = `{"repo":"acme/ledger"}`
	event("org_setting_changed", `{"org":"acme","members_can_fork_private_repositories":true}`)()
	event("repo_settings_changed", `{"repo":"acme/ledger","allow_forking":true}`)()
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"made with a commit", event("repo_created", `{"owner":"acme","name":"fresh","visibility":"private","auto_init":true,"is_template":true}`), []string{"repository created", "create  W111"}},
		{"made from a template", event("repo_generated", `{"template":"acme/fresh","owner":"acme","name":"copy","visibility":"private"}`), []string{"repository created", "create  W111"}},
		{"a fork in the organisation", event("repo_forked", `{"source":"frank/dotfiles","owner":"acme","name":"dotfiles"}`), []string{"repository created W113", "create  W111"}},
		{"its default branch renamed", event("branch_renamed", `{"repo":"acme/ledger","branch":"main","new_name":"trunk"}`), []string{"repository edited W115", "create  W110", "delete  W110"}},
		{"another renamed", event("branch_renamed", `{"repo":"acme/ledger","branch":"skip-voided","new_name":"voided"}`), []string{"create  W110", "delete  W110"}},
		{"a private fork", by(world.Bob, "repo_forked", `{"source":"acme/ledger","owner":"bob","name":"ledger"}`), []string{"fork  W116"}},
		{"watched", by(world.Bob, "repo_subscription_set", `{"repo":"acme/ledger","state":"subscribed"}`), []string{"watch started W119"}},
		{"ignored", by(world.Bob, "repo_subscription_set", `{"repo":"acme/ledger","state":"ignored"}`), []string{}},
		{"starred", by(world.Bob, "repo_starred", star), []string{"star created", "watch started"}},
		{"its user removed", event("collaborator_removed", `{"repo":"acme/ledger","user":"bob"}`), []string{"star deleted W118"}},
		{"a stargazer blocked", event("user_blocked", `{"blocker":"acme","user":"frank"}`), []string{"star deleted W118"}},
		{"starred again", by(world.Alice, "repo_starred", star), []string{"star created", "watch started"}},
		{"made public", event("repo_visibility_changed", `{"repo":"acme/ledger","visibility":"public"}`), []string{"repository publicized", "public "}},
		{"made private, which takes its stars", event("repo_visibility_changed", `{"repo":"acme/ledger","visibility":"private"}`), []string{"repository privatized", "star deleted W118"}},
		{"removed with no star", event("collaborator_removed", `{"repo":"acme/ledger","user":"alice"}`), []string{}},
	} {
		if got := withheldFor(h.told(step.do)); !slices.Equal(got, step.want) {
			t.Errorf("%s: owed %q, want %q", step.name, got, step.want)
		}
	}
}
