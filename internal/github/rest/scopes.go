package rest

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// loadTable is the operations table (optable), read once, with every row
// checked against GitHub's operations, the domains' write types and the
// credentials this package takes.
var loadTable = sync.OnceValues(func() (optable.Table, error) { //nolint:gochecknoglobals // a constant table, checked once
	t, err := optable.Load()
	if err != nil {
		return nil, fmt.Errorf("rest: %w", err)
	}
	methods := map[string]string{}
	for _, op := range operations {
		methods[op.id] = op.method
	}
	if err := errors.Join(t.CheckOperations(methods), t.CheckWrites(domains.Payloads()), checkCredentials(t)); err != nil {
		return nil, fmt.Errorf("rest: %w", err)
	}
	return t, nil
})

// checkCredentials refuses a row whose scopes disagree with its credentials. An
// operation that takes an App's JWT (jwt in the table) has no scopes: it never takes a user's
// token, which it answers 401 with no OAuth headers (captured: org-apps 033).
// The installation token's operations answer a user's token 403 with an empty
// X-Accepted-OAuth-Scopes (captured: org-apps 035 and 036), so they have
// scopes. The plain ones send no OAuth headers either.
func checkCredentials(t optable.Table) error {
	for _, id := range t.REST() {
		r := t[id]
		if (r.Permissions.JWT || plainOp(id)) && !r.Scopes.None {
			return fmt.Errorf("%w: %s: it sends no OAuth headers, so its scopes are (none)", optable.ErrTable, id)
		}
	}
	return nil
}

// acceptedScopes are the scopes the row says the operation accepts of a
// classic token, for requireAccepted.
func acceptedScopes(row optable.Row) []orgdomain.Scope {
	names := row.Scopes.Accepted()
	out := make([]orgdomain.Scope, 0, len(names))
	for _, name := range names {
		out = append(out, orgdomain.Scope(name))
	}
	return out
}

// setScopeHeaders adds GitHub's OAuth headers to an answer for a user's token
// (captured on every such answer but a 304 and a 302 redirect; an API's 301
// with its JSON body has them: git-rest 657, a renamed branch): the token's
// scopes, the OAuth app that minted it, and what the operation accepts. An
// anonymous caller and an App's bot get none.
func (h *Handler) setScopeHeaders(hd http.Header, op string, status int, c auth.Credential) {
	if !c.OAuth || status == http.StatusNotModified || (status >= 300 && status < 400 && status != http.StatusMovedPermanently) {
		return
	}
	hd.Set("X-OAuth-Scopes", strings.Join(c.Scopes, ", ")) //nolint:canonicalheader // GitHub's spelling, as it sends it
	if row, ok := h.table[op]; ok && !row.Scopes.None {
		switch {
		case status != http.StatusNotFound:
			hd.Set("X-Accepted-OAuth-Scopes", row.Scopes.Value) //nolint:canonicalheader // GitHub's spelling
		case row.Scopes.NotFound != nil:
			hd.Set("X-Accepted-OAuth-Scopes", *row.Scopes.NotFound) //nolint:canonicalheader // GitHub's spelling
		}
	}
	if c.ClientID != "" {
		hd.Set("X-OAuth-Client-Id", c.ClientID) //nolint:canonicalheader // GitHub's spelling
	}
}
