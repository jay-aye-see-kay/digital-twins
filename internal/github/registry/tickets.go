package registry

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"net/url"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// BlobsPath is where a registry's origin serves the bytes a redirect leads to.
const BlobsPath = "/_blobs/"

// Key draws a key from the seed for one use, which the name says.
func Key(random *rng.Source, name string) []byte {
	draws := random.Fork(name)
	var key []byte
	for range sha256.Size / 8 {
		key = binary.BigEndian.AppendUint64(key, draws.Uint64())
	}
	return key
}

// Tickets sign the URLs a registry redirects a download to: whoever has one may
// have that blob, with no credential, for as long as the twin has the seed. So
// one is given only to who may read the package it was asked through
// (docs/packages.md#where-blobs-come-from).
type Tickets struct{ key []byte }

// NewTickets are a registry's, whose name keeps them from another's.
func NewTickets(random *rng.Source, name string) Tickets {
	return Tickets{Key(random, name+" blob tickets")}
}

// Path is a blob's path and query, below the origin's root.
func (t Tickets) Path(d digest.Digest) string {
	return BlobsPath + d.String() + "?" + url.Values{"ticket": {base64.RawURLEncoding.EncodeToString(t.sign(d))}}.Encode()
}

// Good is whether the ticket is the digest's.
func (t Tickets) Good(d digest.Digest, ticket string) bool {
	mac, err := base64.RawURLEncoding.DecodeString(ticket)
	return err == nil && hmac.Equal(mac, t.sign(d))
}

func (t Tickets) sign(d digest.Digest) []byte {
	mac := hmac.New(sha256.New, t.key)
	_, _ = mac.Write([]byte(d)) // a hash's Write never fails
	return mac.Sum(nil)
}
