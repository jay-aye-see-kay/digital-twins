package pkgdomain_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
)

type world struct {
	t   *testing.T
	log *eventlog.Log
}

// newWorld is alice, who owns acme (with api) and tools of her own, bob, a member
// of acme, and carol, who has pub.
func newWorld(t *testing.T) *world {
	t.Helper()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.New(nil, domains.With(store))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, log: l}
	w.do("alice", orgdomain.UserCreated{Login: "alice"})
	w.do("bob", orgdomain.UserCreated{Login: "bob"})
	w.do("carol", orgdomain.UserCreated{Login: "carol"})
	w.do("alice", orgdomain.OrgCreated{Login: "acme"})
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "bob", Role: orgdomain.RoleMember})
	w.do("bob", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"})
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.RepoCreated{Owner: "alice", Name: "tools", Visibility: orgdomain.Private})
	w.do("carol", orgdomain.RepoCreated{Owner: "carol", Name: "pub", Visibility: orgdomain.Public})
	return w
}

func (w *world) try(actor string, p eventlog.Payload) error {
	_, err := w.log.Append(eventlog.Draft{Actor: actor, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: p})
	return err //nolint:wrapcheck // the log's own, looked at by the test
}

func (w *world) do(actor string, p eventlog.Payload) {
	w.t.Helper()
	if err := w.try(actor, p); err != nil {
		w.t.Fatalf("%s %T: %v", actor, p, err)
	}
}

func source(repo string) map[string]string {
	return map[string]string{v1.AnnotationSource: "https://github.com/" + repo}
}

func TestPushRefusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	good := pkgtest.Image("acme/web", "1", nil, []byte("layer"))
	other := blob.NewRef([]byte("other"))
	config, layer := good.Layers[0], good.Layers[1]
	version := specs.Versioned{SchemaVersion: 2}
	manifest := func(change func(*v1.Manifest)) pkgdomain.ContainerManifestPushed {
		m := v1.Manifest{Versioned: version, Config: pkgtest.Descriptor(v1.MediaTypeImageConfig, config), Layers: []v1.Descriptor{pkgtest.Descriptor(v1.MediaTypeImageLayer, layer)}}
		change(&m)
		return pkgtest.Push("acme/web", "", v1.MediaTypeImageManifest, m, config, layer)
	}
	with := func(change func(*pkgdomain.ContainerManifestPushed)) pkgdomain.ContainerManifestPushed {
		p := good
		change(&p)
		return p
	}
	w.do("alice", pkgtest.Image("acme/there", "", nil))
	inThere := pkgtest.Image("acme/there", "", nil)

	for name, tt := range map[string]struct {
		actor string
		p     pkgdomain.ContainerManifestPushed
		want  []error
	}{
		"nobody":                 {"zoe", good, []error{eventlog.ErrReference}},
		"a member, on another's": {"bob", pkgtest.Image("acme/there", "2", nil), []error{eventlog.ErrNotAllowed}},
		"a new one, no member":   {"carol", good, []error{eventlog.ErrNotAllowed}},
		"another user's":         {"alice", pkgtest.Image("carol/web", "", nil), []error{eventlog.ErrNotAllowed}},
		"no such owner":          {"alice", pkgtest.Image("nobody/web", "", nil), []error{eventlog.ErrReference}},
		"no owner":               {"alice", pkgtest.Image("web", "", nil), []error{eventlog.ErrInvalid}},
		"capitals":               {"alice", pkgtest.Image("acme/Web", "", nil), []error{eventlog.ErrInvalid}},
		"a bad tag":              {"alice", pkgtest.Image("acme/web", "a b", nil), []error{eventlog.ErrInvalid}},
		"a layer not there":      {"alice", pkgtest.Image("acme/web", "", nil, pkgtest.Large('x')), []error{eventlog.ErrReference, blob.ErrMissing}},
		"schema 1": {"alice", with(func(p *pkgdomain.ContainerManifestPushed) {
			p.MediaType = "application/vnd.docker.distribution.manifest.v1+json"
		}), []error{eventlog.ErrInvalid, pkgdomain.ErrDeclined}},
		"another type":                     {"alice", with(func(p *pkgdomain.ContainerManifestPushed) { p.MediaType = pkgdomain.DockerManifest }), []error{pkgdomain.ErrManifest}},
		"an image as an index":             {"alice", with(func(p *pkgdomain.ContainerManifestPushed) { p.MediaType = v1.MediaTypeImageIndex }), []error{pkgdomain.ErrManifest}},
		"a blob left out":                  {"alice", with(func(p *pkgdomain.ContainerManifestPushed) { p.Layers = p.Layers[:1] }), []error{pkgdomain.ErrManifest}},
		"another blob":                     {"alice", with(func(p *pkgdomain.ContainerManifestPushed) { p.Layers = []blob.Ref{config, other} }), []error{pkgdomain.ErrManifest}},
		"not JSON":                         {"alice", with(func(p *pkgdomain.ContainerManifestPushed) { p.Manifest = other }), []error{pkgdomain.ErrManifest}},
		"no version":                       {"alice", manifest(func(m *v1.Manifest) { m.SchemaVersion = 0 }), []error{pkgdomain.ErrManifest}},
		"sha512":                           {"alice", manifest(func(m *v1.Manifest) { m.Layers[0].Digest = digest.SHA512.FromString("layer") }), []error{pkgdomain.ErrDeclined, blob.ErrDigest}},
		"a digest cut short":               {"alice", manifest(func(m *v1.Manifest) { m.Layers[0].Digest = "sha256:00" }), []error{pkgdomain.ErrManifest, blob.ErrDigest}},
		"two sizes":                        {"alice", manifest(func(m *v1.Manifest) { d := m.Layers[0]; d.Size++; m.Layers = append(m.Layers, d) }), []error{pkgdomain.ErrManifest}},
		"a foreign layer":                  {"alice", manifest(func(m *v1.Manifest) { m.Layers[0].URLs = []string{"https://example.com/l"} }), []error{pkgdomain.ErrDeclined}},
		"a config that isn't one":          {"alice", pkgtest.Push("acme/web", "", v1.MediaTypeImageManifest, v1.Manifest{Versioned: version, Config: pkgtest.Descriptor(v1.MediaTypeImageConfig, other), Layers: []v1.Descriptor{}}, other), []error{pkgdomain.ErrDeclined}},
		"docker without its type":          {"alice", pkgtest.Push("acme/web", "", pkgdomain.DockerManifest, v1.Manifest{Versioned: version, Config: pkgtest.Descriptor(pkgdomain.DockerConfig, config), Layers: []v1.Descriptor{}}, config), []error{pkgdomain.ErrManifest}},
		"an index of a new package":        {"alice", pkgtest.Index("acme/web", "", nil, inThere), []error{eventlog.ErrReference, pkgdomain.ErrManifestUnknown}},
		"an index of another package's":    {"alice", pkgtest.Index("acme/there", "", nil, good), []error{eventlog.ErrReference, pkgdomain.ErrManifestUnknown}},
		"another owner's repository":       {"alice", pkgtest.Image("acme/web", "", source("carol/pub")), []error{eventlog.ErrInvalid, pkgdomain.ErrDeclined}},
		"another owner's, that is alice's": {"alice", pkgtest.Image("acme/web", "", source("alice/tools")), []error{pkgdomain.ErrDeclined}},
	} {
		err := w.try(tt.actor, tt.p)
		for _, want := range tt.want {
			if !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", name, err, want)
			}
		}
	}
	w.do("alice", good) // none of them was the good one's fault
}

