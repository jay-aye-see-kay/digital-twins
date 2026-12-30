package registry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// Publishing (docs/npm.md, "Publishing"). The caller is let in before the body is read,
// which is read without the twin, its tarball going to the store as it comes; and they are
// let in again as the one event is appended, as minutes may have passed. What isn't
// allowed is the domain's to say (pkgdomain), but for what only a request has: its token
// and its body.

// maxRest is the most of a publish that isn't its tarball: a manifest, with room for what
// goes round it.
const maxRest = pkgdomain.MaxManifest + 64<<10

// maxPackument is the most of a body with no tarball in it: a whole packument, sent back.
// It is the twin's own. A package of a thousand versions may have 20 MB.
const maxPackument = 256 << 20

// publish is a PUT of a package, which is a publish, or a deprecation if there is no
// tarball in it (deprecate.go). Which it is shows once all of it has come, so what is
// refused before that is what neither may.
func (h *Handler) publish(w http.ResponseWriter, r *request) {
	h.origin.Run(w, r.Request, func(held *http.Request) (answer, error) {
		req := &request{Request: held, Match: r.Match}
		refused, err := h.enter(req, either)
		if err != nil {
			return nil, err
		}
		if refused != nil {
			return drained(refused), nil
		}
		unpublishable, err := h.enter(req, publishing)
		if err != nil {
			return nil, err
		}
		store, err := h.twin.Blobs()
		if err != nil {
			return nil, fmt.Errorf("npm publish: %w", err)
		}
		return func(w http.ResponseWriter, body *http.Request) {
			c, bad := h.read(body.Body, store, r, unpublishable)
			_, _ = io.Copy(io.Discard, body.Body)                            // what a refusal left of it
			h.origin.Run(w, body, func(held *http.Request) (answer, error) { //nolint:contextcheck // the request has it
				req := &request{Request: held, Match: r.Match}
				to := publishing
				if c.packument != nil {
					to = changing
				}
				if refused, err := h.enter(req, to); err != nil || refused != nil {
					return refused, err
				}
				if bad != nil {
					return bad()
				}
				if c.packument != nil {
					return h.deprecate(req, c.packument)
				}
				if err := h.twin.Append(req.token.User, c.version); err != nil {
					return h.refusal(err, subject{name: c.version.Package, version: c.version.Version})
				}
				return says(http.StatusOK, succeeded), nil
			})
		}, nil
	})
}

const succeeded = `{"success":true}` // [A]

// drained is an answer that is given once all of the request's body has come: npm's client
// sends a whole publish before it looks for one.
func drained(a answer) answer {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // one that is cut short changes no answer
		a(w, r)
	}
}

// act is what somebody would do to a package.
type act int

const (
	either     act = iota // publishing or changing, as isn't known yet
	publishing            // a version
	changing              // its dist-tags, or what is deprecated
)

// enter is whether a request may do something to its package, whatever else it says: nil
// for yes. Its token is the caller's from then on.
func (h *Handler) enter(r *request, to act) (answer, error) {
	if refused, err := h.admit(r); err != nil || refused != nil {
		return refused, err
	}
	name, may := r.Params["package"], h.twin.MayPublish
	if to == changing {
		may = h.twin.MayChange
	}
	if err := may(r.token.User, name); err != nil {
		return h.refusal(err, subject{name: name, tag: r.Params["tag"]})
	}
	n, _ := npmdoc.ParseName(name)
	over := r.token.Over(n)
	switch {
	case over != orgdomain.ReadWrite && over != orgdomain.StageOnly:
		return wrong(http.StatusForbidden, msgToken)
	case to == either:
		return nil, nil //nolint:nilnil // no refusal
	case to == publishing && over == orgdomain.StageOnly: // it may do the rest [D1]
		return wrong(http.StatusForbidden, msgStageOnly)
	case r.token.Bypass2FA, to == changing && r.token.TwoFactor != orgdomain.AuthAndWrites: // [D8] [C]
		return nil, nil //nolint:nilnil // no refusal
	case r.token.TwoFactor == orgdomain.NoTwoFactor:
		return wrong(http.StatusForbidden, msgTwoFactor)
	case r.Header.Get("Npm-Otp") != "":
		return notImplemented(r.Operation, "a one-time password (npm-otp): use a token that has bypass_2fa"), nil
	}
	a, err := wrong(http.StatusUnauthorized, msgOTP)
	return with(http.Header{"Www-Authenticate": {"OTP"}}, a), err
}

