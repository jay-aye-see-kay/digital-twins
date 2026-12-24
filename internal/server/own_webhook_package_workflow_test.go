package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgnpm"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ownPackageHooks is a repository's webhook and an organisation's, both told of
// packages by the event GitHub recommends, beside an App told of registry_package.
type ownPackageHooks struct {
	packageHooks
	receiver  *hookApp
	repo, org int64
}

func newOwnPackageHooks(t *testing.T, repoEvents string) ownPackageHooks {
	t.Helper()
	h := ownPackageHooks{packageHooks: newPackageHooks(t, newHookApp(t).srv.URL), receiver: newHookApp(t)}
	h.receiver.secret = "for packages"
	tell(t, h.f, ownerEvent("token_issued", fmt.Sprintf(`{"token":%q,"login":"owen","scopes":["admin:org_hook"]}`, orgHooksToken)))
	hook := func(hooks, token, events string) int64 {
		var made struct{ ID int64 }
		readerDecode(t, h.f.do(http.MethodPost, hooks, token, fmt.Sprintf(`{"name":"web","config":{"url":%q,"content_type":"json","secret":%q},"events":%s}`, h.receiver.srv.URL+hooks, h.receiver.secret, events)), http.StatusCreated, &made)
		return made.ID
	}
	h.repo = hook(ledgerHooks, world.Token(world.Owner), repoEvents)
	h.org = hook(acmeHooks, orgHooksToken, `["package"]`)
	deliver(t, h.f, "")
	h.receiver.received()
	return h
}

// owed is what a step owes about packages, by either event, as "whose event action
// state".
func (h ownPackageHooks) owed(step func()) (lines []string, all []deliveryJSON) {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	for _, d := range owedAfter(h.t, h.f, seq) {
		if d.Event != "package" && d.Event != "registry_package" {
			continue
		}
		who := map[int64]string{h.repo: "repo", h.org: "org"}[d.Hook.ID]
		if d.App != "" {
			who = d.App
		}
		lines, all = append(lines, strings.Join(strings.Fields(who+" "+d.Event+" "+d.Action+" "+d.State), " ")), append(all, d)
	}
	return lines, all
}

// takeOnly takes members out of an object that has them and another that doesn't.
func takeOnly(t *testing.T, name string, has, lacks map[string]any, members []string) {
	t.Helper()
	for _, member := range members {
		if has[member] == nil || lacks[member] != nil {
			t.Errorf("%s alone should have %s: %v, and the other's %v", name, member, has[member], lacks[member])
		}
		delete(has, member)
	}
}

// TestOwnWebhooksToldOfPackages is a team with a server and no App, whose webhooks
// subscribe to package: a repository's and an organisation's are each told of an
// image pushed with go-containerregistry and of an npm publish, with what
// registry_package tells an App of the same push. No App can subscribe to it.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#package
func TestOwnWebhooksToldOfPackages(t *testing.T) {
	t.Parallel()
	h := newOwnPackageHooks(t, `["package"]`)
	registry := httptest.NewServer(npm.New(h.f.twin, ""))
	t.Cleanup(registry.Close)
	want := []string{"reviewer registry_package published owed", "repo package published owed", "org package published owed"}
	image := ofLedger(t, "1")
	npmBody := pkgtest.NPMBody(npmPublish(t, abacus, "1.0.0",
		pkgnpm.Field{Key: "repository", Value: "github:acme/ledger"}, pkgnpm.Field{Key: "author", Value: "Alice"},
		pkgnpm.Field{Key: "bugs", Value: map[string]string{"url": "https://acme.test/bugs"}},
		pkgnpm.Field{Key: "contributors", Value: []map[string]string{{"name": "Alice"}}},
		pkgnpm.Field{Key: "maintainers", Value: []string{"alice"}}))
	for _, c := range []struct {
		name string
		push func()
		// inPackage and inRegistry are the members of npm_metadata in one alone: the schemas give
		// them other shapes (docs/packages.md, K34).
		inPackage, inRegistry []string
	}{
		{name: "an image", push: h.push(packager, ledgerImage+":1.0", image)},
		{
			name: "an npm version", push: h.toNPM(registry, http.MethodPut, "/@acme%2fabacus", npmBody, http.StatusCreated),
			inPackage: []string{"contributors"}, inRegistry: []string{"author", "maintainers", "repository"},
		},
	} {
		got, all := h.owed(c.push)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %q, want %q", c.name, got, want)
		}
		if out := deliver(t, h.f, ""); !out.Settled || !slices.Equal(h.receiver.received(), []string{"package published", "package published"}) {
			t.Errorf("%s: delivered %q", c.name, names(out.Delivered))
		}
		apps, repo, org := decodeBody(t, all[0]), decodeBody(t, all[1]), decodeBody(t, all[2])
		if !reflect.DeepEqual(repo, org) || all[1].GUID != all[2].GUID || all[0].GUID == all[1].GUID {
			t.Errorf("%s: the repository's %s\nand the organisation's %s", c.name, all[1].Body, all[2].Body)
		}
		told, registered := asObject(repo["package"]), asObject(apps["registry_package"])
		mine, theirs := asObject(asObject(told["package_version"])["npm_metadata"]), asObject(asObject(registered["package_version"])["npm_metadata"])
		takeOnly(t, c.name+": package", mine, theirs, c.inPackage)
		takeOnly(t, c.name+": registry_package", theirs, mine, c.inRegistry)
		if len(told) == 0 || !reflect.DeepEqual(told, registered) {
			t.Errorf("%s: package\n%v\nregistry_package\n%v", c.name, told, registered)
		}
		for _, member := range []string{"repository", "organization", "sender"} {
			if repo[member] == nil || !reflect.DeepEqual(repo[member], apps[member]) {
				t.Errorf("%s: %s %v, and an App's %v", c.name, member, repo[member], apps[member])
			}
		}
	}
	checkWebhookReplayStates(t, h.f)
}

