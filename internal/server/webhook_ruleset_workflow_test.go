package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	ledgerRulesets = ledgerAPI + "/rulesets"
	rulesetEvent   = "repository_ruleset"
)

// rulesetHooks is acme/ledger, told of its rulesets.
type rulesetHooks struct{ ruleHooks }

// toldOf is what a step owes about rulesets.
func (h rulesetHooks) toldOf(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return d.Event != rulesetEvent })
}

// reading is a ruleset as someone reads it over REST, but for how they get past
// it themselves, which a payload has no place for.
func (h rulesetHooks) reading(token, path string) map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, path, token, ""), http.StatusOK, &out)
	delete(out, "current_user_can_bypass")
	return out
}

// checkEdit checks what an edit owes: one with these changes and the ruleset as
// it reads now, which is returned, "R19" for one withheld, "" for none.
func (h rulesetHooks) checkEdit(step, want string, got []deliveryJSON, reading func() map[string]any) []deliveryJSON {
	h.t.Helper()
	if want == "" {
		if len(got) != 0 {
			h.t.Errorf("%s: owed %+v", step, got)
		}
		return nil
	}
	if len(got) != 1 || got[0].Action != "edited" {
		h.t.Fatalf("%s: owed %+v, want one edited", step, got)
	}
	if want == "R19" {
		if got[0].State != "withheld" || !strings.Contains(got[0].Reason, "open question R19") {
			h.t.Errorf("%s: %s, %q", step, got[0].State, got[0].Reason)
		}
		return nil
	}
	var changes any
	if err := json.Unmarshal([]byte(want), &changes); err != nil {
		h.t.Fatal(err)
	}
	body := decodeBody(h.t, got[0])
	if !reflect.DeepEqual(body["changes"], changes) {
		h.t.Errorf("%s: changes %v, want %v", step, body["changes"], changes)
	}
	if now := reading(); !reflect.DeepEqual(asObject(body[rulesetEvent]), now) {
		h.t.Errorf("%s\n%v\nREST has\n%v", step, body[rulesetEvent], now)
	}
	return got
}

