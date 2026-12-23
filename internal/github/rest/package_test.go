package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The packages story (docs/base-world.md#packages) over REST. Every rule here is
// believed, from GitHub's description and docs (docs/packages.md#over-rest).

const (
	readsPackages = "token:%s-packages" // a user's classic token with read:packages
	appReads      = "token:packages-app-token"
	asContainers  = "?package_type=container"
	asNPM         = "?package_type=npm"
	npmKit        = "@frank/kit" // a user's own npm package
	needsToken    = "Requires authentication"
	needsScope    = "You need at least read:packages scope to %s."
)

// newPackages is the packages story, each user with a second token that has
// read:packages, and an App installed on acme with packages: read.
func newPackages(t *testing.T) *fixture {
	t.Helper()
	seed, err := world.StoryJSONL(world.StoryPackages)
	if err != nil {
		t.Fatal(err)
	}
	f := newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
	for _, v := range packageUsers() {
		f.event(v, orgdomain.TokenIssued{Token: v + "-packages", Login: v, Scopes: []string{"read:packages"}})
	}
	perms := map[string]string{"metadata": "read", "packages": "read"}
	f.event(world.Owner, orgdomain.AppRegistered{Slug: "puller", Name: "Puller", Owner: world.Org, Permissions: perms})
	installation := f.event(world.Owner, orgdomain.AppInstalled{App: "puller", Org: world.Org, Selection: orgdomain.SelectionAll, Permissions: perms})
	f.event(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "packages-app-token", Login: "puller" + orgdomain.BotSuffix, Installation: installation})
	return f
}

// event appends one, and returns its sequence number.
func (f *fixture) event(actor string, p eventlog.Payload) int64 {
	f.t.Helper()
	line, err := json.Marshal(map[string]any{"actor": actor, "type": p.EventType(), "payload": p})
	if err != nil {
		f.t.Fatal(err)
	}
	events, _, err := f.tw.Append(strings.NewReader(string(line)))
	if err != nil {
		f.t.Fatal(err)
	}
	return events[0].Seq
}

// packageUsers are the base world's viewers who are users.
func packageUsers() []string {
	var out []string
	for _, v := range world.Viewers() {
		if v.Login != "" && v.Login != world.AppBot {
			out = append(out, v.Login)
		}
	}
	return out
}

func withScope(login string) string { return fmt.Sprintf(readsPackages, login) }

// aVersion is the newest version of a package, read by somebody who can.
func (f *fixture) aVersion(reader, base string) string {
	f.t.Helper()
	r := f.get(withScope(reader), base+"/versions?per_page=1")
	wantStatus(f.t, r, http.StatusOK, "")
	return fmt.Sprintf("%.0f", r.list(f.t)[0]["id"])
}

// sharePackages gives the packages story one of each way to read a package, of
// both types.
func (f *fixture) sharePackages() {
	f.t.Helper()
	// dave, whom acme/billing has as an outside collaborator, is one of the
	// depot too; engineering (owen, alice, bob, and mia through platform) and dana
	// are given a package each.
	f.event(world.Owner, orgdomain.CollaboratorAdded{Repo: world.RepoDepot, User: world.Dave, Permission: orgdomain.Read})
	f.event(world.Owner, pkgdomain.PackageAccessGranted{Kind: pkgdomain.Container, Package: world.PackageSigner, Team: "engineering", Role: pkgdomain.RoleRead})
	f.event(world.Frank, pkgdomain.PackageAccessGranted{Kind: pkgdomain.Container, Package: world.PackageShell, User: world.Erin, Role: pkgdomain.RoleRead})
	f.event(world.Frank, pkgtest.NPM(npmKit, "1.0.0", "", "kit"))
	f.event(world.Frank, pkgdomain.PackageAccessGranted{Kind: pkgdomain.NPM, Package: npmKit, User: world.Erin, Role: pkgdomain.RoleRead})
	f.event(world.Owner, pkgtest.NPM("@acme/house", "1.0.0", "", "house"))
	f.event(world.Owner, pkgdomain.PackageVisibilityChanged{Kind: pkgdomain.NPM, Package: "@acme/house", Visibility: pkgdomain.Internal})
}

