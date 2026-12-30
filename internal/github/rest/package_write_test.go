package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	kindContainer = pkgdomain.Container
	npmVault      = "@acme/vault" // linked to nothing
)

// kindOf is the type of the package with an event's name for it.
func kindOf(name string) pkgdomain.Kind {
	if strings.HasPrefix(name, "@") {
		return pkgdomain.NPM
	}
	return kindContainer
}

// wantDeclined is the twin's own refusal, naming its open question.
func wantDeclined(t *testing.T, r reply, question string) {
	t.Helper()
	wantStatus(t, r, http.StatusNotImplemented, "")
	if got := str(t, r.object(t), "message"); !strings.HasPrefix(got, "not implemented: ") || !strings.Contains(got, question) {
		t.Errorf("%q, want it to name %s", got, question)
	}
}

// newDeleters is the packages story with a token for each user that has every
// packages scope: withAll(login).
func newDeleters(t *testing.T) *fixture {
	t.Helper()
	f := newPackages(t)
	for _, v := range packageUsers() {
		f.event(v, orgdomain.TokenIssued{Token: v + "-all", Login: v, Scopes: []string{"write:packages", "delete:packages"}})
	}
	return f
}

func withAll(login string) string { return "token:" + login + "-all" }

// administerPackages gives a package of each owner, of both types, an
// administrator who isn't its owner, one who writes it and, of acme's, dana, who
// reads it.
func (f *fixture) administerPackages() {
	f.t.Helper()
	f.event(world.Owner, pkgtest.NPM(npmVault, "1.0.0", "", "vault"))
	f.event(world.Frank, pkgtest.NPM(npmKit, "1.0.0", "", "kit"))
	grant := func(by, name, to string, role pkgdomain.Role) {
		f.event(by, pkgdomain.PackageAccessGranted{Kind: kindOf(name), Package: name, User: to, Role: role})
	}
	grant(world.Owner, npmVault, world.Alice, pkgdomain.RoleAdmin)
	grant(world.Owner, npmVault, world.Bob, pkgdomain.RoleWrite)
	grant(world.Owner, npmVault, world.Dana, pkgdomain.RoleRead)
	grant(world.Frank, npmKit, world.Erin, pkgdomain.RoleAdmin)
	grant(world.Frank, npmKit, world.Carol, pkgdomain.RoleWrite)
	grant(world.Owner, world.PackageSigner, world.Alice, pkgdomain.RoleAdmin) // no owner of acme (K23); dana reads it
	grant(world.Owner, world.PackageSigner, world.Bob, pkgdomain.RoleWrite)
	grant(world.Frank, world.PackageShell, world.Erin, pkgdomain.RoleAdmin)
	grant(world.Frank, world.PackageShell, world.Carol, pkgdomain.RoleWrite)
}

