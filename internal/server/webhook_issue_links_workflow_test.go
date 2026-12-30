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

const linkEvents = `["sub_issues","issue_dependencies"]`

// linkHooks is acme/ledger, private, and acme/api, public, with the reviewer App
// told of what its issues have to do with each other.
type linkHooks struct{ *pullHooks }

func newLinkHooks(t *testing.T, hookURL, repos string) linkHooks {
	t.Helper()
	h := linkHooks{newPullHooks(t, hookURL)}
	covers(t, h.f, repos)
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"sub_issues", "issue_dependencies"}}))
	return h
}

// linkedIssue is an issue made for a test.
type linkedIssue struct{ repo, path, id, node string }

func (h linkHooks) issue(repo, title string) linkedIssue {
	h.t.Helper()
	made := h.rest(world.Alice, http.MethodPost, "/repos/"+repo+"/issues", fmt.Sprintf(`{"title":%q}`, title))
	node, _ := made["node_id"].(string)
	return linkedIssue{repo: repo, path: fmt.Sprintf("/repos/%s/issues/%v", repo, made["number"]), id: idOf(made), node: node}
}

func (i linkedIssue) number() string { return i.path[strings.LastIndex(i.path, "/")+1:] }

// told is what a step owes of the two events.
func (h linkHooks) told(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool {
		return d.Event != "sub_issues" && d.Event != "issue_dependencies"
	})
}

// as sends alice's request.
func (h linkHooks) as(method, path, body string) func() {
	return func() { h.t.Helper(); h.rest(world.Alice, method, path, body) }
}

func (h linkHooks) graph(mutation string) func() {
	return func() { h.t.Helper(); h.mutate(mutation) }
}

func (h linkHooks) fetch(path string) map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, path, h.token, ""), http.StatusOK, &out)
	return out
}

// checkLink checks a delivery about a link: both issues are what the
// installation's token reads now, under their IDs, and the repository beside the
// issue the action names is that issue's, the envelope's the other's.
func (h linkHooks) checkLink(step string, d deliveryJSON, issues map[string]linkedIssue) {
	h.t.Helper()
	body := decodeBody(h.t, d)
	other := map[string]string{"sub_issue": "sub_issue", "parent_issue": "parent_issue", "blocking": "blocked_issue", "blocked_by": "blocking_issue"}[d.Action[:strings.LastIndex(d.Action, "_")]]
	for name, is := range issues {
		if !reflect.DeepEqual(body[name], any(h.fetch(is.path))) {
			h.t.Errorf("%s: %s's %s has\n%v\nand REST\n%v", step, d.Action, name, body[name], h.fetch(is.path))
		}
		if got := idOf(map[string]any{"id": body[name+"_id"]}); got != is.id {
			h.t.Errorf("%s: %s's %s_id is %s, want %s", step, d.Action, name, got, is.id)
		}
		repo, beside := asObject(body[name+"_repo"])["full_name"], name == other
		if beside && repo != is.repo || !beside && repo != nil {
			h.t.Errorf("%s: %s's %s_repo is %v", step, d.Action, name, repo)
		}
		if envelope := asObject(body["repository"])["full_name"]; !beside && envelope != is.repo {
			h.t.Errorf("%s: %s is in %v, want %s", step, d.Action, envelope, is.repo)
		}
	}
	if asObject(body["sender"])["login"] != world.Alice || asObject(body["organization"])["login"] != world.Org {
		h.t.Errorf("%s: by %v in %v", step, body["sender"], body["organization"])
	}
}