// TestWhoReadsPackages: every user of the base world, over each owner's form of
// the operations. The four agree, and a package somebody can't read answers byte
// for byte as one that isn't there.
func TestWhoReadsPackages(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	f.sharePackages()
	const everyone = "owen alice bob dana mia tom carol dave erin frank"
	for _, c := range []struct{ base, name, owner, read string }{ // name is container's, or has its type
		{"/orgs/acme/packages", "depot%2Fserver", world.Owner, "owen alice bob dana mia tom dave"},
		{"/orgs/acme/packages", "signer", world.Owner, "owen alice bob dana mia"},
		{"/orgs/acme/packages", "cli", world.Owner, everyone},
		{"/orgs/acme/packages", "handbook", world.Owner, "owen alice bob dana mia tom"},
		{"/users/frank/packages", "shell", world.Frank, "erin frank"},
		{"/user/packages", "shell", world.Frank, "frank"},
		{"/orgs/acme/packages", "npm/pallet", world.Owner, "owen alice bob dana mia tom dave"},
		{"/orgs/acme/packages", "npm/label", world.Owner, everyone},
		{"/orgs/acme/packages", "npm/house", world.Owner, "owen alice bob dana mia tom"},
		{"/users/frank/packages", "npm/kit", world.Frank, "erin frank"},
		{"/user/packages", "npm/kit", world.Frank, "frank"},
	} {
		list := asContainers
		if name, npm := strings.CutPrefix(c.name, "npm/"); npm {
			c.name, list = name, asNPM
		}
		internal := c.name == "handbook" || c.name == "house"
		base := c.base + "/" + strings.TrimPrefix(list, "?package_type=") + "/" + c.name
		version := f.aVersion(c.owner, base)
		for _, v := range packageUsers() {
			reads := slices.Contains(strings.Fields(c.read), v)
			for _, path := range []string{base, base + "/versions", base + "/versions/" + version} {
				r := f.get(withScope(v), path)
				switch {
				case reads && internal && path == base: // K2
					wantStatus(t, r, http.StatusNotImplemented, "")
				case reads:
					wantStatus(t, r, http.StatusOK, "")
				default:
					wantStatus(t, r, http.StatusNotFound, msgNotFound)
					if gone := f.get(withScope(v), strings.Replace(path, c.name, "nothing", 1)); gone.Raw != r.Raw || gone.Status != r.Status {
						t.Errorf("%s: %s is hidden as %s, and what isn't there is %s", v, path, r.Raw, gone.Raw)
					}
				}
			}
			// A list names it to the same people. An internal one refuses the
			// whole list (K2), so that is asked for on its own.
			visibility := "private"
			switch {
			case c.name == "cli", c.name == "label":
				visibility = wordPublic
			case internal:
				visibility = "internal"
			}
			r := f.get(withScope(v), c.base+list+"&visibility="+visibility)
			if reads && internal {
				wantStatus(t, r, http.StatusNotImplemented, "")
				continue
			}
			wantStatus(t, r, http.StatusOK, "")
			name := strings.ReplaceAll(c.name, "%2F", "/")
			if lists := slices.Contains(namesOf(t, r.list(t)), name); lists != reads {
				t.Errorf("%s: %s lists %v, and reads %s: %t", v, c.base, namesOf(t, r.list(t)), name, reads)
			}
		}
	}
}

