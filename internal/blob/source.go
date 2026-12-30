package blob

import (
	"errors"
	"fmt"
	"io"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Source is the state that blobs are asked of, for the length of one question. A nil one
// has none but what a ref brings.
type Source func(ask func(db projection.DB) error) error

// In is the state for who holds the twin.
func In(db projection.DB) Source {
	return func(ask func(db projection.DB) error) error { return ask(db) }
}

// Stat is a stored blob's size, or ErrMissing.
func (s Source) Stat(d digest.Digest) (size int64, err error) {
	if err := CheckDigest(d); err != nil {
		return 0, err
	}
	there := false
	if s != nil {
		if err := s(func(db projection.DB) error {
			there = db.Get(`SELECT size FROM blobs WHERE digest = ?`, []any{string(d)}, &size)
			return nil
		}); err != nil {
			return 0, err
		}
	}
	if !there {
		return 0, fmt.Errorf("%w: %s", ErrMissing, d)
	}
	return size, nil
}

// Check fails unless the ref is well formed and its bytes are there: those it brings are
// hashed, and of what it only names the size is compared. The error is ErrDigest,
// ErrMismatch or ErrMissing.
func (s Source) Check(r Ref) error {
	if err := r.checkForm(); err != nil || r.Brought() || r.upload != 0 {
		return err
	}
	size, err := s.Stat(r.Digest)
	if err != nil {
		return err
	}
	if size != r.Size {
		return fmt.Errorf("%w: %s is %d bytes, not %d", ErrMismatch, r.Digest, size, r.Size)
	}
	return nil
}

// Bytes are the whole of a blob that passed Check, for one that a write's meaning is in: a
// manifest, or a config. It holds them in memory, so look at the ref's size first.
func (s Source) Bytes(r Ref) ([]byte, error) {
	if r.Brought() {
		return r.Data, nil
	}
	f, err := s.File(r)
	if err != nil {
		return nil, err
	}
	data := make([]byte, r.Size)
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrCut, r.Digest, err)
	}
	return data, nil
}

// File is a blob that passed Check, to read without holding it all.
func (s Source) File(r Ref) (*File, error) {
	if r.Brought() {
		return &File{digest: r.Digest, size: r.Size, data: r.Data}, nil
	}
	if r.upload != 0 {
		return &File{from: s, digest: r.Digest, size: r.Size, where: `b.id = ?`, id: r.upload}, nil
	}
	return s.Open(r.Digest)
}

// Open is a stored blob, to read, or ErrMissing.
func (s Source) Open(d digest.Digest) (*File, error) {
	size, err := s.Stat(d)
	if err != nil {
		return nil, err
	}
	return &File{from: s, digest: d, size: size, where: `b.digest = ?`, id: string(d)}, nil
}

// File is a blob's bytes, read in order or where one likes, with a chunk of them in memory.
// There is nothing to close. It isn't safe for concurrent use.
type File struct {
	from   Source
	digest digest.Digest
	size   int64
	where  string // which blob it is, for id
	id     any

	next int64 // where Read goes on
	// data is what was read last, from start on.
	start int64
	data  []byte
}

// ReadAt implements io.ReaderAt.
func (f *File) ReadAt(p []byte, at int64) (n int, err error) {
	for n < len(p) {
		here := at + int64(n)
		if here >= f.size {
			return n, io.EOF
		}
		if here < f.start || here >= f.start+int64(len(f.data)) {
			if err := f.fetch(here); err != nil {
				return n, err
			}
		}
		n += copy(p[n:], f.data[here-f.start:])
	}
	return n, nil
}

// fetch reads the chunk that has the byte at.
func (f *File) fetch(at int64) error {
	there := false
	err := f.from(func(db projection.DB) error {
		there = db.Get(`SELECT c.start, c.data FROM blobs b JOIN blob_chunks c ON c.blob = b.id WHERE `+f.where+` AND c.start <= ? ORDER BY c.start DESC LIMIT 1`,
			[]any{f.id, at}, &f.start, &f.data)
		return nil
	})
	if err == nil && (!there || at >= f.start+int64(len(f.data))) {
		return fmt.Errorf("%w: %s", ErrMissing, f.digest) // an upload that was cancelled meanwhile
	}
	return err
}

// Read implements io.Reader, with no more than a chunk at once.
func (f *File) Read(p []byte) (int, error) {
	n, err := f.ReadAt(p[:min(len(p), chunk)], f.next)
	f.next += int64(n)
	if n > 0 && errors.Is(err, io.EOF) {
		err = nil
	}
	return n, err
}

var errSeek = errors.New("seek before the start of a blob")

// Seek implements io.Seeker.
func (f *File) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += f.next
	case io.SeekEnd:
		offset += f.size
	}
	if offset < 0 {
		return 0, errSeek
	}
	f.next = offset
	return offset, nil
}
