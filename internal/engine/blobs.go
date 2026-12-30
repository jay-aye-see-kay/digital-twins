package engine

import (
	"errors"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
)

// ErrNoBlobs means the twin was made without a blob store (Config.Blobs).
var ErrNoBlobs = errors.New("not implemented: the twin was made without a blob store")

// Blobs is the store of the bytes that writes name by digest, or ErrNoBlobs. Every
// blob that one named is in it, an inline one too. Unlike the rest of
// the twin it is used outside Exclusive: never stream a blob inside.
func (s *Shell) Blobs() (*blob.Store, error) {
	if s.blobs == nil {
		return nil, ErrNoBlobs
	}
	return s.blobs, nil
}