// packageReads are the twelve operations, on packages of the story and on ones
// that nobody has, and what a token without the scope is told it needs it for.
func packageReads() map[string]string {
	out := map[string]string{}
	for _, base := range []string{"/orgs/acme/packages", "/users/frank/packages", "/user/packages", "/orgs/nobody/packages", "/users/nobody/packages"} {
		out[base+asContainers] = "list packages"
		for _, name := range []string{"/container/cli", "/container/shell", "/npm/web"} {
			for _, rest := range []string{"", "/versions", "/versions/1"} {
				out[base+name+rest] = "get a package"
			}
		}
	}
	return out
}

// TestCredentialsForPackages: what a credential can't do it is told before
// anything about the owner or the package, a public one too, in both versions.
func TestCredentialsForPackages(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	f.event(world.Bob, orgdomain.TokenIssued{Token: "bob-writes", Login: world.Bob, Scopes: []string{"write:packages"}})
	f.event(world.Bob, orgdomain.TokenIssued{Token: "bob-deletes", Login: world.Bob, Scopes: []string{"delete:packages"}})
	for path, does := range packageReads() {
		for _, version := range []string{"2022-11-28", "2026-03-10"} {
			ask := func(as string) reply { return f.get(as, path, versionHeader, version) }
			wantStatus(t, ask(""), http.StatusUnauthorized, needsToken)
			for _, v := range packageUsers() { // the base world's tokens have no packages scope
				r := ask(v)
				wantStatus(t, r, http.StatusForbidden, fmt.Sprintf(needsScope, does))
				if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != "read:packages" {
					t.Errorf("%s accepts %q", path, got)
				}
			}
			wantStatus(t, ask("token:bob-deletes"), http.StatusForbidden, fmt.Sprintf(needsScope, does))
			for _, app := range []string{appReads, world.AppBot} {
				wantStatus(t, ask(app), http.StatusForbidden, msgIntegration)
			}
			if r := ask("token:bob-writes"); r.Status == http.StatusForbidden || r.Status == http.StatusUnauthorized {
				t.Errorf("%s with write:packages, which includes read: %d %s", path, r.Status, r.Raw)
			}
		}
	}
}

// TestPackageBodies pins the two representations whole, over the organisation's
// form and the user's, in both versions. dana reads the server through its
// repository; the public package's has no repository to show.
func TestPackageBodies(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		get := func(as, path string) map[string]any {
			r := f.get(withScope(as), path, versionHeader, version)
			wantStatus(t, r, http.StatusOK, "")
			if got := r.Header.Get(omittedHeader); got != "" {
				t.Errorf("%s omits %q", path, got)
			}
			return r.object(t)
		}
		server := get(world.Dana, "/orgs/acme/packages/container/depot%2Fserver")
		repository := sub(t, server, "repository")
		if len(repository) != 46 || repository["full_name"] != world.RepoDepot || repository["private"] != true || repository["permissions"] != nil {
			t.Errorf("repository: %d fields, %v", len(repository), repository)
		}
		if owner := sub(t, server, "owner"); owner["login"] != world.Org || owner["type"] != "Organization" {
			t.Errorf("owner: %v", owner)
		}
		wantFields(t, server, `created_at html_url id name owner package_type repository updated_at url version_count visibility`, map[string]any{
			"name": "depot/server", "package_type": "container", "visibility": "private", "version_count": 3.0,
			"url":        "http://twin.test/orgs/acme/packages/container/depot%2Fserver",
			"html_url":   "https://github.com/orgs/acme/packages/container/package/depot%2Fserver",
			"created_at": "2025-12-15T10:00:03Z", "updated_at": "2025-12-16T10:00:08Z",
		})
		id := f.aVersion(world.Dana, "/orgs/acme/packages/container/depot%2Fserver")
		latest := get(world.Dana, "/orgs/acme/packages/container/depot%2Fserver/versions/"+id)
		wantFields(t, latest, `created_at description html_url id license metadata name package_html_url updated_at url`, map[string]any{
			"name":             "sha256:9d7fb5bc03dff2a4c000a2beea16b0c946617f70868390ed0868946470560182",
			"url":              "http://twin.test/orgs/acme/packages/container/depot%2Fserver/versions/" + id,
			"package_html_url": "https://github.com/orgs/acme/packages/container/package/depot%2Fserver",
			"html_url":         "https://github.com/orgs/acme/packages/container/depot%2Fserver/" + id,
			"description":      "The depot's server", "license": "MIT",
			"created_at": "2025-12-16T10:00:06Z", "updated_at": "2025-12-16T10:00:08Z",
		})
		if got, want := fmt.Sprint(latest["metadata"]), "map[container:map[tags:[1.1 latest nightly]] package_type:container]"; got != want {
			t.Errorf("metadata %s, want %s", got, want)
		}

		// The caller's own gives a user's URLs, and a version with no labels has
		// no description or licence.
		shell := get(world.Frank, "/user/packages/container/shell")
		wantFields(t, shell, `created_at html_url id name owner package_type updated_at url version_count visibility`, map[string]any{
			"url": "http://twin.test/users/frank/packages/container/shell", "html_url": "https://github.com/users/frank/packages/container/package/shell",
		})
		if same := get(world.Frank, "/users/frank/packages/container/shell"); fmt.Sprint(same) != fmt.Sprint(shell) {
			t.Errorf("a user's: %v, their own: %v", same, shell)
		}
		own := "/user/packages/container/shell/versions/" + f.aVersion(world.Frank, "/user/packages/container/shell")
		wantFields(t, get(world.Frank, own), `created_at html_url id metadata name package_html_url updated_at url`, map[string]any{
			"url": "http://twin.test" + strings.Replace(own, "/user/", "/users/frank/", 1),
		})
	}
}

