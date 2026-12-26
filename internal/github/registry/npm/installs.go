package npm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// Installing (docs/packages.md#installing). Each request has the GitHub token
// itself as its bearer, and is decided holding the twin.

// asked is a package as a path names it, without the scope's @.
type asked struct{ owner, name string }

// parse is the package that may have the name. A scope is matched ignoring case,
// as an owner is.
func (a asked) parse() (pkgdomain.Name, error) {
	return pkgdomain.ParseName(pkgdomain.NPM, "@"+orgdomain.Fold(a.owner)+"/"+a.name) //nolint:wrapcheck // only whether there is one matters
}

// missing is GitHub's answer for a package that doesn't exist (observed), and for
// one the caller can't read (believed).
func (a asked) missing() origin.Answer {
	return failure(http.StatusNotFound, fmt.Sprintf(`npm package "%s" does not exist under owner "%s"`, a.name, a.owner))
}

// entry is a request on a package that its caller may do.
type entry struct {
	ctx    context.Context //nolint:containedctx // the one request's, with its credential
	cred   auth.Credential
	viewer orgproj.Viewer
	name   pkgdomain.Name
	asked  asked
}

// enter is a request whose caller may do the action to the package, or the answer
// if they may not. Call it in every Decide: nothing is kept from the one before.
func (h *handler) enter(r *http.Request, a asked, action pkgproj.Action) (entry, origin.Answer, error) {
	n, bad := a.parse()
	cred, refused, err := h.bearer(r)
	if errors.Is(err, auth.ErrBadCredentials) {
		refused, err = badToken, nil
		if bad == nil && action == pkgproj.Pull {
			refused, err = h.badTokenOn(r.Context(), n)
		}
	}
	if err != nil || refused != nil {
		return entry{}, refused, err
	}
	if bad == nil {
		err = h.twin.Packages().Authorise(r.Context(), cred, pkgproj.ViaRegistry, action, n)
	} else if err = pkgproj.Allows(cred, pkgproj.ViaRegistry, action); err == nil { // a token is looked at first
		if action == pkgproj.Publish {
			return entry{}, badName(a), nil
		}
		err = pkgproj.ErrNotFound // no package has the name
	}
	if refused, err := refusal(err, a); err != nil || refused != nil {
		return entry{}, refused, err
	}
	return entry{ctx: auth.WithCredential(r.Context(), cred), cred: cred, viewer: cred.Viewer, name: n, asked: a}, nil, nil
}

// read answers a request on a package with what decide says of it, or with the
// refusal if its caller may not read it.
func (h *handler) read(w http.ResponseWriter, r *http.Request, a asked, decide func(*http.Request, entry) (origin.Answer, error)) {
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		on, refused, err := h.enter(r, a, pkgproj.Pull)
		if err != nil || refused != nil {
			return refused, err
		}
		return decide(r, on)
	})
}

// badToken is the twin's own refusal of a token that nobody issued, or that has
// ended, where GitHub's isn't known.
func badToken(w http.ResponseWriter, r *http.Request) {
	unbuilt("a token that nobody issued, or that has ended (K16)")(w, r)
}

// badTokenOn is the answer to a read of a package with such a token. For one that
// anybody may read it is GitHub's (captured, for a packument and a token nobody
// issued: registries 035 to 037). Any other gets the one refusal, there or not: a
// bad token learns nothing of what is private.
func (h *handler) badTokenOn(ctx context.Context, n pkgdomain.Name) (origin.Answer, error) {
	err := h.twin.Packages().Authorise(ctx, auth.Credential{}, pkgproj.ViaRegistry, pkgproj.Pull, n)
	switch {
	case err == nil, errors.Is(err, pkgproj.ErrAnonymous): // it is public
		return failure(http.StatusUnauthorized, "unauthenticated: User cannot be authenticated with the token provided."), nil
	case errors.Is(err, pkgproj.ErrNotFound):
		return badToken, nil
	}
	return nil, err //nolint:wrapcheck // it says it was reading a package's access
}

// bearer is whose token the request has: nobody's if it has no Authorization. The
// error is auth.ErrBadCredentials for one that nobody issued or that has ended.
func (h *handler) bearer(r *http.Request) (auth.Credential, origin.Answer, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		return auth.Credential{}, nil, nil
	}
	scheme, token, _ := strings.Cut(header, " ")
	if !strings.EqualFold(scheme, "bearer") {
		return auth.Credential{}, unbuilt("an Authorization that isn't a bearer, such as npm's _auth (K38)"), nil
	}
	c, err := h.authn.Credential(r.Context(), strings.TrimSpace(token))
	switch {
	case errors.Is(err, auth.ErrSuspended):
		return auth.Credential{}, failure(http.StatusNotImplemented, auth.SuspendedMessage()), nil
	case err != nil:
		return auth.Credential{}, nil, fmt.Errorf("an npm request's credential: %w", err)
	}
	return c, nil, nil
}

