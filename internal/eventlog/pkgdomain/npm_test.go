package pkgdomain_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
)

// edit is a publish with something of its manifest replaced.
func edit(p pkgdomain.NPMVersionPublished, was, is string) pkgdomain.NPMVersionPublished {
	if !bytes.Contains(p.Manifest, []byte(was)) {
		panic("no " + was)
	}
	p.Manifest = bytes.Replace(p.Manifest, []byte(was), []byte(is), 1)
	return p
}

func TestNPMPublishRefusals(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	w := newWorld(t)
	npm := func(name string) pkgdomain.NPMVersionPublished { return pkgtest.NPM(name, "1.0.0", "", "a") }
	version := func(v string) pkgdomain.NPMVersionPublished { return pkgtest.NPM("@acme/web", v, "", "a") }
	from := func(repo string) pkgdomain.NPMVersionPublished { return pkgtest.NPM("@acme/web", "1.0.0", repo, "a") }
	good := npm("@acme/web")
	with := func(change func(*pkgdomain.NPMVersionPublished)) pkgdomain.NPMVersionPublished {
		p := good
		change(&p)
		return p
	}
	tarball := func(r blob.Ref) pkgdomain.NPMVersionPublished {
		return with(func(p *pkgdomain.NPMVersionPublished) { p.Tarball = r })
	}
	dist := pkgdomain.NewDistHash()
	_, _ = dist.Write(good.Tarball.Data)
	sums := dist.Dist()
	unknown := digest.FromString("large")
	invalid, declined := []error{eventlog.ErrInvalid}, []error{eventlog.ErrInvalid, pkgdomain.ErrDeclined}
	manifest := []error{eventlog.ErrInvalid, pkgdomain.ErrManifest}
	w.do("alice", pkgtest.NPM("@acme/there", "1.0.0", "", "a"))

	for name, tt := range map[string]struct {
		actor string
		p     pkgdomain.NPMVersionPublished
		want  []error
	}{
		"nobody":                    {"zoe", good, []error{eventlog.ErrReference}},
		"a member, on another's":    {"bob", version("2.0.0"), nil}, // a new one: a member's to make
		"no member":                 {"carol", good, []error{eventlog.ErrNotAllowed}},
		"no such owner":             {"alice", npm("@nobody/web"), []error{eventlog.ErrReference}},
		"no scope":                  {"alice", npm("web"), invalid},
		"a container's name":        {"alice", npm("acme/web"), invalid},
		"a scope in capitals":       {"alice", npm("@Acme/web"), invalid},
		"a name in capitals":        {"alice", npm("@acme/Web"), invalid},
		"a name with a slash":       {"alice", npm("@acme/web/x"), invalid},
		"a leading period":          {"alice", npm("@acme/.web"), invalid},
		"a character of npm's past": {"alice", npm("@acme/web!"), invalid},
		"too long a name":           {"alice", npm("@acme/" + strings.Repeat("a", 209)), invalid},
		"no semver":                 {"alice", version("1.0"), invalid},
		"a v":                       {"alice", version("v1.0.0"), invalid},
		"a leading zero":            {"alice", version("1.0.0-01"), invalid},
		"too large a number":        {"alice", version("1.0.9007199254740992"), invalid},
		"build metadata":            {"alice", version("1.0.0+build.1"), declined},
		"the version is there":      {"alice", pkgtest.NPM("@acme/there", "1.0.0", "", "b"), []error{eventlog.ErrExists}},
		"a tag that is a range":     {"alice", pkgtest.NPM("@acme/web", "1.0.0", "", "a", "v1.4"), invalid},
		"a tag twice":               {"alice", pkgtest.NPM("@acme/web", "1.0.0", "", "a", "x", "x"), invalid},
		"another package's":         {"alice", with(func(p *pkgdomain.NPMVersionPublished) { p.Package = "@acme/other" }), manifest},
		"another version's":         {"alice", with(func(p *pkgdomain.NPMVersionPublished) { p.Version = "1.0.1" }), manifest},
		"no manifest":               {"alice", with(func(p *pkgdomain.NPMVersionPublished) { p.Manifest = nil }), manifest},
		"a manifest that's a list":  {"alice", with(func(p *pkgdomain.NPMVersionPublished) { p.Manifest = json.RawMessage(`[]`) }), manifest},
		"a name in other letters":   {"alice", edit(good, `"name"`, `"Name"`), manifest},
		"no dist":                   {"alice", edit(good, `"dist"`, `"dost"`), declined},
		"no integrity":              {"alice", edit(good, `"integrity"`, `"integrated"`), declined},
		"another tarball's sha512":  {"alice", edit(good, sums.Integrity, "sha512-"+strings.Repeat("A", 86)+"=="), manifest},
		"another tarball's sha1":    {"alice", edit(good, sums.Shasum, strings.Repeat("0", 40)), manifest},
		"a shasum cut short":        {"alice", edit(good, sums.Shasum, sums.Shasum[1:]), manifest},
		"integrity in sha256":       {"alice", edit(good, "sha512-", "sha256-"), declined},
		"a licence of its own":      {"alice", edit(good, `"_id":"@acme/web@1.0.0"`, `"license":{"type":"MIT"}`), declined},
		"a tarball of 256 MB":       {"alice", tarball(blob.Ref{Digest: unknown, Size: pkgdomain.MaxTarball}), []error{eventlog.ErrInvalid, pkgdomain.ErrTooLarge}},
		"a tarball that isn't there": {
			"alice", tarball(blob.Ref{Digest: unknown, Size: pkgdomain.MaxTarball - 1}),
			[]error{eventlog.ErrReference, blob.ErrMissing},
		},
		"another owner's repository":       {"alice", from("https://github.com/carol/pub"), declined},
		"another owner's, that is alice's": {"alice", from("alice/tools"), declined},
	} {
		if tt.want == nil {
			w.do(tt.actor, tt.p)
			w.do("alice", pkgdomain.PackageDeleted{Kind: pkgdomain.NPM, Package: "@acme/web"})
			continue
		}
		err := w.try(tt.actor, tt.p)
		for _, want := range tt.want {
			if !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", name, err, want)
			}
		}
	}
	w.do("alice", good) // none of them was the good one's fault
}