// TestIssueLinkWebhooks: an issue gains and loses a sub-issue and a blocker, in
// its own repository and in another, over both APIs, as an App on both hears of
// it: once at each end, with both issues as its token reads them then. Offline
// and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#sub_issues
func TestIssueLinkWebhooks(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	app := newHookApp(t)
	h := newLinkHooks(t, app.srv.URL, `"ledger","api"`)
	const post, remove, patch = http.MethodPost, http.MethodDelete, http.MethodPatch
	top, near, far := h.issue(world.RepoLedger, "Top"), h.issue(world.RepoLedger, "Near"), h.issue(world.RepoAPI, "Far")

	// Everything an issue can have, for the schema of one inside a link.
	h.as(post, "/repos/"+world.RepoLedger+"/labels", `{"name":"epic","color":"00ff00"}`)()
	h.as(post, "/repos/"+world.RepoLedger+"/milestones", `{"title":"Close"}`)()
	h.as(patch, top.path, `{"body":"All of it","labels":["epic"],"assignees":["bob"],"milestone":1,"type":"Bug"}`)()
	h.as(patch, near.path, `{"state":"closed"}`)()

	subbed := func(change string) []string {
		return []string{"sub_issues sub_issue_" + change, "sub_issues parent_issue_" + change}
	}
	blocked := func(change string) []string {
		return []string{"issue_dependencies blocking_" + change, "issue_dependencies blocked_by_" + change}
	}
	sub := func(is linkedIssue) map[string]linkedIssue {
		return map[string]linkedIssue{"parent_issue": top, "sub_issue": is}
	}
	blocks := func(is linkedIssue) map[string]linkedIssue {
		return map[string]linkedIssue{"blocked_issue": top, "blocking_issue": is}
	}
	var all []string
	for _, step := range []struct {
		name   string
		do     func()
		want   []string
		issues map[string]linkedIssue
	}{
		{"a sub-issue", h.as(post, top.path+"/sub_issues", `{"sub_issue_id":`+near.id+`}`), subbed("added"), sub(near)},
		{"one in another repository", h.as(post, top.path+"/sub_issues", `{"sub_issue_id":`+far.id+`}`), subbed("added"), sub(far)},
		{"another order", h.as(patch, top.path+"/sub_issues/priority", `{"sub_issue_id":`+far.id+`,"before_id":`+near.id+`}`), []string{}, nil},
		{"the sub-issue gone", h.as(remove, top.path+"/sub_issue", `{"sub_issue_id":`+near.id+`}`), subbed("removed"), sub(near)},
		{"and the other", h.as(remove, top.path+"/sub_issue", `{"sub_issue_id":`+far.id+`}`), subbed("removed"), sub(far)},
		{"a blocker", h.as(post, top.path+"/dependencies/blocked_by", `{"issue_id":`+near.id+`}`), blocked("added"), blocks(near)},
		{"one in another repository", h.as(post, top.path+"/dependencies/blocked_by", `{"issue_id":`+far.id+`}`), blocked("added"), blocks(far)},
		{"the blocker gone", h.as(remove, top.path+"/dependencies/blocked_by/"+near.id, ""), blocked("removed"), blocks(near)},
		{"and again", h.as(remove, top.path+"/dependencies/blocked_by/"+near.id, ""), []string{}, nil},
		{"and the other", h.as(remove, top.path+"/dependencies/blocked_by/"+far.id, ""), blocked("removed"), blocks(far)},
		{"a sub-issue over GraphQL", h.graph(fmt.Sprintf(`addSubIssue(input: {issueId: %q, subIssueId: %q})`, top.node, near.node)), subbed("added"), sub(near)},
		{"and gone", h.graph(fmt.Sprintf(`removeSubIssue(input: {issueId: %q, subIssueId: %q})`, top.node, near.node)), subbed("removed"), sub(near)},
		{"a blocker over GraphQL", h.graph(fmt.Sprintf(`addBlockedBy(input: {issueId: %q, blockingIssueId: %q})`, top.node, far.node)), blocked("added"), blocks(far)},
		{"and gone", h.graph(fmt.Sprintf(`removeBlockedBy(input: {issueId: %q, blockingIssueId: %q})`, top.node, far.node)), blocked("removed"), blocks(far)},
	} {
		got := h.told(step.do)
		if !slices.Equal(withheldFor(got), step.want) {
			t.Fatalf("%s: owed %q, want %q", step.name, withheldFor(got), step.want)
		}
		for _, d := range got {
			h.checkLink(step.name, d, step.issues)
		}
		all = append(all, step.want...)
	}

	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool {
		return !strings.HasPrefix(name, "sub_issues ") && !strings.HasPrefix(name, "issue_dependencies ")
	})
	if !out.Settled || !slices.Equal(sent, all) {
		t.Errorf("the App got %q (settled %v)\nwant %q", sent, out.Settled, all)
	}
}