// refusal is how an answer of Authorise's is said: nil if it allows it.
func refusal(err error, a asked) (origin.Answer, error) {
	switch {
	case err == nil:
		return nil, nil //nolint:nilnil // no refusal
	case errors.Is(err, pkgdomain.ErrDeclined):
		return failure(http.StatusNotImplemented, err.Error()), nil
	case errors.Is(err, pkgproj.ErrScope), errors.Is(err, pkgproj.ErrIntegration):
		// Remembered, with no source read (K14).
		return failure(http.StatusForbidden, "Permission permission_denied: The token provided does not match expected scopes."), nil
	case errors.Is(err, pkgproj.ErrAnonymous):
		// Captured for a public package's packument (registries 031 to 033), and
		// believed for its tarball and dist-tags, and for a write, which GitHub's
		// guide says needs a token.
		return failure(http.StatusUnauthorized, "authentication token not provided"), nil
	case errors.Is(err, pkgproj.ErrRole):
		return mayNotWrite, nil
	case errors.Is(err, pkgproj.ErrNotFound):
		return a.missing(), nil
	}
	return nil, err
}

// packument answers with all there is to install of a package.
func (h *handler) packument(r *http.Request, on entry) (origin.Answer, error) {
	p, err := h.twin.Packages().Packument(on.ctx, on.viewer, on.name)
	if err != nil {
		return nil, fmt.Errorf("read an npm package: %w", err)
	}
	short := npmdoc.WantsShort(r.Header.Values("Accept"))
	render, media := full, npmdoc.MediaFull
	if short {
		render, media = abbreviated, npmdoc.MediaShort
	}
	doc, err := render(p, on.name, h.origin.URL(r))
	if err != nil {
		return nil, err
	}
	body, err := npmdoc.Encode(doc)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says it was encoding
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Vary", "Accept") // npm keeps answers, by their URL (twin)
		write(w, media, body)
	}, nil
}

// distTags answers with the version each tag is on.
func (h *handler) distTags(_ *http.Request, on entry) (origin.Answer, error) {
	tags, _, err := h.twin.Packages().Tags(on.ctx, on.viewer, on.name, "", -1)
	if err != nil {
		return nil, fmt.Errorf("read dist-tags: %w", err)
	}
	body, err := npmdoc.Encode(tagsOf(tags))
	if err != nil {
		return nil, err //nolint:wrapcheck // it says it was encoding
	}
	return func(w http.ResponseWriter, _ *http.Request) { write(w, npmdoc.MediaFull, body) }, nil
}

func write(w http.ResponseWriter, media string, body []byte) {
	w.Header().Set("Content-Type", media)
	_, _ = w.Write(body) // the client is gone
}

// tarballURL is where a packument says a version's tarball is.
func tarballURL(origin string, n pkgdomain.Name, version, shasum string) string {
	return origin + n.TarballPath(version, shasum)
}

// tarball redirects to a version's bytes, as a container's blob is (believed,
// K13).
func (h *handler) tarball(r *http.Request, on entry, version, shasum string) (origin.Answer, error) {
	v, err := h.twin.Packages().VersionByName(on.ctx, on.viewer, on.name, version)
	if errors.Is(err, pkgproj.ErrNotFound) || err == nil && v.NPM.Shasum != shasum {
		// The status is HTTP's, and the words are the twin's (K14).
		return failure(http.StatusNotFound, fmt.Sprintf("npm package %s has no tarball %s/%s", on.name, version, shasum)), nil
	} else if err != nil {
		return nil, fmt.Errorf("find a tarball: %w", err)
	}
	location := h.origin.URL(r) + h.tickets.Path(v.NPM.Digest)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}, nil
}

// ticketed streams the tarball that a redirect leads to. The ticket is all it
// asks for: it was given to somebody who could read the package.
func (h *handler) ticketed(r *http.Request) (origin.Answer, error) {
	d := digest.Digest(strings.TrimPrefix(r.URL.Path, registry.BlobsPath))
	if !h.tickets.Good(d, r.URL.Query().Get("ticket")) {
		return failure(http.StatusForbidden, "the ticket isn't this tarball's"), nil // (twin)
	}
	store, err := h.twin.Blobs()
	if err != nil {
		return nil, fmt.Errorf("stream %s: %w", d, err)
	}
	answer, err := origin.Blob(store, d, http.Header{"Content-Type": {"application/octet-stream"}}) // believed
	if err != nil {
		return nil, fmt.Errorf("stream %s: %w", d, err)
	}
	return answer, nil
}
