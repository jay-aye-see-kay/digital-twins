package server_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

const (
	success  = `{"success":true}`
	notFound = `{"error":"Not found"}`
)

// pack is a small version.
func pack(name, version string) npmpack.Package {
	return npmpack.Package{Name: name, Version: version, Fields: []npmdoc.Member{{Key: "description", Value: "It is " + version}}}
}

// document is the body of a publish as npm's client writes it, with change made to it.
func document(tb testing.TB, p npmpack.Package, access any, change ...func(map[string]any)) string {
	tb.Helper()
	packed, err := p.Pack("http://client.test")
	if err != nil {
		tb.Fatal(err)
	}
	doc := map[string]any{
		"_id": p.Name, "name": p.Name, "dist-tags": map[string]any{"latest": p.Version}, "versions": map[string]any{p.Version: packed.Manifest}, "access": access,
		"_attachments": map[string]any{p.Name + "-" + p.Version + ".tgz": map[string]any{
			"content_type": "application/octet-stream", "data": base64.StdEncoding.EncodeToString(packed.Tarball), "length": len(packed.Tarball),
		}},
	}
	for _, do := range change {
		do(doc)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		tb.Fatal(err)
	}
	return string(raw)
}

func path(name string) string { return "/" + strings.ReplaceAll(name, "/", "%2f") }

// publish sends a version, and is its answer and how many events it made.
func (f *fixture) publish(token, name, body string) (answer, int64) {
	f.t.Helper()
	before := f.twin.Status().Seq
	got := f.send(http.MethodPut, path(name), "Bearer "+token, body)
	return got, f.twin.Status().Seq - before
}

// says is an error as npm's registry has it.
func says(words string) string {
	raw, err := npmdoc.Encode(npmdoc.Object{{Key: "error", Value: words}})
	if err != nil {
		return err.Error()
	}
	return string(raw)
}

func denied(name string) string {
	return says(fmt.Sprintf("You do not have permission to publish %q. Are you logged in as the correct user?", name))
}

// TestConsumerPublishesToNPMsRegistry is a release by npm's own client: a package with no
// scope, a public one of an organisation's and a restricted one, each one event, and each
// read back by npm view, by who may.
func TestConsumerPublishesToNPMsRegistry(t *testing.T) { //nolint:funlen // one release, step by step
	t.Parallel()
	w := base().Do("paula", orgdomain.UserCreated{Name: "paula", Email: "paula@acme.test", Paid: true}).
		Do("bob", ci2("bob-all", "bob", "*")).Do("paula", ci("paula", "@paula")).Session("paula", "paula-session")
	f := serve(t, w, manual(t))
	for _, c := range []struct {
		name, token, reader string
		args                []string
		access              pkgdomain.Access
	}{
		{"loose", "bob-all", "", nil, pkgdomain.Public},
		{"@acme/web", "bob-all", "", []string{"--access=public"}, pkgdomain.Public},
		{"@paula/web", "paula-ci", "paula-session", nil, pkgdomain.Restricted},
	} {
		seq := f.twin.Status().Seq
		ci := npmtest.New(t, f.url, c.token)
		ci.Write("package.json", `{"name":"`+c.name+`","version":"1.0.0","description":"It works","files":["index.js"],"bin":"index.js"}`)
		ci.Write("index.js", "#!/usr/bin/env node\n")
		ci.Write("README.md", "# "+c.name+"\n")
		if out := ci.Must("npm", append([]string{"publish"}, c.args...)...); !strings.Contains(out, "+ "+c.name+"@1.0.0") {
			t.Errorf("npm publish: %s", out)
		}
		events := f.twin.EventsAfter(seq)
		if len(events) != 1 || events[0].Type() != pkgdomain.TypeVersionPublished || events[0].Actor != strings.TrimSuffix(strings.TrimSuffix(c.token, "-ci"), "-all") {
			t.Fatalf("%s: %+v", c.name, events)
		}
		reader := npmtest.New(t, f.url, c.reader)
		if out := reader.Must("npm", "view", c.name, "version", "description", "readme", "dist.fileCount", "--json"); !strings.Contains(out, `"description": "It works"`) ||
			!strings.Contains(out, `"dist.fileCount": 3`) || !strings.Contains(out, `"readme": "# `+c.name) {
			t.Errorf("npm view: %s", out)
		}
		if out := reader.Must("npm", "access", "get", "status", c.name); !strings.Contains(out, c.name+": "+map[pkgdomain.Access]string{"public": "public", "restricted": "private"}[c.access]) {
			t.Errorf("npm access: %s", out)
		}
		if out := reader.Must("npm", "dist-tag", "ls", c.name); out != "latest: 1.0.0\n" {
			t.Errorf("npm dist-tag ls: %s", out)
		}
		if out, err := ci.Run("npm", "publish", "--force"); err == nil || !strings.Contains(out, "403 Forbidden - PUT "+f.url+path(c.name)+" - You cannot publish over the previously published versions: 1.0.0.") {
			t.Errorf("npm publish --force again: %v, %s", err, out)
		}
		// npm's client checks the integrity of what it downloads.
		reader.Must("npm", "pack", c.name)
	}
	for _, c := range [][]string{{"view", "@paula/web"}, {"pack", "@paula/web"}, {"access", "get", "status", "@paula/web"}} {
		for _, token := range []string{"", "bob-all"} {
			if out, err := npmtest.New(t, f.url, token).Run("npm", c...); err == nil || !strings.Contains(out, "E404") {
				t.Errorf("npm %v with %q: %v, %s", c, token, err, out)
			}
		}
	}
	if out := npmtest.New(t, f.url, "bob-all").Must("npm", "access", "list", "packages", "@acme"); out != "@acme/web: read-write\n" {
		t.Errorf("npm access list packages: %s", out)
	}
	if out := npmtest.New(t, f.url, "bob-all").Must("npm", "access", "list", "collaborators", "@acme/web"); out != "alice: read-write\nbob: read-write\n" {
		t.Errorf("npm access list collaborators: %s", out)
	}
	if out := npmtest.New(t, f.url, "").Must("npm", "owner", "ls", "@acme/web"); out != "alice <alice@acme.test>\nbob <bob@acme.test>\n" {
		t.Errorf("npm owner ls: %s", out)
	}
	session := npmtest.New(t, f.url, "paula-session")
	session.Write("package.json", `{"name":"@paula/web","version":"2.0.0"}`)
	if out, err := session.Run("npm", "publish"); err == nil || !strings.Contains(out, "Two-factor authentication or granular access token with bypass 2fa enabled is required to publish packages.") {
		t.Errorf("a session's publish: %v, %s", err, out)
	}
}

