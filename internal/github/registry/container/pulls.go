package container

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// Pulling (docs/packages.md#pulling): manifests, blobs, tags and referrers. Each
// is decided holding the twin, and what a client then reads comes a chunk at a time, so
// it is held in no memory, and what happens to the package meanwhile doesn't end
// it.

// entry is a request on a repository that handler.access let through.
type entry struct {
	ctx        context.Context //nolint:containedctx // the one request's, with its credential
	cred       auth.Credential
	viewer     orgproj.Viewer
	repository string // as the path has it
	name       pkgdomain.Name
}

// enter is a request that may do the action to the repository, or the answer if
// it may not (handler.access).
func (h *handler) enter(r *http.Request, repository string, a pkgproj.Action) (entry, origin.Answer, error) {
	cred, refused, err := h.access(r, repository, a)
	if err != nil || refused != nil {
		return entry{}, refused, err
	}
	name, _ := packageName(repository) // access refuses what can't be one
	return entry{ctx: auth.WithCredential(r.Context(), cred), cred: cred, viewer: cred.Viewer, repository: repository, name: name}, nil, nil
}

// pull answers a GET or HEAD on a repository, whoever it is from.
func (h *handler) pull(r *http.Request, on target) (origin.Answer, error) {
	p, refused, err := h.enter(r, on.repository, pkgproj.Pull)
	if err != nil || refused != nil {
		return refused, err
	}
	switch on.kind {
	case manifests:
		return h.manifest(r, p, on.reference)
	case blobs:
		return h.blob(r, p, on.reference)
	case referrers:
		// A 404 for a manifest that exists (observed), so whatever is asked.
		return manifestUnknown, nil
	case tags:
		return h.tags(r, p)
	}
	return notImplemented, nil
}

func manifestUnknown(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, codeManifestUnknown, "manifest unknown")
}

// manifest answers with a manifest's bytes as they were pushed, by tag or digest.
func (h *handler) manifest(r *http.Request, p entry, reference string) (origin.Answer, error) {
	var (
		v   pkgproj.Version
		err error
	)
	if strings.Contains(reference, ":") {
		d, refused := parseDigest(reference)
		if refused != nil {
			return refused, nil
		}
		v, err = h.twin.Packages().VersionByName(p.ctx, p.viewer, p.name, d.String())
	} else {
		v, err = h.twin.Packages().VersionByTag(p.ctx, p.viewer, p.name, reference)
	}
	if errors.Is(err, pkgproj.ErrNotFound) {
		return manifestUnknown, nil
	} else if err != nil {
		return nil, fmt.Errorf("pull a manifest: %w", err)
	}
	m := v.Container
	if refused := unaccepted(r.Header.Values("Accept"), m.MediaType); refused != nil {
		return refused, nil
	}
	return h.stored(h.origin.Whole, m.Digest, m.MediaType), nil
}

// unaccepted is the refusal of a manifest whose type the request's Accept doesn't
// name, or nil. ghcr takes no Accept and */* for one that doesn't (captured:
// registries 007 to 009 and 012 to 014), of OCI's types. That a type is enough
// among others, and that a HEAD is refused as a GET is, are believed; the rest is
// refused by name (K10): any wildcard but */*, and what isn't a media type.
func unaccepted(accept []string, mediaType string) origin.Answer {
	unsure := ""
	for item := range strings.SplitSeq(strings.Join(accept, ","), ",") {
		media, _, err := mime.ParseMediaType(item)
		switch {
		case strings.TrimSpace(item) == "" || err == nil && media == "*/*": // as no Accept
		case err == nil && media == mediaType:
			return nil
		case err != nil || strings.Contains(media, "*") || !strings.Contains(media, "/"):
			unsure = strings.TrimSpace(item)
		}
	}
	if unsure != "" {
		return declined("a manifest of type " + mediaType + " for an Accept of " + unsure + " (K10)")
	}
	switch mediaType {
	case ocispec.MediaTypeImageIndex:
		return failure(http.StatusNotFound, codeManifestUnknown, "OCI index found, but Accept header does not support OCI indexes")
	case ocispec.MediaTypeImageManifest:
		return failure(http.StatusNotFound, codeManifestUnknown, "OCI manifest found, but Accept header does not support OCI manifests")
	}
	return declined("a manifest of type " + mediaType + " for an Accept without it (K10)")
}