// TestNPMPackageBodies pins the same two for npm, whose version is named by its
// number, and says its type alone of itself: no dist-tag, as in the
// description's examples.
func TestNPMPackageBodies(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	f.event(world.Frank, pkgtest.NPM(npmKit, "1.0.0", "", "kit"))
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		get := func(as, path string) map[string]any {
			r := f.get(withScope(as), path, versionHeader, version)
			wantStatus(t, r, http.StatusOK, "")
			if got := r.Header.Get(omittedHeader); got != "" {
				t.Errorf("%s omits %q", path, got)
			}
			return r.object(t)
		}
		const pallet = "/orgs/acme/packages/npm/pallet"
		p := get(world.Dana, pallet)
		wantFields(t, p, `created_at html_url id name owner package_type repository updated_at url version_count visibility`, map[string]any{
			"name": "pallet", "package_type": "npm", "visibility": "private", "version_count": 1.0,
			"url": "http://twin.test" + pallet, "html_url": "https://github.com/orgs/acme/packages/npm/package/pallet",
		})
		if got := sub(t, p, "repository")["full_name"]; got != world.RepoDepot {
			t.Errorf("it is linked to %v", got)
		}
		id := f.aVersion(world.Dana, pallet)
		v := get(world.Dana, pallet+"/versions/"+id)
		wantFields(t, v, `created_at description html_url id license metadata name package_html_url updated_at url`, map[string]any{
			"name": "0.1.0", "description": "Stacks of labels", "license": "MIT",
			"url":              "http://twin.test" + pallet + "/versions/" + id,
			"package_html_url": "https://github.com/orgs/acme/packages/npm/package/pallet",
			"html_url":         "https://github.com/orgs/acme/packages/npm/pallet/" + id,
			"created_at":       p["created_at"], "updated_at": p["updated_at"],
		})
		if got := fmt.Sprint(v["metadata"]); got != "map[package_type:npm]" {
			t.Errorf("metadata %s", got)
		}
		own := "/user/packages/npm/kit/versions/" + f.aVersion(world.Frank, "/user/packages/npm/kit")
		wantFields(t, get(world.Frank, own), `created_at html_url id metadata name package_html_url updated_at url`, map[string]any{
			"url": "http://twin.test" + strings.Replace(own, "/user/", "/users/frank/", 1),
		})
	}
}

