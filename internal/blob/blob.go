// Package blob is the bytes that writes name by digest: the layers and configs of images,
// tarballs, logs and artifacts (docs/packages.md#the-blob-store). They are rows of the
// state, in chunks, so that one of any size goes in and out with a chunk of it in memory.
//
// A write names a blob with a Ref, and either brings its bytes (Ref.Data, or an Upload's
// Ref) or names one that is there. The engine keeps what a write brings in the write's
// transaction, once it is checked (Keep), and refuses one that names what nobody has.
//
// Who holds the twin asks for blobs of its DB (In). Who doesn't streams them through a
// Store, which takes the twin for each chunk alone: a blob can be 10 GB, and its other end
// a slow client.
package blob

import (
	"errors"
	"fmt"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Sentinel errors.
var (
	// ErrDigest means a digest isn't one the twin can use: badly formed, or not
	// sha256.
	ErrDigest = errors.New("invalid digest")
	// ErrMissing means the bytes aren't there.
	ErrMissing = errors.New("blob not found")
	// ErrMismatch means the bytes aren't those of the digest or the size.
	ErrMismatch = errors.New("blob doesn't match")
	// ErrCut means a stream failed before its end.
	ErrCut = errors.New("blob stream cut off")
)

// Ref is how a write names a blob.
type Ref struct {
	Digest digest.Digest `json:"digest"`
	Size   int64         `json:"size"`
	// Data is the bytes, base64 in JSON, of a blob that the write brings. One with none names
	// a blob that is there, or is empty.
	Data []byte `json:"data,omitempty"`
	// upload is the ID of the Upload that has the bytes, for one that a write brings so.
	upload int64
}

// NewRef names data, and brings it.
func NewRef(data []byte) Ref {
	r := Ref{Digest: digest.FromBytes(data), Size: int64(len(data))}
	if len(data) > 0 { // as it reads back from JSON
		r.Data = data
	}
	return r
}

// Brought is whether Data is all of the blob.
func (r Ref) Brought() bool { return r.upload == 0 && (r.Size == 0 || len(r.Data) > 0) }

// Namer is a payload that names blobs.
type Namer interface {
	// Blobs are the blobs the payload names, in the payload's order.
	Blobs() []Ref
}

// checkForm is what can be checked of a ref by itself: everything, if it has its data.
func (r Ref) checkForm() error {
	if err := CheckDigest(r.Digest); err != nil {
		return err
	}
	switch {
	case !r.Brought() && r.Size > 0:
		return nil
	case int64(len(r.Data)) != r.Size:
		return fmt.Errorf("%w: %s has a size of %d and %d bytes of data", ErrMismatch, r.Digest, r.Size, len(r.Data))
	}
	if got := digest.FromBytes(r.Data); got != r.Digest {
		return fmt.Errorf("%w: the data of %s is %s", ErrMismatch, r.Digest, got)
	}
	return nil
}

// CheckDigest accepts lowercase sha256 digests. The error is ErrDigest.
func CheckDigest(d digest.Digest) error {
	if err := d.Validate(); err != nil {
		return fmt.Errorf("%w: %q: %w", ErrDigest, d, err)
	}
	if d.Algorithm() != digest.SHA256 {
		return fmt.Errorf("%w: %q: only sha256 is supported", ErrDigest, d)
	}
	return nil
}

// Tables are where the blobs are: the engine's (engine.NewState).
func Tables() []string {
	return []string{
		`CREATE TABLE blobs (
			id INTEGER PRIMARY KEY,
			digest TEXT UNIQUE, -- null while it is uploaded
			size INTEGER NOT NULL,
			hash BLOB -- how far the digest of an upload is worked out, null once it has it
		) STRICT`,
		`CREATE TABLE blob_chunks (
			blob INTEGER NOT NULL REFERENCES blobs (id) ON DELETE CASCADE,
			start INTEGER NOT NULL, -- where in the blob it begins
			data BLOB NOT NULL,
			PRIMARY KEY (blob, start)
		) STRICT`,
	}
}

// chunk is the most of a blob that is in one row, and in memory for each stream.
const chunk = 256 << 10

func addChunks(tx projection.Tx, id, start int64, data []byte) {
	for len(data) > 0 {
		n := min(len(data), chunk)
		tx.Exec(`INSERT INTO blob_chunks (blob, start, data) VALUES (?, ?, ?)`, id, start, data[:n])
		start, data = start+int64(n), data[n:]
	}
}

// Keep has the state have what a ref names, if it brings it. It is the engine's to call for
// what a write names, or whoever ends an upload that no write names yet. The error is
// Source.Check's.
func Keep(tx projection.Tx, r Ref) error {
	if err := In(tx.DB).Check(r); err != nil {
		return err
	}
	if tx.Has(`SELECT 1 FROM blobs WHERE digest = ?`, string(r.Digest)) {
		return nil // who began an upload cancels it
	}
	if r.upload != 0 {
		tx.Exec(`UPDATE blobs SET digest = ?, hash = NULL WHERE id = ?`, string(r.Digest), r.upload)
		return nil
	}
	tx.Exec(`INSERT INTO blobs (digest, size) VALUES (?, ?)`, string(r.Digest), r.Size)
	addChunks(tx, made(tx), 0, r.Data)
	return nil
}

// made is the ID of the blob just made.
func made(tx projection.Tx) (id int64) {
	tx.Get(`SELECT last_insert_rowid()`, nil, &id)
	return id
}