// ci2 is ci by another name.
func ci2(token, user string, over ...string) orgdomain.TokenIssued {
	p := ci(user, over...)
	p.Token = token
	return p
}

// roles is acme with a package of each access, and somebody in every place there is to
// it.
func roles() *story.World {
	w := story.New(newYear())
	for _, name := range []string{"owner", "admin", "dev", "reader", "writer", "apart", "out", "paid"} {
		w.Do(name, orgdomain.UserCreated{Name: name, Email: name + "@acme.test", TwoFactor: orgdomain.AuthAndWrites, Paid: name == "paid"})
	}
	w.Do("owner", orgdomain.OrgCreated{Name: "acme", Paid: true})
	member := func(org, user string, role orgdomain.Role) {
		w.Do("owner", orgdomain.OrgMemberSet{Org: org, User: user, Role: role})
	}
	member("acme", "admin", orgdomain.Admin)
	for _, user := range []string{"dev", "reader", "writer", "apart"} {
		member("acme", user, orgdomain.Developer)
	}
	for _, user := range []string{"reader", "writer", "apart"} {
		w.Do("owner", orgdomain.TeamMemberRemoved{Org: "acme", Team: orgdomain.Developers, User: user})
	}
	for _, c := range [][2]string{{"reads", "reader"}, {"writes", "writer"}} {
		w.Do("owner", orgdomain.TeamCreated{Org: "acme", Team: c[0]}).Do("owner", orgdomain.TeamMemberAdded{Org: "acme", Team: c[0], User: c[1]})
	}
	w.Publish("dev", pack("@acme/open", "1.0.0"), story.Public).Publish("dev", pack("@acme/closed", "1.0.0")).
		Publish("out", pack("loose", "1.0.0")).Publish("paid", pack("@paid/web", "1.0.0"))
	for _, name := range []string{"@acme/open", "@acme/closed"} {
		w.Do("owner", orgdomain.TeamAccessSet{Org: "acme", Team: "reads", Package: name, Permission: orgdomain.ReadOnly}).
			Do("admin", orgdomain.TeamAccessSet{Org: "acme", Team: "writes", Package: name, Permission: orgdomain.ReadWrite})
	}
	for _, name := range []string{"owner", "admin", "dev", "reader", "writer", "apart", "out", "paid"} {
		w.Do(name, ci(name, "*"))
	}
	return w
}