// The words of refusals. Which are npm's, and who says so: docs/npm.md, "What a publish is
// refused with", "Dist-tags" and "Deprecating".
const (
	msgStageOnly  = "E_STAGE_REQUIRED: this token can't publish a version directly. Run npm stage publish, and have the version approved." // the code [A]; the rest (twin)
	msgToken      = "You may not perform that action with these credentials."                                                              //nolint:gosec // G101: words, and no credential
	msgTwoFactor  = "Two-factor authentication or granular access token with bypass 2fa enabled is required to publish packages."          //nolint:gosec // G101: likewise
	msgOTP        = "You must provide a one-time pass."
	msgScope      = "Scope not found"
	msgPlan       = "You must sign up for private packages"
	msgTooLarge   = "Payload Too Large"
	msgPermission = "You do not have permission to publish %q. Are you logged in as the correct user?"
	msgPublished  = "You cannot publish over the previously published versions: %s."
	msgSimilar    = "Package name too similar to existing package %s"
	msgUnscoped   = "Can't restrict access to unscoped packages."
	msgLatest     = `must have a "latest" dist-tag`
	msgNoVersion  = "tag points to invalid version: %s"
	msgUnchanged  = "Unprocessable Entity"
)

// wrong is a refusal in the shape that npm's has: its client reads error.
func wrong(status int, words string) (answer, error) {
	return saysJSON(status, npmdoc.Object{{Key: "error", Value: words}})
}

// subject is what a refusal is of: a package, and a version or a dist-tag of it.
type subject struct{ name, version, tag string }

// refusal is how npm says what a domain refused, the one place that does. What is nobody's
// refusal is the twin's own failure.
func (h *Handler) refusal(err error, of subject) (answer, error) {
	if of.tag != "" && errors.Is(err, pkgdomain.ErrUnseen) { // as the list of them has it (O020)
		return says(http.StatusNotFound, notFoundText), nil
	}
	for _, r := range []struct {
		is     error
		status int
		words  string
	}{
		{pkgdomain.ErrUnseen, http.StatusNotFound, "Not found"},
		{pkgdomain.ErrScope, http.StatusNotFound, msgScope},
		{pkgdomain.ErrPermission, http.StatusForbidden, fmt.Sprintf(msgPermission, of.name)},
		{pkgdomain.ErrPlan, http.StatusPaymentRequired, msgPlan},
		{pkgdomain.ErrPublished, http.StatusForbidden, fmt.Sprintf(msgPublished, of.version)},
		{pkgdomain.ErrUnscoped, http.StatusBadRequest, msgUnscoped},
		{pkgdomain.ErrLatest, http.StatusBadRequest, msgLatest},
		{pkgdomain.ErrNoVersion, http.StatusBadRequest, fmt.Sprintf(msgNoVersion, of.tag)},
		{pkgdomain.ErrUnchanged, http.StatusUnprocessableEntity, msgUnchanged},
		{pkgdomain.ErrTooLarge, http.StatusRequestEntityTooLarge, msgTooLarge},
	} {
		if errors.Is(err, r.is) {
			return wrong(r.status, r.words)
		}
	}
	switch {
	case errors.Is(err, pkgdomain.ErrSimilar):
		like, err := h.twin.Similar(of.name)
		if err != nil {
			return nil, err //nolint:wrapcheck // the twin's own
		}
		return wrong(http.StatusForbidden, fmt.Sprintf(msgSimilar, like))
	case errors.Is(err, pkgdomain.ErrNotImplemented):
		return wrong(http.StatusNotImplemented, "not implemented: publish: "+err.Error())
	case errors.Is(err, eventlog.ErrInvalid): // a name, a version, a tag, a manifest or a tarball: words of the twin's
		return wrong(http.StatusBadRequest, "Bad Request: "+err.Error())
	}
	return nil, err
}

// badBody is what is wrong with a body, said once the caller has been let in again: nil for
// nothing.
type badBody func() (answer, error)

func bad(status int, format string, args ...any) badBody {
	return func() (answer, error) { return wrong(status, fmt.Sprintf(format, args...)) }
}

// invalid is a body that isn't a publish, in the twin's words: npm's are "Bad Request".
func invalid(format string, args ...any) badBody {
	return bad(http.StatusBadRequest, "Bad Request: "+format, args...)
}

// content is what a body has: a version, or a packument with no tarball beside it.
type content struct {
	version   pkgdomain.VersionPublished
	packument *npmdoc.Document
}

