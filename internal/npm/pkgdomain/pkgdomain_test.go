package pkgdomain_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

type step struct {
	actor string
	p     eventlog.Payload
}

// world is acme, which pays, with ann who owns it and dev; and eve, who is in nothing.
func world(t *testing.T, more ...step) *pkgdomain.Domain {
	t.Helper()
	who := orgdomain.New()
	d := pkgdomain.New(who, pkgdomain.NewTarballs(blob.InlineOnly{}))
	for i, s := range append([]step{
		{"ann", orgdomain.UserCreated{Name: "ann", Email: "ann@acme.test"}}, {"dev", orgdomain.UserCreated{Name: "dev", Email: "dev@acme.test"}},
		{"eve", orgdomain.UserCreated{Name: "eve", Email: "eve@acme.test"}}, {"ann", orgdomain.OrgCreated{Name: "acme", Paid: true}},
		{"ann", orgdomain.OrgMemberSet{Org: "acme", User: "dev", Role: orgdomain.Developer}},
	}, more...) {
		ev := eventlog.Event{Seq: int64(i + 1), At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Actor: s.actor, Payload: s.p}
		var in eventlog.Domain = who
		if _, ok := s.p.(pkgdomain.VersionPublished); ok {
			in = d
		}
		if err := in.Check(ev); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		in.Apply(ev)
	}
	return d
}

func version(t *testing.T, name, number string, change ...func(*pkgdomain.VersionPublished)) pkgdomain.VersionPublished {
	t.Helper()
	packed, err := npmpack.Package{Name: name, Version: number}.Pack("")
	if err != nil {
		t.Fatal(err)
	}
	p := pkgdomain.VersionPublished{Package: name, Version: number, Manifest: packed.Manifest, Tarball: blob.NewRef(packed.Tarball)}
	for _, do := range change {
		do(&p)
	}
	return p
}

// TestRefusals: each reason beside the log's own error, which is all that the API goes by.
func TestRefusals(t *testing.T) {
	t.Parallel()
	d := world(
		t, step{"dev", version(t, "@acme/web", "1.0.0")}, step{"dev", version(t, "@acme/open", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Access = pkgdomain.Public })},
		step{"eve", version(t, "a.b", "1.0.0")},
	)
	access := func(a pkgdomain.Access) func(*pkgdomain.VersionPublished) {
		return func(p *pkgdomain.VersionPublished) { p.Access = a }
	}
	large := make([]byte, blob.InlineMax+1)
	for name, c := range map[string]struct {
		by    string
		p     pkgdomain.VersionPublished
		wants []error
	}{
		"nobody":                       {"zed", version(t, "web", "1.0.0"), []error{eventlog.ErrReference}},
		"a name":                       {"eve", version(t, "Web", "1.0.0"), []error{eventlog.ErrInvalid, pkgdomain.ErrName}},
		"a scope of nobody's":          {"eve", version(t, "@zed/web", "1.0.0"), []error{eventlog.ErrReference, pkgdomain.ErrScope}},
		"another's scope":              {"eve", version(t, "@acme/new", "1.0.0"), []error{eventlog.ErrNotAllowed, pkgdomain.ErrUnseen}},
		"another's restricted package": {"eve", version(t, "@acme/web", "2.0.0"), []error{eventlog.ErrNotAllowed, pkgdomain.ErrUnseen}},
		"another's public package":     {"eve", version(t, "@acme/open", "2.0.0"), []error{eventlog.ErrNotAllowed, pkgdomain.ErrPermission}},
		"a version that is there":      {"ann", version(t, "@acme/web", "1.0.0"), []error{eventlog.ErrExists, pkgdomain.ErrPublished}},
		"another name for it":          {"ann", version(t, "a_b", "1.0.0"), []error{eventlog.ErrNotAllowed, pkgdomain.ErrSimilar}},
		"not paying":                   {"eve", version(t, "@eve/web", "1.0.0"), []error{eventlog.ErrNotAllowed, pkgdomain.ErrPlan}},
		"no scope, and restricted":     {"eve", version(t, "web", "1.0.0", access(pkgdomain.Restricted)), []error{eventlog.ErrInvalid, pkgdomain.ErrUnscoped}},
		"opened by who isn't an owner": {"dev", version(t, "@acme/web", "2.0.0", access(pkgdomain.Public)), []error{eventlog.ErrNotAllowed, pkgdomain.ErrPermission}},
		"no such access":               {"eve", version(t, "web", "1.0.0", access("private")), []error{eventlog.ErrInvalid}},
		"a tag twice":                  {"eve", version(t, "web", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Tags = []string{"a", "a"} }), []error{eventlog.ErrInvalid}},
		"a number too large":           {"eve", version(t, "web", "9007199254740992.0.0"), []error{eventlog.ErrInvalid}},
		"a tarball too large":          {"eve", version(t, "web", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Tarball.Size = pkgdomain.MaxTarball }), []error{eventlog.ErrInvalid, pkgdomain.ErrTooLarge}},
		"a tarball that isn't there":   {"eve", version(t, "web", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Tarball = blob.NewRef(large) }), []error{eventlog.ErrReference, blob.ErrMissing}},
		"another tarball":              {"eve", version(t, "web", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Tarball = version(t, "web", "1.0.1").Tarball }), []error{eventlog.ErrInvalid, pkgdomain.ErrManifest}},
		"no tarball":                   {"eve", version(t, "web", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Tarball = blob.NewRef([]byte("x")) }), []error{eventlog.ErrInvalid, pkgdomain.ErrTarball}},
		"no manifest":                  {"eve", version(t, "web", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Manifest = nil }), []error{eventlog.ErrInvalid, pkgdomain.ErrManifest}},
	} {
		err := d.Check(eventlog.Event{Actor: c.by, Payload: c.p})
		for _, want := range c.wants {
			if !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", name, err, want)
			}
		}
	}
	missing := d.Missing(version(t, "web", "1.0.0", func(p *pkgdomain.VersionPublished) { p.Tarball = blob.NewRef(large) }))
	if len(missing) != 1 {
		t.Errorf("missing: %q", missing)
	}
}

// TestSimilar: names are too alike when only their punctuation differs, of those with no
// scope.
func TestSimilar(t *testing.T) {
	t.Parallel()
	d := world(t, step{"eve", version(t, "react-dom", "1.0.0")}, step{"ann", version(t, "@acme/vue-x", "1.0.0")})
	for name, want := range map[string]string{
		"reactdom": "react-dom", "react.dom": "react-dom", "react_d-om": "react-dom", "react-dom": "", "react-dom2": "", "vuex": "", "@ann/reactdom": "",
	} {
		n, ok := npmdoc.ParseName(name)
		if got := d.Similar(n); !ok || got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestUnder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		tags  []string
		first bool
		want  []string
	}{
		{nil, false, []string{"latest"}}, {nil, true, []string{"latest"}}, {[]string{"next"}, false, []string{"next"}},
		{[]string{"next"}, true, []string{"next", "latest"}}, {[]string{"latest"}, true, []string{"latest"}},
	} {
		if got := (pkgdomain.VersionPublished{Tags: c.tags}).Under(c.first); !slices.Equal(got, c.want) {
			t.Errorf("%v, first %t: %v", c.tags, c.first, got)
		}
	}
}
