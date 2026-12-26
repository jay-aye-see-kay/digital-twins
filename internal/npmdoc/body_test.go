package npmdoc_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

// The rest of the reader is held by GitHub's tests of a publish
// (internal/github/registry/npm/body_test.go), which take one attachment.

func newStore(t *testing.T) (store *blob.Store, dir string) {
	t.Helper()
	dir = t.TempDir()
	store, err := blob.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store, dir
}

// stored are the files the store has, whole or not.
func stored(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// bundle is as much of a Sigstore bundle as has what JSON escapes, and characters
// that JavaScript counts otherwise than UTF-8 has bytes.
const bundle = `{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","note":"a \\ in é 😀"}`

// provenance is what libnpmpublish 11 sends for a publish with a bundle: these
// members, in this order.
func provenance(t *testing.T, p npmpack.Package) (body string, packed npmpack.Packed) {
	t.Helper()
	packed, err := p.Pack("http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	file := `"` + p.Name + `-` + p.Version
	return `{"_id":"` + p.Name + `","name":"` + p.Name + `","dist-tags":{"latest":"` + p.Version + `"},"versions":{"` + p.Version + `":` + string(packed.Manifest) + `},"access":"public",` +
		`"_attachments":{` + file + `.tgz":{"content_type":"application/octet-stream","data":"` + base64.StdEncoding.EncodeToString(packed.Tarball) + `","length":` + strconv.Itoa(len(packed.Tarball)) + `},` +
		file + `.sigstore":{"content_type":"application/vnd.dev.sigstore.bundle.v0.3+json","data":` + string(text) + `,"length":83}}}`, packed
}

func limits() npmdoc.Limits {
	return npmdoc.Limits{Attachments: 2, Attachment: 1 << 20, Rest: 1 << 16, Text: npmdoc.Provenance}
}

// A publish of a name with no scope, with a second attachment, gives both.
func TestReadTwoAttachments(t *testing.T) {
	t.Parallel()
	body, packed := provenance(t, npmpack.Package{Name: "web", Version: "1.0.0", Files: []npmpack.File{{Path: "index.js", Content: "1\n"}}})
	at := strings.Index(body, `"_attachments"`)
	for name, text := range map[string]string{
		"as npm sends it":       body,
		"the attachments first": "{" + body[at:len(body)-1] + "," + body[1:at-1] + "}",
	} {
		store, dir := newStore(t)
		doc, refused := npmdoc.Read(iotest.OneByteReader(strings.NewReader(text)), store, limits())
		if refused != nil {
			t.Errorf("%s: %+v", name, refused)
			continue
		}
		var id string
		var versions map[string]json.RawMessage
		if refused := errors.Join(shape(doc.Member("name", &id)), shape(doc.Member("versions", &versions))); refused != nil {
			t.Fatal(refused)
		}
		if n, ok := npmdoc.ParseName(id); !ok || n != (npmdoc.Name{Name: "web"}) {
			t.Errorf("%s: it is of %q", name, id)
		}
		m, refusal := npmdoc.ReadManifest(versions["1.0.0"], id, "1.0.0")
		if refusal != nil {
			t.Fatalf("%s: %+v", name, refusal)
		}
		dist, refusal := m.Dist()
		if refusal != nil {
			t.Fatalf("%s: %+v", name, refusal)
		}
		if len(doc.Attachments) != 2 || doc.Members["_attachments"] != nil {
			t.Fatalf("%s: %+v", name, doc)
		}
		tarball, statement := doc.Attachments[0], doc.Attachments[1]
		if tarball.Name != "web-1.0.0.tgz" || !tarball.HasData() || tarball.Dist != dist || tarball.Size != int64(len(packed.Tarball)) || *tarball.Length != tarball.Size {
			t.Errorf("%s: the tarball is %+v", name, tarball)
		}
		if statement.Name != "web-1.0.0.sigstore" || !statement.HasData() || statement.Size != int64(len(bundle)) || *statement.Length != 83 {
			t.Errorf("%s: the bundle is %+v", name, statement)
		}
		r, err := statement.Commit()
		if err != nil || string(r.Data) != bundle {
			t.Errorf("%s: the bundle is stored as %s, %v", name, r.Data, err)
		}
		// What isn't committed goes, and what is stays.
		if doc.Cancel(); stored(t, dir) != 1 {
			t.Errorf("%s: %d files are left", name, stored(t, dir))
		}
	}
}

func shape(r *npmdoc.BodyRefusal) error {
	if r == nil {
		return nil
	}
	return r.Err
}

// What is refused leaves nothing in the store, the attachments before it included.
func TestReadRefusals(t *testing.T) {
	t.Parallel()
	body, _ := provenance(t, npmpack.Package{Name: "web", Version: "1.0.0"})
	swap := func(was, is string) string {
		if !strings.Contains(body, was) {
			t.Fatalf("no %s", was)
		}
		return strings.Replace(body, was, is, 1)
	}
	before, _, _ := strings.Cut(body, "é")
	with := func(change func(*npmdoc.Limits)) npmdoc.Limits {
		l := limits()
		change(&l)
		return l
	}
	for name, tt := range map[string]struct {
		body   string
		limits npmdoc.Limits
		want   npmdoc.BodyRefusal
	}{
		"one more":             {body, with(func(l *npmdoc.Limits) { l.Attachments = 1 }), npmdoc.BodyRefusal{Reason: npmdoc.BodyAttachments}},
		"none":                 {body, with(func(l *npmdoc.Limits) { l.Attachments = 0 }), npmdoc.BodyRefusal{Reason: npmdoc.BodyAttachments}},
		"a bundle as base64":   {body, with(func(l *npmdoc.Limits) { l.Text = nil }), npmdoc.BodyRefusal{Reason: npmdoc.BodyNotBase64}},
		"too large a tarball":  {body, with(func(l *npmdoc.Limits) { l.Attachment = 100 }), npmdoc.BodyRefusal{Reason: npmdoc.BodyAttachment}},
		"too large a bundle":   {swap(`\"mediaType\"`, strings.Repeat("a", 1<<16)), limits(), npmdoc.BodyRefusal{Reason: npmdoc.BodyRest}},
		"a bundle, a number":   {swap(`"data":"{`, `"data":1,"x":"{`), limits(), npmdoc.BodyRefusal{Reason: npmdoc.BodyMalformed}},
		"a bundle, not UTF-8":  {swap("é", "\xff"), limits(), npmdoc.BodyRefusal{Reason: npmdoc.BodyMalformed}},
		"an attachment twice":  {swap(".sigstore", ".tgz"), limits(), npmdoc.BodyRefusal{Reason: npmdoc.BodyTwice, Member: "web-1.0.0.tgz"}},
		"a length that's text": {swap(`"length":83`, `"length":"83"`), limits(), npmdoc.BodyRefusal{Reason: npmdoc.BodyShape, Member: "_attachments"}},
		"cut in the bundle":    {before, limits(), npmdoc.BodyRefusal{Reason: npmdoc.BodyCutShort}},
		"something after":      {body + "{}", limits(), npmdoc.BodyRefusal{Reason: npmdoc.BodyTrailing}},
	} {
		store, dir := newStore(t)
		doc, got := npmdoc.Read(strings.NewReader(tt.body), store, tt.limits)
		if got == nil || doc != nil {
			t.Errorf("%s: %+v", name, doc)
			continue
		}
		if (got.Err != nil) != (tt.want.Reason == npmdoc.BodyShape) || got.Reason != tt.want.Reason || got.Member != tt.want.Member {
			t.Errorf("%s: %+v, want %+v", name, *got, tt.want)
		}
		if n := stored(t, dir); n != 0 {
			t.Errorf("%s: %d files left in the store", name, n)
		}
	}
}
