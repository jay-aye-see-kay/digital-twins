package blob

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"

	"github.com/opencontainers/go-digest"
)

// Store is a directory of blobs, each a file at sha256/<first two>/<hex>. A file
// is only ever renamed to there, whole and hashed, so two stores, in one process
// or two, can share a directory. Nothing removes a blob.
type Store struct {
	dir string
	// uploads is this store's own directory for what isn't whole yet.
	uploads string
	next    atomic.Int64
}

// New opens the store at dir, making the directory if need be. Close it to
// remove its unfinished uploads; the blobs stay.
func New(dir string) (*Store, error) {
	parent := filepath.Join(dir, "uploads")
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStore, err)
	}
	// The name has to be new among the processes sharing dir, and a process ID
	// isn't (each container has a 1). It is never seen, so it needn't replay.
	uploads, err := os.MkdirTemp(parent, "")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStore, err)
	}
	return &Store{dir: dir, uploads: uploads}, nil
}

// Close removes the uploads that weren't committed. An upload still being
// written then fails to commit.
func (s *Store) Close() error {
	if err := os.RemoveAll(s.uploads); err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	return nil
}

func (s *Store) path(d digest.Digest) string {
	hex := d.Encoded()
	return filepath.Join(s.dir, "sha256", hex[:2], hex)
}

// Stat is a blob's size, or ErrMissing.
func (s *Store) Stat(d digest.Digest) (int64, error) {
	if err := CheckDigest(d); err != nil {
		return 0, err
	}
	info, err := os.Stat(s.path(d))
	if err != nil {
		return 0, notThere(d, err)
	}
	return info.Size(), nil
}

// Open opens a blob to read, or fails with ErrMissing. The caller closes it.
func (s *Store) Open(d digest.Digest) (*os.File, error) {
	if err := CheckDigest(d); err != nil {
		return nil, err
	}
	f, err := os.Open(s.path(d))
	if err != nil {
		return nil, notThere(d, err)
	}
	return f, nil
}

func notThere(d digest.Digest, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrMissing, d)
	}
	return fmt.Errorf("%w: %w", ErrStore, err)
}

// Ref names a stored blob for an event, with its bytes if it is inline. It reads
// no more than InlineMax, so it may be called under the twin's lock.
func (s *Store) Ref(d digest.Digest) (Ref, error) {
	size, err := s.Stat(d)
	if err != nil {
		return Ref{}, err
	}
	r := Ref{Digest: d, Size: size}
	if !r.Inline() || size == 0 {
		return r, nil
	}
	if r.Data, err = os.ReadFile(s.path(d)); err != nil {
		return Ref{}, notThere(d, err)
	}
	return r, nil
}

// Check implements Source.
func (s *Store) Check(r Ref) error {
	if err := r.checkForm(); err != nil || r.Inline() {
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

// Bytes implements Source.
func (s *Store) Bytes(r Ref) ([]byte, error) {
	if r.Inline() {
		return r.Data, nil
	}
	if err := CheckDigest(r.Digest); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.path(r.Digest))
	if err != nil {
		return nil, notThere(r.Digest, err)
	}
	return data, nil
}

// Keep stores an inline blob's bytes, if they aren't there yet. It does nothing
// for a larger one, whose event has none.
func (s *Store) Keep(r Ref) error {
	if !r.Inline() {
		return nil
	}
	if _, err := s.Stat(r.Digest); !errors.Is(err, ErrMissing) {
		return err
	}
	return s.Put(r.Digest, r.Size, bytes.NewReader(r.Data))
}

// Put streams a blob in. Unless all of r is read and is what d and size say, the
// store is as it was, and the error is ErrMismatch, or ErrCut if reading failed.
// A size below 0 is one not known.
func (s *Store) Put(d digest.Digest, size int64, r io.Reader) error {
	if err := CheckDigest(d); err != nil {
		return err
	}
	u, err := s.Upload()
	if err != nil {
		return err
	}
	defer u.Cancel()
	if size >= 0 {
		r = io.LimitReader(r, size+1) // one more tells a stream that is too long
	}
	if _, err := io.Copy(u, r); err != nil {
		if errors.Is(err, ErrStore) {
			return err //nolint:wrapcheck // Upload.Write's own, wrapped there
		}
		return fmt.Errorf("%w: %s after %d bytes: %w", ErrCut, d, u.Size(), err)
	}
	if size >= 0 && u.Size() != size {
		return fmt.Errorf("%w: %s was to be %d bytes, and the stream isn't", ErrMismatch, d, size)
	}
	return u.Commit(d)
}

// Upload is a blob being written, in as many pieces as its client likes. It is
// not safe for concurrent use, and ends with Commit or Cancel.
type Upload struct {
	store *Store
	file  *os.File
	hash  digest.Digester
	size  int64
	done  bool
}

// Upload begins a blob whose digest may not be known yet.
func (s *Store) Upload() (*Upload, error) {
	name := filepath.Join(s.uploads, strconv.FormatInt(s.next.Add(1), 10))
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: a name of the store's own
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStore, err)
	}
	return &Upload{store: s, file: f, hash: digest.SHA256.Digester()}, nil
}

// Write adds to the blob. An error is ErrStore: the file system's.
func (u *Upload) Write(p []byte) (int, error) {
	n, err := u.file.Write(p)
	_, _ = u.hash.Hash().Write(p[:n]) // a hash's Write never fails
	u.size += int64(n)
	if err != nil {
		return n, fmt.Errorf("%w: %w", ErrStore, err)
	}
	return n, nil
}

// Size is how many bytes have been written.
func (u *Upload) Size() int64 { return u.size }

// Digest is the digest of what has been written.
func (u *Upload) Digest() digest.Digest { return u.hash.Digest() }

// Commit ends the upload and stores the blob under d, or, if that isn't its
// digest, removes it and fails with ErrMismatch.
func (u *Upload) Commit(d digest.Digest) error {
	defer u.Cancel()
	if err := CheckDigest(d); err != nil {
		return err
	}
	if got := u.Digest(); got != d {
		return fmt.Errorf("%w: the bytes of %s are %s", ErrMismatch, d, got)
	}
	if err := u.file.Close(); err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	path := u.store.path(d)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	if err := os.Rename(u.file.Name(), path); err != nil {
		return fmt.Errorf("%w: %w", ErrStore, err)
	}
	u.done = true
	return nil
}

// Cancel ends the upload and removes what was written. After Commit it does
// nothing.
func (u *Upload) Cancel() {
	if u.done {
		return
	}
	u.done = true
	// What can't be removed now, Close removes.
	_ = u.file.Close()
	_ = os.Remove(u.file.Name())
}
