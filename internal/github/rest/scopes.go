package rest

import (
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
)

// ErrAcceptedScopes means accepted_scopes.txt is malformed, or doesn't match
// operations.txt.
var ErrAcceptedScopes = errors.New("bad accepted_scopes.txt")

//go:embed accepted_scopes.txt
var acceptedScopesTxt string

// operations.txt is the codegen's list of implemented operations.
//
//go:embed operations.txt
var operationsTxt string

// accepted is an operation's X-Accepted-OAuth-Scopes (accepted_scopes.txt).
type accepted struct {
	ok string
	// none says the operation sends no X-Accepted-OAuth-Scopes at all
	// ("(none)" in the table), on any status.
	none bool
	// notFound is the value on a 404, if one was captured; nil means no 404
	// was, and the twin sends no header rather than guess.
	notFound *string
}

// installationOnly reports whether an implemented operation has no scopes:
// it takes an App's JWT (apps_auth.go), never a user's token, which it
// answers 401 with no OAuth headers (captured: org-apps 033). The
// installation token's operations answer a user's token 403 with an empty
// X-Accepted-OAuth-Scopes (captured: org-apps 035 and 036), so they have a
// line.
func installationOnly(op string) bool { return jwtOp(op) }

// parseAcceptedScopes reads accepted_scopes.txt, and fails unless it has
// exactly one line for each implemented operation (operations.txt) but the
// installation's and the plain ones (plainOp), which send no OAuth headers.
func parseAcceptedScopes(table, implementedTxt string) (map[string]accepted, error) {
	out := map[string]accepted{}
	for line := range strings.Lines(table) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "|")
		if len(cols) != 3 {
			return nil, fmt.Errorf("%w: %q has %d columns, want 3", ErrAcceptedScopes, line, len(cols))
		}
		op, ok, nf := strings.TrimSpace(cols[0]), strings.TrimSpace(cols[1]), strings.TrimSpace(cols[2])
		if _, dup := out[op]; dup {
			return nil, fmt.Errorf("%w: %s listed twice", ErrAcceptedScopes, op)
		}
		a := accepted{ok: ok}
		if ok == "(none)" {
			a = accepted{none: true}
			nf = "-"
		}
		switch nf {
		case "-":
		case "=":
			a.notFound = &a.ok
		default:
			a.notFound = &nf
		}
		out[op] = a
	}
	var want []string
	for line := range strings.Lines(implementedTxt) {
		if op := strings.TrimSpace(line); op != "" && !strings.HasPrefix(op, "#") && !installationOnly(op) && !plainOp(op) {
			want = append(want, op)
		}
	}
	var got []string
	for op := range out {
		got = append(got, op)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		return nil, fmt.Errorf("%w: it lists %v, operations.txt implements %v", ErrAcceptedScopes, got, want)
	}
	return out, nil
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
	if a, ok := h.accepted[op]; ok && !a.none {
		switch {
		case status != http.StatusNotFound:
			hd.Set("X-Accepted-OAuth-Scopes", a.ok) //nolint:canonicalheader // GitHub's spelling
		case a.notFound != nil:
			hd.Set("X-Accepted-OAuth-Scopes", *a.notFound) //nolint:canonicalheader // GitHub's spelling
		}
	}
	if c.ClientID != "" {
		hd.Set("X-OAuth-Client-Id", c.ClientID) //nolint:canonicalheader // GitHub's spelling
	}
}
