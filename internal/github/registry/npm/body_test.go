package npm_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
)

func newStore(t *testing.T) (store *blob.Store, dir string) {
	t.Helper()
	dir = t.TempDir()
	store, err := blob.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store, dir
}

// files are how many the store has, whole or not.
func files(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// body is what libnpmpublish 11 sends for a publish: these members, in this order.
func body(p pkgdomain.NPMVersionPublished) string {
	name, manifest := p.Package, string(p.Manifest)
	data := base64.StdEncoding.EncodeToString(p.Tarball.Data)
	length, err := json.Marshal(p.Tarball.Size)
	if err != nil {
		panic(err) // a number
	}
	return `{"_id":"` + name + `","name":"` + name + `","dist-tags":{"latest":"` + p.Version + `"},"versions":{"` + p.Version + `":` + manifest + `},"access":null,` +
		`"_attachments":{"` + name + `-` + p.Version + `.tgz":{"content_type":"application/octet-stream","data":"` + data + `","length":` + string(length) + `}}}`
}

// web is the package that the tests' bodies are of.
func web(t *testing.T) pkgdomain.Name {
	t.Helper()
	return named(t, "@acme/web")
}

func named(t *testing.T, name string) pkgdomain.Name {
	t.Helper()
	n, err := pkgdomain.ParseName(pkgdomain.NPM, name)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestReadPublish(t *testing.T) {
	t.Parallel()
	good := pkgtest.NPM("@acme/web", "1.0.0", "", strings.Repeat("a tarball ", 1000), "latest")
	usual := body(good)
	start := strings.Index(usual, `"_attachments"`)
	attachments := usual[start : len(usual)-1]
	for name, text := range map[string]string{
		"as npm sends it":       usual,
		"the tarball first":     "{" + attachments + "," + usual[1:start-1] + "}",
		"escaped, and spaced":   strings.ReplaceAll(strings.NewReplacer(`,"`, " ,\n\t\"", `":`, `" : `, `_attachments`, `_attachm\u0065nts`, `+`, `\u002b`).Replace(usual), "/", `\/`),
		"with something nested": strings.Replace(usual, `"access":null`, `"access":[{"data":"x","_attachments":{"a":{"data":"}]\\\""}}},-1.5e3,true,[]]`, 1),
	} {
		for _, slowly := range []bool{false, true} {
			store, _ := newStore(t)
			var in io.Reader = strings.NewReader(text)
			if slowly {
				in = iotest.OneByteReader(in)
			}
			p, err := npm.ReadPublish(in, store, web(t))
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			ev := p.Event()
			var got, want any
			if err := errors.Join(json.Unmarshal(ev.Manifest, &got), json.Unmarshal(good.Manifest, &want)); err != nil {
				t.Fatal(err)
			}
			wantJSON, gotJSON := mustJSON(t, want), mustJSON(t, got)
			if ev.Package != good.Package || ev.Version != good.Version || strings.Join(ev.Tags, " ") != "latest" || gotJSON != wantJSON ||
				ev.Tarball.Digest != good.Tarball.Digest || !bytes.Equal(ev.Tarball.Data, good.Tarball.Data) {
				t.Errorf("%s: %+v", name, ev)
			}
			if _, ok := p.Members["access"]; !ok || p.Members["_attachments"] != nil {
				t.Errorf("%s: members %v", name, p.Members)
			}
			if size, err := store.Stat(ev.Tarball.Digest); err != nil || size != good.Tarball.Size {
				t.Errorf("%s: stored %d, %v", name, size, err)
			}
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Whatever is refused leaves nothing in the store.
func TestReadPublishRefusals(t *testing.T) {
	t.Parallel()
	good := pkgtest.NPM("@acme/web", "1.0.0", "", "a", "latest")
	usual := body(good)
	data := base64.StdEncoding.EncodeToString(good.Tarball.Data)
	swap := func(was, is string) string {
		if !strings.Contains(usual, was) {
			panic("no " + was)
		}
		return strings.Replace(usual, was, is, 1)
	}
	for name, tt := range map[string]struct {
		body string
		want error
	}{
		"nothing":                     {"", npm.ErrBody},
		"a list":                      {"[]", npm.ErrBody},
		"cut in the tarball":          {usual[:strings.Index(usual, data)+100], npm.ErrBody},
		"cut at the end":              {usual[:len(usual)-1], npm.ErrBody},
		"something after":             {usual + "{}", npm.ErrBody},
		"a member with no value":      {swap(`"access":null`, `"access":`), npm.ErrBody},
		"a word that isn't one":       {swap(`"access":null`, `"access":nil`), npm.ErrBody},
		"brackets that don't match":   {swap(`"access":null`, `"access":[}`), npm.ErrBody},
		"a member twice":              {swap(`"access":null`, `"name":"@acme/web"`), npm.ErrBody},
		"not base64":                  {swap(data, "!"+data[1:]), npm.ErrBody},
		"base64 cut short":            {swap(data, data[:len(data)-1]), npm.ErrBody},
		"base64 after its padding":    {swap(data, "QQ=="+data), npm.ErrBody},
		"a line's end in the base64":  {swap(data, data[:4]+"\n"+data[4:]), npm.ErrBody},
		"an escape in the base64":     {swap(data, data[:4]+`\n`+data[4:]), npm.ErrBody},
		"a tarball that is a number":  {swap(`"`+data+`"`, "1"), npm.ErrBody},
		"another length":              {swap(`"length":`, `"length":1`), npm.ErrBody},
		"another tarball":             {swap(data, "QUJD"), npm.ErrBody}, // by its length
		"no length, another tarball":  {strings.Replace(swap(data, "QUJD"), `"length"`, `"size"`, 1), pkgdomain.ErrManifest},
		"another name":                {swap(`"name":"@acme/web"`, `"name":"@acme/other"`), pkgdomain.ErrManifest},
		"another package":             {strings.ReplaceAll(usual, "@acme/web", "@acme/other"), npm.ErrBody},
		"no tarball":                  {`{"name":"@acme/web","versions":{}}`, pkgdomain.ErrDeclined},
		"an attachment with no data":  {swap(`"data"`, `"date"`), pkgdomain.ErrDeclined},
		"provenance":                  {swap(`"_attachments":{`, `"_attachments":{"b":{"data":""},`), pkgdomain.ErrDeclined},
		"no version":                  {swap(`"versions"`, `"version"`), pkgdomain.ErrDeclined},
		"a tag on another version":    {swap(`"latest":"1.0.0"`, `"latest":"0.9.0"`), pkgdomain.ErrDeclined},
		"more than a manifest's room": {swap(`"access":null`, `"readme":"`+strings.Repeat("a", 5<<20)+`"`), pkgdomain.ErrDeclined},
	} {
		store, dir := newStore(t)
		if _, err := npm.ReadPublish(strings.NewReader(tt.body), store, web(t)); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
		if n := files(t, dir); n != 0 {
			t.Errorf("%s: %d files left in the store", name, n)
		}
	}

	// A connection that fails isn't a body that is wrong.
	store, dir := newStore(t)
	cut := io.MultiReader(strings.NewReader(usual[:strings.Index(usual, data)+100]), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err := npm.ReadPublish(cut, store, web(t)); !errors.Is(err, blob.ErrCut) || errors.Is(err, npm.ErrBody) || files(t, dir) != 0 {
		t.Errorf("cut off: %v", err)
	}
}

// large is a publish of a tarball of that many bytes, made as it is read, with
// the tarball before the rest or after it.
func large(t *testing.T, size int64, tarballFirst bool) io.Reader {
	t.Helper()
	h := pkgdomain.NewDistHash()
	if _, err := io.Copy(h, blobtest.NewPattern(size)); err != nil {
		t.Fatal(err)
	}
	dist := h.Dist()
	data, encoded := io.Pipe()
	go func() {
		enc := base64.NewEncoder(base64.StdEncoding, encoded)
		_, err := io.Copy(enc, blobtest.NewPattern(size))
		encoded.CloseWithError(errors.Join(err, enc.Close()))
	}()
	t.Cleanup(func() {
		if err := data.Close(); err != nil {
			t.Error(err)
		}
	})
	attachments := []io.Reader{strings.NewReader(`"_attachments":{"w.tgz":{"data":"`), data, strings.NewReader(`"}}`)}
	rest := strings.NewReader(`"name":"@acme/web","dist-tags":{"latest":"1.0.0"},"versions":{"1.0.0":{"name":"@acme/web","version":"1.0.0","dist":{"shasum":"` +
		dist.Shasum + `","integrity":"` + dist.Integrity + `"}}}`)
	parts := []io.Reader{rest, strings.NewReader(","), io.MultiReader(attachments...)}
	if tarballFirst {
		slices.Reverse(parts)
	}
	return io.MultiReader(strings.NewReader("{"), io.MultiReader(parts...), strings.NewReader("}"))
}

// TestLargePublish: a tarball of 200 MB goes to the store without being held,
// wherever it is in the document. It bounds all that is allocated, by the reader
// and by what makes the body. It isn't parallel: a test beside it would be
// measured too.
func TestLargePublish(t *testing.T) { //nolint:paralleltest // it measures the process
	const (
		size  = 200 << 20
		bound = 2 << 20
	)
	want := blobtest.PatternDigest(t, size)
	for _, first := range []bool{false, true} {
		store, _ := newStore(t)
		in := large(t, size, first)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		p, err := npm.ReadPublish(in, store, web(t))
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		if p.Tarball.Digest != want || p.Tarball.Size != size || p.Tarball.Data != nil {
			t.Errorf("tarball %+v", p.Tarball)
		}
		allocated := after.TotalAlloc - before.TotalAlloc
		t.Logf("the tarball first %t: %d MiB read, %d KiB allocated", first, size>>20, allocated>>10)
		if allocated > bound {
			t.Errorf("%d bytes allocated for a tarball of %d, want %d at most", allocated, size, bound)
		}
	}
}

// One of 256 MB is refused before the rest of it is read.
func TestTooLargePublish(t *testing.T) { //nolint:paralleltest // beside TestLargePublish it would be measured
	store, dir := newStore(t)
	in := large(t, pkgdomain.MaxTarball+(1<<20), false)
	if _, err := npm.ReadPublish(in, store, web(t)); !errors.Is(err, pkgdomain.ErrTooLarge) || files(t, dir) != 0 {
		t.Errorf("%v, with %d files left", err, files(t, dir))
	}
	if left, err := io.Copy(io.Discard, in); err != nil || left == 0 {
		t.Errorf("%d bytes were left to read, %v", left, err)
	}
}
