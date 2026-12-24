package fidelity

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// twinOnlyHeader says whether name is a header the twin may send that
// GitHub's recordings don't hold, and so isn't a divergence: the framing
// net/http chooses (the recording drops content-length too), and the twin's
// own diagnostics.
func twinOnlyHeader(name string) bool {
	return name == "content-length" || name == "transfer-encoding" || strings.HasPrefix(name, "x-twin-")
}

// compareResponse compares a twin response with GitHub's recorded one: the
// status, every recorded header, extra headers, and the body. first is the
// twin's first answer when the query was asked again without its
// unimplemented fields (pruneQuery), whose errors say what was pruned.
//
// The body is compared before the headers, so its timestamps place GitHub's
// moments first: a Last-Modified that lags the body's updated_at on GitHub
// then diverges on its own, instead of binding the moment to the twin's
// updated_at and failing every later use of it.
func compareResponse(c *comparison, rec StepResponse, got answer, raw, first []byte) {
	c.compared++
	if rec.Status != got.status {
		c.diverge("status", DivValue, strconv.Itoa(rec.Status), strconv.Itoa(got.status), 1)
	}

	body, err := decodeBody(raw)
	if _, text := rec.Body.(string); err != nil && text {
		// A text representation (a pull request's diff or patch): the
		// capture library keeps a body that isn't JSON as a string, its bytes
		// that aren't UTF-8 replaced by U+FFFD (captured: git-rest 085, a
		// raw blob's 0xff), as the twin's are here.
		body, err = strings.ToValidUTF8(string(raw), "\uFFFD"), nil
	}
	if err != nil {
		n := leaves(rec.Body)
		c.compared += n
		c.diverge("body", DivType, clip(show(rec.Body)), clip(string(raw)), n)
		compareHeaders(c, rec.Headers, got.header)
		return
	}
	ni, body := notImplemented(got.status, body, rec.Body)
	if c.step.Origin != OriginAPI && got.status == http.StatusNotImplemented {
		ni.rest = declinedBy(c.step, raw)
	}
	if first != nil {
		if fb, err := decodeBody(first); err == nil {
			pruned, _ := notImplemented(http.StatusOK, fb, rec.Body)
			maps.Copy(ni.fields, pruned.fields)
		}
	}
	before := len(c.divs)
	if rec.Body == nil && body == nil {
		c.compared++
	} else {
		c.value("body", rec.Body, body)
	}
	attribute(c.divs[before:], ni)
	omitted(c.divs[before:], got.header.Get("X-Twin-Omitted-Fields"))
	compareHeaders(c, rec.Headers, got.header)
	if ni.rest != "" {
		for i := range c.divs {
			c.divs[i].NotImplemented = ni.rest
		}
	}
}

func compareHeaders(c *comparison, rec [][2]string, got http.Header) {
	var names []string
	values := map[string][]string{}
	for _, h := range rec {
		if _, ok := values[h[0]]; !ok {
			names = append(names, h[0])
		}
		values[h[0]] = append(values[h[0]], h[1])
	}
	for _, name := range names {
		want := listSpaces(strings.Join(values[name], ", "))
		have := got.Values(name)
		if len(have) == 0 {
			c.compared++
			c.diverge("header "+name, DivMissing, want, "", 1)
			continue
		}
		c.str("header "+name, want, listSpaces(strings.Join(have, ", ")))
	}
	var extra []string
	for name := range got {
		lower := strings.ToLower(name)
		if _, ok := values[lower]; !ok && !twinOnlyHeader(lower) {
			extra = append(extra, lower)
		}
	}
	slices.Sort(extra)
	for _, name := range extra {
		c.compared++
		c.diverge("header "+name, DivExtra, "", got.Get(name), 1)
	}
}

// unimplemented is what the twin said it hasn't implemented in one response:
// a REST operation, or GraphQL fields by the path of their error.
type unimplemented struct {
	rest   string
	fields map[string]string // "body.data.a.b[0].c" → "Type.field"
}

