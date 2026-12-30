package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// TestReleases: releases told to acme/api and read over GraphQL (card 360):
// one by its tag, a draft only for who can push, the latest, the list in
// each order, a release's assets, and each by its node ID.
func TestReleases(t *testing.T) { //nolint:funlen,gocognit // one repository's releases, read part by part
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("alice", prdomain.ReleaseCreated{Repo: "acme/api", TagName: "v1.0.0", Name: new("One"), Body: new("The first.")}),
		eventlog.By("bob", prdomain.ReleaseCreated{Repo: "acme/api", TagName: "v1.1.0", Name: new("Another"), Draft: true}),
		eventlog.By("alice", prdomain.ReleaseCreated{Repo: "acme/api", TagName: "v0.9.0", Prerelease: true}))
	const fields = `id databaseId tagName name description isDraft isPrerelease isLatest immutable createdAt publishedAt updatedAt url resourcePath
		author { login } repository { nameWithOwner } tag { name prefix } tagCommit { oid }`
	ask := func(login, selection string) map[string]any {
		t.Helper()
		r := f.ask(login, `{ repository(owner: "acme", name: "api") { `+selection+` } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("%s: %s", selection, r.Raw)
		}
		return obj(obj(r.Data)["repository"])
	}
	main := str(obj(obj(ask("dana", `ref(qualifiedName: "main") { target { oid } }`)["ref"])["target"])["oid"])
	one := obj(ask("dana", `release(tagName: "v1.0.0") { `+fields+` }`)["release"])
	for key, want := range map[string]any{
		"tagName": "v1.0.0", "name": "One", "description": "The first.", "isDraft": false, "isPrerelease": false, "isLatest": true, "immutable": false,
		"url": "https://github.com/acme/api/releases/tag/v1.0.0", "resourcePath": "/acme/api/releases/tag/v1.0.0",
	} {
		if one[key] != want {
			t.Errorf("%s: %v, want %v", key, one[key], want)
		}
	}
	if obj(one["author"])["login"] != "alice" || obj(one["repository"])["nameWithOwner"] != "acme/api" || obj(one["tag"])["name"] != "v1.0.0" ||
		obj(one["tagCommit"])["oid"] != main || one["publishedAt"] == nil || one["publishedAt"] == one["createdAt"] || !strings.HasPrefix(str(one["id"]), "RE_") {
		t.Errorf("the release: %v", one)
	}
	if latest := obj(ask("erin", `latestRelease { tagName }`)["latestRelease"]); latest["tagName"] != "v1.0.0" {
		t.Errorf("the latest: %v", latest)
	}
	// A draft is found by its tag_name by who can push, and by nobody else; it has no tag yet.
	if got := ask("dana", `release(tagName: "v1.1.0") { id }`)["release"]; got != nil {
		t.Errorf("a draft, to a reader: %v", got)
	}
	draft := obj(ask("bob", `release(tagName: "v1.1.0") { `+fields+` }`)["release"])
	if draft["isDraft"] != true || draft["publishedAt"] != nil || draft["tag"] != nil || draft["tagCommit"] != nil || draft["isLatest"] != false ||
		!strings.HasPrefix(str(draft["url"]), "https://github.com/acme/api/releases/tag/untagged-") {
		t.Errorf("the draft: %v", draft)
	}
	if got := ask("dana", `release(tagName: "nope") { id }`)["release"]; got != nil {
		t.Errorf("a release that isn't there: %v", got)
	}
	// The list: oldest first unless told, by name too, drafts for who can push.
	tags := func(login, args string) string {
		t.Helper()
		conn := obj(ask(login, `releases(`+args+`) { totalCount nodes { tagName } }`)["releases"])
		nodes := arr(conn["nodes"])
		out := make([]string, 0, len(nodes))
		for _, n := range nodes {
			out = append(out, str(obj(n)["tagName"]))
		}
		return fmt.Sprintf("%v of %v", strings.Join(out, " "), conn["totalCount"])
	}
	for _, c := range []struct{ login, args, want string }{
		{"dana", `first: 10`, "v1.0.0 v0.9.0 of 2"},
		{"bob", `first: 10`, "v1.0.0 v1.1.0 v0.9.0 of 3"},
		{"bob", `first: 10, orderBy: {field: CREATED_AT, direction: DESC}`, "v0.9.0 v1.1.0 v1.0.0 of 3"},
		{"bob", `last: 1`, "v0.9.0 of 3"},
		{"bob", `first: 2, orderBy: {field: NAME, direction: DESC}`, "v1.0.0 v1.1.0 of 3"},
	} {
		if got := tags(c.login, c.args); got != c.want {
			t.Errorf("releases(%s) as %s: %s, want %s", c.args, c.login, got, c.want)
		}
	}
	// Its assets, and each thing by its node ID.
	f.append(eventlog.By("bob", prdomain.ReleaseAssetUploaded{Repo: "acme/api", Release: int64(num(one["databaseId"])), Name: "notes.txt", Label: new("Notes"), ContentType: "text/plain", File: blob.NewRef([]byte("a"))}),
		eventlog.By("bob", prdomain.ReleaseAssetUploaded{Repo: "acme/api", Release: int64(num(one["databaseId"])), Name: "more.txt", ContentType: "text/plain", File: blob.NewRef([]byte("a"))}))
	const assetFields = `id name contentType size digest downloadCount downloadUrl createdAt updatedAt uploadedBy { login } release { tagName }`
	assets := obj(obj(ask("erin", `release(tagName: "v1.0.0") { releaseAssets(first: 5) { totalCount nodes { `+assetFields+` } } }`)["release"])["releaseAssets"])
	nodes := arr(assets["nodes"])
	if assets["totalCount"] != float64(2) || len(nodes) != 2 {
		t.Fatalf("the assets: %v", assets)
	}
	a := obj(nodes[0])
	for key, want := range map[string]any{
		"name": "notes.txt", "contentType": "text/plain", "size": float64(1), "downloadCount": float64(0),
		"digest":      "sha256:ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb",
		"downloadUrl": "http://example.com/acme/api/releases/download/v1.0.0/notes.txt",
	} {
		if a[key] != want {
			t.Errorf("an asset's %s: %v, want %v", key, a[key], want)
		}
	}
	if obj(a["uploadedBy"])["login"] != "bob" || obj(a["release"])["tagName"] != "v1.0.0" || !strings.HasPrefix(str(a["id"]), "RA_") {
		t.Errorf("the asset: %v", a)
	}
	named := obj(obj(ask("erin", `release(tagName: "v1.0.0") { releaseAssets(first: 5, name: "more.txt") { nodes { name } } }`)["release"])["releaseAssets"])
	if got := arr(named["nodes"]); len(got) != 1 || obj(got[0])["name"] != "more.txt" {
		t.Errorf("the asset of a name: %v", named)
	}
	node := func(login, id, selection string) any {
		t.Helper()
		return obj(f.ask(login, fmt.Sprintf(`{ node(id: %q) { %s } }`, id, selection)).Data)["node"]
	}
	if got := obj(node("erin", str(one["id"]), `... on Release { tagName }`)); got["tagName"] != "v1.0.0" {
		t.Errorf("a release by its node ID: %v", got)
	}
	if got := obj(node("erin", str(a["id"]), `... on ReleaseAsset { name release { tagName } }`)); got["name"] != "notes.txt" || obj(got["release"])["tagName"] != "v1.0.0" {
		t.Errorf("an asset by its node ID: %v", got)
	}
	if got := node("dana", str(draft["id"]), `... on Release { tagName }`); got != nil {
		t.Errorf("a draft by its node ID, to a reader: %v", got)
	}
	// A bot is no User: what GitHub answers for its release's author isn't known.
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "packer", Name: "Packer", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "packer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "write", "metadata": "read"}}),
		eventlog.By("packer[bot]", prdomain.ReleaseCreated{Repo: "acme/api", TagName: "v2.0.0"}))
	if r := f.ask("dana", `{ repository(owner: "acme", name: "api") { release(tagName: "v2.0.0") { tagName author { login } } } }`); !strings.Contains(r.Raw, "NOT_IMPLEMENTED") || !strings.Contains(r.Raw, "Release.author of a bot") {
		t.Errorf("a bot's release: %s", r.Raw)
	}
}
