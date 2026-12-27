package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// npm deprecate reads a whole packument, writes a message into some of its versions, and
// sends all of it back (docs/npm.md, "Deprecating"). What it changes is found here, against
// what there is now: a message is an event's, and any other change is refused by name.
//
// The packument may be old by then. Its _rev says so, and nothing is refused for that, as
// npm never did [S]: what may be the age's (tags, times, maintainers, a version that isn't
// in it) then isn't looked at. A version's manifest never changes but for its message, so
// that is compared whatever the _rev.

// notStrings is the 400 for a deprecation that isn't a text, or is missing where the
// version has one (npm/cli#9803).
const notStrings = `{"success":false,"error":"deprecations must be strings"}`

// shows are the members that a packument may have, and so an old one.
func shows(key string) bool {
	return slices.Contains([]string{
		idKey, revKey, nameKey, distTags, "time", "bugs", "author", "license", "homepage", "keywords", "repository", "description", "contributors",
		"maintainers", "readme", "readmeFilename",
	}, key)
}

func (h *Handler) deprecate(r *request, doc *npmdoc.Document) (answer, error) {
	name := r.Params["package"]
	p, missing, err := h.find(r, says(http.StatusNotFound, notFound))
	if err != nil || missing != nil {
		return missing, err
	}
	now, err := h.document(r, p)
	if err != nil {
		return nil, err
	}
	var id, named, rev string
	var sent map[string]json.RawMessage
	for _, m := range []struct {
		key  string
		into any
	}{{idKey, &id}, {nameKey, &named}, {revKey, &rev}, {versions, &sent}} {
		if refused := doc.Member(m.key, m.into); refused != nil {
			return invalid("its %s: %v", refused.Member, refused.Err)()
		}
	}
	switch {
	case named != name || id != "" && id != name:
		return invalid("it is of %q, and was sent to %s", named, name)()
	case sent == nil:
		return invalid("its versions are null")()
	}
	what, err := now.changedAround(doc, sent, rev)
	if err != nil {
		return nil, err
	}
	if what != "" {
		return notImplemented(r.Operation, "a packument with "+what), nil
	}
	said, refused, err := now.messages(r, sent, h.at(r))
	if err != nil || refused != nil {
		return refused, err
	}
	if err := h.twin.Append(r.token.User, pkgdomain.VersionsDeprecated{Package: name, Versions: said}); err != nil {
		return h.refusal(err, subject{name: name})
	}
	return says(http.StatusOK, succeeded), nil
}

// changedAround is what a packument changes that isn't in a version, "" for nothing: any of
// it if its _rev is the package's now, and else only what no packument has.
func (d *document) changedAround(doc *npmdoc.Document, sent map[string]json.RawMessage, rev string) (string, error) {
	top, err := npmdoc.ReadObject(json.RawMessage(d.head[full] + d.tail[full]))
	if err != nil {
		return "", fmt.Errorf("package %s: %w", d.name, err)
	}
	var is string
	if err := json.Unmarshal(top.Get(revKey), &is); err != nil {
		return "", fmt.Errorf("package %s's _rev: %w", d.name, err)
	}
	for _, key := range slices.Sorted(maps.Keys(doc.Members)) {
		if key == versions {
			continue
		}
		if !shows(key) || rev == is && !same(top.Get(key), doc.Members[key]) {
			return "another " + key, nil
		}
	}
	for _, v := range d.versions {
		if rev == is && sent[v.name] == nil {
			return "version " + v.name + " taken out, which npm unpublish sends elsewhere", nil
		}
	}
	return "", nil
}

// messages are what a packument says of each version that it says something new of, or the
// refusal of one that says anything else.
func (d *document) messages(r *request, sent map[string]json.RawMessage, at string) (map[string]string, answer, error) {
	byName := make(map[string]pkgproj.Piece, len(d.versions))
	for _, v := range d.versions {
		byName[v.name] = v.full
	}
	out := map[string]string{}
	for _, number := range slices.Sorted(maps.Keys(sent)) {
		is, ok := byName[number]
		if !ok {
			return nil, notImplemented(r.Operation, "a packument with a version that isn't there, "+number), nil
		}
		v := sent[number]
		if untouched(is, string(v), tarballAddress(at, d.name, number)) {
			continue
		}
		had, said, what, err := compared(is, v, tarballAddress("", d.name, number))
		switch {
		case errors.Is(err, errSent):
			a, err := invalid("its version %s isn't an object", number)()
			return nil, a, err
		case err != nil:
			return nil, nil, fmt.Errorf("version %s of %s: %w", number, d.name, err)
		case what != "":
			return nil, notImplemented(r.Operation, "a packument with another "+what+" of version "+number), nil
		case said == nil && had == nil, said != nil && same(had, said):
			continue
		}
		message, ok := text(said)
		if !ok {
			return nil, says(http.StatusBadRequest, notStrings), nil
		}
		if message != "" || had != nil {
			out[number] = message
		}
	}
	return out, nil, nil
}

// text is what a JSON string says, or false for any other value and for none.
func text(raw json.RawMessage) (string, bool) {
	var s *string
	if err := json.Unmarshal(raw, &s); err != nil || s == nil {
		return "", false
	}
	return *s, true
}

// untouched is whether a version was sent back to the letter, as most are: npm's client writes
// JSON as the twin does, and it saves reading both.
func untouched(is pkgproj.Piece, sent, address string) bool {
	rest, ok := strings.CutPrefix(sent, is.Text[:is.At])
	if !ok {
		return false
	}
	rest, ok = strings.CutPrefix(rest, address)
	return ok && rest == is.Text[is.At:]
}

var errSent = errors.New("what was sent isn't an object")

// compared is a version's deprecation as it was and as it was sent, nil for none, and which
// other member was changed, if one was. A tarball's address may be at any origin.
func compared(is pkgproj.Piece, sent json.RawMessage, path string) (had, said json.RawMessage, what string, err error) {
	a, err := npmdoc.ReadObject(json.RawMessage(is.Text))
	if err != nil {
		return nil, nil, "", err //nolint:wrapcheck // the caller says of what
	}
	b, err := npmdoc.ReadObject(sent)
	if err != nil {
		return nil, nil, "", errSent
	}
	const deprecated = "deprecated"
	for _, m := range slices.Concat(a, b) {
		switch is, was := b.Get(m.Key), a.Get(m.Key); {
		case m.Key == deprecated, m.Key == "dist" && sameDist(was, is, path):
		case is == nil || was == nil || !same(was, is):
			return nil, nil, m.Key, nil
		}
	}
	return a.Get(deprecated), b.Get(deprecated), "", nil
}

// same is whether two values say the same, however they are written.
func same(a, b json.RawMessage) bool {
	if a == nil || b == nil || bytes.Equal(a, b) {
		return bytes.Equal(a, b)
	}
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func sameDist(is, sent json.RawMessage, path string) bool {
	var a, b map[string]any
	if json.Unmarshal(is, &a) != nil || json.Unmarshal(sent, &b) != nil {
		return false
	}
	address, _ := b["tarball"].(string)
	delete(a, "tarball")
	delete(b, "tarball")
	return strings.HasSuffix(address, path) && reflect.DeepEqual(a, b)
}