// TestRulesetWebhooks is an owner making a ruleset over REST, changing a part of
// it at a time and then several, and removing it. An App that reads the
// repository's administration is told of each: the ruleset is what the owner
// reads then, a deleted one what they read just before. An edit that changes
// only who gets past it is withheld, and a PUT that changes nothing is no edit.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#repository_ruleset
func TestRulesetWebhooks(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	app := newHookApp(t)
	h := rulesetHooks{newLedgerRules(t, app.srv.URL)}
	covers(t, h.f, `"ledger"`, "administration")
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"repository_ruleset"}}))

	refs := func(include, exclude string) string {
		return `"conditions":{"ref_name":{"include":[` + include + `],"exclude":[` + exclude + `]}}`
	}
	const writers, admins = `{"actor_id":4,"actor_type":"RepositoryRole","bypass_mode":"always"}`, `{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"pull_request"}`
	made := h.toldOf(h.owner(http.MethodPost, ledgerRulesets, `{"name":"trunk","enforcement":"active",`+refs(`"~DEFAULT_BRANCH"`, "")+`,"bypass_actors":[`+admins+`]}`))
	if len(made) != 1 || made[0].Action != "created" || made[0].State != "owed" {
		t.Fatalf("made: owed %+v", made)
	}
	ruleset := asObject(decodeBody(t, made[0])[rulesetEvent])
	path := fmt.Sprintf("%s/%.0f", ledgerRulesets, ruleset["id"])
	admin := world.Token(world.Owner)
	if want := h.reading(admin, path); !reflect.DeepEqual(ruleset, want) {
		t.Errorf("made\n%v\nREST has\n%v", ruleset, want)
	}
	// The App's own read is the same but for who gets past, which it can't write.
	bypass := ruleset["bypass_actors"]
	delete(ruleset, "bypass_actors")
	if own := h.reading(h.token, path); bypass == nil || !reflect.DeepEqual(ruleset, own) {
		t.Errorf("made\n%v\nthe App reads\n%v", ruleset, own)
	}

	all := made
	put := func(body string) func() { return h.owner(http.MethodPut, path, body) }
	for _, step := range []struct {
		name string
		do   func()
		want string // the changes, "R19" for a withheld edit, "" for no delivery
	}{
		{"renamed", put(`{"name":"main line"}`), `{"name":{"from":"trunk"}}`},
		{"more branches", put(`{` + refs(`"~DEFAULT_BRANCH","refs/heads/rel/*"`, "") + `}`), `{"conditions":{"updated":[{"condition":{"ref_name":{"include":["~DEFAULT_BRANCH","refs/heads/rel/*"],"exclude":[]}},"changes":{"include":{"from":["~DEFAULT_BRANCH"]}}}]}}`},
		{"but one", put(`{` + refs(`"~DEFAULT_BRANCH","refs/heads/rel/*"`, `"refs/heads/rel/0"`) + `}`), `{"conditions":{"updated":[{"condition":{"ref_name":{"include":["~DEFAULT_BRANCH","refs/heads/rel/*"],"exclude":["refs/heads/rel/0"]}},"changes":{"exclude":{"from":[]}}}]}}`},
		{"disabled", put(`{"enforcement":"disabled"}`), `{"enforcement":{"from":"active"}}`},
		{"writers get past", put(`{"bypass_actors":[` + writers + `]}`), "R19"},
		{"put as it is", put(`{"enforcement":"disabled"}`), ""},
		{"told as it is", func() {
			h.f.tell(eventlog.By("owen", prdomain.RepositoryRulesetEdited{Repo: "acme/ledger", ID: numberOf(ruleset["id"]), Ruleset: prdomain.Ruleset{Name: "main line", Enforcement: prdomain.EnforcementDisabled, Include: []string{"~DEFAULT_BRANCH", "refs/heads/rel/*"}, Exclude: []string{"refs/heads/rel/0"}, Bypass: []prdomain.BypassActor{{Role: orgdomain.Write, Mode: prdomain.BypassAlways}}}}))
		}, "R19"},
		{"all at once", put(`{"name":"trunk","enforcement":"active",` + refs(`"~ALL"`, "") + `,"bypass_actors":[]}`), `{"name":{"from":"main line"},"enforcement":{"from":"disabled"},"conditions":{"updated":[{"condition":{"ref_name":{"include":["~ALL"],"exclude":[]}},"changes":{"include":{"from":["~DEFAULT_BRANCH","refs/heads/rel/*"]},"exclude":{"from":["refs/heads/rel/0"]}}}]}}`},
		{"two rules", put(`{"rules":[{"type":"deletion"},{"type":"creation"}]}`), `{"rules":{"added":[{"type":"deletion"},{"type":"creation"}]}}`},
		{"one for another", put(`{"rules":[{"type":"deletion"},{"type":"non_fast_forward"}]}`), `{"rules":{"added":[{"type":"non_fast_forward"}],"deleted":[{"type":"creation"}]}}`},
		{"signed commits too", put(`{"rules":[{"type":"deletion"},{"type":"non_fast_forward"},{"type":"required_signatures"}]}`), `{"rules":{"added":[{"type":"required_signatures"}]}}`},
	} {
		got := h.toldOf(step.do)
		all = append(all, h.checkEdit(step.name, step.want, got, func() map[string]any { return h.reading(admin, path) })...)
	}

	last := h.reading(admin, path)
	gone := h.toldOf(h.owner(http.MethodDelete, path, ""))
	if len(gone) != 1 || gone[0].Action != "deleted" || !reflect.DeepEqual(asObject(decodeBody(t, gone[0])[rulesetEvent]), last) {
		t.Errorf("removed: owed %+v, want %v as it was", gone, last)
	}
	all = append(all, gone...)
	for _, d := range all {
		body := decodeBody(t, d)
		if _, there := body["changes"]; there != (d.Action == "edited") || asObject(body["sender"])["login"] != world.Owner || asObject(body["repository"])["full_name"] != world.RepoLedger {
			t.Errorf("%s of %v by %v, changes %v", d.Action, body["repository"], body["sender"], body["changes"])
		}
	}

	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool { return !strings.HasPrefix(name, rulesetEvent+" ") })
	want := make([]string, 0, len(all))
	for _, d := range all {
		want = append(want, d.Event+" "+d.Action)
	}
	if !out.Settled || !slices.Equal(sent, want) {
		t.Errorf("the App got %q (settled %v), want %q", sent, out.Settled, want)
	}
}

