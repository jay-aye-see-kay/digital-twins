package registry

import (
	"bufio"
	"crypto/md5" //nolint:gosec // G501: npm's ETag is the MD5 of the body (docs/public-npm.md)
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// A packument can be tens of megabytes, and is polled. So the twin keeps each as the
// pieces it is made of, one for a version in each form, and reads only the versions that
// changed since. What is long, hashing it all for its ETag and sending it, is done once the
// twin is let go, and the hash is kept until the package changes. All of this follows from
// the state: what is dropped is made again, the same to the byte.

// maxHeld is how many bytes of pieces are kept, over all packages.
const maxHeld = 256 << 20

// Members of a packument, and of a publish.
const (
	idKey    = "_id"
	nameKey  = "name"
	revKey   = "_rev"
	distTags = "dist-tags"
	versions = "versions"
)

// varies is every packument's and every version's Vary.
const varies = "accept-encoding, accept"

// packument answers with a whole package, in the form that is asked for.
func (h *Handler) packument(r *request) (answer, error) {
	p, missing, err := h.find(r, nowhere(r.Params["package"]))
	if err != nil || missing != nil {
		return missing, err
	}
	doc, err := h.document(r, p)
	if err != nil {
		return nil, err
	}
	form := form{at: h.at(r), short: npmdoc.WantsShort(r.Header.Values("Accept"))}
	media := npmdoc.MediaFull
	if form.short {
		media = npmdoc.MediaShort
	}
	header := openly("Cache-Control", fiveMinutes)
	// npm's client asks for this before a write, and is told nothing to keep it by (O090).
	fresh := r.URL.Query().Get("write") == "true"
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := doc.in(form)
		if err != nil {
			Fail(w, origin.Failure(err))
			return
		}
		if !fresh {
			header.Set("ETag", body.etag)
			header.Set("Last-Modified", p.Modified.Format(http.TimeFormat))
			if matches(r.Header.Values("If-None-Match"), body.etag) {
				with(header, says(http.StatusNotModified, ""))(w, r)
				return
			}
		}
		header.Set("Content-Type", media)
		header.Set("Vary", varies)
		header.Set("Content-Length", strconv.Itoa(body.size))
		with(header, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_ = doc.write(w, form) // the client has gone
			}
		})(w, r)
	}, nil
}

// matches is whether an If-None-Match has a tag, by HTTP's weak comparison: something
// between the twin and its client may have made it weak.
func matches(headers []string, etag string) bool {
	for tag := range strings.SplitSeq(strings.Join(headers, ","), ",") {
		tag = strings.TrimPrefix(strings.TrimSpace(tag), "W/")
		if tag == etag || tag == "*" {
			return true
		}
	}
	return false
}

// form is one of the bodies that a package is asked for in.
type form struct {
	at    string // the root of its addresses
	short bool
}

// tagOf is what is worked out of a body by reading all of it.
type tagOf struct {
	etag string
	size int
}

// document is a package at one revision, and is never changed but for what is worked out
// of it. It needs none of the twin's lock.
type document struct {
	key      string // of what isn't a version's: its Changed, and its maintainers
	changed  int64
	name     string
	versions []shownVersion
	// head is what comes before the versions, and tail what follows them, in the full form
	// and the abbreviated one.
	head, tail [2]string
	bytes      int

	mu     sync.Mutex
	worked map[form]tagOf
}

// shownVersion is a version's part of both forms.
type shownVersion struct {
	id          int64
	name        string
	full, short pkgdomain.Piece
	published   string
	readme      string
}

// packuments are the documents that are kept, the one asked for last at the end. It is
// used holding the twin.
type packuments struct {
	most   int
	bytes  int
	byID   map[int64]*document
	recent []int64
}

func newPackuments(most int) *packuments {
	return &packuments{most: most, byID: map[int64]*document{}}
}

// keep keeps a document in the place of what was kept of its package, and drops those that
// weren't asked for the longest. The one that is kept stays, whatever its size.
func (c *packuments) keep(id int64, doc *document) {
	if old := c.byID[id]; old != nil {
		c.bytes -= old.bytes
	}
	c.byID[id] = doc
	c.bytes += doc.bytes
	c.recent = append(slices.DeleteFunc(c.recent, func(other int64) bool { return other == id }), id)
	for c.bytes > c.most && len(c.recent) > 1 {
		c.bytes -= c.byID[c.recent[0]].bytes
		delete(c.byID, c.recent[0])
		c.recent = c.recent[1:]
	}
}

// document is a package as it is now, holding the twin: what was kept of it, with the
// versions that changed since.
func (h *Handler) document(r *request, p pkgdomain.Package) (*document, error) {
	people, err := h.twin.Packages().People(r.Context(), p)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	maintainers, err := npmdoc.Encode(pkgdomain.Maintainers(people)) // a change of a team changes them, and no version
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	key := strconv.FormatInt(p.Changed, 10) + string(maintainers)
	old := h.packuments.byID[p.ID]
	if old != nil && old.key == key {
		h.packuments.keep(p.ID, old)
		return old, nil
	}
	doc := &document{key: key, changed: p.Changed, name: p.Name, worked: map[form]tagOf{}}
	var after int64
	if old != nil {
		doc.versions, after = slices.Clone(old.versions), old.changed
	}
	changed, err := h.twin.Packages().Versions(r.Context(), p, after)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	for _, v := range changed {
		doc.put(shownVersion{id: v.ID, name: v.Name, full: v.Full, short: v.Short, published: npmdoc.Time(v.Published), readme: v.Readme})
	}
	tags, err := h.twin.Packages().Tags(r.Context(), p)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if err := doc.around(p, tags, maintainers); err != nil {
		return nil, err
	}
	h.packuments.keep(p.ID, doc)
	return doc, nil
}

