package registry

import (
	"cmp"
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
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
func viewer(t orgdomain.Token, name string) string {
	n, ok := npmdoc.ParseName(name)
	if !ok || t.Over(n) == orgdomain.NoAccess {
		return ""
	}
	return t.User
}

// find is the package that a path names, if there is one to be seen.
func (r *request) find() (pkgdomain.Package, bool) {
	name := r.Params["package"]
	return pkgdomain.Seen(r.db, name, viewer(r.token, name))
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
	p, there := r.find()
	if !there {
		return with(openly(), says(http.StatusNotFound, notFoundText)), nil
	}
	asked := r.Params["version"]
	v, there := pkgdomain.VersionOf(r.db, p, asked)
	if !there {
		a, err := saysJSON(http.StatusNotFound, versionNotFound+asked)
		return with(openly(), a), err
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
	p, there := r.find()
	if !there {
		return missing, nil
	}
	n, _ := npmdoc.ParseName(p.Name)
	number, ok := strings.CutPrefix(r.Params["file"], n.Name+"-")
	number, isTarball := strings.CutSuffix(number, ".tgz")
	if !ok || !isTarball || !exact(number) { // a tag has no file
		return missing, nil
	}
	v, there := pkgdomain.VersionOf(r.db, p, number)
	if !there {
		return missing, nil
	}
	header := openly(
		"Content-Type", "application/octet-stream", "Cache-Control", forAYear, "ETag", `"`+v.MD5+`"`,
		"Last-Modified", v.Published.Format(http.TimeFormat),
	)
	size, err := blob.In(r.db).Stat(v.Digest)
	if err != nil {
		return nil, fmt.Errorf("a tarball: %w", err)
	}
	// What it is answered with is known by answering it with no body, and so no byte of it.
	head, tried := r.Clone(r.Context()), origin.NewBuffer()
	head.Method = http.MethodHead
	maps.Copy(tried.Head, header)
	http.ServeContent(tried, head, "", time.Time{}, io.NewSectionReader(strings.NewReader(""), 0, size))
	if r.Method == http.MethodGet && tried.Status == http.StatusOK {
		who := cmp.Or(r.token.User, orgdomain.Anonymous)
		if err := h.twin.Write(who, countdomain.TarballDownloaded{Package: p.Name, Version: v.Name}); err != nil {
			return nil, err
		}
	}
	return h.origin.Blob(h.twin.Blobs(), v.Digest, header), nil
}

func (h *Handler) distTags(r *request) (answer, error) {
	p, there := r.find()
	if !there {
		return says(http.StatusNotFound, notFoundText), nil
	}
	return saysJSON(http.StatusOK, tagged(pkgdomain.Tags(r.db, p)))
}

func tagged(tags []pkgdomain.Tag) npmdoc.Object {
	out := make(npmdoc.Object, len(tags))
	for i, t := range tags {
		out[i] = npmdoc.Member{Key: t.Name, Value: t.Version}
	}
	return out
}

func (h *Handler) visibility(r *request) (answer, error) {
	p, there := r.find()
	if !there {
		return says(http.StatusNotFound, notFound), nil
	}
	return saysJSON(http.StatusOK, npmdoc.Object{{Key: "public", Value: p.Access == pkgdomain.Public}})
}

func (h *Handler) collaborators(r *request) (answer, error) {
	p, there := r.find()
	if !there {
		return says(http.StatusNotFound, notFound), nil
	}
	people := pkgdomain.PeopleOf(r.db, p.ID)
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
	return held(r, r.Params["user"], orgdomain.IsUser, pkgdomain.OfUser)
}

// orgPackages is a 404 for a user, whose packages npm's client then asks for [C].
func (h *Handler) orgPackages(r *request) (answer, error) {
	return held(r, r.Params["org"], orgdomain.IsOrg, pkgdomain.OfOrg)
}

func held(r *request, whose string, there func(db statedb.DB, name string) bool, read func(db statedb.DB, name, viewer string) []pkgdomain.Held) (answer, error) {
	if !there(r.db, whose) {
		return says(http.StatusNotFound, notFound), nil
	}
	out := npmdoc.Object{}
	for _, p := range read(r.db, whose, r.token.User) {
		if p.Access == pkgdomain.Restricted && viewer(r.token, p.Name) == "" {
			continue // its user may see it, and this token not
		}
		out = append(out, npmdoc.Member{Key: p.Name, Value: access(p.Permission)})
	}
	return saysJSON(http.StatusOK, out)
}
