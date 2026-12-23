package container

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// tokens are the registry tokens /token has given out. They are transport state:
// in memory, gone with the process, and not in the log. Use them only while
// holding the twin.
type tokens struct {
	key    []byte
	grants map[string]grant
}

// grant is what a registry token stands for. It says nothing of what its holder
// may do now: each request asks that again (handler.access).
type grant struct {
	// credential is the GitHub token it was exchanged for, "" for nobody.
	credential string
	scopes     []scope
}

// scope is what a client asked to do with one package.
type scope struct {
	name       pkgdomain.Name // its owner folded
	pull, push bool
}

// newTokens draws a key of its own from the seed.
func newTokens(random *rng.Source) *tokens {
	draws := random.Fork("container registry tokens")
	var key []byte
	for range sha256.Size / 8 {
		key = binary.BigEndian.AppendUint64(key, draws.Uint64())
	}
	return &tokens{key: key, grants: map[string]grant{}}
}

// issue is the token for a grant: an HMAC of it, so the same seed and the same
// request give the same token, whatever was asked in between.
func (t *tokens) issue(g grant) string {
	mac := hmac.New(sha256.New, t.key)
	_, _ = fmt.Fprintf(mac, "%q", g.credential) // a hash's Write never fails
	for _, s := range g.scopes {
		_, _ = fmt.Fprintf(mac, " %q %t %t", s.name, s.pull, s.push)
	}
	token := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	t.grants[token] = g
	return token
}

// on is what the grant has for a package, from all of its scopes.
func (g grant) on(n pkgdomain.Name) scope {
	all := scope{name: n}
	for _, s := range g.scopes {
		if s.name == n {
			all.pull = all.pull || s.pull
			all.push = all.push || s.push
		}
	}
	return all
}