// put puts a version in its place: the last, or where it was.
func (d *document) put(v shownVersion) {
	at, there := slices.BinarySearchFunc(d.versions, v.id, func(v shownVersion, id int64) int { return int(v.id - id) })
	if there {
		d.versions[at] = v
		return
	}
	d.versions = slices.Insert(d.versions, at, v)
}

// around writes all that isn't a version, in the order that npm's registry has (O003, O024,
// O090, O095). What the full form says of the package is what the version that latest is on
// says.
func (d *document) around(p pkgdomain.Package, tags []pkgdomain.Tag, maintainers json.RawMessage) error {
	times := npmdoc.Object{{Key: "created", Value: npmdoc.Time(p.Created)}, {Key: "modified", Value: npmdoc.Time(p.Modified)}}
	var about npmdoc.Object
	var readme string
	for _, v := range d.versions {
		d.bytes += len(v.full.Text) + len(v.short.Text) + len(v.readme)
		times = append(times, npmdoc.Member{Key: v.name, Value: v.published})
		if !slices.Contains(tags, pkgdomain.Tag{Name: npmdoc.LatestTag, Version: v.name}) {
			continue
		}
		manifest, err := npmdoc.ReadObject(json.RawMessage(v.full.Text))
		if err != nil {
			return fmt.Errorf("version %s of %s: %w", v.name, d.name, err)
		}
		for _, key := range []string{"bugs", "author", "license", "homepage", "keywords", "repository", "description", "contributors"} {
			about = append(about, manifest.Only(key)...)
		}
		readme = v.readme
	}
	var err error
	if d.head[full], d.tail[full], err = split(
		npmdoc.Object{
			{Key: idKey, Value: p.Name}, {Key: revKey, Value: strconv.FormatInt(p.Changes, 10) + "-" + p.Hash}, {Key: nameKey, Value: p.Name},
			{Key: distTags, Value: tagged(tags)},
		},
		slices.Concat(npmdoc.Object{{Key: "time", Value: times}}, about, npmdoc.Object{
			{Key: "maintainers", Value: maintainers}, {Key: "readme", Value: cut(readme)}, {Key: "readmeFilename", Value: ""},
		}),
	); err != nil {
		return err
	}
	d.head[short], d.tail[short], err = split(
		npmdoc.Object{{Key: nameKey, Value: p.Name}, {Key: distTags, Value: tagged(tags)}},
		npmdoc.Object{{Key: "modified", Value: npmdoc.Time(p.Modified)}},
	)
	return err
}

// The indexes of document.head and tail.
const (
	full = iota
	short
)

// split is a JSON object with versions in the middle of it, in two.
func split(before, after npmdoc.Object) (head, tail string, err error) {
	b, err := npmdoc.Encode(append(before, npmdoc.Member{Key: versions, Value: npmdoc.Object{}}))
	if err != nil {
		return "", "", err //nolint:wrapcheck // it says what it is
	}
	a, err := npmdoc.Encode(after)
	if err != nil {
		return "", "", err //nolint:wrapcheck // likewise
	}
	return string(b[:len(b)-2]), "}," + string(a[1:]), nil
}

// maxReadme is how much of a readme a package has: "the first 64K" [R2].
const maxReadme = 64 << 10

func cut(readme string) string {
	if len(readme) <= maxReadme {
		return readme
	}
	return strings.ToValidUTF8(readme[:maxReadme], "")
}

// in is what is worked out of the document in a form, once.
func (d *document) in(f form) (tagOf, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t, ok := d.worked[f]; ok {
		return t, nil
	}
	sum := &counted{to: md5.New()} //nolint:gosec // G401: as above
	if err := d.write(sum, f); err != nil {
		return tagOf{}, err
	}
	if len(d.worked) >= maxForms { // a client may say any Host
		clear(d.worked)
	}
	t := tagOf{etag: `"` + hex.EncodeToString(sum.to.Sum(nil)) + `"`, size: sum.size}
	d.worked[f] = t
	return t, nil
}

// maxForms is how many forms of a document are remembered.
const maxForms = 16

// counted is a hash, and how much it was given.
type counted struct {
	to   hash.Hash
	size int
}

// Write implements io.Writer, and never fails.
func (c *counted) Write(p []byte) (int, error) {
	c.size += len(p)
	return c.to.Write(p) //nolint:wrapcheck // a hash's Write never fails
}

// write writes the document in a form.
func (d *document) write(to io.Writer, f form) error {
	which := full
	if f.short {
		which = short
	}
	out := bufio.NewWriterSize(to, 64<<10) // its first failure is kept
	_, _ = out.WriteString(d.head[which])
	for i, v := range d.versions {
		p := v.full
		if f.short {
			p = v.short
		}
		address, err := pkgdomain.Inside(tarballAddress(f.at, d.name, v.name))
		if err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
		if i > 0 {
			_ = out.WriteByte(',')
		}
		for _, s := range []string{`"`, v.name, `":`, p.Text[:p.At], address, p.Text[p.At:]} {
			_, _ = out.WriteString(s)
		}
	}
	_, _ = out.WriteString(d.tail[which])
	if err := out.Flush(); err != nil {
		return fmt.Errorf("a packument: %w", err)
	}
	return nil
}