// TestWhoDeletesPackages: an administrator of the package, by each owner's form
// of the four operations. Somebody who only reads or writes it is told so, and
// for anybody else it isn't there.
func TestWhoDeletesPackages(t *testing.T) {
	t.Parallel()
	f := newDeleters(t)
	f.administerPackages()
	for _, c := range []struct{ base, full, admins, readers string }{
		{"/orgs/acme/packages/container/signer", world.PackageSigner, "owen alice", "bob dana"},
		{"/users/frank/packages/container/shell", world.PackageShell, "frank erin", "carol"},
		{"/user/packages/container/shell", world.PackageShell, "frank", ""},
		{"/orgs/acme/packages/npm/vault", npmVault, "owen alice", "bob dana"},
		{"/users/frank/packages/npm/kit", npmKit, "frank erin", "carol"},
		{"/user/packages/npm/kit", npmKit, "frank", ""},
	} {
		kind := kindOf(c.full)
		owner, _, _ := strings.Cut(c.admins, " ")
		version := c.base + "/versions/" + f.aVersion(owner, c.base)
		for _, v := range packageUsers() {
			admin, reads := slices.Contains(strings.Fields(c.admins), v), slices.Contains(strings.Fields(c.readers), v)
			send := func(method, path string) reply { return f.send(method, withAll(v), path, "") }
			// The only version, and one that isn't deleted, the twin declines for
			// who may ask.
			for _, r := range []reply{send(http.MethodDelete, version), send(http.MethodPost, version+"/restore")} {
				switch {
				case admin:
					wantDeclined(t, r, "(K")
				case reads:
					wantStatus(t, r, http.StatusForbidden, msgPackageAdmin)
				default:
					wantStatus(t, r, http.StatusNotFound, msgNotFound)
				}
			}
			if !admin {
				status := http.StatusNotFound
				if reads {
					status = http.StatusForbidden
				}
				twintest.WantNothingAppended(t, f.tw, func() { wantStatus(t, send(http.MethodDelete, c.base), status, "") })
				// Deleted, it is there for nobody but who may restore it.
				f.event(owner, pkgdomain.PackageDeleted{Kind: kind, Package: c.full})
				wantStatus(t, send(http.MethodPost, c.base+"/restore"), http.StatusNotFound, msgNotFound)
				f.event(owner, pkgdomain.PackageRestored{Kind: kind, Package: c.full})
				continue
			}
			for _, step := range []struct {
				method, path string
				want         twintest.Want
			}{
				{http.MethodDelete, c.base, twintest.Want{Actor: v, Payload: pkgdomain.PackageDeleted{Kind: kind, Package: c.full}}},
				{http.MethodPost, c.base + "/restore", twintest.Want{Actor: v, Payload: pkgdomain.PackageRestored{Kind: kind, Package: c.full}}},
			} {
				var r reply
				twintest.WantAppended(t, f.tw, func() { r = send(step.method, step.path) }, step.want)
				if r.Status != http.StatusNoContent || r.Raw != "" {
					t.Errorf("%s: %s %s: %d %s", v, step.method, step.path, r.Status, r.Raw)
				}
				after := map[string]int{http.MethodDelete: http.StatusNotFound, http.MethodPost: http.StatusOK}[step.method]
				wantStatus(t, f.get(withScope(owner), c.base), after, "")
				wantStatus(t, f.get(withScope(owner), version), after, "")
			}
		}
	}
}

// TestCredentialsForDeletes: what a credential lacks it is told before anything
// about the package, one that isn't there too, in both versions.
func TestCredentialsForDeletes(t *testing.T) {
	t.Parallel()
	f := newPackages(t)
	scopes := map[string][]string{"none": {}, "repo": {"repo"}, "read": {"read:packages"}, "write": {"write:packages"}, "delete": {"delete:packages"}, "both": {"read:packages", "delete:packages"}}
	for name, s := range scopes {
		f.event(world.Owner, orgdomain.TokenIssued{Token: "owen-" + name, Login: world.Owner, Scopes: s})
	}
	for _, op := range packageWrites() {
		for _, version := range []string{"2022-11-28", "2026-03-10"} {
			send := func(as string) reply { return f.send(op.method, as, op.path, "", versionHeader, version) }
			wantStatus(t, send(""), http.StatusUnauthorized, needsToken)
			wantStatus(t, send(appReads), http.StatusForbidden, msgIntegration)
			for name := range scopes {
				r := send("token:owen-" + name)
				if name == op.may {
					if r.Status != http.StatusNotFound && r.Status != http.StatusNotImplemented {
						t.Errorf("%s %s with %s: %d %s", op.method, op.path, name, r.Status, r.Raw)
					}
					continue
				}
				wantStatus(t, r, http.StatusForbidden, op.message)
				if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != op.accepts {
					t.Errorf("%s %s accepts %q", op.method, op.path, got)
				}
			}
		}
	}
}

// packageWrite is a delete or a restore: what a token that may not is told, the
// scopes that let one, and the name of the token above that has them.
type packageWrite struct{ method, path, message, accepts, may string }