// TestIssueLinkWebhookAudience: both events take Issues. An App without can't
// subscribe, by name, one whose installation holds less gets nothing, and one on
// one of two repositories hears of its own end alone: whole where its token can
// read the other issue, as in a public repository, and withheld where it can't.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#issue_dependencies
func TestIssueLinkWebhookAudience(t *testing.T) {
	t.Parallel()
	h := linkHooks{newPullHooks(t, world.ReviewerHookURL)}
	const triage, none = `{"metadata":"read","issues":"read"}`, `{"metadata":"read","pull_requests":"write"}`
	register := func(slug, events, may string) string {
		return eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: RAW(may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: RAW(events)})
	}
	for _, event := range []string{"sub_issues", "issue_dependencies"} {
		r := h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: "unable", Name: "unable", Owner: "acme", URL: "https://acme.test/unable", Permissions: map[string]string{"metadata": "read", "pull_requests": "write"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/unable", ContentType: orgdomain.HookJSON}, Events: []string{event}}))
		if r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, event) || !strings.Contains(r.body, "issues: read") {
			t.Errorf("%s without issues: %d %s", event, r.status, r.body)
		}
	}
	for _, app := range []struct{ slug, granted, repo string }{
		{"on-ledger", triage, "ledger"}, {"on-api", triage, "api"}, {"held-back", none, "ledger"},
	} {
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: app.slug, Name: app.slug, Owner: "acme", URL: "https://acme.test/" + app.slug, Permissions: map[string]string{"issues": "read", "metadata": "read", "pull_requests": "write"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + app.slug, ContentType: orgdomain.HookJSON}, Events: []string{"sub_issues", "issue_dependencies"}}))
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: app.slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{app.repo}, Permissions: RAW(app.granted)}))
	}
	private, public := h.issue(world.RepoLedger, "Private"), h.issue(world.RepoAPI, "Public")
	for _, step := range []struct {
		name, path, body string
		want             []string
	}{
		{"a sub-issue", private.path + "/sub_issues", `{"sub_issue_id":` + public.id + `}`, []string{"on-ledger sub_issues sub_issue_added owed", "on-api sub_issues parent_issue_added withheld"}},
		{"a blocker", public.path + "/dependencies/blocked_by", `{"issue_id":` + private.id + `}`, []string{"on-ledger issue_dependencies blocking_added owed", "on-api issue_dependencies blocked_by_added withheld"}},
	} {
		got := slices.DeleteFunc(h.told(h.as(http.MethodPost, step.path, step.body)), func(d deliveryJSON) bool { return d.App == world.Reviewer })
		if !slices.Equal(names(got), step.want) {
			t.Fatalf("%s: told %q, want %q", step.name, names(got), step.want)
		}
		if !strings.Contains(got[1].Reason, "W182") {
			t.Errorf("%s: withheld for %q", step.name, got[1].Reason)
		}
	}
}

