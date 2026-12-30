package container

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// Pushing a manifest (docs/packages.md#pushing), the one event of a push. The
// blobs it names are the package's already (uploads.go).

// pushed is a manifest as it came.
type pushed struct {
	tag       string // "" for one pushed by its digest
	mediaType string
	data      []byte
}

// push answers the PUT of a manifest: it lets the caller in, reads the manifest
// without the twin, and takes the twin again to record it.
func (h *handler) push(r *http.Request, on target) (origin.Answer, error) {
	if _, refused, err := h.enter(r, on.repository, pkgproj.Publish); err != nil || refused != nil {
		return refused, err
	}
	if r.URL.Query().Has("tag") {
		return declined("tagging a manifest with ?tag="), nil
	}
	var (
		m    pushed
		want digest.Digest
	)
	if strings.Contains(on.reference, ":") {
		var refused origin.Answer
		if want, refused = parseDigest(on.reference); refused != nil {
			return refused, nil
		}
	} else if m.tag = on.reference; !pkgdomain.ValidTag(m.tag) {
		// distribution has no route for it, as for a blob without its digest
		// (believed).
		return func(w http.ResponseWriter, _ *http.Request) { notFoundPage(w) }, nil
	}
	// None, or one that can't be read, is refused as a type of "".
	m.mediaType, _, _ = mime.ParseMediaType(r.Header.Get("Content-Type"))

	return func(w http.ResponseWriter, r *http.Request) {
		var err error
		m.data, err = io.ReadAll(io.LimitReader(r.Body, pkgdomain.MaxDocument+1))
		switch {
		case err != nil:
			manifestInvalid(w, r) // cut off
		case len(m.data) > pkgdomain.MaxDocument:
			declined(fmt.Sprintf("a manifest over %d bytes", pkgdomain.MaxDocument))(w, r)
		case want != "" && digest.FromBytes(m.data) != want:
			digestInvalid(w, r)
		default:
			h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) { return h.record(r, on, m) }) //nolint:contextcheck // a write isn't the request's to cancel
		}
	}, nil
}

// record appends the event of a manifest, if who sent it may still push and all
// that it names is there, and answers from the projection.
func (h *handler) record(r *http.Request, on target, m pushed) (origin.Answer, error) {
	p, refused, err := h.enter(r, on.repository, pkgproj.Publish)
	if err != nil || refused != nil {
		return refused, err
	}
	contents, err := pkgdomain.ReadManifest(m.mediaType, m.data)
	if err != nil {
		return pushRefusal(err)
	}
	ev := pkgdomain.ContainerManifestPushed{Package: on.repository, Tag: m.tag, MediaType: m.mediaType}
	if !contents.Index { // an index's manifests are versions, which the domain knows
		if ev.Layers, err = h.layers(p, contents); err != nil {
			return pushRefusal(err)
		}
	}
	ev.Manifest = blob.NewRef(m.data)
	if _, err := h.twin.Writer().Append(p.cred, ev); err != nil {
		return pushRefusal(err)
	}
	if err := h.named(p.name, ev.Layers); err != nil {
		return nil, err
	}
	v, err := h.twin.Packages().VersionByName(p.ctx, p.viewer, p.name, ev.Manifest.Digest.String())
	if err != nil {
		return nil, fmt.Errorf("read the manifest that was pushed: %w", err)
	}
	return h.created(r, on.repository, manifests, v.Container.Digest), nil
}

// layers are the refs of an image's blobs, which the package has to have: that
// the twin does says that somebody has them.
func (h *handler) layers(p entry, c pkgdomain.Contents) ([]blob.Ref, error) {
	refs := make([]blob.Ref, 0, len(c.Names))
	for _, d := range c.Names {
		has, err := h.has(p, p.name, d.Digest)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, fmt.Errorf("%w: %s in %s", blob.ErrMissing, d.Digest, p.name)
		}
		ref := blob.Ref{Digest: d.Digest}
		if err := h.twin.Ask(p.ctx, func(db projection.DB) (err error) {
			ref.Size, err = blob.In(db).Stat(d.Digest)
			return err //nolint:wrapcheck // as below
		}); err != nil {
			return nil, fmt.Errorf("name a layer: %w", err)
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// pushRefusal is how a refused manifest is answered, or the twin's own failure.
func pushRefusal(err error) (origin.Answer, error) {
	switch {
	case errors.Is(err, pkgdomain.ErrDeclined):
		return refusal(err)
	case errors.Is(err, blob.ErrMissing), errors.Is(err, pkgdomain.ErrManifestUnknown):
		return failure(http.StatusBadRequest, codeManifestBlobUnknown, "blob unknown to registry"), nil
	case errors.Is(err, pkgdomain.ErrManifest):
		return manifestInvalid, nil
	case errors.Is(err, eventlog.ErrNotAllowed):
		return denied, nil
	}
	return nil, err
}

func manifestInvalid(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusBadRequest, codeManifestInvalid, "manifest invalid")
}
