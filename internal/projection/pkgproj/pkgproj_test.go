package pkgproj_test

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// fixture is a log and its projection.
type fixture struct {
	t      *testing.T
	log    *eventlog.Log
	store  *blob.Store
	proj   *projection.Projection
	reader *pkgproj.Reader
	now    time.Time
	// owner is acme's, whom pkg reads as.
	owner orgproj.Viewer
}

func newProjection(t *testing.T, store *blob.Store) *projection.Projection {
	t.Helper()
	p, err := projection.New(orgproj.New(), consistproj.New(), prproj.New(), pkgproj.New(store))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	return p
}

// newWorld is alice, who owns acme, with bob a member and the repository api. An
// event is a second after the one before.
func newWorld(t *testing.T) *fixture {
	t.Helper()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.New(nil, domains.With(store))
	if err != nil {
		t.Fatal(err)
	}
	p := newProjection(t, store)
	l.Subscribe(p)
	w := &fixture{t: t, log: l, store: store, proj: p, reader: pkgproj.NewReader(p), now: start(), owner: "alice"}
	p.Bind(func() (time.Time, error) { return w.now, nil })
	w.do(orgdomain.UserCreated{Login: "alice"})
	w.as("bob", orgdomain.UserCreated{Login: "bob"})
	w.do(orgdomain.OrgCreated{Login: "acme"})
	w.do(orgdomain.MemberInvited{Org: "acme", Invitee: "bob", Role: orgdomain.RoleMember})
	w.as("bob", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"})
	w.do(orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private})
	return w
}

func (w *fixture) as(actor string, p eventlog.Payload) eventlog.Event {
	w.t.Helper()
	w.now = w.now.Add(time.Second)
	ev, err := w.log.Append(eventlog.Draft{Actor: actor, At: w.now, Payload: p})
	if err != nil {
		w.t.Fatalf("%s %T: %v", actor, p, err)
	}
	return ev
}

func (w *fixture) do(p eventlog.Payload) eventlog.Event { w.t.Helper(); return w.as("alice", p) }

