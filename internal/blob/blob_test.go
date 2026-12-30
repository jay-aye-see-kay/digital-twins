package blob_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sync"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// long is more than is in memory of a stream, and no whole number of that.
func long() []byte {
	out := make([]byte, 700_000)
	if _, err := io.ReadFull(blobtest.NewPattern(int64(len(out))), out); err != nil {
		panic(err)
	}
	return out
}

func read(t *testing.T, s blob.Source, d digest.Digest) []byte {
	t.Helper()
	f, err := s.Open(d)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// named is the ref of a blob that is there.
func named(r blob.Ref) blob.Ref { return blob.Ref{Digest: r.Digest, Size: r.Size} }

func TestKeepThenRead(t *testing.T) {
	t.Parallel()
	s := blobtest.New(t)
	for _, data := range [][]byte{nil, []byte("hello"), long()} {
		r := blob.NewRef(data)
		if len(data) > 0 {
			if err := s.Keep(named(r)); !errors.Is(err, blob.ErrMissing) {
				t.Errorf("%d bytes, before they are there: %v", len(data), err)
			}
		}
		before := s.Count()
		if err := s.Keep(r, r, named(r)); err != nil { // a second changes nothing
			t.Fatal(err)
		}
		if n := s.Count() - before; n != 1 {
			t.Errorf("%d bytes are %d blobs", len(data), n)
		}
		if size, err := s.Stat(r.Digest); err != nil || size != int64(len(data)) {
			t.Errorf("Stat = %d, %v", size, err)
		}
		for _, r := range []blob.Ref{r, named(r)} {
			if got, err := s.Bytes(r); err != nil || !bytes.Equal(got, data) || !bytes.Equal(read(t, s.Source, r.Digest), data) {
				t.Errorf("read %d bytes of %d, %v", len(got), len(data), err)
			}
		}
	}
}

func TestAskingForWhatIsNotThere(t *testing.T) {
	t.Parallel()
	s := blobtest.New(t)
	for d, want := range map[digest.Digest]error{digest.FromString("nothing"): blob.ErrMissing, "sha256:": blob.ErrDigest, "x": blob.ErrDigest} {
		for _, src := range []blob.Source{s.Source, nil} {
			_, statErr := src.Stat(d)
			_, openErr := src.Open(d)
			for _, err := range []error{statErr, openErr} {
				if !errors.Is(err, want) {
					t.Errorf("%q: %v, want %v", d, err, want)
				}
			}
		}
	}
}

func upload(t *testing.T, s *blobtest.State, pieces ...string) *blob.Upload {
	t.Helper()
	u, err := s.Upload()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pieces {
		if _, err := io.WriteString(u, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := u.Flush(); err != nil {
		t.Fatal(err)
	}
	return u
}

// TestUpload: an upload is nobody's until a write takes it, and none of it is left if none
// does. It goes on where it was, by its ID alone.
func TestUpload(t *testing.T) {
	t.Parallel()
	s := blobtest.New(t)
	u := upload(t, s, "hel")
	if _, err := s.Open(u.Ref().Digest); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("an upload is found: %v", err)
	}
	u, err := s.Resume(u.ID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(u, "lo"); err != nil {
		t.Fatal(err)
	}
	if err := u.Flush(); err != nil {
		t.Fatal(err)
	}
	r := u.Ref()
	if u.Size() != 5 || r.Digest != digest.FromString("hello") || r.Size != 5 {
		t.Errorf("size %d, %+v", u.Size(), r)
	}
	if err := s.Change(func(tx projection.Tx) error {
		again, err := blob.Uploaded(tx.DB, u.ID())
		if err != nil || !reflect.DeepEqual(again, r) {
			t.Errorf("by its ID it is %+v, %v", again, err)
		}
		return err //nolint:wrapcheck // for the test to see
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Bytes(r); err != nil || string(got) != "hello" { // before anybody takes it
		t.Errorf("read %q, %v", got, err)
	}
	if err := errors.Join(s.Keep(r), u.Cancel()); err != nil { // too late: the blob stays
		t.Fatal(err)
	}
	if got := read(t, s.Source, digest.FromString("hello")); string(got) != "hello" {
		t.Errorf("read %q", got)
	}
	if _, err := s.Resume(u.ID()); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("an upload that has ended goes on: %v", err)
	}

	again := upload(t, s, "hello") // which is there
	if err := errors.Join(s.Keep(again.Ref()), again.Cancel(), upload(t, s, "never mind").Cancel()); err != nil {
		t.Fatal(err)
	}
	if n := s.Count(); n != 1 {
		t.Errorf("%d blobs, want the one", n)
	}
	gone := upload(t, s, "x")
	if err := gone.Cancel(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(gone, "y"); err != nil {
		t.Fatal(err)
	}
	if err := gone.Flush(); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("a write after the end: %v", err)
	}
}

// Many clients at once, some sending the same blob. Run with -race.
func TestStreamsBesideEachOther(t *testing.T) {
	t.Parallel()
	s := blobtest.New(t)
	var wg sync.WaitGroup
	for i := range 16 {
		data := bytes.Repeat([]byte{byte(i / 4)}, 600_000)
		wg.Go(func() {
			u, err := s.Upload()
			if err != nil {
				t.Error(err)
				return
			}
			_, err = u.Write(data)
			if err := errors.Join(err, u.Flush()); err != nil {
				t.Error(err)
				return
			}
			if err := errors.Join(s.Keep(u.Ref()), u.Cancel()); err != nil {
				t.Error(err)
				return
			}
			f, err := s.Open(digest.FromBytes(data))
			if err != nil {
				t.Error(err)
				return
			}
			if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, data) {
				t.Errorf("read %d bytes, %v", len(got), err)
			}
		})
	}
	wg.Wait()
	if n := s.Count(); n != 4 {
		t.Errorf("%d blobs, want 4", n)
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	s := blobtest.New(t)
	small, large := blob.NewRef([]byte("hello")), blob.NewRef(long())
	if err := s.Keep(large); err != nil {
		t.Fatal(err)
	}
	with := func(r blob.Ref, change func(*blob.Ref)) blob.Ref { change(&r); return r }
	for name, tt := range map[string]struct {
		ref blob.Ref
		// state and none are what a state, and no source, say.
		state, none error
	}{
		"brought":                 {small, nil, nil},
		"empty":                   {blob.NewRef(nil), nil, nil},
		"brought, and large":      {large, nil, nil},
		"stored":                  {named(large), nil, blob.ErrMissing},
		"not stored":              {named(small), blob.ErrMissing, blob.ErrMissing},
		"stored, of another size": {with(named(large), func(r *blob.Ref) { r.Size++ }), blob.ErrMismatch, blob.ErrMissing},
		"of another size":         {with(small, func(r *blob.Ref) { r.Size++ }), blob.ErrMismatch, blob.ErrMismatch},
		"of other data":           {with(small, func(r *blob.Ref) { r.Data = []byte("jello") }), blob.ErrMismatch, blob.ErrMismatch},
		"a size below 0":          {with(small, func(r *blob.Ref) { r.Size = -1 }), blob.ErrMismatch, blob.ErrMismatch},
		"no digest":               {with(small, func(r *blob.Ref) { r.Digest = "" }), blob.ErrDigest, blob.ErrDigest},
	} {
		if err := s.Check(tt.ref); !errors.Is(err, tt.state) {
			t.Errorf("%s: the state says %v, want %v", name, err, tt.state)
		}
		if err := (blob.Source)(nil).Check(tt.ref); !errors.Is(err, tt.none) {
			t.Errorf("%s: with no source %v, want %v", name, err, tt.none)
		}
	}
}

// A file is read where one likes, whether the blob is in its ref, stored or uploaded.
func TestFile(t *testing.T) {
	t.Parallel()
	s := blobtest.New(t)
	data := long()
	brought := blob.NewRef(data)
	uploaded := upload(t, s, string(data[:1000]), string(data[1000:])).Ref()
	if _, err := s.File(named(brought)); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("what isn't there: %v", err)
	}
	if err := s.Keep(brought); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]blob.Ref{"brought": brought, "stored": named(brought), "uploaded": uploaded} {
		f, err := s.File(r)
		if err != nil {
			t.Fatal(err)
		}
		for _, at := range []int{0, 999, 1000, 262_143, 262_144, 263_144, 500_000, len(data) - 3} {
			part := make([]byte, min(300_000, len(data)-at))
			if _, err := f.ReadAt(part, int64(at)); err != nil || !bytes.Equal(part, data[at:at+len(part)]) {
				t.Errorf("%s: at %d, %v", name, at, err)
			}
		}
		if n, err := f.ReadAt(make([]byte, 10), int64(len(data)-3)); n != 3 || !errors.Is(err, io.EOF) {
			t.Errorf("%s: past the end, %d, %v", name, n, err)
		}
		if size, err := f.Seek(0, io.SeekEnd); err != nil || size != int64(len(data)) {
			t.Errorf("%s: it ends at %d, %v", name, size, err)
		}
		if _, err := f.Seek(-5, io.SeekCurrent); err != nil {
			t.Error(err)
		}
		if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, data[len(data)-5:]) {
			t.Errorf("%s: its end is %d bytes, %v", name, len(got), err)
		}
	}
}

func TestRefJSON(t *testing.T) {
	t.Parallel()
	for _, data := range [][]byte{nil, []byte("hello"), long()} {
		r := blob.NewRef(data)
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var again blob.Ref
		if err := json.Unmarshal(line, &again); err != nil || !reflect.DeepEqual(again, r) {
			t.Errorf("%d bytes: the ref doesn't read back: %v", len(data), err)
		}
	}
	line, err := json.Marshal(blob.NewRef([]byte("hello")))
	if want := `{"digest":"sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824","size":5,"data":"aGVsbG8="}`; err != nil || string(line) != want {
		t.Errorf("a ref is %s, %v; want %s", line, err, want)
	}
}

// TestStreamsAreBounded: a blob goes in and out with little of it in memory.
func TestStreamsAreBounded(t *testing.T) { //nolint:paralleltest // it measures the process
	size, s := blobtest.LargeSize(t), blobtest.New(t)
	peak := blobtest.Peak(func() {
		u, err := s.Upload()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(u, blobtest.NewPattern(size)); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(u.Flush(), s.Keep(u.Ref())); err != nil {
			t.Fatal(err)
		}
		f, err := s.Open(u.Ref().Digest)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.Copy(blobtest.NewPattern(size), f); err != nil || n != size {
			t.Fatalf("read %d of %d, %v", n, size, err)
		}
	})
	const bound = 24 << 20
	if peak > bound {
		t.Errorf("%d bytes in memory at once of a blob of %d, want %d at most", peak, size, bound)
	}
}
