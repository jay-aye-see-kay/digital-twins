package rest

import (
	"net/http"
	"net/url"
	"strings"
)

// operation is an endpoint of the REST API, from the generated route table.
type operation struct {
	method string // upper case, e.g. GET
	path   string // the template, e.g. /v2/organizations/{org.slug}
	id     string // our name for it: Buildkite has none
	docs   string // Buildkite's documentation of it
	// scopes are those a token needs, all of them. None is that the page says none,
	// or doesn't say.
	scopes    []string
	public    bool // needs no token
	uncounted bool // counts against no rate limit
	served    bool // listed in served.txt
	byHand    bool // as one that isn't generated (hands)
	// note is why it isn't served, if there is more to say than that it isn't.
	note string
	// query is the parameters that a served one takes; name[*] is for any key.
	query []string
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

// param is what a path has for a parameter of the operation's template, if the
// template has it.
func (op operation) param(name, path string) (value string, ok bool) {
	segs := segments(path)
	for i, s := range segments(op.path) {
		if s == "{"+name+"}" {
			return literal(segs[i]), true
		}
	}
	return "", false
}

// plain is a path that matched the operation, written as its template is, for
// ogen's router: with no slash at the end, and no escapes but in parameters.
func (op operation) plain(path string) string {
	segs := segments(path)
	for i, s := range segments(op.path) {
		if !strings.HasPrefix(s, "{") {
			segs[i] = s
		}
	}
	return "/" + strings.Join(segs, "/")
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