// TestOwnWebhooksWithheldPackages: what registry_package can't tell an App by name,
// package can't tell an own webhook either, but for what only an App may not read.
func TestOwnWebhooksWithheldPackages(t *testing.T) {
	t.Parallel()
	h := newOwnPackageHooks(t, `["package"]`)
	image := ofLedger(t, "1")
	h.push(packager, ledgerImage+":1.0", image)()
	for _, c := range []struct {
		name string
		do   func()
		want []string
		says string
	}{
		{"the same again", h.pushAgain(ledgerImage, "1.0", image), []string{"reviewer registry_package withheld", "repo package withheld", "org package withheld"}, withheldAgain},
		{"another tag", h.push(packager, ledgerImage+":stable", image), []string{"reviewer registry_package withheld", "repo package withheld", "org package withheld"}, withheldTag},
		{"linked to nothing", h.push(packager, "acme/loose:1", labelled(t, nil)), []string{"reviewer registry_package published withheld", "org package published withheld"}, withheldAlone},
	} {
		got, all := h.owed(c.do)
		if !slices.Equal(got, c.want) || slices.ContainsFunc(all, func(d deliveryJSON) bool { return d.Reason != c.says }) {
			t.Errorf("%s: %q, want %q for %q", c.name, got, c.want, c.says)
		}
	}
	// What an App may not be able to read, the owner can (W90).
	tell(t, h.f, ownerEvent("package_inheritance_changed", `{"type":"container","package":"`+ledgerImage+`","inherits":false}`))
	tell(t, h.f, ownerEvent("package_access_granted", `{"type":"container","package":"`+ledgerImage+`","user":"alice","role":"write"}`))
	if got, _ := h.owed(h.push(packager, ledgerImage+":2", ofLedger(t, "2"))); !slices.Equal(got, []string{"reviewer registry_package published withheld", "repo package published owed", "org package published owed"}) {
		t.Errorf("not inheriting: %q", got)
	}
	if r := h.f.do(http.MethodPost, "/_twin/events", "", ownerEvent("app_webhook_changed", `{"app":"reviewer","events":["package"]}`)); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, `an App can't subscribe to the webhook event \"package\"`) {
		t.Errorf("an App subscribed: %d %s", r.status, r.body)
	}
	checkWebhookReplayStates(t, h.f)
}

// TestWebhookOfEveryEventToldOfPackagesTwice: a webhook subscribed to all events is
// one of both, as each is its own (documented).
func TestWebhookOfEveryEventToldOfPackagesTwice(t *testing.T) {
	t.Parallel()
	h := newOwnPackageHooks(t, `["*"]`)
	got, _ := h.owed(h.push(packager, ledgerImage+":1.0", ofLedger(t, "1")))
	if want := []string{"reviewer registry_package published owed", "repo registry_package published owed", "repo package published owed", "org package published owed"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