// wantFields checks an object's keys, all of them, and the values given.
func wantFields(t *testing.T, o map[string]any, keys string, values map[string]any) {
	t.Helper()
	got := make([]string, 0, len(o))
	for k := range o {
		got = append(got, k)
	}
	slices.Sort(got)
	if strings.Join(got, " ") != keys {
		t.Errorf("fields %v, want %s", got, keys)
	}
	for k, want := range values {
		if o[k] != want {
			t.Errorf("%s: %v, want %v", k, o[k], want)
		}
	}
}

// TestPackageOfAHiddenRepository: a public package's repository isn't shown to
// somebody who can't read that (believed).
func TestPackageOfAHiddenRepository(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	f.event(world.Owner, pkgdomain.PackageVisibilityChanged{Kind: pkgdomain.Container, Package: world.PackageServer, Visibility: pkgdomain.Public})
	for v, shown := range map[string]bool{world.Dana: true, world.Erin: false} {
		r := f.get(withScope(v), "/orgs/acme/packages/container/depot%2Fserver")
		wantStatus(t, r, http.StatusOK, "")
		if _, ok := r.object(t)["repository"]; ok != shown {
			t.Errorf("%s sees the repository: %t, want %t", v, ok, shown)
		}
	}
}

// TestPackagePages walks each owner's lists by their Link headers, whose URLs
// have the owner's ID.
func TestPackagePages(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	for _, c := range []struct{ as, path, link, want string }{
		{world.Owner, "/orgs/acme/packages" + asContainers + "&visibility=private&per_page=1", "/organizations/%d/packages?", "depot/server signer"},
		{world.Owner, "/orgs/acme/packages/container/cli/versions?per_page=1", "/organizations/%d/packages/container/cli/versions?", "[1.0 latest] [] []"},
		{world.Dana, "/orgs/acme/packages/container/depot%2Fserver/versions?per_page=2", "/organizations/%d/packages/container/depot%%2Fserver/versions?", "[1.1 latest nightly] [] [1.0]"},
		{world.Owner, "/orgs/acme/packages" + asNPM + "&per_page=1", "/organizations/%d/packages?", "label pallet"},
		{world.Erin, "/orgs/acme/packages/npm/label/versions?per_page=1", "/organizations/%d/packages/npm/label/versions?", "2.0.0-beta.1 1.1.0 1.0.0"},
	} {
		org := f.get(world.Owner, "/orgs/acme").object(t)["id"]
		link := "http://twin.test" + strings.Replace(c.link, "%d", fmt.Sprintf("%.0f", org), 1)
		link = strings.ReplaceAll(link, "%%", "%")
		if got := f.walk(c.as, c.path, link); got != c.want {
			t.Errorf("%s: %s, want %s", c.path, got, c.want)
		}
	}
	// A page past the end is empty, and one list has a last page of its own.
	r := f.get(withScope(world.Owner), "/orgs/acme/packages/container/cli/versions?page=9")
	wantStatus(t, r, http.StatusOK, "")
	if len(r.list(t)) != 0 || !strings.Contains(r.Header.Get("Link"), `rel="prev"`) {
		t.Errorf("page 9: %s, Link %s", r.Raw, r.Header.Get("Link"))
	}
}

