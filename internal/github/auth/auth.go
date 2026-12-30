// Package auth resolves who is calling the twin: the viewer of a request.
//
// The organisation domain answers differently for each kind of viewer
// (docs/domain.md "Viewers"), so both APIs ask here first. A bearer token maps
// to an actor (a user, or an App's bot) by a token_issued event; no Authorization header is the
// anonymous viewer; a token nobody issued is GitHub's 401. The viewer travels in the request
// context: handlers read it with ViewerFrom.
//
// What GitHub does, observed 2026-11-29 against api.github.com (not yet a
// recording; see "Callers" in docs/server.md):
//
//   - "Authorization: Bearer <t>" and "token <t>" (scheme case-insensitive)
//     are the same. An unknown or empty token is 401 {"message": "Bad
//     credentials", ...}, on any known route, public data included, and
//     before the API version is checked.
//   - Any other scheme (a bare word, Basic) is 401 "Requires authentication".
//     The twin doesn't implement Basic, though GitHub takes a token there.
//   - REST resolves the route first: a bad token on a path GitHub doesn't
//     have is a 404.
//   - /graphql answers a bad token the same REST-shaped 401, whatever the
//     body. With no token it answers 403 "API rate limit exceeded for <ip>",
//     with a graphql rate limit of 0.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Sentinel errors.
var (
	// ErrBadCredentials means the request carried a token that nobody issued
	// (or no token after a Bearer or token scheme).
	ErrBadCredentials = errors.New("bad credentials")
	// ErrRequiresAuthentication means the Authorization header is in a form
	// the twin doesn't accept.
	ErrRequiresAuthentication = errors.New("requires authentication")
	// ErrSuspended means the token is a suspended installation's: blocked
	// (GitHub's description of apps/suspend-installation), but with which
	// status and words isn't documented (docs/webhooks.md, W160), so every
	// door answers it "not implemented", in SuspendedMessage's words.
	ErrSuspended = errors.New("suspended installation")
)

// Viewer is who is calling: a login, or empty for anonymous. It is the type
// the projection's reads take.
type Viewer = orgproj.Viewer

// IsBot reports whether v is an App's bot (its installation token).
func IsBot(v Viewer) bool { return strings.HasSuffix(string(v), orgdomain.BotSuffix) }

// Credential is the caller's token: the viewer, and a user's OAuth scopes.
// The anonymous caller's is the zero Credential.
type Credential = orgproj.Credential

// Tokens looks a bearer token up. *orgproj.Reader implements it. It returns
// an error wrapping orgproj.ErrNotFound for a token nobody issued.
type Tokens interface {
	CredentialForToken(ctx context.Context, token string) (Credential, error)
}

// Clock gives the simulated time, which dates a rate-limit reset.
type Clock interface {
	Now() time.Time
}

// Authenticator resolves requests to viewers. Like the projection that it reads, it must only be
// used while the server holds the twin (internal/twin), because looking a token up reads the
// projection.
type Authenticator struct {
	tokens Tokens
	clock  Clock
}

// New returns an Authenticator.
func New(tokens Tokens, clock Clock) *Authenticator {
	return &Authenticator{tokens: tokens, clock: clock}
}

// WithViewer returns ctx carrying v, with no scopes: for a caller the twin
// knows only by login (tests, and git, which needs no scopes).
func WithViewer(ctx context.Context, v Viewer) context.Context {
	return WithCredential(ctx, Credential{Viewer: v})
}

// WithCredential returns ctx carrying c. The projection's reads take their
// access key from it (orgproj.AccessKey), so a read with an installation
// token reaches only what the token does.
func WithCredential(ctx context.Context, c Credential) context.Context {
	return orgproj.WithCredential(ctx, c)
}

// ViewerFrom is the viewer an Authenticator put in the request's context. A
// context without one is anonymous, so a handler can't be given more access
// than the request earned.
func ViewerFrom(ctx context.Context) Viewer { return CredentialFrom(ctx).Viewer }

// CredentialFrom is the credential in the request's context: the zero one,
// anonymous, if there is none.
func CredentialFrom(ctx context.Context) Credential { return orgproj.CredentialFrom(ctx) }

