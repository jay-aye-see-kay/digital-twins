package container

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/signed"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// tokens are the registry tokens /token has given out. They are rows that requests use up
// (served.Module), as giving one is nobody's write. Use them only while holding the twin.
type tokens struct {
	key  signed.Key
	twin *twin.Twin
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

// told is a scope as a row has it.
type told struct {
	Package pkgdomain.Name `json:"package"`
	Pull    bool           `json:"pull"`
	Push    bool           `json:"push"`
}

// newTokens draws a key of its own from the seed.
func newTokens(t *twin.Twin) *tokens {
	return &tokens{key: signed.NewKey(t.Rand(), "container registry tokens", base64.RawURLEncoding), twin: t}
}

// issue is the token for a grant: an HMAC of it, so the same seed and the same
// request give the same token, whatever was asked in between.
func (t *tokens) issue(g grant) (string, error) {
	var text strings.Builder
	_, _ = fmt.Fprintf(&text, "%q", g.credential) // a Builder's Write never fails
	scopes := make([]told, len(g.scopes))
	for i, s := range g.scopes {
		_, _ = fmt.Fprintf(&text, " %q %t %t", s.name, s.pull, s.push)
		scopes[i] = told{s.name, s.pull, s.push}
	}
	token := t.key.Sign(text.String())
	raw, err := json.Marshal(scopes) //nolint:musttag // a package's name writes itself
	if err != nil {
		return "", fmt.Errorf("a registry token: %w", err)
	}
	return token, t.twin.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		tx.Exec(`INSERT OR REPLACE INTO registry_tokens (token, credential, scopes) VALUES (?, ?, ?)`, token, g.credential, string(raw))
		return nil
	})
}

// find is what a token stands for, or ok false for one that wasn't given out.
func (t *tokens) find(ctx context.Context, token string) (g grant, ok bool, err error) {
	var scopes []told
	err = t.twin.Ask(ctx, func(db projection.DB) error {
		ok = db.Get(`SELECT credential, scopes FROM registry_tokens WHERE token = ?`, []any{strings.TrimSpace(token)}, &g.credential, projection.ScanJSON(&scopes))
		return nil
	})
	for _, s := range scopes {
		g.scopes = append(g.scopes, scope{s.Package, s.Pull, s.Push})
	}
	return g, ok, err //nolint:wrapcheck // it says what it is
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
