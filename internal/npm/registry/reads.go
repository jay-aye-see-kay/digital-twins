package registry

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What is read of a package (docs/npm.md, "Reading a package"). Nobody is answered of what
// is public, and a restricted package is to anybody else as one that isn't there.

// The values of Cache-Control.
const (
	fiveMinutes = "public, max-age=300"
	forAYear    = "public, immutable, max-age=31557600"
)

// The bodies of what isn't there that are texts and no objects (O012, O020, O021).
const (
	notFoundText    = `"Not Found"`
	versionNotFound = "version not found: "
)

// viewer is who asks about a package: "" for nobody, and for who has a token that may do
// nothing with it.
func viewer(t orgproj.Token, name string) string {
	n, ok := npmdoc.ParseName(name)
	if !ok || t.Over(n) == orgdomain.NoAccess {
		return ""
	}
	return t.User
}

// find is the package that a path names, or the answer if there is none to be seen.
func (h *Handler) find(r *request, missing answer) (pkgproj.Package, answer, error) {
	name := r.Params["package"]
	p, err := h.twin.Packages().Package(r.Context(), name, viewer(r.token, name))
	if errors.Is(err, pkgproj.ErrNotFound) {
		return p, missing, nil
	}
	return p, nil, err //nolint:wrapcheck // it says what it is
}

// openly is the headers of an answer that any page may read.
func openly(more ...string) http.Header {
	h := http.Header{"Access-Control-Allow-Origin": {"*"}}
	for pair := range slices.Chunk(more, 2) {
		h.Set(pair[0], pair[1])
	}
	return h
}

// nowhere is the 404 of a packument or a tarball. Of a name with a scope it has fewer
// headers (O018, O019, O048, O079).
func nowhere(name string) answer {
	a := says(http.StatusNotFound, notFound)
	if strings.HasPrefix(name, "@") {
		return a
	}
	return with(openly("Cache-Control", fiveMinutes), a)
}

// at is the root of the addresses in an answer.
func (h *Handler) at(r *request) string { return origin.URL(r.Request, h.url) }

func (h *Handler) version(r *request) (answer, error) {
	p, missing, err := h.find(r, with(openly(), says(http.StatusNotFound, notFoundText)))
	if err != nil || missing != nil {
		return missing, err
	}
	asked := r.Params["version"]
	v, err := h.twin.Packages().Version(r.Context(), p, asked)
	if errors.Is(err, pkgproj.ErrNotFound) {
		a, err := saysJSON(http.StatusNotFound, versionNotFound+asked)
		return with(openly(), a), err
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	body, err := v.Full.ByItself(tarballAddress(h.at(r), p.Name, v.Name))
	if err != nil {
		return nil, fmt.Errorf("version %s of %s: %w", v.Name, p.Name, err)
	}
	return with(openly("Cache-Control", "max-age=300", "Vary", varies), says(http.StatusOK, string(body))), nil
}

// tarball streams the file of a version, as npm does itself (O078). One that is sent whole
// is a download, and is counted before it is sent.
func (h *Handler) tarball(r *request) (answer, error) {
	missing := nowhere(r.Params["package"])
	p, refused, err := h.find(r, missing)
	if err != nil || refused != nil {
		return refused, err
	}
	n, _ := npmdoc.ParseName(p.Name)
	number, ok := strings.CutPrefix(r.Params["file"], n.Name+"-")
	number, isTarball := strings.CutSuffix(number, ".tgz")
	if !ok || !isTarball || !exact(number) { // a tag has no file
		return missing, nil
	}
	v, err := h.twin.Packages().Version(r.Context(), p, number)
	if errors.Is(err, pkgproj.ErrNotFound) {
		return missing, nil
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	header := openly(
		"Content-Type", "application/octet-stream", "Cache-Control", forAYear, "ETag", `"`+v.MD5+`"`,
		"Last-Modified", v.Published.Format(http.TimeFormat),
	)
	var size int64
	if err := h.twin.Ask(r.Context(), func(db projection.DB) (err error) {
		size, err = blob.In(db).Stat(v.Digest)
		return err //nolint:wrapcheck // as below
	}); err != nil {
		return nil, fmt.Errorf("a tarball: %w", err)
	}
	// What it is answered with is known by answering it with no body, and so no byte of it.
	head, tried := r.Clone(r.Context()), origin.NewBuffer()
	head.Method = http.MethodHead
	maps.Copy(tried.Head, header)
	http.ServeContent(tried, head, "", time.Time{}, io.NewSectionReader(strings.NewReader(""), 0, size))
	if r.Method == http.MethodGet && tried.Status == http.StatusOK {
		who := cmp.Or(r.token.User, orgdomain.Anonymous)
		if err := h.twin.Append(who, countdomain.TarballDownloaded{Package: p.Name, Version: v.Name}); err != nil {
			return nil, err //nolint:wrapcheck // likewise
		}
	}
	return h.origin.Blob(h.twin.Blobs(), v.Digest, header), nil
}

func (h *Handler) distTags(r *request) (answer, error) {
	p, missing, err := h.find(r, says(http.StatusNotFound, notFoundText))
	if err != nil || missing != nil {
		return missing, err
	}
	tags, err := h.twin.Packages().Tags(r.Context(), p)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	return saysJSON(http.StatusOK, tagged(tags))
}

func tagged(tags []pkgproj.Tag) npmdoc.Object {
	out := make(npmdoc.Object, len(tags))
	for i, t := range tags {
		out[i] = npmdoc.Member{Key: t.Name, Value: t.Version}
	}
	return out
}

func (h *Handler) visibility(r *request) (answer, error) {
	p, missing, err := h.find(r, says(http.StatusNotFound, notFound))
	if err != nil || missing != nil {
		return missing, err
	}
	return saysJSON(http.StatusOK, npmdoc.Object{{Key: "public", Value: p.Access == pkgdomain.Public}})
}

func (h *Handler) collaborators(r *request) (answer, error) {
	p, missing, err := h.find(r, says(http.StatusNotFound, notFound))
	if err != nil || missing != nil {
		return missing, err
	}
	people, err := h.twin.Packages().People(r.Context(), p)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	out := make(npmdoc.Object, len(people))
	for i, c := range people {
		out[i] = npmdoc.Member{Key: c.Name, Value: access(c.Permission)}
	}
	return saysJSON(http.StatusOK, out)
}

// access is a permission as the registry says it: npm's client shows it as the other
// (O039, O042).
func access(p orgdomain.Permission) string {
	if p == orgdomain.ReadWrite {
		return "write"
	}
	return "read"
}

func (h *Handler) userPackages(r *request) (answer, error) {
	return h.held(r, r.Params["user"], h.twin.Packages().OfUser)
}

// orgPackages is a 404 for a user, whose packages npm's client then asks for [C].
func (h *Handler) orgPackages(r *request) (answer, error) {
	return h.held(r, r.Params["org"], h.twin.Packages().OfOrg)
}

func (h *Handler) held(r *request, whose string, read func(ctx context.Context, name, viewer string) ([]pkgproj.Held, error)) (answer, error) {
	all, err := read(r.Context(), whose, r.token.User)
	if errors.Is(err, pkgproj.ErrNotFound) {
		return says(http.StatusNotFound, notFound), nil
	}
	if err != nil {
		return nil, err
	}
	out := npmdoc.Object{}
	for _, p := range all {
		if p.Access == pkgdomain.Restricted && viewer(r.token, p.Name) == "" {
			continue // its user may see it, and this token not
		}
		out = append(out, npmdoc.Member{Key: p.Name, Value: access(p.Permission)})
	}
	return saysJSON(http.StatusOK, out)
}