// blob answers a GET with the redirect to the blob's bytes, and a HEAD itself
// (captured: registries 018 and 019).
func (h *handler) blob(r *http.Request, p entry, reference string) (origin.Answer, error) {
	d, refused := parseDigest(reference)
	if refused != nil {
		return refused, nil
	}
	if has, err := h.has(p, p.name, d); err != nil {
		return nil, err
	} else if !has {
		return failure(http.StatusNotFound, codeBlobUnknown, "blob unknown to registry"), nil
	}
	if r.Method == http.MethodHead {
		return h.stored(h.origin.Whole, d, mediaBytes), nil
	}
	location := h.origin.URL(r) + h.tickets.Path(d)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location)
		w.Header().Set("Content-Type", mediaBytes)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}, nil
}

// has is whether the package has the blob: an image of it names it, or it was
// uploaded or mounted there and none does yet, as a client asks between that and
// its manifest.
func (h *handler) has(p entry, n pkgdomain.Name, d digest.Digest) (bool, error) {
	unnamed := false
	if err := h.twin.Ask(p.ctx, func(db projection.DB) error {
		unnamed = db.Has(`SELECT 1 FROM registry_unnamed WHERE package = ? AND digest = ?`, n.String(), string(d))
		return nil
	}); err != nil || unnamed {
		return unnamed, err //nolint:wrapcheck // it says what it is
	}
	_, err := h.twin.Packages().Blob(p.ctx, p.viewer, n, d)
	if errors.Is(err, pkgproj.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("find a blob: %w", err)
	}
	return true, nil
}

// ticketed answers where a blob's redirect leads. The ticket is all it asks for:
// it was given to somebody who could read a package that names the blob.
func (h *handler) ticketed(r *http.Request) (origin.Answer, error) {
	d := digest.Digest(strings.TrimPrefix(r.URL.Path, registry.BlobsPath))
	if !h.tickets.Good(d, r.URL.Query().Get("ticket")) {
		return denied, nil
	}
	return h.stored(h.origin.Blob, d, mediaBytes), nil
}

// stored streams the blob that has the digest: origin.Whole, or
// origin.Blob where a Range may be asked for.
func (h *handler) stored(stream func(blob.Store, digest.Digest, http.Header) origin.Answer, d digest.Digest, mediaType string) origin.Answer {
	return stream(h.twin.Blobs(), d, http.Header{
		"Content-Type":          {mediaType},
		"Docker-Content-Digest": {d.String()},
		"Etag":                  {`"` + d.String() + `"`},
	})
}

// digestInvalid is the answer to a digest that isn't one, or isn't that of what
// came with it.
func digestInvalid(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusBadRequest, codeDigestInvalid, "provided digest did not match uploaded content")
}

// parseDigest reads a digest in a path, or refuses it.
func parseDigest(s string) (digest.Digest, origin.Answer) {
	d, err := digest.Parse(s)
	switch {
	case errors.Is(err, digest.ErrDigestUnsupported), err == nil && d.Algorithm() != digest.SHA256:
		return "", declined("a digest that isn't sha256: " + s)
	case err != nil:
		return "", digestInvalid
	}
	return d, nil
}

// tags lists the tags in byte order, n of them after last.
func (h *handler) tags(r *http.Request, p entry) (origin.Answer, error) {
	q, limit := r.URL.Query(), -1
	if n := q.Get("n"); n != "" {
		i, err := strconv.ParseUint(n, 10, 31)
		if err != nil {
			//nolint:nilerr // a refusal is an answer
			return failure(http.StatusBadRequest, codePageInvalid, "invalid number of results requested"), nil
		}
		limit = int(i)
	}
	found, more, err := h.twin.Packages().Tags(p.ctx, p.viewer, p.name, q.Get("last"), limit)
	if errors.Is(err, pkgproj.ErrNotFound) { // a push of a new package looks first
		return failure(http.StatusNotFound, codeNameUnknown, "repository name not known to registry"), nil
	} else if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	body := struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}{p.repository, make([]string, len(found))}
	for i, t := range found {
		body.Tags[i] = t.Name
	}
	link := ""
	if more && len(found) > 0 { // n=0 has no next page
		next := url.Values{"last": {found[len(found)-1].Name}, "n": {strconv.Itoa(limit)}}
		link = "<" + r.URL.EscapedPath() + "?" + next.Encode() + `>; rel="next"`
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		if link != "" {
			w.Header().Set("Link", link)
		}
		write(w, mediaJSON, http.StatusOK, body)
	}, nil
}
