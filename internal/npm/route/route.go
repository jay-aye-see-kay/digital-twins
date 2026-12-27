// Package route is the table of every endpoint of npm's: those of npm's own description
// of its registry's API, those its client asks for, and the downloads API's
// (routes_gen.go, made from specs/npm/). It finds which a request is for, and answers "not
// implemented" for it. See docs/npm.md, "The route table".
package route

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// The origins npm has, each with a table of its own.
const (
	Registry  = "https://registry.npmjs.org"
	Downloads = "https://api.npmjs.org"
)

// Operation is an endpoint.
type Operation struct {
	Origin string
	Method string // upper case
	Path   string // the template: /{package}/{version}
	ID     string // npm's operationId, or ours where npm has none
	Docs   string // the page or the source it is known from
	// RawSlash is whether a package's name may have the slash of its scope as it is, and
	// not as %2f alone.
	RawSlash bool
}

// Match is an operation that a request is for, and what its path has for each of the
// template's parameters, unescaped.
type Match struct {
	Operation

	Params map[string]string
}

// Router finds the operations of one origin.
type Router struct {
	origin string
	routes []route // the more literal first
}

type route struct {
	Operation

	segments []segment
}

// segment is one of a template's: a literal, a parameter, or a mix of them such as
// org.couchdb.user:{user} and {package}@{version}.
type segment struct {
	literal string // what it is, or begins with
	first   string // the parameter after it, or ""
	between string // what parts it from the second
	second  string // or ""
}

// rank is how literal a segment is: a lower one is tried first.
func (s segment) rank() int {
	switch {
	case s.first == "":
		return 0
	case s.literal != "" || s.second != "":
		return 1
	}
	return 2
}

// New is the router of an origin.
func New(origin string) *Router {
	r := &Router{origin: origin}
	for _, op := range operations {
		if op.Origin == origin {
			r.routes = append(r.routes, route{op, templateOf(op.Path)})
		}
	}
	slices.SortStableFunc(r.routes, func(a, b route) int {
		return slices.CompareFunc(a.segments, b.segments, func(s, t segment) int { return cmp.Compare(s.rank(), t.rank()) })
	})
	return r
}

func templateOf(path string) []segment {
	segments := split(path)
	out := make([]segment, 0, len(segments))
	for _, s := range segments {
		var g segment
		g.literal, s, _ = strings.Cut(s, "{")
		g.first, s, _ = strings.Cut(s, "}")
		g.between, s, _ = strings.Cut(s, "{")
		g.second, _, _ = strings.Cut(s, "}")
		out = append(out, g)
	}
	return out
}

// split is a path's segments. A slash at its end is ignored, as an example of npm's has
// one (R5's POST /-/npm/v1/hooks/hook/); for the rest that is believed.
func split(path string) []string {
	path = strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

// Match finds the operation for a method and an escaped path. A HEAD is its path's GET
// (believed).
func (r *Router) Match(method, path string) (Match, bool) {
	if method == http.MethodHead {
		method = http.MethodGet
	}
	segments := split(path)
	for _, rt := range r.routes {
		if rt.Method != method {
			continue
		}
		if params, ok := rt.match(segments); ok {
			return Match{rt.Operation, params}, true
		}
	}
	return Match{}, false
}

func (rt route) match(segments []string) (map[string]string, bool) {
	params := map[string]string{}
	for _, t := range rt.segments {
		if len(segments) == 0 {
			return nil, false
		}
		text, err := url.PathUnescape(segments[0])
		if err != nil {
			return nil, false
		}
		segments = segments[1:]
		for rt.RawSlash && isPackage(t.first) && cutOff(text) && len(segments) > 0 {
			rest, err := url.PathUnescape(segments[0])
			if err != nil {
				return nil, false
			}
			text, segments = text+"/"+rest, segments[1:]
		}
		if !t.take(text, params) {
			return nil, false
		}
	}
	return params, len(segments) == 0
}

// take reads a segment's parameters, and is whether it fits.
func (s segment) take(text string, params map[string]string) bool {
	if s.first == "" {
		return text == s.literal
	}
	text, ok := strings.CutPrefix(text, s.literal)
	if !ok {
		return false
	}
	if s.second != "" {
		i := strings.LastIndex(text, s.between)
		if i < 0 {
			return false
		}
		params[s.second], text = text[i+len(s.between):], text[:i]
		if params[s.second] == "" {
			return false
		}
	}
	params[s.first] = text
	// - is where npm's own endpoints are, and no package's name; and a scope alone is none.
	return text != "" && (!isPackage(s.first) || text != "-" && !cutOff(text))
}

// isPackage is whether a parameter is a package's name: npm's description has it as
// package, package-name, package_name and escapedPackageName.
func isPackage(param string) bool { return strings.Contains(strings.ToLower(param), "package") }

// cutOff is whether a name, or the last of several with commas, is a scope alone, as the
// slash after it was taken for the path's.
func cutOff(names string) bool {
	last := names[strings.LastIndex(names, ",")+1:]
	return strings.HasPrefix(last, "@") && !strings.Contains(last, "/")
}

// refusal is the twin's own. npm's client prints error, or else message, and nothing of
// npm's was seen to answer with a 501.
type refusal struct {
	Error     string `json:"error"`
	Message   string `json:"message"`
	Operation string `json:"operation,omitempty"`
	Docs      string `json:"documentation_url,omitempty"`
}

// ServeHTTP answers that the twin doesn't implement what the request is for, by name.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	path := req.URL.EscapedPath()
	if m, ok := r.Match(req.Method, path); ok {
		NotImplemented(w, m.Operation, "")
		return
	}
	text := "not implemented: " + req.Method + " " + path + " is no endpoint of " + r.origin + " that the twin knows"
	if whole, ok := wholeScope(path); ok {
		if m, ok := r.Match(req.Method, whole); ok {
			text += ": " + m.ID + " takes the slash of a scoped name as %2f, " + whole
		}
	}
	refuse(w, refusal{Error: text})
}

// wholeScope is a path whose first scope has its slash as it is, with it as %2f.
func wholeScope(path string) (string, bool) {
	before, scoped, ok := strings.Cut(path, "/@")
	if !ok {
		return "", false
	}
	scope, name, ok := strings.Cut(scoped, "/")
	return before + "/@" + scope + "%2f" + name, ok
}

// NotImplemented answers that the twin doesn't implement an operation or, with what, a
// part of it.
func NotImplemented(w http.ResponseWriter, op Operation, what string) {
	text := "not implemented: " + op.ID + " (" + op.Method + " " + op.Path + ")"
	if what != "" {
		text += ": " + what
	}
	refuse(w, refusal{Error: text, Operation: op.ID, Docs: op.Docs})
}

func refuse(w http.ResponseWriter, out refusal) {
	out.Message = out.Error
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*") // so that a page's script can read which it is
	w.WriteHeader(http.StatusNotImplemented)
	_, _ = w.Write(body.Bytes()) // the client has gone
}
