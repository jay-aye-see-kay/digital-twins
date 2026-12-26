// Package links signs the addresses that an artifact is downloaded from: whoever has one
// may have the artifact, with no credential, until it ends, which the address says
// (docs/buildkite.md, "Artifacts").
package links

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Path is what an address begins with, below the origin.
const Path = "/_artifacts/"

// Lifetime is how long an address is good for: "you should assume the URL returned will
// only be valid for 60 seconds".
const Lifetime = 60 * time.Second

// The parameters of an address, as those of the page's example that aren't Amazon's.
const (
	paramExpires   = "Expires" // in Unix seconds
	paramSignature = "Signature"
)

// Signer signs addresses with a key drawn from the twin's seed. Create one with New.
type Signer struct{ key []byte }

// New draws the key.
func New(random *rng.Source) Signer {
	draws := random.Fork("artifact links")
	var key []byte
	for range sha256.Size / 8 {
		key = binary.BigEndian.AppendUint64(key, draws.Uint64())
	}
	return Signer{key}
}

// Link is the path and query of an artifact, by its UUID and its own path, made now.
func (s Signer) Link(uuid, path string, now time.Time) string {
	expires := now.Add(Lifetime).Unix()
	return Path + uuid + "/" + (&url.URL{Path: path}).EscapedPath() + "?" +
		url.Values{paramExpires: {strconv.FormatInt(expires, 10)}, paramSignature: {s.sign(uuid, path, expires)}}.Encode()
}

// Good is whose address it is, by its path and query, and whether it was signed here and
// is not over.
func (s Signer) Good(address string, query url.Values, now time.Time) (uuid string, signed, over bool) {
	uuid, path, _ := strings.Cut(strings.TrimPrefix(address, Path), "/")
	expires, err := strconv.ParseInt(query.Get(paramExpires), 10, 64)
	// The texts are compared, as several of them decode to the same bytes.
	signed = err == nil && hmac.Equal([]byte(query.Get(paramSignature)), []byte(s.sign(uuid, path, expires)))
	return uuid, signed, signed && now.Unix() >= expires
}

func (s Signer) sign(uuid, path string, expires int64) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = fmt.Fprintf(mac, "%s\n%d\n%s", uuid, expires, path) // a hash's Write never fails
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