// notImplemented finds the twin's "not implemented" answers. For GraphQL it
// takes the NOT_IMPLEMENTED errors out of the body, so the rest of the errors
// compare as they are, and drops an errors list left empty that GitHub
// didn't send.
func notImplemented(status int, body, rec any) (unimplemented, any) {
	ni := unimplemented{fields: map[string]string{}}
	m, ok := body.(map[string]any)
	if !ok {
		return ni, body
	}
	if op, ok := m["operation"].(string); ok && status == http.StatusNotImplemented {
		ni.rest = op
		return ni, body
	}
	errs, ok := m["errors"].([]any)
	if !ok {
		return ni, body
	}
	var kept []any
	for _, e := range errs {
		em, _ := e.(map[string]any)
		if em["type"] != typeNotImplemented {
			kept = append(kept, e)
			continue
		}
		msg, _ := em["message"].(string)
		ni.fields[errorPath(em["path"])] = strings.TrimPrefix(msg, "not implemented: ")
	}
	if len(ni.fields) == 0 {
		return ni, body
	}
	out := make(map[string]any, len(m))
	maps.Copy(out, m)
	if rm, _ := rec.(map[string]any); len(kept) == 0 && rm["errors"] == nil {
		delete(out, "errors")
	} else {
		out["errors"] = kept
	}
	return ni, out
}

// errorPath turns a GraphQL error's path into a divergence's Where.
func errorPath(p any) string {
	parts, _ := p.([]any)
	var b strings.Builder
	b.WriteString("body.data")
	for _, x := range parts {
		switch x := x.(type) {
		case string:
			b.WriteString("." + x)
		case json.Number:
			b.WriteString("[" + x.String() + "]")
		default:
			fmt.Fprintf(&b, "[%v]", x)
		}
	}
	return b.String()
}

// attribute marks divergences under a field the twin said it hasn't
// implemented with that field, and divergences above such fields (a non-null
// one's null bubbled up) with all of them, since any may be the one.
func attribute(divs []Divergence, ni unimplemented) {
	paths := slices.Sorted(maps.Keys(ni.fields))
	for i := range divs {
		w := divs[i].Where
		var below []string
		for _, path := range paths {
			if under(w, path) {
				divs[i].NotImplemented = ni.fields[path]
				below = nil
				break
			}
			if under(path, w) && !slices.Contains(below, ni.fields[path]) {
				below = append(below, ni.fields[path])
			}
		}
		if len(below) > 0 {
			divs[i].NotImplemented = strings.Join(below, ", ")
		}
	}
}

// under says whether where is path or inside it.
func under(where, path string) bool {
	if !strings.HasPrefix(where, path) {
		return false
	}
	rest := where[len(path):]
	return rest == "" || rest[0] == '.' || rest[0] == '['
}

// topField is a body's top-level field in a Where: body.f or body[i].f.
var topField = regexp.MustCompile(`^body(?:\[\d+\])?\.([a-z_]+)$`)

// omitted marks missing top-level fields the twin listed in its
// X-Twin-Omitted-Fields header: fields it says it doesn't serve, its REST
// way of saying "not implemented" (docs/rest-organisation.md).
func omitted(divs []Divergence, header string) {
	if header == "" {
		return
	}
	fields := strings.Split(header, ",")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	for i := range divs {
		if divs[i].Kind != DivMissing || divs[i].NotImplemented != "" {
			continue
		}
		if m := topField.FindStringSubmatch(divs[i].Where); m != nil && slices.Contains(fields, m[1]) {
			divs[i].NotImplemented = "field " + m[1] + " (X-Twin-Omitted-Fields)"
		}
	}
}

var commaRE = regexp.MustCompile(`,\s*`)

// listSpaces writes a header's comma-separated list one way: two header
// lines mean the same as one joined with a comma (RFC 9110 5.3), and GitHub
// joins Vary's parts with and without a space.
func listSpaces(v string) string { return commaRE.ReplaceAllString(v, ", ") }
