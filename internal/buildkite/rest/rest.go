// Package rest is Buildkite's REST API: for now its route table alone, which
// answers "not implemented" for every endpoint Buildkite documents, and 404 for
// any other path. The server, with its tokens and limits, is to come
// (docs/buildkite.md).
package rest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// operation is an endpoint of the REST API, from the generated route table
// (routes_gen.go).
type operation struct {
	method string // upper case, e.g. GET
	path   string // the template, e.g. /v2/organizations/{org.slug}
	id     string // our name for it: Buildkite has none
	docs   string // Buildkite's documentation of it
}

// Unimplemented answers every documented endpoint with a 501 that names it, and
// anything else with a 404.
//
// Buildkite answers none of its endpoints with a 501, so a consumer can't take
// it for Buildkite's. Its body has the message, as Buildkite's errors do, and the
// operation and its documentation. The words of the 404 are believed: no page
// quotes the one of a path that doesn't exist (docs/buildkite.md, K13).
func Unimplemented() http.Handler {
	routes := newRouter(operations)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		op, ok := routes.match(r.Method, r.URL.EscapedPath())
		if !ok {
			writeError(w, http.StatusNotFound, refusal{Message: "Not Found"})
			return
		}
		writeError(w, http.StatusNotImplemented, refusal{Message: "not implemented", Operation: op.id, Docs: op.docs})
	})
}

type refusal struct {
	Message   string `json:"message"`
	Operation string `json:"operation,omitempty"`
	Docs      string `json:"documentation_url,omitempty"`
}

func writeError(w http.ResponseWriter, status int, body refusal) {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err) // three strings always marshal
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data) // the client has gone
}

// router matches a request's path against the templates: a literal segment
// beats a parameter, and a parameter is one segment that isn't empty.
type router struct {
	literals map[string]*router
	param    *router
	ops      map[string]operation // by method
}

func newRouter(ops []operation) *router {
	root := newNode()
	for _, op := range ops {
		n := root
		for _, s := range segments(op.path) {
			n = n.child(s)
		}
		n.ops[op.method] = op
	}
	return root
}

func newNode() *router {
	return &router{literals: map[string]*router{}, ops: map[string]operation{}}
}

func (n *router) child(segment string) *router {
	if strings.HasPrefix(segment, "{") {
		if n.param == nil {
			n.param = newNode()
		}
		return n.param
	}
	if n.literals[segment] == nil {
		n.literals[segment] = newNode()
	}
	return n.literals[segment]
}

// match finds the operation for a method and an escaped path. A slash at the
// end is ignored, as some of the pages' examples have one. A HEAD is its own
// operation where a page documents one, and otherwise its path's GET, as HTTP
// has it (believed).
func (n *router) match(method, path string) (operation, bool) {
	segs := segments(path)
	if op, ok := n.find(method, segs); ok || method != http.MethodHead {
		return op, ok
	}
	return n.find(http.MethodGet, segs)
}

func (n *router) find(method string, segs []string) (operation, bool) {
	if len(segs) == 0 {
		op, ok := n.ops[method]
		return op, ok
	}
	if next, ok := n.literals[literal(segs[0])]; ok {
		if op, ok := next.find(method, segs[1:]); ok {
			return op, true
		}
	}
	if n.param == nil || segs[0] == "" {
		return operation{}, false
	}
	return n.param.find(method, segs[1:])
}

// literal is a segment as a template's literal is written: %75ser is user. A
// slash in a segment (%2F) stays in it, and matches no literal.
func literal(segment string) string {
	s, err := url.PathUnescape(segment)
	if err != nil {
		return segment
	}
	return s
}

func segments(path string) []string {
	path = strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}