// A version that was published once can't be again, whatever was deleted.
func TestNPMDeletedVersions(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	refused := func(p eventlog.Payload, want error) {
		t.Helper()
		if err := w.try("alice", p); !errors.Is(err, want) {
			t.Errorf("%+v: %v, want %v", p, err, want)
		}
	}
	const kind, name = pkgdomain.NPM, "@acme/web"
	remove := func(v string) eventlog.Payload {
		return pkgdomain.PackageVersionDeleted{Kind: kind, Package: name, Version: v}
	}
	one, two, three := pkgtest.NPM(name, "1.0.0", "", "a"), pkgtest.NPM(name, "2.0.0", "", "a"), pkgtest.NPM(name, "3.0.0", "", "a")
	w.do("alice", one)
	refused(remove("1.0.0"), pkgdomain.ErrDeclined) // the only one (K3)
	w.do("alice", two)
	refused(remove("2.0.0"), pkgdomain.ErrDeclined) // latest's (K35)
	w.do("alice", remove("1.0.0"))
	refused(one, pkgdomain.ErrDeclined) // (K34)
	w.do("alice", pkgdomain.PackageVersionRestored{Kind: kind, Package: name, Version: "1.0.0"})
	refused(one, eventlog.ErrExists)
	w.do("alice", remove("1.0.0"))
	w.do("alice", pkgdomain.PackageDeleted{Kind: kind, Package: name})
	refused(one, pkgdomain.ErrDeclined)
	refused(two, pkgdomain.ErrDeclined)
	w.do("alice", three) // another package
}