// walk follows rel="next" from a path, checking that each starts as given, and
// says what each item is: a package's name, a container version's tags or an npm
// version's name.
func (f *fixture) walk(as, path, start string) string {
	f.t.Helper()
	var out []string
	for path != "" {
		r := f.get(withScope(as), path)
		wantStatus(f.t, r, http.StatusOK, "")
		for _, item := range r.list(f.t) {
			if m, ok := item["metadata"].(map[string]any); ok && m["container"] != nil {
				out = append(out, fmt.Sprint(m["container"].(map[string]any)["tags"])) //nolint:forcetypeassert // a wrong shape fails the test
				continue
			}
			out = append(out, str(f.t, item, "name"))
		}
		path = ""
		for l := range strings.SplitSeq(r.Header.Get("Link"), ", ") {
			target, rel, _ := strings.Cut(l, "; ")
			if target = strings.Trim(target, "<>"); target != "" && !strings.HasPrefix(target, start) {
				f.t.Errorf("Link %s, want it to start %s", target, start)
			}
			if rel == `rel="next"` {
				path = strings.TrimPrefix(target, "http://twin.test")
			}
		}
	}
	return strings.Join(out, " ")
}

// TestUserPackagePages: a user's versions page as an organisation's, though the
// description gives that operation no parameters (K28), and so do the caller's.
func TestUserPackagePages(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	f.copyImage(world.PackageCLI, "frank/tool", world.Frank)
	id := fmt.Sprintf("%.0f", f.get(world.Owner, "/users/frank").object(t)["id"])
	for path, link := range map[string]string{"/users/frank/packages": "/user/" + id + "/packages", "/user/packages": "/user/packages"} {
		if got := f.walk(world.Frank, path+"/container/tool/versions?per_page=1", "http://twin.test"+link+"/container/tool/versions?"); got != "[1.0 latest] [] []" {
			t.Errorf("%s: %s", path, got)
		}
		if got := f.walk(world.Frank, path+asContainers+"&per_page=1", "http://twin.test"+link+"?"); got != "shell tool" {
			t.Errorf("%s: %s", path, got)
		}
		r := f.get(withScope(world.Frank), path+"/container/tool/versions?state=deleted")
		wantStatus(t, r, http.StatusOK, "")
		if r.Raw != "[]" {
			t.Errorf("%s, deleted: %s", path, r.Raw)
		}
	}
}

// copyImage pushes every manifest of a package again, as another's.
func (f *fixture) copyImage(from, to, by string) {
	f.t.Helper()
	for _, ev := range f.tw.EventsAfter(0) {
		if p, ok := ev.Payload.(pkgdomain.ContainerManifestPushed); ok && p.Package == from {
			p.Package = to
			f.event(by, p)
		}
	}
}