// packageWrites are the twelve operations, on packages that nobody has.
func packageWrites() []packageWrite {
	out := make([]packageWrite, 0, 24)
	for _, base := range []string{"/orgs/acme/packages", "/users/frank/packages", "/user/packages", "/orgs/nobody/packages"} {
		for _, path := range []string{"/container/nothing", "/container/nothing/versions/1", "/npm/web"} {
			out = append(out,
				packageWrite{http.MethodDelete, base + path, msgDeletePackage, "delete:packages, read:packages", "both"},
				packageWrite{http.MethodPost, base + path + "/restore", msgRestorePackage, "read:packages, write:packages", "write"})
		}
	}
	return out
}

// TestDeletedVersions: what each read says of a deleted version, and what isn't
// settled, by the question's number.
func TestDeletedVersions(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	f := newDeleters(t)
	const cli = "/orgs/acme/packages/container/cli"
	send := func(method, path string) reply {
		t.Helper()
		return f.send(method, withAll(world.Owner), path, "")
	}
	done := func(method, path string) {
		t.Helper()
		wantStatus(t, send(method, path), http.StatusNoContent, "")
	}
	listed := func(path string) []map[string]any {
		t.Helper()
		r := f.get(withScope(world.Owner), path)
		wantStatus(t, r, http.StatusOK, "")
		return r.list(t)
	}
	all := listed(cli + "/versions") // the index, with 1.0 and latest, and two images
	at := func(i int) string { return fmt.Sprintf("%s/versions/%.0f", cli, all[i]["id"]) }
	name := func(i int) string { return str(t, all[i], "name") }

	wantDeclined(t, send(http.MethodDelete, at(0)), "K3") // the last tagged one
	done(http.MethodDelete, at(1))
	if left := listed(cli + "/versions"); len(left) != 2 {
		t.Errorf("%d versions are left", len(left))
	}
	if p := f.get(withScope(world.Erin), cli).object(t); p["version_count"] != 2.0 {
		t.Errorf("version_count %v", p["version_count"])
	}
	deleted := listed(cli + "/versions?state=deleted")
	if len(deleted) != 1 || deleted[0]["id"] != all[1]["id"] || str(t, deleted[0], "deleted_at") < "2026-11-29T00:00:00Z" {
		t.Fatalf("deleted: %v", deleted)
	}
	delete(deleted[0], "deleted_at")
	if fmt.Sprint(deleted[0]) != fmt.Sprint(all[1]) {
		t.Errorf("deleted %v, and it was %v", deleted[0], all[1])
	}
	wantDeclined(t, f.get(withScope(world.Owner), at(1)), "K33")
	wantStatus(t, send(http.MethodDelete, at(1)), http.StatusNotFound, msgNotFound)
	wantStatus(t, send(http.MethodDelete, cli+"/versions/1"), http.StatusNotFound, msgNotFound)
	wantStatus(t, send(http.MethodPost, cli+"/versions/1/restore"), http.StatusNotFound, msgNotFound)

	// Published again meanwhile, its place is taken; deleted again, there are two
	// of the digest, and each has its ID.
	for _, ev := range twintest.Told(t, world.StoryPackages) {
		if p, ok := ev.Payload.(pkgdomain.ContainerManifestPushed); ok && p.Manifest.Digest.String() == name(1) {
			f.event(world.Owner, p)
			break
		}
	}
	wantDeclined(t, send(http.MethodPost, at(1)+"/restore"), "K19")
	again := listed(cli + "/versions?per_page=1")[0]
	done(http.MethodDelete, fmt.Sprintf("%s/versions/%.0f", cli, again["id"]))
	if got := listed(cli + "/versions?state=deleted&per_page=1"); len(got) != 1 || got[0]["id"] != again["id"] {
		t.Errorf("the newest deleted: %v", got)
	}
	done(http.MethodPost, at(1)+"/restore")
	if now := listed(cli + "/versions"); fmt.Sprint(now) != fmt.Sprint(all) {
		t.Errorf("restored %v, and it was %v", now, all)
	}

	// Downloads keep a public one.
	f.event(orgdomain.HarnessActor, pkgdomain.PackageDownloadsRecorded{Kind: kindContainer, Package: world.PackageCLI, Version: name(1), Downloads: pkgdomain.MaxDeletableDownloads + 1})
	wantDeclined(t, send(http.MethodDelete, at(1)), "K19")
	wantDeclined(t, send(http.MethodDelete, cli), "K19")
	done(http.MethodDelete, at(2))

	// A tag that moved while its version was deleted (K32).
	const server = "/orgs/acme/packages/container/depot%2Fserver"
	was := listed(server + "/versions")
	first := fmt.Sprintf("%s/versions/%.0f", server, was[2]["id"])
	done(http.MethodDelete, first)
	for _, ev := range twintest.Told(t, world.StoryPackages) {
		if p, ok := ev.Payload.(pkgdomain.ContainerManifestPushed); ok && p.Package == world.PackageServer && p.Tag == "1.1" {
			p.Tag = "1.0"
			f.event(world.Owner, p)
		}
	}
	wantDeclined(t, send(http.MethodPost, first+"/restore"), "K32")
	wantDeclined(t, send(http.MethodPost, server+"/restore?token=x"), "K31")
}