// TestIssueLinkWebhooksWithheld: what no document settles is owed by name. Not a
// recording.
func TestIssueLinkWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newLinkHooks(t, world.ReviewerHookURL, `"ledger","api"`)
	first, second := h.issue(world.RepoLedger, "First"), h.issue(world.RepoLedger, "Second")
	sub, below, far := h.issue(world.RepoLedger, "Sub"), h.issue(world.RepoLedger, "Below"), h.issue(world.RepoAPI, "Far")
	h.as(http.MethodPost, first.path+"/sub_issues", `{"sub_issue_id":`+sub.id+`}`)()
	h.as(http.MethodPost, sub.path+"/sub_issues", `{"sub_issue_id":`+below.id+`}`)()
	h.as(http.MethodPost, sub.path+"/dependencies/blocked_by", `{"issue_id":`+far.id+`}`)()
	event := func(typ, payload string) func() {
		return func() { h.t.Helper(); h.f.tell(ownerEvent(typ, payload)) }
	}
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"another parent", h.as(http.MethodPost, second.path+"/sub_issues", `{"sub_issue_id":`+sub.id+`,"replace_parent":true}`), []string{
			"sub_issues sub_issue_removed W180", "sub_issues parent_issue_removed W180", "sub_issues sub_issue_added", "sub_issues parent_issue_added",
		}},
		{"transferred", event("issue_transferred", `{"repo":"acme/ledger","number":`+below.number()+`,"to":"acme/api"}`), []string{
			"sub_issues sub_issue_removed W181", "sub_issues parent_issue_removed W181",
		}},
		{"deleted", event("issue_deleted", `{"repo":"acme/ledger","number":`+sub.number()+`}`), []string{
			"sub_issues sub_issue_removed W181", "sub_issues parent_issue_removed W181",
			"issue_dependencies blocking_removed W181", "issue_dependencies blocked_by_removed W181",
		}},
		{"no link to lose", event("issue_deleted", `{"repo":"acme/ledger","number":`+first.number()+`}`), []string{}},
		{"its repository deleted", func() {
			h.as(http.MethodPost, second.path+"/sub_issues", `{"sub_issue_id":`+far.id+`}`)()
			h.as(http.MethodPost, second.path+"/dependencies/blocked_by", `{"issue_id":`+far.id+`}`)()
			event("repo_deleted", `{"repo":"acme/api"}`)()
		}, []string{
			"sub_issues sub_issue_added", "sub_issues parent_issue_added", "issue_dependencies blocking_added", "issue_dependencies blocked_by_added",
			"sub_issues sub_issue_removed W181", "issue_dependencies blocked_by_removed W181",
		}},
	} {
		if got := withheldFor(h.told(step.do)); !slices.Equal(got, step.want) {
			t.Errorf("%s: owed %q, want %q", step.name, got, step.want)
		}
	}
}

// TestIssueLinkWebhooksOfAUser: a user's repository has no organization, which
// issue_dependencies requires and sub_issues doesn't. Its own webhook reads both
// as its owner. Not a recording.
func TestIssueLinkWebhooksOfAUser(t *testing.T) {
	t.Parallel()
	h := linkHooks{newPullHooks(t, world.ReviewerHookURL)}
	frank := func(method, path, body string) map[string]any {
		h.t.Helper()
		return h.rest(world.Frank, method, "/repos/"+world.RepoDotfiles+path, body)
	}
	frank(http.MethodPost, "/hooks", `{"config":{"url":"http://127.0.0.1:9/hook","content_type":"json"},"events":`+linkEvents+`}`)
	over, under := frank(http.MethodPost, "/issues", `{"title":"Over"}`), frank(http.MethodPost, "/issues", `{"title":"Under"}`)
	got := h.told(func() {
		frank(http.MethodPost, fmt.Sprintf("/issues/%v/sub_issues", over["number"]), `{"sub_issue_id":`+idOf(under)+`}`)
		frank(http.MethodPost, fmt.Sprintf("/issues/%v/dependencies/blocked_by", over["number"]), `{"issue_id":`+idOf(under)+`}`)
	})
	want := []string{"sub_issues sub_issue_added", "sub_issues parent_issue_added", "issue_dependencies blocking_added W183", "issue_dependencies blocked_by_added W183"}
	if !slices.Equal(withheldFor(got), want) {
		t.Errorf("owed %q, want %q", withheldFor(got), want)
	}
}