// Resolve is the credential for a request's Authorization header: the zero
// one (anonymous) if there is none, ErrBadCredentials for an unknown token,
// and ErrRequiresAuthentication for a scheme other than Bearer or token.
func (a *Authenticator) Resolve(r *http.Request) (Credential, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		return Credential{}, nil
	}
	scheme, token, _ := strings.Cut(header, " ")
	if !strings.EqualFold(scheme, "bearer") && !strings.EqualFold(scheme, "token") {
		return Credential{}, ErrRequiresAuthentication
	}
	return a.Credential(r.Context(), strings.TrimSpace(token))
}

// SuspendedMessage is what the twin says for ErrSuspended.
func SuspendedMessage() string {
	return "not implemented: " + orgdomain.ErrInstallationSuspended.Error()
}

// Credential is the token's credential, or ErrBadCredentials if nobody
// issued it (or it was revoked, or its installation is gone). Git sends its
// token another way (internal/github/gitserve), so it looks the token up
// here.
//
// An installation token past its expiry is refused the same way: GitHub's
// docs say an expired token is a 401 (believed to be this one). One whose
// installation is suspended is ErrSuspended.
func (a *Authenticator) Credential(ctx context.Context, token string) (Credential, error) {
	c, err := a.tokens.CredentialForToken(ctx, token)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return Credential{}, ErrBadCredentials
	case err != nil:
		return Credential{}, fmt.Errorf("resolve token: %w", err)
	}
	if g := c.Installation; g != nil && g.ExpiresAt != nil && !a.clock.Now().Before(*g.ExpiresAt) {
		return Credential{}, ErrBadCredentials
	}
	if g := c.Installation; g != nil && g.Suspended {
		return Credential{}, ErrSuspended
	}
	return c, nil
}

// Authenticate resolves the request's credential. If the credentials are
// refused it writes GitHub's 401 and returns false, and the caller must stop.
// On success the caller puts it in the context with WithCredential, for the
// handler to read with ViewerFrom and CredentialFrom. An error that isn't a
// refusal (the projection failing) is a 500 in the twin's own shape.
func (a *Authenticator) Authenticate(w http.ResponseWriter, r *http.Request) (Credential, bool) {
	c, err := a.Resolve(r)
	if err != nil {
		writeFailure(w, err)
		return Credential{}, false
	}
	return c, true
}

// RequireToken is for /graphql, which has no anonymous access: if the viewer
// Authenticate resolved is anonymous it writes GitHub's answer and returns
// false.
func (a *Authenticator) RequireToken(w http.ResponseWriter, r *http.Request, v Viewer) bool {
	if v != "" {
		return true
	}
	// Observed: the reset is an hour from now.
	faults.WriteAnonymousGraphQL(w, ClientIP(r), a.clock.Now().Add(time.Hour))
	return false
}

// ClientIP is the address GitHub's anonymous rate-limit messages name: the
// connection's.
func ClientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

const restDocs = "https://docs.github.com/rest"

func writeFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrBadCredentials):
		edge.Mark(w.Header(), edge.Edge)
		writeBody(w, http.StatusUnauthorized, "Bad credentials", restDocs, "401")
	case errors.Is(err, ErrRequiresAuthentication):
		edge.Mark(w.Header(), edge.Edge)
		writeBody(w, http.StatusUnauthorized, "Requires authentication", restDocs, "401")
	case errors.Is(err, ErrSuspended):
		writeBody(w, http.StatusNotImplemented, SuspendedMessage(), "", "501")
	default:
		writeBody(w, http.StatusInternalServerError, origin.Fault(w, err), "", "500")
	}
}

// writeBody writes GitHub's error shape: message, documentation_url and
// status, in that order, the last two left out when empty.
func writeBody(w http.ResponseWriter, code int, message, docs, status string) {
	type body struct {
		Message          string `json:"message"`
		DocumentationURL string `json:"documentation_url,omitempty"`
		Status           string `json:"status,omitempty"`
	}
	data, err := json.Marshal(body{Message: message, DocumentationURL: docs, Status: status})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(data)
}