// TestDeletedNPMVersions: any version may go but the one latest is on (K36) and
// the only one (K3), a tagged one too, whose dist-tag goes and comes back with it.
func TestDeletedNPMVersions(t *testing.T) {
	t.Parallel()
	f := newDeleters(t)
	const label = "/orgs/acme/packages/npm/label"
	send := func(method, path string) reply { return f.send(method, withAll(world.Owner), path, "") }
	list := func(query string) []map[string]any {
		t.Helper()
		r := f.get(withScope(world.Owner), label+"/versions"+query)
		wantStatus(t, r, http.StatusOK, "")
		return r.list(t)
	}
	all := list("") // 2.0.0-beta.1 is next, 1.1.0 latest, 1.0.0 stable
	at := func(i int) string { return fmt.Sprintf("%s/versions/%.0f", label, all[i]["id"]) }

	wantDeclined(t, send(http.MethodDelete, at(1)), "K36")
	wantStatus(t, send(http.MethodDelete, at(2)), http.StatusNoContent, "")
	if left := strings.Join(namesOf(t, list("")), " "); left != "2.0.0-beta.1 1.1.0" {
		t.Errorf("left: %s", left)
	}
	gone := list("?state=deleted")
	if len(gone) != 1 || gone[0]["id"] != all[2]["id"] || gone[0]["deleted_at"] == nil {
		t.Fatalf("deleted: %v", gone)
	}
	f.event(world.Owner, pkgdomain.NPMTagSet{Package: world.NPMLabel, Tag: "stable", Version: "1.1.0"})
	wantDeclined(t, send(http.MethodPost, at(2)+"/restore"), "K32")
	f.event(world.Owner, pkgdomain.NPMTagRemoved{Package: world.NPMLabel, Tag: "stable"})
	wantStatus(t, send(http.MethodPost, at(2)+"/restore"), http.StatusNoContent, "")
	wantDeclined(t, send(http.MethodPost, at(2)+"/restore"), "K19") // it isn't deleted
	if now := list(""); fmt.Sprint(now[2]) != fmt.Sprint(all[2]) {
		t.Errorf("restored %v, and it was %v", now[2], all[2])
	}

	f.event(orgdomain.HarnessActor, pkgdomain.PackageDownloadsRecorded{Kind: pkgdomain.NPM, Package: world.NPMLabel, Version: "1.0.0", Downloads: pkgdomain.MaxDeletableDownloads + 1})
	wantDeclined(t, send(http.MethodDelete, at(2)), "K19")
	wantDeclined(t, send(http.MethodDelete, label), "K19")
	wantDeclined(t, send(http.MethodDelete, "/orgs/acme/packages/npm/pallet/versions/"+f.aVersion(world.Owner, "/orgs/acme/packages/npm/pallet")), "K3")
}
