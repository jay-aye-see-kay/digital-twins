package blob

import (
	"crypto/sha256"
	"encoding"
	"fmt"
	"hash"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Store is the blobs to who doesn't hold the twin, and streams (engine.Shell.Blobs). Never
// use one holding it.
type Store struct {
	Source

	change func(fn func(tx projection.Tx) error) error
}

// NewStore is one that asks and changes the state with these, each of which takes the twin.
func NewStore(ask Source, change func(fn func(tx projection.Tx) error) error) Store {
	return Store{Source: ask, change: change}
}

// Upload is a blob that comes in, in as many pieces as its client likes: a blob of the state
// with no digest, which nobody finds, until a write or Keep takes its Ref. Nothing but
// Cancel removes one that is never ended. It isn't safe for concurrent use, and is for who
// doesn't hold the twin, but for Size and Ref.
type Upload struct {
	store Store
	id    int64
	hash  hash.Hash
	size  int64
	// held is what isn't in the state yet, to go there a chunk at a time.
	held []byte
}

// Upload begins one.
func (s Store) Upload() (*Upload, error) {
	u := &Upload{store: s, hash: sha256.New()}
	return u, s.change(func(tx projection.Tx) error {
		u.id = Begin(tx)
		return nil
	})
}

// Begin is Store.Upload for who holds the twin. The ID is for Resume.
func Begin(tx projection.Tx) (id int64) {
	tx.Exec(`INSERT INTO blobs (size, hash) VALUES (0, ?)`, stateOf(sha256.New()))
	return made(tx)
}

// Resume goes on with an upload where it was flushed last, or fails with ErrMissing.
func (s Store) Resume(id int64) (*Upload, error) {
	u := &Upload{store: s, id: id}
	return u, s.Source(func(db projection.DB) (err error) {
		u.size, u.hash, err = standing(db, id)
		return err
	})
}

// Uploaded is the ref of an upload as it was flushed last, by its ID, for who holds the
// twin, or ErrMissing.
func Uploaded(db projection.DB, id int64) (Ref, error) {
	size, sum, err := standing(db, id)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Digest: digest.NewDigest(digest.SHA256, sum), Size: size, upload: id}, nil
}

func standing(db projection.DB, id int64) (size int64, sum hash.Hash, err error) {
	var state []byte
	if !db.Get(`SELECT size, hash FROM blobs WHERE id = ? AND digest IS NULL`, []any{id}, &size, &state) {
		return 0, nil, fmt.Errorf("%w: upload %d", ErrMissing, id)
	}
	sum = sha256.New()
	if err := sum.(encoding.BinaryUnmarshaler).UnmarshalBinary(state); err != nil { //nolint:forcetypeassert // documented of it
		return 0, nil, fmt.Errorf("%w: the hash of an upload: %w", projection.ErrDatabase, err)
	}
	return size, sum, nil
}

func stateOf(sum hash.Hash) []byte {
	state, err := sum.(encoding.BinaryMarshaler).MarshalBinary() //nolint:forcetypeassert // documented of it
	if err != nil {
		panic(err) // it never is
	}
	return state
}

// Write adds to the blob. An error is the twin's.
func (u *Upload) Write(p []byte) (n int, err error) {
	for n < len(p) {
		if len(u.held) == chunk {
			if err := u.Flush(); err != nil {
				return n, err
			}
		}
		if u.held == nil {
			u.held = make([]byte, 0, chunk)
		}
		took := p[n:min(len(p), n+chunk-len(u.held))]
		u.held = append(u.held, took...)
		_, _ = u.hash.Write(took) // a hash's Write never fails
		u.size += int64(len(took))
		n += len(took)
	}
	return n, nil
}

// Flush has the state have all that was written.
func (u *Upload) Flush() error {
	if len(u.held) == 0 {
		return nil
	}
	err := u.store.change(func(tx projection.Tx) error {
		if tx.ExecAll(`UPDATE blobs SET size = ?, hash = ? WHERE id = ? AND digest IS NULL AND size = ?`, u.size, stateOf(u.hash), u.id, u.size-int64(len(u.held))) != 1 {
			return fmt.Errorf("%w: upload %d", ErrMissing, u.id) // it was ended meanwhile
		}
		addChunks(tx, u.id, u.size-int64(len(u.held)), u.held)
		return nil
	})
	u.held = u.held[:0]
	return err
}

// ID is what Resume and Uploaded know it by.
func (u *Upload) ID() int64 { return u.id }

// Size is how many bytes have been written.
func (u *Upload) Size() int64 { return u.size }

// Ref brings the blob to a write. Flush before it.
func (u *Upload) Ref() Ref {
	return Ref{Digest: digest.NewDigest(digest.SHA256, u.hash), Size: u.size, upload: u.id}
}

// Cancel removes what was written, unless a write has it.
func (u *Upload) Cancel() error {
	return u.store.change(func(tx projection.Tx) error {
		Cancel(tx, u.id)
		return nil
	})
}

// Cancel is Upload.Cancel for who holds the twin.
func Cancel(tx projection.Tx, id int64) {
	tx.ExecAll(`DELETE FROM blobs WHERE id = ? AND digest IS NULL`, id)
}
