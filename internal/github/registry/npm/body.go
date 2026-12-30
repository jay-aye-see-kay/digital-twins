package npm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// maxRest is the most of a publish that isn't its tarball: a manifest, with room
// for what goes round it.
const maxRest = pkgdomain.MaxDocument + 64<<10

// ErrBody means the body isn't a publish: not JSON, not in a publish's shape, or
// saying two things of its tarball.
var ErrBody = errors.New("not an npm publish")

// Publish is what a publish's body says, whose tarball is an upload. End with Cancel, which
// removes that if no write has taken it.
type Publish struct {
	// Name is the package's, with its scope.
	Name    string
	Version string
	// Manifest is the version's, as sent.
	Manifest json.RawMessage
	// Tags are the dist-tags, in byte order.
	Tags []string
	// Tarball is its bytes, which have been checked against the manifest's dist.
	Tarball blob.Ref
	// Members are all of the document's but _attachments, as sent: access is one.
	Members map[string]json.RawMessage

	Cancel func()
}

// Event is the publish as the log has it.
func (p Publish) Event() pkgdomain.NPMVersionPublished {
	return pkgdomain.NPMVersionPublished{Package: p.Name, Version: p.Version, Manifest: p.Manifest, Tags: p.Tags, Tarball: p.Tarball}
}

// ReadPublish reads the body of a publish to the package that its URL names,
// sending its tarball to the state as it comes. It holds
// what isn't the tarball, a little over pkgdomain.MaxDocument at most, so call it
// without the twin's lock. Unless it returns no error nothing is left of it.
//
// The error is ErrBody; blob.ErrCut, if reading failed; projection.ErrFault;
// pkgdomain.ErrTooLarge; pkgdomain.ErrManifest, for a manifest that isn't its
// version's or its tarball's; or pkgdomain.ErrDeclined, for what the twin doesn't
// take, such as a body with no tarball (npm deprecate and unpublish, K15).
func ReadPublish(r io.Reader, store blob.Store, to pkgdomain.Name) (Publish, error) {
	doc, refused := npmdoc.Read(r, store, npmdoc.Limits{Attachments: 1, Attachment: pkgdomain.MaxTarball, Rest: maxRest})
	if refused != nil {
		return Publish{}, bodyRefusal(refused)
	}
	p, err := publish(doc, to)
	if p.Cancel = doc.Cancel; err != nil {
		doc.Cancel()
	}
	return p, err
}

func declined(format string, args ...any) error {
	return fmt.Errorf("%w: %w", pkgdomain.ErrDeclined, fmt.Errorf(format, args...)) //nolint:err113 // the reason, beside its sentinel
}

// bodyRefusal is why a body can't be read, in the twin's words (K14): nil for no
// refusal.
func bodyRefusal(r *npmdoc.BodyRefusal) error {
	if r == nil {
		return nil
	}
	switch r.Reason {
	case npmdoc.BodyMalformed:
		if r.Err != nil {
			return fmt.Errorf("%w: %w", ErrBody, r.Err)
		}
	case npmdoc.BodyCutShort:
		return fmt.Errorf("%w: it ends too soon", ErrBody)
	case npmdoc.BodyTrailing:
		return fmt.Errorf("%w: something after the document", ErrBody)
	case npmdoc.BodyTwice:
		return fmt.Errorf("%w: %q is there twice", ErrBody, r.Member)
	case npmdoc.BodyShape:
		return fmt.Errorf("%w: its %s: %w", ErrBody, r.Member, r.Err)
	case npmdoc.BodyNotBase64:
		return fmt.Errorf("%w: its tarball isn't base64", ErrBody)
	case npmdoc.BodyAttachments:
		return declined("a publish with two attachments, as with provenance")
	case npmdoc.BodyAttachment:
		return fmt.Errorf("npm publish: %w: a tarball of %d bytes or more", pkgdomain.ErrTooLarge, pkgdomain.MaxTarball)
	case npmdoc.BodyRest:
		return declined("a publish of over %d bytes beside its tarball", maxRest)
	case npmdoc.BodyStream:
		return fmt.Errorf("%w: npm publish: %w", blob.ErrCut, r.Err)
	case npmdoc.BodyStore:
		return fmt.Errorf("npm publish: %w", r.Err)
	}
	return fmt.Errorf("%w: malformed JSON", ErrBody)
}

// publish is the one publish that GitHub's registry takes: of one version, with its
// tarball and nothing else, to the package that the URL names.
func publish(doc *npmdoc.Document, to pkgdomain.Name) (Publish, error) {
	out := Publish{Members: doc.Members}
	switch n := len(doc.Attachments); {
	case n > 1:
		return out, declined("a publish with %d attachments, as with provenance", n)
	case n == 0 || !doc.Attachments[0].HasData():
		return out, declined("an npm document with no tarball, as deprecate and unpublish send (K15)")
	}
	tarball := doc.Attachments[0]
	if tarball.Length != nil && *tarball.Length != tarball.Size {
		return out, fmt.Errorf("%w: its tarball is %d bytes, and its length says %d", ErrBody, tarball.Size, *tarball.Length)
	}
	var (
		versions map[string]json.RawMessage
		tags     map[string]string
	)
	if err := errors.Join(
		bodyRefusal(doc.Member("name", &out.Name)), bodyRefusal(doc.Member("versions", &versions)), bodyRefusal(doc.Member("dist-tags", &tags)),
	); err != nil {
		return out, err
	}
	if len(versions) != 1 {
		return out, declined("a publish of %d versions at once", len(versions))
	}
	for out.Version, out.Manifest = range versions { // the one
	}
	out.Tags = slices.Sorted(maps.Keys(tags))
	for _, tag := range out.Tags {
		if tags[tag] != out.Version {
			return out, declined("a publish of version %s that puts the tag %s on %s", out.Version, tag, tags[tag])
		}
	}
	contents, err := pkgdomain.ReadNPM(out.Name, out.Version, out.Manifest)
	if err != nil {
		return out, fmt.Errorf("npm publish: %w", err)
	}
	if out.Name != to.String() {
		return out, fmt.Errorf("%w of %s: it is of %s", ErrBody, to, out.Name)
	}
	if err := pkgdomain.CheckDist(contents.Dist, tarball.Dist); err != nil {
		return out, fmt.Errorf("npm publish: %w", err)
	}
	out.Tarball = tarball.Ref()
	return out, nil
}
