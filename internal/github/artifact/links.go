// Package artifact signs the links that the artifacts of workflow runs are downloaded from
// (docs/actions.md#artifacts): whoever has one may have the artifact, with no credential,
// until it ends. On GitHub that is a store of Azure's, whose own links these are like.
package artifact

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
const Path = "/_artifacts/"

// Lifetime is how long a link is good for: "This URL expires after 1 minute".
const Lifetime = time.Minute

// ContentType is an artifact's, which is an archive always.
const ContentType = "application/zip"

// The parameters of a link, of those that a shared access signature of Azure's has: the
// headers it gives the answer, when it ends and the signature (believed).
const (
	paramDisposition = "rscd"
	paramType        = "rsct"
	paramExpires     = "se"
	paramSignature   = "sig"
)

const suffix = ".zip"

// Links signs links. One is given only to who may have the artifact. Create one with
// NewLinks.
type Links struct{ key signed.Key }

// NewLinks draws the key from the twin's seed.
func NewLinks(random *rng.Source) Links {
	return Links{signed.NewKey(random, "actions artifact links", base64.StdEncoding)}
}

// Link is the path and query of a link made now to an artifact, by its ID and its name,
// which the file it is saved as has.
func (l Links) Link(id int64, name string, now time.Time) string {
	path := Path + strconv.FormatInt(id, 10) + suffix
	query := url.Values{
		paramDisposition: {mime.FormatMediaType("attachment", map[string]string{"filename": name + suffix})},
		paramType:        {ContentType},
		paramExpires:     {now.Add(Lifetime).UTC().Format(time.RFC3339)},
	}
	query.Set(paramSignature, l.key.Sign(text(path, query)))
	return path + "?" + query.Encode()
}

// Good is the artifact that a link leads to, and the Content-Disposition to answer with. ok
// is false if it wasn't made here, was altered, or has expired.
func (l Links) Good(path string, query url.Values, now time.Time) (id int64, disposition string, ok bool) {
	if !l.key.Good(text(path, query), query.Get(paramSignature)) {
		return 0, "", false
	}
	ends, err := time.Parse(time.RFC3339, query.Get(paramExpires))
	if err != nil || !now.Before(ends) {
		return 0, "", false
	}
	// It was signed, so it is one that Link made.
	id, err = strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(path, Path), suffix), 10, 64)
	return id, query.Get(paramDisposition), err == nil
}

// text is what is signed: all that a link says.
func text(path string, query url.Values) string {
	return strings.Join([]string{path, query.Get(paramExpires), query.Get(paramType), query.Get(paramDisposition)}, "\n")
}
