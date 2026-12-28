package sealedbox_test

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/sealedbox"
)

// TestSealAndOpen: what is sealed for a key opens with it and with no other, a key is its
// seed's alone, and its ID is a number.
func TestSealAndOpen(t *testing.T) {
	t.Parallel()
	key, err := sealedbox.FromSeed([32]byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := sealedbox.FromSeed([32]byte{1, 2, 3})
	other, _ := sealedbox.FromSeed([32]byte{3, 2, 1})
	if key != again || key == other || key.ID() == other.ID() {
		t.Errorf("keys of the same seed %v and %v, of another %v", key.ID(), again.ID(), other.ID())
	}
	if public, err := base64.StdEncoding.DecodeString(key.Public()); err != nil || len(public) != 32 {
		t.Errorf("the public key %q: %d bytes, %v", key.Public(), len(public), err)
	}
	for _, c := range key.ID() {
		if c < '0' || c > '9' {
			t.Fatalf("the ID %q isn't a number", key.ID())
		}
	}
	sealed, err := key.Seal([]byte("hunter2"), bytes.NewReader(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := key.Open(sealed); !ok || string(got) != "hunter2" {
		t.Errorf("opened %q, %t", got, ok)
	}
	if got, ok := other.Open(sealed); ok {
		t.Errorf("another key opened it: %q", got)
	}
	if _, ok := key.Open([]byte("c2VjcmV0")); ok {
		t.Error("opened what was never sealed")
	}
}
