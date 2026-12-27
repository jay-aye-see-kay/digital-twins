package blob_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
)

func newStore(t *testing.T) (*blob.Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blobs")
	return openStore(t, dir), dir
}

func openStore(t *testing.T, dir string) *blob.Store {
	t.Helper()
	s, err := blob.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

// files are the regular files under dir.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			out = append(out, strings.TrimPrefix(path, dir+string(filepath.Separator)))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func read(t *testing.T, s *blob.Store, d digest.Digest) []byte {
	t.Helper()
	f, err := s.Open(d)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // a read-only file
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPutThenOpen(t *testing.T) {
	t.Parallel()
	s, dir := newStore(t)
	const hello = "sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	for range 2 { // a second copy changes nothing
		if err := s.Put(hello, 5, strings.NewReader("hello")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Put(digest.FromString(""), -1, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, s, hello); string(got) != "hello" {
		t.Errorf("read %q", got)
	}
	if size, err := s.Stat(hello); err != nil || size != 5 {
		t.Errorf("Stat = %d, %v", size, err)
	}
	want := []string{
		"sha256/2c/2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
		"sha256/e3/e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
	}
	if got := files(t, dir); !reflect.DeepEqual(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
}

var errGone = errors.New("connection reset")

// What doesn't arrive whole and right leaves no file at all, under a digest or
// as an upload.
func TestPutRefuses(t *testing.T) {
	t.Parallel()
	hello := digest.FromString("hello")
	for name, tt := range map[string]struct {
		digest digest.Digest
		size   int64
		body   io.Reader
		want   error
	}{
		"other bytes":                 {hello, 5, strings.NewReader("jello"), blob.ErrMismatch},
		"other bytes, size not known": {hello, -1, strings.NewReader("hello!"), blob.ErrMismatch},
		"too short":                   {hello, 6, strings.NewReader("hello"), blob.ErrMismatch},
		"too long":                    {hello, 5, strings.NewReader("hello!"), blob.ErrMismatch},
		"cut":                         {hello, 5, io.MultiReader(strings.NewReader("hel"), iotest.ErrReader(errGone)), blob.ErrCut},
		"cut after its last byte":     {hello, -1, io.MultiReader(strings.NewReader("hello"), iotest.ErrReader(errGone)), blob.ErrCut},
		"no digest":                   {"", 5, strings.NewReader("hello"), blob.ErrDigest},
		"a path":                      {"sha256:../../../../etc/passwd", 5, strings.NewReader("hello"), blob.ErrDigest},
		"capitals":                    {digest.Digest("sha256:" + strings.ToUpper(hello.Encoded())), 5, strings.NewReader("hello"), blob.ErrDigest},
		"another algorithm":           {digest.Digest("sha512:" + strings.Repeat("a", 128)), 5, strings.NewReader("hello"), blob.ErrDigest},
	} {
		s, dir := newStore(t)
		if err := s.Put(tt.digest, tt.size, tt.body); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
		if got := files(t, dir); len(got) != 0 {
			t.Errorf("%s: left %v", name, got)
		}
	}
}

func TestAskingForWhatIsNotThere(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	for d, want := range map[digest.Digest]error{digest.FromString("nothing"): blob.ErrMissing, "sha256:": blob.ErrDigest, "x": blob.ErrDigest} {
		_, statErr := s.Stat(d)
		_, openErr := s.Open(d)
		_, refErr := s.Ref(d)
		for _, err := range []error{statErr, openErr, refErr} {
			if !errors.Is(err, want) {
				t.Errorf("%q: %v, want %v", d, err, want)
			}
		}
	}
}

// An upload is written in pieces, by a client that says the digest at the end.
func TestUpload(t *testing.T) {
	t.Parallel()
	s, dir := newStore(t)
	begin := func(pieces ...string) *blob.Upload {
		u, err := s.Upload()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pieces {
			if _, err := io.WriteString(u, p); err != nil {
				t.Fatal(err)
			}
		}
		return u
	}
	u := begin("hel", "lo")
	if u.Size() != 5 || u.Digest() != digest.FromString("hello") {
		t.Errorf("size %d, digest %s", u.Size(), u.Digest())
	}
	if err := u.Commit(u.Digest()); err != nil {
		t.Fatal(err)
	}
	u.Cancel() // too late: the blob stays
	if got := read(t, s, digest.FromString("hello")); string(got) != "hello" {
		t.Errorf("read %q", got)
	}

	begin("never mind").Cancel()
	if err := begin("one").Commit(digest.FromString("other")); !errors.Is(err, blob.ErrMismatch) {
		t.Errorf("a wrong digest: %v", err)
	}
	if got := files(t, dir); len(got) != 1 {
		t.Errorf("files %v, want the one blob", got)
	}

	left := begin("left behind")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dir); len(got) != 1 {
		t.Errorf("files after Close %v, want the one blob", got)
	}
	if err := left.Commit(left.Digest()); !errors.Is(err, blob.ErrStore) {
		t.Errorf("commit after Close: %v", err)
	}
}

// Two twins on one directory, each with many clients, some sending the same
// blob at once. Run with -race.
func TestStoresShareADirectory(t *testing.T) {
	t.Parallel()
	a, dir := newStore(t)
	b := openStore(t, dir)
	var wg sync.WaitGroup
	for i := range 32 {
		s := []*blob.Store{a, b}[i%2]
		data := bytes.Repeat([]byte{byte(i / 8)}, 100_000)
		wg.Go(func() {
			d := digest.FromBytes(data)
			if err := s.Put(d, int64(len(data)), bytes.NewReader(data)); err != nil {
				t.Error(err)
				return
			}
			f, err := s.Open(d)
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close() //nolint:errcheck // a read-only file
			if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, data) {
				t.Errorf("read %d bytes, %v", len(got), err)
			}
		})
	}
	wg.Wait()
	if got := files(t, dir); len(got) != 4 {
		t.Errorf("files %v, want 4 blobs", got)
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	atMax, over := bytes.Repeat([]byte("a"), blob.InlineMax), bytes.Repeat([]byte("b"), blob.InlineMax+1)
	large := blob.NewRef(over)
	if err := s.Put(large.Digest, large.Size, bytes.NewReader(over)); err != nil {
		t.Fatal(err)
	}
	with := func(r blob.Ref, change func(*blob.Ref)) blob.Ref { change(&r); return r }
	small := blob.NewRef([]byte("hello"))
	for name, tt := range map[string]struct {
		ref blob.Ref
		// store and none are what a store, and InlineOnly, say.
		store, none error
	}{
		"small":                   {small, nil, nil},
		"empty":                   {blob.NewRef(nil), nil, nil},
		"the largest inline":      {blob.NewRef(atMax), nil, nil},
		"stored":                  {large, nil, blob.ErrMissing},
		"not stored":              {blob.NewRef(append(over, 'c')), blob.ErrMissing, blob.ErrMissing},
		"stored, of another size": {with(large, func(r *blob.Ref) { r.Size++ }), blob.ErrMismatch, blob.ErrMissing},
		"large with data":         {with(large, func(r *blob.Ref) { r.Data = over }), blob.ErrInline, blob.ErrInline},
		"small with no data":      {with(small, func(r *blob.Ref) { r.Data = nil }), blob.ErrInline, blob.ErrInline},
		"small, of another size":  {with(small, func(r *blob.Ref) { r.Size++ }), blob.ErrMismatch, blob.ErrMismatch},
		"small, of other data":    {with(small, func(r *blob.Ref) { r.Data = []byte("jello") }), blob.ErrMismatch, blob.ErrMismatch},
		"a size below 0":          {with(small, func(r *blob.Ref) { r.Size = -1 }), blob.ErrMismatch, blob.ErrMismatch},
		"no digest":               {with(small, func(r *blob.Ref) { r.Digest = "" }), blob.ErrDigest, blob.ErrDigest},
	} {
		if err := s.Check(tt.ref); !errors.Is(err, tt.store) {
			t.Errorf("%s: the store says %v, want %v", name, err, tt.store)
		}
		if err := (blob.InlineOnly{}).Check(tt.ref); !errors.Is(err, tt.none) {
			t.Errorf("%s: with no store %v, want %v", name, err, tt.none)
		}
	}
}

func TestBytes(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	small, over := []byte("hello"), bytes.Repeat([]byte("b"), blob.InlineMax+1)
	large := blob.NewRef(over)
	if _, err := s.Bytes(large); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("before it is stored: %v", err)
	}
	if err := s.Put(large.Digest, large.Size, bytes.NewReader(over)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Bytes(large); err != nil || !bytes.Equal(got, over) {
		t.Errorf("%d bytes of a stored blob, %v", len(got), err)
	}
	if _, err := (blob.InlineOnly{}).Bytes(large); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("with no store: %v", err)
	}
	for _, src := range []blob.Source{s, blob.InlineOnly{}} {
		if got, err := src.Bytes(blob.NewRef(small)); err != nil || !bytes.Equal(got, small) {
			t.Errorf("%T: inline %q, %v", src, got, err)
		}
	}
}

// A file is read where one likes, whether the blob is in its ref, stored or on offer.
func TestFile(t *testing.T) {
	t.Parallel()
	s, _ := newStore(t)
	over := append(bytes.Repeat([]byte("b"), blob.InlineMax), "end"...)
	large := blob.NewRef(over)
	end := func(src blob.Source, r blob.Ref) (string, error) {
		f, err := src.File(r)
		if err != nil {
			return "", err //nolint:wrapcheck // a test's
		}
		part := make([]byte, 3)
		_, err = f.ReadAt(part, r.Size-3)
		return string(part), errors.Join(err, f.Close())
	}
	for _, src := range []blob.Source{s, blob.InlineOnly{}} {
		if got, err := end(src, blob.NewRef([]byte("the end"))); err != nil || got != "end" {
			t.Errorf("%T: inline %q, %v", src, got, err)
		}
		if _, err := src.File(large); !errors.Is(err, blob.ErrMissing) {
			t.Errorf("%T: what isn't there: %v", src, err)
		}
	}
	_, withdraw := s.Offer(over)
	if got, err := end(s, large); err != nil || got != "end" {
		t.Errorf("on offer: %q, %v", got, err)
	}
	withdraw()
	if err := s.Put(large.Digest, large.Size, bytes.NewReader(over)); err != nil {
		t.Fatal(err)
	}
	if got, err := end(s, large); err != nil || got != "end" {
		t.Errorf("stored: %q, %v", got, err)
	}
}

// A ref from the store is the one made from the bytes, and reads back from an
// event as it was.
func TestRef(t *testing.T) {
	t.Parallel()
	s, dir := newStore(t)
	for _, data := range [][]byte{nil, []byte("hello"), bytes.Repeat([]byte("a"), blob.InlineMax), bytes.Repeat([]byte("a"), blob.InlineMax+1)} {
		if err := s.Put(digest.FromBytes(data), -1, bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
		got, err := s.Ref(digest.FromBytes(data))
		if want := blob.NewRef(data); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%d bytes: ref of %d bytes with %d of data, %v", len(data), got.Size, len(got.Data), err)
		}
		line, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var again blob.Ref
		if err := json.Unmarshal(line, &again); err != nil || !reflect.DeepEqual(again, got) {
			t.Errorf("%d bytes: the ref doesn't read back: %v", len(data), err)
		}
	}
	line, err := json.Marshal(blob.NewRef([]byte("hello")))
	if want := `{"digest":"sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824","size":5,"data":"aGVsbG8="}`; err != nil || string(line) != want {
		t.Errorf("a ref is %s, %v; want %s", line, err, want)
	}

	// Keep stores inline bytes, and what has none is left alone.
	before := len(files(t, dir))
	for _, r := range []blob.Ref{blob.NewRef([]byte("kept")), blob.NewRef([]byte("kept")), {Digest: digest.FromString("large"), Size: blob.InlineMax + 1}} {
		if err := s.Keep(r); err != nil {
			t.Error(err)
		}
	}
	if got := files(t, dir); len(got) != before+1 {
		t.Errorf("%d files after keeping one, from %d", len(got), before)
	}
	if got := read(t, s, digest.FromString("kept")); string(got) != "kept" {
		t.Errorf("kept %q", got)
	}
}

func TestNewFailsWhereItCannotWrite(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := blob.New(filepath.Join(file, "blobs")); !errors.Is(err, blob.ErrStore) {
		t.Errorf("error = %v, want ErrStore", err)
	}
}

// A document on offer is there for an event to name, and in the store only once
// the event is recorded.
func TestOffer(t *testing.T) {
	t.Parallel()
	s, dir := newStore(t)
	data := bytes.Repeat([]byte("m"), blob.InlineMax+1)
	ref, withdraw := s.Offer(data)
	if err := s.Check(ref); err != nil {
		t.Errorf("on offer: %v", err)
	}
	if got, err := s.Bytes(ref); err != nil || !bytes.Equal(got, data) {
		t.Errorf("on offer: %d bytes, %v", len(got), err)
	}
	if _, err := s.Stat(ref.Digest); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("on offer it is stored: %v", err)
	}
	withdraw()
	if err := errors.Join(s.Check(ref), s.Keep(ref)); !errors.Is(err, blob.ErrMissing) || len(files(t, dir)) != 0 {
		t.Errorf("withdrawn: %v, %v", err, files(t, dir))
	}

	ref, withdraw = s.Offer(data)
	if err := s.Keep(ref); err != nil {
		t.Fatal(err)
	}
	withdraw()
	if err := s.Check(ref); err != nil || !bytes.Equal(read(t, s, ref.Digest), data) {
		t.Errorf("kept: %v", err)
	}
	small, withdraw := s.Offer([]byte("small"))
	withdraw()
	if err := s.Check(small); err != nil || string(small.Data) != "small" {
		t.Errorf("a small one is %+v, %v", small, err)
	}
}