// A manifest or config too large for the event is read from the store, up to
// MaxDocument.
func TestLargeDocuments(t *testing.T) {
	t.Parallel()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(data []byte) blob.Ref {
		r := blob.NewRef(data)
		if err := store.Put(r.Digest, r.Size, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		return r
	}
	pad := bytes.Repeat([]byte(" "), blob.InlineMax)
	config := put(append([]byte(`{"config":{"Labels":{"a":"b"}}}`), pad...))
	manifest := func(more int) blob.Ref {
		return put(append([]byte(`{"schemaVersion":2,"config":{"mediaType":"`+pkgdomain.DockerConfig+`","digest":"`+config.Digest.String()+`","size":65567},"layers":[]}`), bytes.Repeat(pad, more)...))
	}
	p := pkgdomain.ContainerManifestPushed{Package: "acme/web", MediaType: v1.MediaTypeImageManifest, Manifest: manifest(1), Layers: []blob.Ref{config}}
	if c, err := pkgdomain.Read(p, store); err != nil || c.Labels["a"] != "b" || len(c.Names) != 1 || c.Names[0].Size != config.Size {
		t.Errorf("%+v, %v", c, err)
	}
	p.Manifest = manifest(pkgdomain.MaxDocument / blob.InlineMax)
	if _, err := pkgdomain.Read(p, store); !errors.Is(err, pkgdomain.ErrDeclined) {
		t.Errorf("over MaxDocument: %v", err)
	}
}

func TestLinkRefusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	link := func(repo string) pkgdomain.PackageLinked {
		return pkgdomain.PackageLinked{Kind: pkgdomain.Container, Package: "acme/web", Repo: repo}
	}
	unlink := pkgdomain.PackageUnlinked{Kind: pkgdomain.Container, Package: "acme/web"}
	refused := func(actor string, p eventlog.Payload, want error) {
		t.Helper()
		if err := w.try(actor, p); !errors.Is(err, want) {
			t.Errorf("%s %+v: %v, want %v", actor, p, err, want)
		}
	}
	refused("alice", link("acme/api"), eventlog.ErrReference)
	w.do("alice", pkgtest.Image("acme/web", "", nil))
	refused("alice", unlink, eventlog.ErrReference)
	refused("bob", link("acme/api"), eventlog.ErrNotAllowed)
	refused("alice", link("acme/none"), eventlog.ErrReference)
	refused("alice", link("alice/tools"), pkgdomain.ErrDeclined)
	refused("alice", pkgdomain.PackageLinked{Kind: "maven", Package: "acme/web", Repo: "acme/api"}, eventlog.ErrInvalid)
	w.do("alice", link("ACME/api"))
	refused("alice", link("acme/api"), eventlog.ErrExists)
	refused("bob", unlink, eventlog.ErrNotAllowed)
	// A repository that is deleted lets the package go, and one of the same name
	// is another.
	w.do("alice", orgdomain.RepoDeleted{Repo: "acme/api"})
	refused("alice", unlink, eventlog.ErrReference)
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private})
	refused("alice", unlink, eventlog.ErrReference)
	w.do("alice", link("acme/api"))
	w.do("alice", unlink)
	// A label is asked about only while the package may still be linked by one.
	w.do("alice", pkgtest.Image("acme/web", "", source("carol/pub")))
}

func TestSourceRepo(t *testing.T) {
	t.Parallel()
	for label, want := range map[string]string{
		"https://github.com/acme/api":           "acme/api",
		"http://GitHub.com/Acme/api.git":        "Acme/api",
		"https://github.com/acme/api/":          "acme/api",
		"https://github.com/acme/api/tree/main": "",
		"https://github.com/acme":               "",
		"https://gitlab.com/acme/api":           "",
		"acme/api":                              "",
		"":                                      "",
		"https://github.com/%zz":                "",
	} {
		got, ok := pkgdomain.Contents{Labels: map[string]string{v1.AnnotationSource: label}}.SourceRepo()
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q, %v", label, got, ok)
		}
	}
}
