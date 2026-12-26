package registry

import (
	"encoding/base64"
	"net/url"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/signed"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// BlobsPath is where a registry's origin serves the bytes a redirect leads to.
const BlobsPath = "/_blobs/"

// Tickets sign the URLs a registry redirects a download to: whoever has one may
// have that blob, with no credential, for as long as the twin has the seed. So
// one is given only to who may read the package it was asked through
// (docs/packages.md#where-blobs-come-from).
type Tickets struct{ key signed.Key }

// NewTickets are a registry's, whose name keeps them from another's.
func NewTickets(random *rng.Source, name string) Tickets {
	return Tickets{signed.NewKey(random, name+" blob tickets")}
}

// Path is a blob's path and query, below the origin's root.
func (t Tickets) Path(d digest.Digest) string {
	return BlobsPath + d.String() + "?" + url.Values{"ticket": {base64.RawURLEncoding.EncodeToString(t.key.Sign(d.String()))}}.Encode()
}

// Good is whether the ticket is the digest's.
func (t Tickets) Good(d digest.Digest, ticket string) bool {
	mac, err := base64.RawURLEncoding.DecodeString(ticket)
	return err == nil && t.key.Good(d.String(), mac)
}
