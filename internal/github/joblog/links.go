package joblog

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

// Path is what a link's path begins with, below the API's origin. A fault rule can name
// it.
const Path = "/_logs/"

// Lifetime is how long a link is good for: "This link expires after 1 minute".
const Lifetime = time.Minute

// The end of a link's path and its parameters, as the description's example has them.
const (
	signedContent  = "/signedlogcontent"
	paramExpires   = "urlExpires"
	paramMethod    = "urlSigningMethod"
	paramSignature = "urlSignature"
	signingMethod  = "HMACV1"
)

// Target is what a link leads to: a job's log, that of its step if Step isn't 0, or the
// archive of a run's attempt.
type Target struct {
	Job  int64
	Step int

	Run     int64
	Attempt int
}

func (t Target) path() string {
	switch {
	case t.Run != 0:
		return fmt.Sprintf("%sruns/%d/attempts/%d%s", Path, t.Run, t.Attempt, signedContent)
	case t.Step != 0:
		return fmt.Sprintf("%sjobs/%d/steps/%d%s", Path, t.Job, t.Step, signedContent)
	}
	return fmt.Sprintf("%sjobs/%d%s", Path, t.Job, signedContent)
}

// Links signs links: whoever has one may have the log, with no credential, until it ends.
// So one is given only to who may read the log. Create one with NewLinks.
type Links struct{ key []byte }

// NewLinks draws the key from the twin's seed.
func NewLinks(random *rng.Source) Links {
	draws := random.Fork("actions log links")
	var key []byte
	for range sha256.Size / 8 {
		key = binary.BigEndian.AppendUint64(key, draws.Uint64())
	}
	return Links{key}
}

// Link is the path and query of a link made now.
func (l Links) Link(t Target, now time.Time) string {
	expires := now.Add(Lifetime).UTC().Format(timeForm)
	return t.path() + "?" + url.Values{
		paramExpires: {expires}, paramMethod: {signingMethod},
		paramSignature: {l.sign(t.path(), expires)},
	}.Encode()
}

// Good is what a link leads to. ok is false if it wasn't made here, was altered, or has
// expired.
func (l Links) Good(path string, query url.Values, now time.Time) (t Target, ok bool) {
	expires := query.Get(paramExpires)
	// The texts are compared, as several decode to the same bytes.
	if query.Get(paramMethod) != signingMethod || !hmac.Equal([]byte(query.Get(paramSignature)), []byte(l.sign(path, expires))) {
		return Target{}, false
	}
	ends, err := time.Parse(timeForm, expires)
	if err != nil || !now.Before(ends) {
		return Target{}, false
	}
	// It was signed, so it is one that Target.path made.
	parts := strings.Split(strings.TrimPrefix(strings.TrimSuffix(path, signedContent), Path), "/")
	id, _ := strconv.ParseInt(parts[1], 10, 64)
	n := 0
	if len(parts) > 2 { //nolint:mnd // a kind, an ID, and what is in it
		n, _ = strconv.Atoi(parts[3])
	}
	if parts[0] == "runs" {
		return Target{Run: id, Attempt: n}, true
	}
	return Target{Job: id, Step: n}, true
}

func (l Links) sign(path, expires string) string {
	mac := hmac.New(sha256.New, l.key)
	_, _ = fmt.Fprintf(mac, "%s\n%s", path, expires) // a hash's Write never fails
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
