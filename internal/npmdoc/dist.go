package npmdoc

import (
	"crypto/sha1" //nolint:gosec // G505: npm's shasum is SHA-1
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"hash"
)

// Dist is how npm names a tarball's bytes, in a manifest's dist.
type Dist struct {
	// Shasum is the SHA-1, in hexadecimal.
	Shasum string
	// Integrity is the SHA-512, as a subresource integrity: "sha512-" and base64.
	Integrity string
}

const integrityPrefix = "sha512-"

// DistHash works out a Dist of the bytes written to it.
type DistHash struct{ sha1, sha512 hash.Hash }

// NewDistHash is a hash of nothing yet.
func NewDistHash() *DistHash {
	return &DistHash{sha1: sha1.New(), sha512: sha512.New()} //nolint:gosec // G401: npm's shasum is SHA-1
}

// Write implements io.Writer, and never fails.
func (h *DistHash) Write(p []byte) (int, error) {
	_, _ = h.sha1.Write(p)
	return h.sha512.Write(p) //nolint:wrapcheck // a hash's Write never fails
}

// Dist is of what has been written.
func (h *DistHash) Dist() Dist {
	return Dist{
		Shasum:    hex.EncodeToString(h.sha1.Sum(nil)),
		Integrity: integrityPrefix + base64.StdEncoding.EncodeToString(h.sha512.Sum(nil)),
	}
}
