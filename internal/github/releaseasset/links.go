// Package releaseasset signs the links that a release's assets are downloaded
// from (docs/domain-releases.md#downloads): whoever has one may have the
// asset, with no credential, until it ends. On GitHub that is a store on
// another host, which the API and github.com redirect to.
package releaseasset

import (
	"encoding/base64"
	"mime"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/signed"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Path is what a link's path begins with, below the API's origin. A fault rule can name it.
const Path = "/_release-assets/"

// Lifetime is how long a link is good for (believed: GitHub's are remembered
// to say five minutes).
const Lifetime = 5 * time.Minute

// ContentType is what an asset is sent as, whatever it was uploaded as, with
// its name to save it by (believed: remembered of GitHub's links, which ask
// their store for both).
const ContentType = "application/octet-stream"

// The parameters of a link: the headers it gives the answer, when it ends and
// the signature (the twin's own, as an artifact's are).
const (
	paramDisposition = "rscd"
	paramType        = "rsct"
	paramExpires     = "se"
	paramSignature   = "sig"
)

// Links signs links. One is given only to who may have the asset. Create one
// with NewLinks.
type Links struct{ key signed.Key }

// NewLinks draws the key from the twin's seed.
func NewLinks(random *rng.Source) Links {
	return Links{signed.NewKey(random, "release asset links", base64.StdEncoding)}
}

// Link is the path and query of a link made now to an asset, by its ID and
// its name, which the file it is saved as has.
func (l Links) Link(id int64, name string, now time.Time) string {
	path := Path + strconv.FormatInt(id, 10) + "/" + name
	query := url.Values{
		paramDisposition: {mime.FormatMediaType("attachment", map[string]string{"filename": name})},
		paramType:        {ContentType},
		paramExpires:     {now.Add(Lifetime).UTC().Format(time.RFC3339)},
	}
	query.Set(paramSignature, l.key.Sign(text(path, query)))
	return path + "?" + query.Encode()
}

// Good is the asset that a link leads to, and the Content-Disposition to
// answer with. ok is false if it wasn't made here, was altered, or has
// expired.
func (l Links) Good(path string, query url.Values, now time.Time) (id int64, disposition string, ok bool) {
	if !l.key.Good(text(path, query), query.Get(paramSignature)) {
		return 0, "", false
	}
	ends, err := time.Parse(time.RFC3339, query.Get(paramExpires))
	if err != nil || !now.Before(ends) {
		return 0, "", false
	}
	// It was signed, so it is one that Link made.
	first, _, _ := strings.Cut(strings.TrimPrefix(path, Path), "/")
	id, err = strconv.ParseInt(first, 10, 64)
	return id, query.Get(paramDisposition), err == nil
}

// text is what is signed: all that a link says.
func text(path string, query url.Values) string {
	return strings.Join([]string{path, query.Get(paramExpires), query.Get(paramType), query.Get(paramDisposition)}, "\n")
}