// TestRulesetWebhookAudience: an App needs Administration: read on the
// repository, and to ask. One that writes a ruleset hears of its own, and one
// that can only read is told who gets past it.
func TestRulesetWebhookAudience(t *testing.T) {
	t.Parallel()
	h := rulesetHooks{newLedgerRules(t, world.ReviewerHookURL)}
	const none, read, write = `{"metadata":"read"}`, `{"metadata":"read","administration":"read"}`, `{"metadata":"read","administration":"write"}`
	const asks = `["repository_ruleset"]`
	h.f.listeners(
		listener{"guard", asks, "ledger", read, read},
		listener{"elsewhere", asks, "api", read, read},
		listener{"not-asking", `[]`, "ledger", read, read},
		listener{"unable", asks, "ledger", read, none},
		listener{"keeper", asks, "ledger", write, write},
	)

	h.f.tell(eventlog.By("twin", orgdomain.TokenIssued{Token: "keeper-token", Login: "keeper[bot]"}))
	got := h.toldOf(func() {
		const body = `{"name":"trunk","enforcement":"disabled","conditions":{"ref_name":{"include":["~ALL"],"exclude":[]}},"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"always"}]}`
		if r := h.f.do(http.MethodPost, ledgerRulesets, "keeper-token", body); r.status != http.StatusCreated {
			t.Fatalf("an App makes a ruleset: %d %s", r.status, r.body)
		}
	})
	if want := []string{"guard repository_ruleset created owed", "keeper repository_ruleset created owed"}; !slices.Equal(names(got), want) {
		t.Fatalf("a ruleset made: %q, want %q", names(got), want)
	}
	for _, d := range got {
		body := decodeBody(t, d)
		if by := asObject(body["sender"])["login"]; by != "keeper[bot]" {
			t.Errorf("sent by %v", by)
		}
		if past := list(asObject(body[rulesetEvent])["bypass_actors"]); len(past) != 1 {
			t.Errorf("who gets past: %v", past)
		}
	}

	h.f.refuses(eventlog.By("owen", orgdomain.AppRegistered{Slug: "hopeful", Name: "hopeful", Owner: "acme", URL: "https://acme.test/hopeful", Permissions: map[string]string{"metadata": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/hopeful", ContentType: orgdomain.HookJSON}, Events: []string{"repository_ruleset"}}), rulesetEvent)
}

// listener is an App with a webhook, what that asks to hear, the repository it is installed on,
// and what it may be granted and is, as JSON.
type listener struct{ slug, events, repo, may, granted string }

func (f *fixture) listeners(all ...listener) {
	f.t.Helper()
	for _, app := range all {
		f.tell(eventlog.By("owen", orgdomain.AppRegistered{
			Slug: app.slug, Name: app.slug, Owner: "acme", URL: "https://acme.test/" + app.slug, Permissions: twintest.JSON[map[string]string](f.t, app.may),
			Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + app.slug, ContentType: orgdomain.HookJSON}, Events: twintest.JSON[[]string](f.t, app.events),
		}))
		f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: app.slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{app.repo}, Permissions: twintest.JSON[map[string]string](f.t, app.granted)}))
	}
}
