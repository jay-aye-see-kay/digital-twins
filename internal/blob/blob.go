// Package blob is the bytes the event log names by digest: the layers and
// configs of images, and tarballs (docs/packages.md#the-blob-store).
//
// An event names a blob with a Ref. One of InlineMax or less carries its bytes
// there, and a larger one is in a Store alone: a directory of files named by
// their digests, beside the log. A domain's Check asks a Source whether what an
// event names is there, and a payload that names blobs says which (Namer).
//
// A Store is safe for concurrent use and needs none of the twin's lock. Stream
// through it without the lock: a blob can be 10 GB, and its other end a slow
// client.
package blob

import (
	"bytes"
	_ "crypto/sha256" // go-digest hashes with what is linked in
	"errors"
	"fmt"
	"io"

	"github.com/opencontainers/go-digest"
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
	// ErrInline means an event has a blob's bytes and should not, or the
	// other way round (InlineMax).
	ErrInline = errors.New("blob inlined wrongly")
	// ErrCut means a stream failed before its end.
	ErrCut = errors.New("blob stream cut off")
	// ErrStore means the file system refused.
	ErrStore = errors.New("blob store")
)

// InlineMax is the size up to which a blob is in its event, so that a world of
// small packages is one file. A larger one never is.
const InlineMax = 64 << 10

// Ref is how an event names a blob. Store.Ref makes one, with Data where it
// belongs.
type Ref struct {
	Digest digest.Digest `json:"digest"`
	Size   int64         `json:"size"`
	// Data is the bytes of an inline blob, base64 in JSON. An empty blob has
	// none, and is inline.
	Data []byte `json:"data,omitempty"`
}

// NewRef names data, which is inline if it is small enough. The bytes of a
// larger one have to be put in the store by themselves.
func NewRef(data []byte) Ref {
	r := Ref{Digest: digest.FromBytes(data), Size: int64(len(data))}
	if r.Inline() && len(data) > 0 {
		r.Data = data
	}
	return r
}

// Inline is whether the blob belongs in its event, by its size.
func (r Ref) Inline() bool { return r.Size <= InlineMax }

// Namer is a payload that names blobs.
type Namer interface {
	// Blobs are the blobs the payload names, in the payload's order.
	Blobs() []Ref
}

// Missing are the digests, with their sizes, of the blobs that a payload names and a source
// hasn't: what an eventlog.Completer says. One that names none lacks none.
func Missing(from Source, payload any) []string {
	n, ok := payload.(Namer)
	if !ok {
		return nil
	}
	var out []string
	for _, r := range n.Blobs() {
		if errors.Is(from.Check(r), ErrMissing) {
			out = append(out, fmt.Sprintf("%s (%d bytes)", r.Digest, r.Size))
		}
	}
	return out
}

// Source is how a domain, and its projection, reach the blobs an event names:
// *Store, or InlineOnly.
type Source interface {
	// Check fails unless the ref is well formed and its bytes are there: an
	// inline blob's in the ref, which are hashed, and a larger one's in the
	// store, of which only the size is compared. The error is ErrDigest,
	// ErrInline, ErrMismatch, ErrMissing or ErrStore.
	Check(r Ref) error
	// Bytes are the whole of a blob that passed Check, for one an event's
	// meaning is in: a manifest, or a config. It holds them in memory, so look at
	// the ref's size first.
	Bytes(r Ref) ([]byte, error)
	// File is a blob that passed Check, to read parts of without holding it: what an
	// archive has in it, say. The caller closes it.
	File(r Ref) (File, error)
}

// File is a blob's bytes, read where one likes.
type File interface {
	io.ReaderAt
	io.Closer
}

// memory is a File of bytes in memory.
type memory struct{ *bytes.Reader }

func (memory) Close() error { return nil }

func inMemory(data []byte) File { return memory{bytes.NewReader(data)} }

// InlineOnly is a Source with no store, so no blob over InlineMax is there.
type InlineOnly struct{}

// Check implements Source.
func (InlineOnly) Check(r Ref) error {
	if err := r.checkForm(); err != nil || r.Inline() {
		return err
	}
	return noStore(r)
}

// Bytes implements Source.
func (InlineOnly) Bytes(r Ref) ([]byte, error) {
	if r.Inline() {
		return r.Data, nil
	}
	return nil, noStore(r)
}

// File implements Source.
func (InlineOnly) File(r Ref) (File, error) {
	if r.Inline() {
		return inMemory(r.Data), nil
	}
	return nil, noStore(r)
}

func noStore(r Ref) error {
	return fmt.Errorf("%w: %s (%d bytes) is too large for its event, and there is no blob store", ErrMissing, r.Digest, r.Size)
}

// checkForm is what can be checked of a ref without a store: everything, if it
// is inline.
func (r Ref) checkForm() error {
	if err := CheckDigest(r.Digest); err != nil {
		return err
	}
	switch {
	case r.Size < 0:
		return fmt.Errorf("%w: %s has a size of %d", ErrMismatch, r.Digest, r.Size)
	case !r.Inline():
		if len(r.Data) > 0 {
			return fmt.Errorf("%w: %s is %d bytes, and only a blob of %d or less has data", ErrInline, r.Digest, r.Size, InlineMax)
		}
		return nil
	case len(r.Data) == 0 && r.Size > 0:
		return fmt.Errorf("%w: %s is %d bytes and has no data: a blob of %d or less is in its event", ErrInline, r.Digest, r.Size, InlineMax)
	case int64(len(r.Data)) != r.Size:
		return fmt.Errorf("%w: %s has a size of %d and %d bytes of data", ErrMismatch, r.Digest, r.Size, len(r.Data))
	}
	if got := digest.FromBytes(r.Data); got != r.Digest {
		return fmt.Errorf("%w: the data of %s is %s", ErrMismatch, r.Digest, got)
	}
	return nil
}

// CheckDigest accepts lowercase sha256 digests, which also makes one safe as a
// file's name. The error is ErrDigest.
func CheckDigest(d digest.Digest) error {
	if err := d.Validate(); err != nil {
		return fmt.Errorf("%w: %q: %w", ErrDigest, d, err)
	}
	if d.Algorithm() != digest.SHA256 {
		return fmt.Errorf("%w: %q: only sha256 is supported", ErrDigest, d)
	}
	return nil
}