// TestWhoPublishes is each place that a user can have to a package, by what they are told
// when they publish to it and when they read it.
func TestWhoPublishes(t *testing.T) {
	t.Parallel()
	f := serve(t, roles(), manual(t))
	const yes = ""
	version := 0
	for _, c := range []struct {
		name string
		// words are the refusal of each user, "" for none.
		words map[string]string
		// reads are those who see it.
		reads string
	}{
		{"@acme/open", map[string]string{
			"owner": yes, "admin": yes, "dev": yes, "writer": yes, "reader": denied("@acme/open"), "apart": denied("@acme/open"), "out": denied("@acme/open"),
		}, "owner admin dev writer reader apart out"},
		{"@acme/closed", map[string]string{
			"owner": yes, "admin": yes, "dev": yes, "writer": yes, "reader": denied("@acme/closed"), "apart": notFound, "out": notFound,
		}, "owner admin dev writer reader"},
		{"loose", map[string]string{"out": yes, "dev": denied("loose")}, "out dev"},
		{"@paid/web", map[string]string{"paid": yes, "out": notFound}, "paid"},
		// None of these is there.
		{"@acme/new", map[string]string{"out": notFound, "apart": yes}, "owner admin dev"},
		{"@out/new", map[string]string{"dev": notFound}, ""},
		{"@nobody/new", map[string]string{"dev": says("Scope not found")}, ""},
	} {
		for _, user := range []string{"owner", "admin", "dev", "writer", "reader", "apart", "out", "paid"} {
			want, asked := c.words[user]
			if !asked {
				continue
			}
			version++
			got, events := f.publish(user+"-ci", c.name, document(t, pack(c.name, fmt.Sprintf("2.0.%d", version)), nil))
			what := user + " to " + c.name
			switch {
			case want == yes:
				f.want(what, got, http.StatusOK, success)
			case strings.HasPrefix(want, `{"error":"You do not`):
				f.want(what, got, http.StatusForbidden, want)
			default:
				f.want(what, got, http.StatusNotFound, want)
			}
			if made := map[bool]int64{true: 1}[want == yes]; events != made {
				t.Errorf("%s: %d events", what, events)
			}
		}
		if c.reads == "" {
			continue
		}
		for _, user := range []string{"owner", "admin", "dev", "writer", "reader", "apart", "out"} {
			sees := slices.Contains(strings.Fields(c.reads), user)
			for _, path := range []string{path(c.name), path(c.name) + "/latest", "/-/package" + path(c.name) + "/dist-tags", "/-/package" + path(c.name) + "/visibility"} {
				if got := f.send(http.MethodGet, path, "Bearer "+user+"-ci", ""); (got.status == http.StatusOK) != sees && c.name != "@paid/web" && c.name != "loose" {
					t.Errorf("%s reads %s: %d", user, path, got.status)
				}
			}
		}
	}
	// Who takes no part in developers makes a package of the organisation's, and has none of it.
	if got := f.send(http.MethodGet, "/-/package/@acme%2fnew/collaborators", "Bearer dev-ci", ""); got.raw != `{"owner":"write","admin":"write","dev":"write"}` {
		t.Errorf("a new package's people: %s", got.raw)
	}
	f.want("and to him", f.send(http.MethodGet, "/@acme%2fnew", "Bearer apart-ci", ""), http.StatusNotFound, notFound)
}