func TestNPMTags(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	set := func(tag, version string) pkgdomain.NPMTagSet {
		return pkgdomain.NPMTagSet{Package: "@acme/web", Tag: tag, Version: version}
	}
	unset := func(tag string) pkgdomain.NPMTagRemoved {
		return pkgdomain.NPMTagRemoved{Package: "@acme/web", Tag: tag}
	}
	refused := func(actor string, p eventlog.Payload, want error) {
		t.Helper()
		if err := w.try(actor, p); !errors.Is(err, want) {
			t.Errorf("%s %+v: %v, want %v", actor, p, err, want)
		}
	}
	refused("alice", set("next", "1.0.0"), eventlog.ErrReference)
	w.do("alice", pkgtest.NPM("@acme/web", "1.0.0", "", "a", "beta"))
	refused("bob", set("next", "1.0.0"), eventlog.ErrNotAllowed)
	refused("bob", unset("beta"), eventlog.ErrNotAllowed)
	refused("alice", set("next", "1.0.1"), eventlog.ErrReference)
	refused("alice", set("1.x", "1.0.0"), eventlog.ErrInvalid)
	refused("alice", unset("next"), eventlog.ErrReference)
	refused("alice", unset("latest"), pkgdomain.ErrDeclined) // which the first version has
	w.do("alice", set("beta", "1.0.0"))                      // as it is
	w.do("alice", unset("beta"))
	refused("alice", unset("beta"), eventlog.ErrReference)
}

// What node-semver's validRange (7.8) says of each, but for the last three, which
// npm-package-arg refuses.
func TestValidDistTag(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"latest", "next", "beta-1", "v", "version", "1st", "1.0.0.0", "01", "v1.x-rc", "1.2.03", "xx", "~", "-1", "1-beta"} {
		if !pkgdomain.ValidDistTag(tag) {
			t.Errorf("%q isn't a tag", tag)
		}
	}
	for _, tag := range []string{"1", "v1.4", "1.x", "x", "X", "*", "1.2.3", "v1.2.3-beta.1", "~1", "~v1.2", "vv1", "", "a b", "a/b", "^1"} {
		if pkgdomain.ValidDistTag(tag) {
			t.Errorf("%q is a tag", tag)
		}
	}
}

func TestNPMSourceRepo(t *testing.T) {
	t.Parallel()
	for repository, want := range map[string]string{
		`"git+https://github.com/acme/api.git"`:   "acme/api",
		`"https://github.com/acme/api"`:           "acme/api",
		`"git://github.com/acme/api.git#main"`:    "acme/api",
		`"ssh://git@github.com/acme/api.git"`:     "acme/api",
		`"git+ssh://git@github.com:acme/api.git"`: "acme/api",
		`"git@github.com:acme/api.git"`:           "acme/api",
		`"acme/api"`:                              "acme/api",
		`"github:acme/api#main"`:                  "acme/api",
		`{"type":"git","url":"https://github.com/acme/api.git","directory":"packages"}`: "acme/api",
		`{"type":"git"}`:                         "",
		`null`:                                   "",
		`"gitlab:acme/api"`:                      "",
		`"https://gitlab.com/acme/api"`:          "",
		`"https://github.com/acme"`:              "",
		`"ftp://github.com/acme/api"`:            "",
		`"https://github.com/acme/api/issues"`:   "",
		`"ssh://git@github.com:22/acme/api.git"`: "acme/api",
		`"https://github.com/%zz"`:               "",
	} {
		p := edit(pkgtest.NPM("@acme/web", "1.0.0", "x", "a"), `"repository":"x"`, `"repository":`+repository)
		c, err := pkgdomain.ReadNPM(p.Package, p.Version, p.Manifest)
		if err != nil {
			t.Errorf("%s: %v", repository, err)
		}
		if got, ok := c.SourceRepo(); got != want || ok != (want != "") {
			t.Errorf("%s: %q, %v", repository, got, ok)
		}
	}
	p := edit(pkgtest.NPM("@acme/web", "1.0.0", "x", "a"), `"repository":"x"`, `"repository":[]`)
	if _, err := pkgdomain.ReadNPM(p.Package, p.Version, p.Manifest); !errors.Is(err, pkgdomain.ErrDeclined) {
		t.Errorf("a list: %v", err)
	}
}

// A user's login may have capitals, and their scope doesn't.
func TestNPMScopeOfALogin(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.do("Zed", orgdomain.UserCreated{Login: "Zed"})
	w.do("Zed", pkgtest.NPM("@zed/web", "1.0.0", "", "a"))
	if got := (pkgdomain.Name{Kind: pkgdomain.NPM, Owner: "Zed", Name: "web"}).String(); got != "@zed/web" {
		t.Error(got)
	}
}
