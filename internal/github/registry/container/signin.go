package container

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// Signing in (docs/packages.md#signing-in): a request with no bearer is
// challenged, /token exchanges a GitHub token (or nothing) for a registry token,
// and each request with one is checked again, credential and access both.

const (
	// service is the challenge's, whatever the origin: a client passes it back.
	service = "ghcr.io"
	// anyRepository is what /v2/ challenges for (observed). No package is meant.
	anyRepository = "user/image"

	pull = "pull"
	push = "push"
)

func (h *handler) tokenRoute(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.origin.Run(w, r, h.token)
	case http.MethodPost: // OAuth2's: a client then uses GET (believed, K8)
		unsupported(w, r)
	default:
		notImplemented(w, r)
	}
}

// token exchanges the caller's credential for a registry token with the scopes
// they ask for: all of them, or none.
func (h *handler) token(r *http.Request) (origin.Answer, error) {
	secret, cred, err := h.signIn(r)
	switch {
	case errors.Is(err, auth.ErrBadCredentials):
		return denied, nil
	case errors.Is(err, auth.ErrSuspended):
		return suspended, nil
	case err != nil:
		return nil, err
	}
	g := grant{credential: secret}
	asked, unknown := repositoriesOf(scopesOf(r.URL.Query()))
	if unknown != "" {
		return declined("a token for the scope " + unknown), nil
	}
	for _, a := range asked {
		refused, err := origin.Answer(denied), error(nil) // what can't be a package's name is no package's
		var ok bool
		if a.name, ok = packageName(a.repository); ok {
			refused, err = h.may(r.Context(), cred, a.scope)
		}
		if err != nil {
			return nil, err
		}
		if refused != nil {
			if a.repository == anyRepository && cred.Viewer != "" {
				continue // a client signing in, that asks for what /v2/ challenged it for
			}
			return refused, nil
		}
		g.scopes = append(g.scopes, a.scope)
	}
	var body struct {
		Token string `json:"token"`
	}
	if body.Token, err = h.tokens.issue(g); err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter, _ *http.Request) { write(w, mediaJSON, http.StatusOK, body) }, nil
}

// signIn is who /token's Basic credentials are: the password is a GitHub token,
// and the user name is anything. None is nobody.
func (h *handler) signIn(r *http.Request) (secret string, c auth.Credential, err error) {
	if r.Header.Get("Authorization") == "" {
		return "", auth.Credential{}, nil
	}
	_, secret, ok := r.BasicAuth()
	if !ok {
		return "", auth.Credential{}, auth.ErrBadCredentials
	}
	c, err = h.authn.Credential(r.Context(), secret)
	if err != nil {
		return "", auth.Credential{}, fmt.Errorf("sign in to the container registry: %w", err)
	}
	return secret, c, nil
}

// scopesOf are the scopes a client asks for: a parameter each, or one with
// spaces between them.
func scopesOf(q url.Values) []string {
	return strings.Fields(strings.Join(q["scope"], " "))
}

// asking is what a client asks to do with one repository.
type asking struct {
	repository string // as it was asked
	scope
}

// repositoriesOf puts together what is asked of each repository. docker's push
// asks for one twice at once, pull and then pull,push: read apart, the first is of
// a package that isn't there yet. unknown is the first scope parseScope refuses.
func repositoriesOf(scopes []string) (asked []asking, unknown string) {
	for _, one := range scopes {
		repository, s, ok := parseScope(one)
		if !ok {
			return nil, one
		}
		i := slices.IndexFunc(asked, func(a asking) bool { return a.repository == repository })
		if i < 0 {
			asked = append(asked, asking{repository: repository, scope: s})
			continue
		}
		asked[i].pull, asked[i].push = asked[i].pull || s.pull, asked[i].push || s.push
	}
	return asked, ""
}

// parseScope reads "repository:acme/web:pull,push". It isn't ok for another kind
// of thing (registry:catalog:*), or another action (delete), which the twin
// refuses by name. The scope has no name yet.
func parseScope(asked string) (name string, s scope, ok bool) {
	kind, rest, _ := strings.Cut(asked, ":")
	i := strings.LastIndex(rest, ":")
	if kind != "repository" || i < 0 {
		return "", scope{}, false
	}
	for action := range strings.SplitSeq(rest[i+1:], ",") {
		switch action {
		case pull:
			s.pull = true
		case push:
			s.push = true
		default:
			return "", scope{}, false
		}
	}
	return rest[:i], s, true
}

// may is whether the credential may have the scope: nil, or the refusal. Who may
// push may pull what they push, even before the package is there.
func (h *handler) may(ctx context.Context, c auth.Credential, s scope) (origin.Answer, error) {
	action := pkgproj.Pull
	if s.push {
		action = pkgproj.Publish
	}
	return refusal(h.twin.Packages().Authorise(ctx, c, pkgproj.ViaRegistry, action, s.name))
}

func packageName(name string) (pkgdomain.Name, bool) {
	n, err := pkgdomain.ParseName(pkgdomain.Container, name)
	n.Owner = orgdomain.Fold(n.Owner)
	return n, err == nil
}

// refusal is how an answer of Authorise's is said: nil if it allows it. What
// can't be read is in the same words as what isn't there.
func refusal(err error) (origin.Answer, error) {
	switch {
	case err == nil:
		return nil, nil //nolint:nilnil // no refusal
	case errors.Is(err, pkgdomain.ErrDeclined):
		return failure(http.StatusNotImplemented, codeUnsupported, err.Error()), nil
	case errors.Is(err, pkgproj.ErrAnonymous), errors.Is(err, pkgproj.ErrScope), errors.Is(err, pkgproj.ErrIntegration),
		errors.Is(err, pkgproj.ErrNotFound), errors.Is(err, pkgproj.ErrRole):
		return denied, nil
	}
	return nil, err
}

