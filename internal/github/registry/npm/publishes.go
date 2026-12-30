package npm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
)

// Publishing (docs/packages.md#publishing): a version with its tarball, and the
// dist-tags. Each lets its caller in, reads the body without the twin, and takes
// the twin again to let them in once more and append the one event.

// maxTagBody is room for a version as a JSON string, however it is escaped.
const maxTagBody = 4 << 10

// publish answers the PUT of a package.
func (h *handler) publish(w http.ResponseWriter, r *http.Request, a asked) {
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		on, refused, err := h.enter(r, a, pkgproj.Publish)
		if err != nil || refused != nil {
			return refused, err
		}
		store, err := h.twin.Blobs()
		if err != nil {
			return nil, fmt.Errorf("npm publish: %w", err)
		}
		return func(w http.ResponseWriter, r *http.Request) {
			p, err := ReadPublish(r.Body, store, on.name)
			h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) { //nolint:contextcheck // a write isn't the request's to cancel
				if err != nil {
					return writeRefusal(err)
				}
				return h.record(r, a, p)
			})
		}, nil
	})
}

// record appends a publish whose tarball is in the store. It stays there if the
// publish is refused now, as nothing deletes a blob.
func (h *handler) record(r *http.Request, a asked, p Publish) (origin.Answer, error) {
	on, refused, err := h.enter(r, a, pkgproj.Publish)
	if err != nil || refused != nil {
		return refused, err
	}
	if err := h.checkAccess(on, p.Members["access"]); err != nil {
		return writeRefusal(err)
	}
	if _, err := h.twin.Writer().Append(on.cred, p.Event()); errors.Is(err, eventlog.ErrExists) {
		// Remembered, with no source read (K14).
		return failure(http.StatusConflict, "Cannot publish over existing version"), nil
	} else if err != nil {
		return writeRefusal(err)
	}
	return done(http.StatusCreated), nil
}

// checkAccess refuses a publish that asks for a visibility (npm publish --access)
// other than the one the package has, or would have as a new one. npm's own
// registry changes it, and GitHub's guide says only that a package starts private
// (K39).
func (h *handler) checkAccess(on entry, raw json.RawMessage) error {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	public := false
	switch p, err := h.twin.Packages().Package(on.ctx, on.viewer, on.name); {
	case err == nil:
		public = p.Visibility == pkgdomain.Public
	case !errors.Is(err, pkgproj.ErrNotFound):
		return fmt.Errorf("npm publish: %w", err)
	}
	if s := string(raw); s == `"public"` && public || s == `"restricted"` && !public {
		return nil
	}
	return declined("a publish with access %s to a package that isn't so (K39)", raw)
}

// setTag answers the PUT of a dist-tag, whose body is the version as a JSON
// string.
func (h *handler) setTag(w http.ResponseWriter, r *http.Request, a asked, tag string) {
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		if _, refused, err := h.enter(r, a, pkgproj.Publish); err != nil || refused != nil {
			return refused, err
		}
		return func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(io.LimitReader(r.Body, maxTagBody+1))
			var version *string
			if err != nil || len(body) > maxTagBody || json.Unmarshal(body, &version) != nil || version == nil {
				failure(http.StatusBadRequest, "a dist-tag's body is a version, as a JSON string")(w, r) // (twin)
				return
			}
			h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) { //nolint:contextcheck // a write isn't the request's to cancel
				return h.tag(r, a, func(n pkgdomain.Name) eventlog.Payload {
					return pkgdomain.NPMTagSet{Package: n.String(), Tag: tag, Version: *version}
				}, "version "+*version)
			})
		}, nil
	})
}

// removeTag answers the DELETE of a dist-tag.
func (h *handler) removeTag(w http.ResponseWriter, r *http.Request, a asked, tag string) {
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		return h.tag(r, a, func(n pkgdomain.Name) eventlog.Payload {
			return pkgdomain.NPMTagRemoved{Package: n.String(), Tag: tag}
		}, "dist-tag "+tag)
	})
}

// tag appends a change of a package's dist-tags. needs is what the package has to
// have for it.
func (h *handler) tag(r *http.Request, a asked, change func(pkgdomain.Name) eventlog.Payload, needs string) (origin.Answer, error) {
	on, refused, err := h.enter(r, a, pkgproj.Publish)
	if err != nil || refused != nil {
		return refused, err
	}
	// Who may make the package gets here without there being one.
	if _, err := h.twin.Packages().Package(on.ctx, on.viewer, on.name); errors.Is(err, pkgproj.ErrNotFound) {
		return a.missing(), nil
	} else if err != nil {
		return nil, fmt.Errorf("change a dist-tag: %w", err)
	}
	if _, err := h.twin.Writer().Append(on.cred, change(on.name)); errors.Is(err, eventlog.ErrReference) {
		// The status is HTTP's, and the words are the twin's (K14).
		return failure(http.StatusNotFound, fmt.Sprintf("npm package %s has no %s", on.name, needs)), nil
	} else if err != nil {
		return writeRefusal(err)
	}
	return done(http.StatusOK), nil
}

// unscoped refuses a publish to a name with no scope, which no package of
// GitHub's has.
func (h *handler) unscoped(w http.ResponseWriter, r *http.Request) {
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		cred, refused, err := h.bearer(r)
		if errors.Is(err, auth.ErrBadCredentials) {
			return badToken, nil
		}
		if err != nil || refused != nil {
			return refused, err
		}
		if err := pkgproj.Allows(cred, pkgproj.ViaRegistry, pkgproj.Publish); err != nil {
			return refusal(err, asked{})
		}
		return failure(http.StatusBadRequest, "GitHub Packages only supports scoped npm packages"), nil // [npm]'s words (K14)
	})
}

// badName refuses a publish to a name that no package may have. The rule is
// GitHub's guide's, and the words are the twin's (K14).
func badName(a asked) origin.Answer {
	return failure(http.StatusBadRequest, fmt.Sprintf("@%s/%s can't be an npm package's name: it takes lowercase letters, digits, - _ and .", a.owner, a.name))
}

// mayNotWrite is the answer to who can read a package and no more: remembered,
// with no source read (K14).
func mayNotWrite(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusForbidden, "Permission permission_denied: write_package")
}

// writeRefusal is how a write that was let in is refused, or the twin's own
// failure. The statuses are HTTP's, and the words are the twin's (K14).
func writeRefusal(err error) (origin.Answer, error) {
	switch {
	case errors.Is(err, pkgdomain.ErrDeclined):
		return failure(http.StatusNotImplemented, err.Error()), nil
	case errors.Is(err, eventlog.ErrNotAllowed):
		return mayNotWrite, nil
	case errors.Is(err, pkgdomain.ErrTooLarge):
		return failure(http.StatusRequestEntityTooLarge, "an npm package's tarball must be smaller than 256 MB"), nil
	case errors.Is(err, blob.ErrInline), errors.Is(err, blob.ErrStore):
		return nil, err
	case errors.Is(err, ErrBody), errors.Is(err, blob.ErrCut), errors.Is(err, eventlog.ErrInvalid):
		return failure(http.StatusBadRequest, err.Error()), nil
	}
	return nil, err
}

// done is the answer to a write that was recorded. npm's client reads only its
// status, and what it and the body are is K40.
func done(status int) origin.Answer {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", npmdoc.MediaFull)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"ok":true}`) // the client is gone
	}
}