func (w *fixture) pkg(name string) pkgproj.Package {
	w.t.Helper()
	p, err := w.reader.Package(w.t.Context(), w.owner, container(name))
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

// version is acme/api/web's with the digest.
func (w *fixture) version(d digest.Digest) pkgproj.Version {
	w.t.Helper()
	v, err := w.reader.VersionByName(w.t.Context(), "alice", container("api/web"), d.String())
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func (w *fixture) dump(p *projection.Projection) string {
	w.t.Helper()
	s, err := p.Dump(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func container(name string) pkgdomain.Name {
	return pkgdomain.Name{Kind: pkgdomain.Container, Owner: "acme", Name: name}
}

func TestEveryPackageEventTypeIsHandled(t *testing.T) {
	t.Parallel()
	payloads := pkgdomain.New(orgdomain.New(), blob.InlineOnly{}).Payloads()
	want := make([]eventlog.Type, 0, len(payloads))
	for _, p := range payloads {
		want = append(want, p.EventType())
	}
	slices.Sort(want)
	if got := pkgproj.New(blob.InlineOnly{}).Types(); !slices.Equal(got, want) {
		t.Errorf("handles %v, want %v", got, want)
	}
}

// TestStory is the card's: a tagged image, an index and a moved tag, as each
// event leaves them, rebuilt the same and saved to the same bytes.
func TestStory(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	large := pkgtest.Large('l')
	if err := w.store.Put(digest.FromBytes(large), -1, bytes.NewReader(large)); err != nil {
		t.Fatal(err)
	}
	amd := pkgtest.Image("acme/api/web", "1", map[string]string{
		v1.AnnotationDescription: "The web", v1.AnnotationLicenses: "MIT",
	}, large, []byte("top"), []byte("top"))
	arm := pkgtest.Image("ACME/api/web", "", nil, []byte("arm"))
	index := pkgtest.Index("acme/api/web", "1", map[string]string{v1.AnnotationSource: "https://github.com/acme/api"}, amd, arm)

	first := w.do(amd)
	p := w.pkg("api/web")
	if p.ID != first.Seq || p.Owner.Login != "acme" || p.Name != "api/web" || p.Visibility != pkgproj.Private || p.RepoID != nil ||
		p.Versions != 1 || p.Publisher.Login != "alice" || !p.CreatedAt.Equal(first.At) || !p.UpdatedAt.Equal(first.At) {
		t.Errorf("published: %+v", p)
	}
	want := pkgproj.Version{
		ID: first.Seq, PackageID: p.ID, Name: amd.Manifest.Digest.String(), Description: new("The web"), License: new("MIT"),
		Tags: []string{"1"}, Publisher: p.Publisher, CreatedAt: first.At, UpdatedAt: first.At,
		Container: &pkgproj.Manifest{Digest: amd.Manifest.Digest, MediaType: v1.MediaTypeImageManifest, Size: amd.Manifest.Size},
	}
	if got := w.version(amd.Manifest.Digest); !reflect.DeepEqual(got, want) {
		t.Errorf("version %+v, want %+v", got, want)
	}

	// Pushed as it is, nothing moves.
	w.do(amd)
	if got := w.version(amd.Manifest.Digest); !reflect.DeepEqual(got, want) || !w.pkg("api/web").UpdatedAt.Equal(first.At) {
		t.Errorf("pushed again: %+v", got)
	}

	// The index, pushed last, takes the tag and links the package.
	armPush := w.do(arm)
	indexPush := w.do(index)
	repo := w.log.Events()[5].Seq
	if p = w.pkg("api/web"); p.Versions != 3 || p.RepoID == nil || *p.RepoID != repo || !p.UpdatedAt.Equal(indexPush.At) {
		t.Errorf("with an index: %+v", p)
	}
	if got := w.version(amd.Manifest.Digest); len(got.Tags) != 0 || !got.UpdatedAt.Equal(first.At) {
		t.Errorf("the version its tag left: %+v", got)
	}
	if got, err := w.reader.VersionByTag(t.Context(), "alice", container("api/web"), "1"); err != nil || got.ID != indexPush.Seq || got.Container.MediaType != v1.MediaTypeImageIndex {
		t.Errorf("the tag is on %+v, %v", got, err)
	}

	// Back it goes, with another beside it.
	amd.Tag = "0"
	w.do(amd)
	amd.Tag = "1"
	moved := w.do(amd)
	if got := w.version(amd.Manifest.Digest); !slices.Equal(got.Tags, []string{"0", "1"}) || !got.UpdatedAt.Equal(moved.At) || !got.CreatedAt.Equal(first.At) {
		t.Errorf("the tag moved back: %+v", got)
	}
	if got := w.version(arm.Manifest.Digest); !got.UpdatedAt.Equal(armPush.At) {
		t.Errorf("a version nothing touched: %+v", got)
	}

	w.checkReplay()
}

// checkReplay rebuilds the projection, and saves the log and loads it.
func (w *fixture) checkReplay() {
	w.t.Helper()
	was := w.dump(w.proj)
	rebuilt := newProjection(w.t, w.store)
	if err := rebuilt.Rebuild(w.log.Events()); err != nil {
		w.t.Fatal(err)
	}
	if got := w.dump(rebuilt); got != was {
		w.t.Errorf("rebuilt\n%s\nwant\n%s", got, was)
	}
	var saved, again bytes.Buffer
	if err := w.log.Save(&saved); err != nil {
		w.t.Fatal(err)
	}
	l, err := eventlog.Load(bytes.NewReader(saved.Bytes()), nil, domains.With(w.store))
	if err != nil {
		w.t.Fatal(err)
	}
	if err := l.Save(&again); err != nil {
		w.t.Fatal(err)
	}
	if !bytes.Equal(saved.Bytes(), again.Bytes()) {
		w.t.Error("a loaded log is saved to other bytes")
	}
}

func TestLinks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	source := map[string]string{v1.AnnotationSource: "https://github.com/acme/api"}
	api := w.log.Events()[5].Seq
	linked := func(when, name string, want bool) {
		t.Helper()
		p := w.pkg(name)
		if (p.RepoID != nil) != want || want && *p.RepoID != api {
			t.Errorf("%s: linked to %v", when, p.RepoID)
		}
	}
	w.do(pkgtest.Image("acme/web", "", source))
	linked("by its label", "web", true)
	at := w.pkg("web").UpdatedAt
	w.do(pkgdomain.PackageUnlinked{Kind: pkgdomain.Container, Package: "acme/web"})
	w.do(pkgtest.Image("acme/web", "", source, []byte("another")))
	linked("unlinked, then pushed to", "web", false)
	at2 := w.pkg("web").UpdatedAt
	w.do(pkgdomain.PackageLinked{Kind: pkgdomain.Container, Package: "acme/web", Repo: "acme/api"})
	linked("in its settings", "web", true)
	if got := w.pkg("web").UpdatedAt; !got.Equal(at2) || !at2.After(at) {
		t.Errorf("updated_at %s, %s, %s", at, at2, got)
	}

	// What isn't an image has annotations; a repository that isn't there is no
	// link, and leaves a later push to make one.
	config := blob.NewRef([]byte("{}"))
	chart := func(repo string) pkgdomain.ContainerManifestPushed {
		m := v1.Manifest{Config: pkgtest.Descriptor("application/vnd.cncf.helm.config.v1+json", config), Layers: []v1.Descriptor{},
			Annotations:   map[string]string{v1.AnnotationSource: "https://github.com/" + repo},
			SchemaVersion: 2}
		return pkgtest.Push("acme/chart", "", v1.MediaTypeImageManifest, m, config)
	}
	w.do(chart("acme/none"))
	linked("to no repository", "chart", false)
	w.do(chart("acme/api"))
	linked("by an annotation", "chart", true)

	w.do(orgdomain.RepoDeleted{Repo: "acme/api"})
	linked("its repository deleted", "web", false)
	w.checkReplay()
}

// pushed is acme/web, pushed as four images with one layer in common, each with a
// tag, and their versions' IDs.
func (w *fixture) pushed(layer []byte) (name pkgdomain.Name, ids [4]int64) {
	w.t.Helper()
	for i, tag := range []string{"b", "a", "B", "c"} {
		ids[i] = w.do(pkgtest.Image("acme/web", tag, nil, layer, []byte(tag))).Seq
	}
	return container("web"), ids
}

func TestTags(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	web, _ := w.pushed(nil)
	for _, tt := range []struct {
		after string
		limit int
		want  string
		more  bool
	}{{"", -1, "B a b c", false}, {"", 2, "B a", true}, {"a", 2, "b c", false}, {"aa", 1, "b", true}, {"", 0, "", true}, {"c", 5, "", false}} {
		tags, more, err := w.reader.Tags(t.Context(), "alice", web, tt.after, tt.limit)
		names := make([]string, len(tags))
		for i, tag := range tags {
			names[i] = tag.Name
		}
		if got := strings.Join(names, " "); err != nil || got != tt.want || more != tt.more {
			t.Errorf("tags after %q, %d of them: %q %v %v", tt.after, tt.limit, got, more, err)
		}
	}
}

func TestPackages(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.pushed(nil)
	w.do(pkgtest.Image("acme/tool", "", nil))
	w.do(pkgtest.Image("alice/web", "", nil))
	for _, tt := range []struct {
		viewer orgproj.Viewer
		owner  string
		q      pkgproj.PackageQuery
		want   string
	}{
		{"alice", "Acme", pkgproj.PackageQuery{}, "acme/web acme/tool"},
		{"Alice", "alice", pkgproj.PackageQuery{Kind: pkgdomain.Container, Visibility: pkgproj.Private}, "alice/web"},
		{"alice", "acme", pkgproj.PackageQuery{Kind: "npm"}, ""},
		{"alice", "acme", pkgproj.PackageQuery{Visibility: pkgproj.Public}, ""},
		{"alice", "nobody", pkgproj.PackageQuery{}, ""},
		{"bob", "acme", pkgproj.PackageQuery{}, ""},
		{"", "alice", pkgproj.PackageQuery{}, ""},
	} {
		tt.q.Page = projection.PageArgs{Size: 10}
		page, err := w.reader.Packages(t.Context(), tt.viewer, tt.owner, tt.q)
		names := make([]string, len(page.Items))
		for i, p := range page.Items {
			names[i] = p.FullName().String()
		}
		if got := strings.Join(names, " "); err != nil || got != tt.want {
			t.Errorf("%q lists %s %+v: %q, want %q, %v", tt.viewer, tt.owner, tt.q, got, tt.want, err)
		}
	}
}

// TestReadsOfWhatIsThere: and each read answers for what isn't there, and for
// what the viewer can't read, alike.
func TestReadsOfWhatIsThere(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t), t.Context()
	layer := []byte("layer")
	d := digest.FromBytes(layer)
	web, ids := w.pushed(layer)
	mine := w.do(pkgtest.Image("alice/web", "", nil, []byte("mine")))

	page, err := w.reader.Versions(ctx, "alice", web, projection.PageArgs{Size: 2, Offset: 2})
	if err != nil || page.Total != 4 || page.HasNext || len(page.Items) != 2 || page.Items[0].ID != ids[1] || page.Items[1].ID != ids[0] {
		t.Errorf("the second page of versions: %+v, %v", page, err)
	}
	version, err := w.reader.VersionByID(ctx, "alice", web, ids[2])
	if err != nil || !slices.Equal(version.Tags, []string{"B"}) {
		t.Fatalf("a version by ID: %+v, %v", version, err)
	}
	if b, err := w.reader.Blob(ctx, "alice", web, d); err != nil || b != (pkgproj.Blob{Digest: d, MediaType: v1.MediaTypeImageLayer, Size: 5}) {
		t.Errorf("blob %+v, %v", b, err)
	}

	missing := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, pkgproj.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, v := range []orgproj.Viewer{"bob", ""} {
		_, err = w.reader.Package(ctx, v, web)
		missing("a package", err)
		_, err = w.reader.Versions(ctx, v, web, projection.PageArgs{Size: 1})
		missing("its versions", err)
		_, err = w.reader.VersionByID(ctx, v, web, ids[0])
		missing("its version", err)
		_, _, err = w.reader.Tags(ctx, v, web, "", -1)
		missing("its tags", err)
		_, err = w.reader.Blob(ctx, v, web, d)
		missing("its blob", err)
	}
	_, err = w.reader.Package(ctx, "alice", container("none"))
	missing("no package", err)
	_, err = w.reader.VersionByTag(ctx, "alice", web, "A")
	missing("no tag", err)
	_, err = w.reader.VersionByID(ctx, "alice", web, mine.Seq)
	missing("another package's version", err)
	_, err = w.reader.Blob(ctx, "alice", web, digest.FromString("mine"))
	missing("another package's blob", err)
	_, err = w.reader.Blob(ctx, "alice", web, version.Container.Digest)
	missing("a manifest as a blob", err)
}