// TestWhatATokenPublishes is each kind of token, of who may publish.
func TestWhatATokenPublishes(t *testing.T) { //nolint:funlen // two tables
	t.Parallel()
	token := func(name string, change func(*orgdomain.TokenIssued)) orgdomain.TokenIssued {
		p := ci2(name, "alice", "@acme")
		change(&p)
		return p
	}
	w := base().Do("carol", orgdomain.UserCreated{Name: "carol", Email: "carol@acme.test", TwoFactor: orgdomain.AuthOnly}).
		Do("alice", orgdomain.OrgMemberSet{Org: "acme", User: "carol", Role: orgdomain.Developer}).Session("carol", "carol-session").
		Do("carol", orgdomain.TokenIssued{Token: "carol-writes", User: "carol", Kind: orgdomain.Granular, Name: "n", Scopes: []string{"acme"}, Access: orgdomain.ReadWrite})
	for _, p := range []orgdomain.TokenIssued{
		token("bypass", func(*orgdomain.TokenIssued) {}),
		token("exact", func(p *orgdomain.TokenIssued) { p.Scopes, p.Packages = nil, []string{"@acme/web"} }),
		token("all", func(p *orgdomain.TokenIssued) { p.Scopes, p.Packages = nil, []string{"*"} }),
		token("other", func(p *orgdomain.TokenIssued) { p.Scopes, p.Packages = nil, []string{"@acme/web2", "web"} }),
		token("org", func(p *orgdomain.TokenIssued) {
			p.Scopes, p.Orgs, p.Access, p.OrgAccess = nil, []string{"acme"}, "", orgdomain.ReadWrite
		}),
		token("reads", func(p *orgdomain.TokenIssued) { p.Access = orgdomain.ReadOnly }),
		token("stages", func(p *orgdomain.TokenIssued) { p.Access = orgdomain.StageOnly }),
		token("stages-asked", func(p *orgdomain.TokenIssued) { p.Access, p.Bypass2FA = orgdomain.StageOnly, false }),
		token("asked", func(p *orgdomain.TokenIssued) { p.Bypass2FA = false }),
	} {
		w.Do("alice", p)
	}
	f := serve(t, w, manual(t))
	const (
		may       = `{"error":"You may not perform that action with these credentials."}`
		stage     = `{"error":"E_STAGE_REQUIRED: this token can't publish a version directly. Run npm stage publish, and have the version approved."}`
		twoFactor = `{"error":"Two-factor authentication or granular access token with bypass 2fa enabled is required to publish packages."}`
		code      = `{"error":"You must provide a one-time pass."}`
	)
	for i, c := range []struct {
		token  string
		status int
		raw    string
	}{
		{"bypass", 200, success},
		{"exact", 200, success},
		{"all", 200, success},
		{"other", 403, may},
		{"org", 403, may},
		{"reads", 403, may},
		{"stages", 403, stage},
		{"stages-asked", 403, stage},
		{"asked", 403, twoFactor}, // alice has no two-factor
		{"alice-session", 403, twoFactor},
		{"carol-session", 401, code},
		{"carol-writes", 401, code},
		{"nobodys", 404, notFound},
	} {
		got, events := f.publish(c.token, "@acme/web", document(t, pack("@acme/web", fmt.Sprintf("1.0.%d", i)), "public"))
		f.want(c.token, got, c.status, c.raw)
		if (events == 1) != (c.status == 200) {
			t.Errorf("%s: %d events", c.token, events)
		}
		if challenge := got.header.Get("WWW-Authenticate"); (challenge == "OTP") != (c.status == 401) {
			t.Errorf("%s: the challenge is %q", c.token, challenge)
		}
	}
	// What comes first: whose the package is, then the token, then the code, then the body.
	for _, c := range []struct {
		token, name string
		status      int
	}{{"reads", "@out/web", 404}, {"asked", "web2", 403}, {"carol-session", "@acme/web", 401}, {"bypass", "@acme/web", 400}} {
		if got, _ := f.publish(c.token, c.name, "no json"); got.status != c.status {
			t.Errorf("%s to %s: %d %s", c.token, c.name, got.status, got.raw)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, f.url+"/@acme%2fweb", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer carol-session")
	req.Header.Set("Npm-Otp", "123456")
	if got := f.do(req); got.status != http.StatusNotImplemented || !strings.Contains(got.raw, "one-time password") {
		t.Errorf("with a code: %d %s", got.status, got.raw)
	}
	if out, err := npmtest.New(t, f.url, "carol-session").Run("npm", "publish"); err == nil || !strings.Contains(out, "EOTP") {
		t.Errorf("npm publish: %v, %s", err, out)
	}
}

// TestRefusedPublishes is all that a publish can have wrong with it, by who may publish:
// each is refused as npm does, where a source has it, and records nothing.
func TestRefusedPublishes(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	w := base().Do("bob", ci2("bob-all", "bob", "*")).Do("alice", ci2("alice-all", "alice", "*")).
		Publish("alice", pack("@acme/web", "1.0.0"), story.Public).Publish("bob", pack("react-dom", "1.0.0"))
	f := serve(t, w, manual(t))
	in := func(key string, v any) func(map[string]any) { return func(doc map[string]any) { doc[key] = v } }
	attachment := func(key string, v any) func(map[string]any) {
		return func(doc map[string]any) {
			for _, a := range doc["_attachments"].(map[string]any) { //nolint:forcetypeassert // it was made above
				a.(map[string]any)[key] = v //nolint:forcetypeassert // likewise
			}
		}
	}
	manifest := func(from, to string) func(map[string]any) {
		return func(doc map[string]any) {
			for v, m := range doc["versions"].(map[string]any) { //nolint:forcetypeassert // likewise
				doc["versions"] = map[string]any{v: json.RawMessage(strings.Replace(string(m.(json.RawMessage)), from, to, 1))} //nolint:forcetypeassert // likewise
			}
		}
	}
	web := pack("@acme/web", "2.0.0")
	for _, c := range []struct {
		what, name, body string
		status           int
		raw              string // or a part of it, for the twin's own words
	}{
		{"a version that is there", "@acme/web", document(t, pack("@acme/web", "1.0.0"), nil), 403, says("You cannot publish over the previously published versions: 1.0.0.")},
		{"a restricted package without paying", "@acme/new", document(t, pack("@acme/new", "1.0.0"), nil), 402, says("You must sign up for private packages")},
		{"one that says so", "@acme/new", document(t, pack("@acme/new", "1.0.0"), "restricted"), 402, says("You must sign up for private packages")},
		{"a public package made restricted by who doesn't own the scope", "@acme/web", document(t, web, "restricted"), 403, denied("@acme/web")},
		{"a restricted package with no scope", "new", document(t, pack("new", "1.0.0"), "restricted"), 400, says("Can't restrict access to unscoped packages.")},
		{"a name too like another", "react_dom", document(t, pack("react_dom", "1.0.0"), nil), 403, says("Package name too similar to existing package react-dom")},
		{"a name with a capital", "React", document(t, pack("React", "1.0.0"), nil), 400, "no package can have the name"},
		{"a tag that is a range", "@acme/web", document(t, web, nil, in("dist-tags", map[string]string{"1.x": "2.0.0"})), 400, `\"1.x\" can't be in an address`},
		{"a tag on another version", "@acme/web", document(t, web, nil, in("dist-tags", map[string]string{"latest": "2.0.0", "old": "1.0.0"})), 400, `\"old\" is on \"1.0.0\"`},
		{"no version", "@acme/web", document(t, pack("@acme/web", "2"), nil), 400, "no semantic version"},
		{"build metadata", "@acme/web", document(t, pack("@acme/web", "2.0.0+b"), nil), 501, "build metadata"},
		{"two versions", "@acme/web", document(t, web, nil, in("versions", map[string]any{"2.0.0": 1, "3.0.0": 1})), 400, "of one version"},
		{"another package", "@acme/web", document(t, pack("@acme/other", "2.0.0"), nil), 400, `it is of \"@acme/other\"`},
		{"another access", "@acme/web", document(t, web, "secret"), 400, `\"secret\" is neither`},
		{"an empty access", "@acme/web", document(t, web, ""), 400, "access is empty"},
		{"an access that is a number", "@acme/web", document(t, web, 1), 400, "its access"},
		{"another tarball", "@acme/web", document(t, web, nil, manifest(`"shasum":"`, `"shasum":"00`)), 400, "isn't a SHA-1"},
		{"a manifest of another version", "@acme/web", document(t, web, nil, manifest(`"version":"2.0.0"`, `"version":"2.0.1"`)), 400, `its version is`},
		{"no dist", "@acme/web", document(t, web, nil, manifest(`"dist"`, `"list"`)), 501, "no dist"},
		{"a length that isn't the tarball's", "@acme/web", document(t, web, nil, attachment("length", 1)), 400, "its length says 1"},
		{"no base64", "@acme/web", document(t, web, nil, attachment("data", "?")), 400, "isn't base64"},
		{"no tarball", "@acme/web", document(t, web, nil, attachment("data", "AAAA"), attachment("length", 3)), 400, "it isn't gzip"},
		{"no version and no tarball", "@acme/web", `{"_id":"@acme/web","name":"@acme/web"}`, 400, "it has no versions"},
		{"a star", "@acme/web", `{"_id":"@acme/web","users":{"bob":true}}`, 501, "a star"},
		{"provenance", "@acme/web", document(t, web, nil, func(doc map[string]any) {
			doc["_attachments"].(map[string]any)["@acme/web-2.0.0.sigstore"] = map[string]any{"data": "{}"} //nolint:forcetypeassert // likewise
		}), 501, "provenance"},
		{"half of it", "@acme/web", document(t, web, nil)[:100], 400, "it ends too soon"},
		{"more than it", "@acme/web", document(t, web, nil) + "{}", 400, "something follows"},
		{"a manifest too large", "@acme/web", document(t, npmpack.Package{Name: "@acme/web", Version: "2.0.0", Fields: []npmdoc.Member{{Key: "x", Value: strings.Repeat("x", 5<<20)}}}, nil), 413, says("Payload Too Large")},
	} {
		got, events := f.publish("bob-all", c.name, c.body)
		if got.status != c.status || !strings.Contains(got.raw, c.raw) || c.status < 400 {
			t.Errorf("%s: %d %.300s, want %d %s", c.what, got.status, got.raw, c.status, c.raw)
		}
		if events != 0 {
			t.Errorf("%s: %d events", c.what, events)
		}
	}
	// A clash of an owner's change of access with the plan, and what is allowed.
	got, _ := f.publish("alice-all", "@acme/web", document(t, web, "restricted"))
	f.want("restricted by the owner, who doesn't pay", got, 402, says("You must sign up for private packages"))
	for name, access := range map[string]any{"react-dom2": nil, "@bob/react-dom": "public", "bobs.own": "public"} {
		if got, events := f.publish("bob-all", name, document(t, pack(name, "1.0.0"), access)); got.raw != success || events != 1 {
			t.Errorf("%s: %d %s", name, got.status, got.raw)
		}
	}
	if got, _ := f.publish("bob-all", "@acme/web", document(t, web, "public")); got.raw != success {
		t.Errorf("after all of them: %s", got.raw)
	}
}

// TestAPublishChangesAccess: said by an owner, it is as npm access set status is; not said,
// it leaves a package as it is.
func TestAPublishChangesAccess(t *testing.T) {
	t.Parallel()
	f := serve(t, roles(), manual(t))
	for i, c := range []struct {
		user, name string
		access     any
		public     string
	}{
		{"dev", "@acme/closed", nil, ""}, {"owner", "@acme/closed", "public", `{"public":true}`}, {"dev", "@acme/closed", nil, `{"public":true}`},
		{"dev", "@acme/closed", "public", `{"public":true}`}, {"owner", "@acme/closed", "restricted", ""}, {"paid", "@paid/web", "public", `{"public":true}`},
	} {
		if got, _ := f.publish(c.user+"-ci", c.name, document(t, pack(c.name, fmt.Sprintf("3.0.%d", i)), c.access)); got.raw != success {
			t.Fatalf("%d: %d %s", i, got.status, got.raw)
		}
		if got := f.send(http.MethodGet, "/-/package"+path(c.name)+"/visibility", "", ""); c.public == "" && got.status != 404 || c.public != "" && got.raw != c.public {
			t.Errorf("%d: %d %s", i, got.status, got.raw)
		}
	}
	f.want("to who may read it", f.send(http.MethodGet, "/-/package/@acme%2fclosed/visibility", "Bearer reader-ci", ""), 200, `{"public":false}`)
}

// TestAPublishIsJudgedAtItsEnd: whoever may publish as the body begins, and no longer when
// all of it has come, is refused, and one who publishes the same meanwhile is first.
func TestAPublishIsJudgedAtItsEnd(t *testing.T) {
	t.Parallel()
	f := at(t)
	body := document(t, pack("@acme/web", "1.0.0"), "public")
	slow := &waits{first: strings.NewReader(body[:50]), rest: strings.NewReader(body[50:]), at: make(chan struct{}), rested: make(chan struct{})}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, f.url+"/@acme%2fweb", slow)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer bob-ci")
	done := make(chan answer)
	go func() { done <- f.do(req) }()
	<-slow.at
	if got := f.send(http.MethodPost, "/_twin/events", "", `{"actor":"bob","type":"token_revoked","payload":{"token":"bob-ci"}}`); got.status != http.StatusOK {
		t.Fatal(got)
	}
	close(slow.rested)
	f.want("revoked meanwhile", <-done, http.StatusNotFound, notFound)
	if got := f.send(http.MethodGet, "/@acme%2fweb", "", ""); got.status != http.StatusNotFound {
		t.Errorf("it is there: %d", got.status)
	}
}

// waits is a body whose rest waits.
type waits struct {
	first, rest *strings.Reader
	at, rested  chan struct{}
	begun       bool
}

func (w *waits) Read(p []byte) (int, error) {
	if w.first.Len() > 0 {
		return w.first.Read(p) //nolint:wrapcheck // a reader's
	}
	if !w.begun {
		w.begun = true
		close(w.at)
		<-w.rested
	}
	return w.rest.Read(p) //nolint:wrapcheck // likewise
}