// read reads a body, and stores its tarball, unless the caller can't publish one. What it
// refuses leaves nothing in the store. It takes as long as the client does, so it isn't
// called holding the twin.
func (h *Handler) read(body io.Reader, store *blob.Store, r *request, unpublishable answer) (content, badBody) {
	none := content{}
	doc, refused := npmdoc.Read(body, store, npmdoc.Limits{Attachments: 1, Attachment: pkgdomain.MaxTarball, Rest: maxPackument, Text: npmdoc.Provenance})
	if refused != nil {
		return none, unreadable(*refused, r)
	}
	defer doc.Cancel()
	unserved := func(what string) badBody {
		return func() (answer, error) { return notImplemented(r.Operation, what), nil }
	}
	if len(doc.Attachments) == 0 || !doc.Attachments[0].HasData() {
		switch {
		case doc.Members[versions] != nil:
			return content{packument: doc}, nil
		case doc.Members["users"] != nil:
			return none, unserved("a star")
		}
		return none, invalid("it has no versions")
	}
	if unpublishable != nil {
		return none, func() (answer, error) { return unpublishable, nil }
	}
	tarball := doc.Attachments[0]
	if len(doc.Attachments) > 1 || npmdoc.Provenance(tarball.Name) {
		return none, unserved(withProvenance)
	}
	if rest(doc) > maxRest {
		return none, bad(http.StatusRequestEntityTooLarge, "%s", msgTooLarge)
	}
	p, wrong := published(doc, r.Params["package"])
	if wrong != nil {
		return none, wrong
	}
	if tarball.Length != nil && *tarball.Length != tarball.Size {
		return none, invalid("the tarball is %d bytes, and its length says %d", tarball.Size, *tarball.Length)
	}
	var err error
	if p.Tarball, err = tarball.Commit(); err != nil {
		return none, failed(err)
	}
	// It is read now, so that the publish's check needn't while it holds the twin. That judges it.
	if _, err := h.twin.Tarballs().Read(p.Tarball); err != nil && !errors.Is(err, eventlog.ErrInvalid) {
		return none, failed(err)
	}
	return content{version: p}, nil
}

// rest is how large a document is without its attachments.
func rest(doc *npmdoc.Document) int {
	n := 0
	for key, value := range doc.Members {
		n += len(key) + len(value)
	}
	return n
}

const withProvenance = "a publish with provenance"

// failed is the twin's own failure to read a body.
func failed(err error) badBody {
	return func() (answer, error) { return nil, fmt.Errorf("npm publish: %w", err) }
}

// published is the event of a document, but for its tarball.
func published(doc *npmdoc.Document, to string) (pkgdomain.VersionPublished, badBody) {
	var (
		p      pkgdomain.VersionPublished
		name   string
		access *pkgdomain.Access
		all    map[string]json.RawMessage
		tags   map[string]string
	)
	for _, m := range []struct {
		key  string
		into any
	}{{nameKey, &name}, {versions, &all}, {distTags, &tags}, {"access", &access}} {
		if refused := doc.Member(m.key, m.into); refused != nil {
			return p, invalid("its %s: %v", refused.Member, refused.Err)
		}
	}
	switch {
	case name != to:
		return p, invalid("it is of %q, and was sent to %s", name, to)
	case len(all) != 1:
		return p, invalid("a publish is of one version, and this has %d", len(all))
	}
	p.Package = name
	for p.Version, p.Manifest = range all { // the one
	}
	for _, tag := range slices.Sorted(maps.Keys(tags)) {
		if tags[tag] != p.Version { // "must be the version being uploaded" [A]
			return p, invalid("the tag %q is on %q, and the publish is of %s", tag, tags[tag], p.Version)
		}
		p.Tags = append(p.Tags, tag)
	}
	if access != nil {
		p.Access = *access
		if p.Access == "" { // which an event says for nothing
			return p, invalid("its access is empty")
		}
	}
	return p, nil
}

// unreadable is why a body can't be read.
func unreadable(b npmdoc.BodyRefusal, r *request) badBody {
	switch b.Reason {
	case npmdoc.BodyMalformed:
		if b.Err != nil {
			return invalid("%v", b.Err)
		}
	case npmdoc.BodyCutShort:
		return invalid("it ends too soon")
	case npmdoc.BodyTrailing:
		return invalid("something follows the document")
	case npmdoc.BodyTwice:
		return invalid("%q is there twice", b.Member)
	case npmdoc.BodyShape:
		return invalid("its %s: %v", b.Member, b.Err)
	case npmdoc.BodyNotBase64:
		return invalid("its tarball isn't base64")
	case npmdoc.BodyStream: // whose client has gone, or was told of no length that holds
		return invalid("it was cut off: %v", b.Err)
	case npmdoc.BodyAttachments:
		return func() (answer, error) { return notImplemented(r.Operation, withProvenance), nil }
	case npmdoc.BodyAttachment, npmdoc.BodyRest:
		return bad(http.StatusRequestEntityTooLarge, "%s", msgTooLarge)
	case npmdoc.BodyStore:
		return failed(b.Err)
	}
	return invalid("malformed JSON")
}
