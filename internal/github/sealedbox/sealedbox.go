// Package sealedbox is the key that GitHub gives out to seal a secret with before it is
// sent, and the opening of what was sealed: libsodium's sealed box, which the page
// "Encrypting secrets for the REST API" has callers use (crypto_box_seal: X25519,
// XSalsa20 and Poly1305, with an ephemeral key in front). GitHub keeps what it is sent
// sealed until a job reads it; the twin opens it at once, to keep the value for a runner.
package sealedbox

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/nacl/box"
)

// ErrKey means a seed that Curve25519 can't make a key of, which none of 32 bytes is.
var ErrKey = errors.New("no key")

// Key is a Curve25519 key pair, and the ID that GitHub's API names it by.
type Key struct {
	public, private [32]byte
}

// FromSeed is the key of 32 bytes: the same bytes give the same key.
func FromSeed(seed [32]byte) (Key, error) {
	public, err := curve25519.X25519(seed[:], curve25519.Basepoint)
	if err != nil {
		return Key{}, fmt.Errorf("%w: %w", ErrKey, err)
	}
	k := Key{private: seed}
	copy(k.public[:], public)
	return k, nil
}

// ForPublic is a public key alone, as a caller of GitHub's API has it: it seals, and
// opens nothing.
func ForPublic(encoded string) (Key, error) {
	public, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(public) != len(Key{}.public) {
		return Key{}, fmt.Errorf("%w: %q is not 32 bytes in base64", ErrKey, encoded)
	}
	var k Key
	copy(k.public[:], public)
	return k, nil
}

// Public is the public key as GitHub's API has it, in base64.
func (k Key) Public() string { return base64.StdEncoding.EncodeToString(k.public[:]) }

// ID is the key's `key_id`: a number as a text, as GitHub's are (the description's
// example is "012345678912345678"). The twin's is made of the public key, so that one
// key has one ID.
func (k Key) ID() string {
	sum := sha256.Sum256(k.public[:])
	return strconv.FormatUint(binary.BigEndian.Uint64(sum[:8]), 10)
}

// Open is what was sealed for the key, or false for what wasn't.
func (k Key) Open(sealed []byte) ([]byte, bool) {
	return box.OpenAnonymous(nil, sealed, &k.public, &k.private)
}

// Seal seals a message for the key, as a caller of GitHub's API does: ephemeral gives the
// 32 bytes of the key that is made for this one message.
func (k Key) Seal(message []byte, ephemeral io.Reader) ([]byte, error) {
	sealed, err := box.SealAnonymous(nil, message, &k.public, ephemeral)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrKey, err)
	}
	return sealed, nil
}
