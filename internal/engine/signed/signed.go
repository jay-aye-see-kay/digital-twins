// Package signed signs what a twin gives out and has to know again without having kept
// it, such as the address of a download, which whoever has it may use with no credential.
// What is signed, how it is written and when it ends are the service's.
package signed

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Key signs for one use. Create one with NewKey.
type Key struct {
	key     []byte
	written *base64.Encoding
}

// NewKey draws a key from the seed for one use, which the name says and keeps from any
// other's: a run that is replayed signs the same. Its signatures are written in base64 as
// the service's are.
func NewKey(random *rng.Source, name string, written *base64.Encoding) Key {
	draws := random.Fork(name)
	var key []byte
	for range sha256.Size / 8 {
		key = binary.BigEndian.AppendUint64(key, draws.Uint64())
	}
	return Key{key, written}
}

// Sign is the signature of a text, its HMAC-SHA256.
func (k Key) Sign(text string) string {
	mac := hmac.New(sha256.New, k.key)
	_, _ = mac.Write([]byte(text)) // a hash's Write never fails
	return k.written.EncodeToString(mac.Sum(nil))
}

// Good is whether the signature is the text's, as it is written: several texts in base64
// decode to the same bytes, and only one of them was given out.
func (k Key) Good(text, signature string) bool {
	return hmac.Equal([]byte(signature), []byte(k.Sign(text)))
}