// TestPackageQueries: the filters, and what each operation refuses.
func TestPackageQueries(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	f := newPackages(t)
	list := "/orgs/acme/packages" + asContainers
	cli := "/orgs/acme/packages/container/cli"
	for _, c := range []struct {
		as, path string
		status   int
		want     string // the names, or part of the message
	}{
		{world.Erin, list, http.StatusOK, "cli"},
		{world.Owner, list + "&visibility=public", http.StatusOK, "cli"},
		{world.Owner, list + "&visibility=private", http.StatusOK, "depot/server signer"},
		{world.Erin, list + "&visibility=internal", http.StatusOK, ""},
		{world.Owner, "/orgs/acme/packages" + asNPM, http.StatusOK, "label pallet"},
		{world.Erin, "/orgs/acme/packages" + asNPM, http.StatusOK, "label"},
		{world.Owner, "/orgs/acme/packages" + asNPM + "&visibility=private", http.StatusOK, "pallet"},
		{world.Frank, "/user/packages" + asNPM, http.StatusOK, ""},
		// Each type has its own names, and npm's is without its scope.
		{world.Owner, "/orgs/acme/packages/container/label", http.StatusNotFound, msgNotFound},
		{world.Owner, "/orgs/acme/packages/npm/cli", http.StatusNotFound, msgNotFound},
		{world.Owner, "/orgs/acme/packages/npm/@acme%2Flabel", http.StatusNotFound, msgNotFound},
		{world.Alice, "/user/packages" + asContainers, http.StatusOK, ""},
		{world.Alice, "/users/frank/packages" + asContainers, http.StatusOK, ""},
		// The first 10,000 results, and no further; not of versions.
		{world.Erin, list + "&per_page=100&page=100", http.StatusOK, ""},
		{world.Erin, list + "&per_page=100&page=101", http.StatusBadRequest, msgPackagePage},
		{world.Erin, list + "&page=334", http.StatusBadRequest, msgPackagePage},
		{world.Erin, "/users/frank/packages" + asContainers + "&page=334", http.StatusBadRequest, msgPackagePage},
		{world.Erin, "/user/packages" + asContainers + "&page=334", http.StatusBadRequest, msgPackagePage},
		{world.Erin, cli + "/versions?page=334", http.StatusOK, ""},
		// An owner of the other kind, or none, has no such list.
		{world.Owner, "/orgs/frank/packages" + asContainers, http.StatusNotFound, msgNotFound},
		{world.Owner, "/users/acme/packages" + asContainers, http.StatusNotFound, msgNotFound},
		{world.Owner, "/orgs/nobody/packages" + asContainers, http.StatusNotFound, msgNotFound},
		{world.Owner, "/users/nobody/packages" + asContainers, http.StatusNotFound, msgNotFound},
		{world.Owner, "/users/acme/packages/container/cli", http.StatusNotFound, msgNotFound},
		{world.Owner, cli + "/versions/1", http.StatusNotFound, msgNotFound},
		{world.Owner, cli + "/versions/latest", http.StatusNotFound, msgNotFound},
		{world.Owner, "/orgs/acme/packages/image/cli", http.StatusNotFound, msgNotFound},
		// The twin's own refusals.
		{world.Owner, list, http.StatusNotImplemented, "K2"},
		{world.Owner, "/orgs/acme/packages", http.StatusNotImplemented, "without its package_type"},
		{world.Owner, "/orgs/acme/packages?package_type=rubygems", http.StatusNotImplemented, `packages of type "rubygems"`},
		{world.Owner, "/orgs/acme/packages?package_type=image", http.StatusNotImplemented, `packages of type "image"`},
		{world.Owner, "/orgs/acme/packages/maven/cli", http.StatusNotImplemented, `packages of type "maven"`},
		{world.Owner, list + "&visibility=secret", http.StatusNotImplemented, `visibility "secret"`},
		{world.Owner, cli + "/versions?state=gone", http.StatusNotImplemented, `state "gone"`},
	} {
		r := f.get(withScope(c.as), c.path)
		wantStatus(t, r, c.status, "")
		if c.status != http.StatusOK {
			if got := str(t, r.object(t), "message"); !strings.Contains(got, c.want) {
				t.Errorf("%s: %q, want %q", c.path, got, c.want)
			}
			continue
		}
		if got := listed(t, r); got != c.want {
			t.Errorf("%s as %s: %q, want %q", c.path, c.as, got, c.want)
		}
	}
	// Active versions are the default, and none is deleted.
	all := f.get(withScope(world.Erin), cli+"/versions")
	if active := f.get(withScope(world.Erin), cli+"/versions?state=active"); active.Raw != all.Raw || len(all.list(t)) != 3 {
		t.Errorf("active: %s, all: %s", active.Raw, all.Raw)
	}
	if deleted := f.get(withScope(world.Owner), cli+"/versions?state=deleted"); deleted.Raw != "[]" || deleted.Header.Get("Link") != "" {
		t.Errorf("deleted: %s", deleted.Raw)
	}
	// Whether somebody who can't restore them may see them isn't documented.
	wantDeclined(t, f.get(withScope(world.Erin), cli+"/versions?state=deleted"), "K33")
	// What is hidden is so in every state.
	wantStatus(t, f.get(withScope(world.Erin), "/orgs/acme/packages/container/signer/versions?state=deleted"), http.StatusNotFound, msgNotFound)
}

func listed(t *testing.T, r reply) string {
	t.Helper()
	return strings.Join(namesOf(t, r.list(t)), " ")
}