// base answers GET /v2/, which is how a client asks whether it is signed in.
func (h *handler) base(r *http.Request) (origin.Answer, error) {
	_, _, refused, err := h.bearer(r, h.challenge(r, anyRepository, pull))
	if err != nil || refused != nil {
		return refused, err
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", mediaJSON)
		_, _ = io.WriteString(w, "{}") // distribution's body (believed); the client is gone
	}, nil
}

// catalog refuses to list every repository, in GitHub's words for a request with no
// token and for one with an anonymous token to pull (captured: registries 024 and
// 025). What any other token gets isn't known (K11).
func (h *handler) catalog(r *http.Request) (origin.Answer, error) {
	challenge := h.challenge(r, anyRepository, pull)
	authorization := r.Header.Get("Authorization")
	if authorization == "" {
		return bare(challenge), nil
	}
	scheme, token, _ := strings.Cut(authorization, " ")
	g, ok, err := h.tokens.find(r.Context(), token)
	if err != nil {
		return nil, err
	}
	pulls := slices.ContainsFunc(g.scopes, func(s scope) bool { return s.pull })
	if !strings.EqualFold(scheme, "bearer") || !ok || g.credential != "" || !pulls {
		return notImplemented, nil
	}
	return h.challengeSaying(r, anyRepository, pull, "unauthenticated: User cannot be authenticated with the token provided."), nil
}

// access is who a request on a repository is from, or the answer if they may not
// do it. Call it in every Decide, and again in an upload's last: a token that was
// revoked and a package made private stop a client that is signed in.
func (h *handler) access(r *http.Request, repository string, a pkgproj.Action) (auth.Credential, origin.Answer, error) {
	actions := pull
	if a != pkgproj.Pull {
		actions = pull + "," + push // the token specification's
	}
	g, c, refused, err := h.bearer(r, bare(h.challenge(r, repository, actions)))
	if err != nil || refused != nil {
		return c, refused, err
	}
	n, ok := packageName(repository)
	has := g.on(n)
	if !ok || a == pkgproj.Pull && !has.pull || a != pkgproj.Pull && !has.push {
		return c, denied, nil
	}
	ctx, packages := r.Context(), h.twin.Packages()
	err = packages.Authorise(ctx, c, pkgproj.ViaRegistry, a, n)
	if a == pkgproj.Pull && has.push && errors.Is(err, pkgproj.ErrNotFound) {
		// A push asks first what is there already, of a package it may be about
		// to make.
		err = packages.Authorise(ctx, c, pkgproj.ViaRegistry, pkgproj.Publish, n)
	}
	refused, err = refusal(err)
	return c, refused, err
}

// bearer is what the request's registry token stands for, and whose it is now.
// With none it is refused with the challenge, and one whose credential has ended
// is one that nobody issued (believed, K9).
func (h *handler) bearer(r *http.Request, challenge origin.Answer) (grant, auth.Credential, origin.Answer, error) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "bearer") {
		return grant{}, auth.Credential{}, challenge, nil
	}
	g, ok, err := h.tokens.find(r.Context(), token)
	if err != nil {
		return grant{}, auth.Credential{}, nil, err
	}
	if !ok {
		return grant{}, auth.Credential{}, invalidToken, nil
	}
	if g.credential == "" {
		return g, auth.Credential{}, nil, nil
	}
	c, err := h.authn.Credential(r.Context(), g.credential)
	switch {
	case errors.Is(err, auth.ErrBadCredentials):
		return grant{}, auth.Credential{}, invalidToken, nil
	case errors.Is(err, auth.ErrSuspended):
		return grant{}, auth.Credential{}, suspended, nil
	case err != nil:
		return grant{}, auth.Credential{}, nil, fmt.Errorf("a registry token's credential: %w", err)
	}
	return g, c, nil, nil
}

// challenge is the 401 that says where to get a token, and for what.
func (h *handler) challenge(r *http.Request, repository, actions string) origin.Answer {
	return h.challengeSaying(r, repository, actions, "authentication required")
}

func (h *handler) challengeSaying(r *http.Request, repository, actions, message string) origin.Answer {
	name := (&url.URL{Path: repository}).EscapedPath() // no quote ends the string
	header := fmt.Sprintf(`Bearer realm="%s/token",service="%s",scope="repository:%s:%s"`, h.origin.URL(r), service, name, actions)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", header)
		writeError(w, http.StatusUnauthorized, codeUnauthorized, message)
	}
}

// suspended is the answer to the token of an App whose installation is suspended.
func suspended(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, codeUnsupported, auth.SuspendedMessage())
}

// denied is the one refusal of a caller who may not: what they may not see and
// what isn't there are the same (observed).
func denied(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusForbidden, codeDenied, "requested access to the resource is denied")
}

// invalidToken is the answer to a bearer nobody issued (observed).
func invalidToken(w http.ResponseWriter, _ *http.Request) {
	withoutTwoHeaders(w)
	writeErrorAs(w, mediaText, http.StatusForbidden, codeDenied, "invalid token")
}

// bare is an answer without the two headers that some of ghcr's lack.
func bare(answer origin.Answer) origin.Answer {
	return func(w http.ResponseWriter, r *http.Request) {
		withoutTwoHeaders(w)
		answer(w, r)
	}
}

func withoutTwoHeaders(w http.ResponseWriter) {
	w.Header().Del(apiVersionHeader)
	w.Header().Del(strictHeader)
}
