package rest

import (
	"net/http"
	"slices"
	"strings"
	"sync"
)

// operation is one operation in GitHub's REST API, from the generated route
// table (routes_gen.go).
type operation struct {
	method    string // upper case, e.g. GET
	path      string // GitHub's template, e.g. /repos/{owner}/{repo}
	id        string // GitHub's operationId, e.g. repos/get
	docs      string // GitHub's documentation URL for the operation
	generated bool   // whether ogen serves it (optable)
}

// router matches a request path against GitHub's path templates.
//
// A literal segment beats a parameter, and a parameter matches one non-empty
// segment. A few parameters that end a template also match several segments
// when nothing narrower does, because they hold slashes: see spanning. A
// file path that ends a template may also be empty, the repository's root
// (contents/, observed).
type router struct {
	root *routeNode
}

type routeNode struct {
	literals map[string]*routeNode
	param    *routeNode
	ops      map[string]operation // by method: templates that end at this node
	tail     map[string]operation // by method: templates whose final parameter starts here
	root     map[string]operation // by method: the templates in tail whose final parameter may be empty
}

func newRouteNode() *routeNode {
	return &routeNode{literals: map[string]*routeNode{}, ops: map[string]operation{}, tail: map[string]operation{}, root: map[string]operation{}}
}

// allRoutes is the router of every operation, which every handler shares: nothing changes
// it once it is made, and it takes 4 MB.
var allRoutes = sync.OnceValue(func() *router { return newRouter(operations) }) //nolint:gochecknoglobals // made once and never changed

func newRouter(ops []operation) *router {
	r := &router{root: newRouteNode()}
	for _, op := range ops {
		r.add(op)
	}
	return r
}

func (r *router) add(op operation) {
	n := r.root
	segs := segments(op.path)
	for i, s := range segs {
		if !isParam(s) {
			next, ok := n.literals[s]
			if !ok {
				next = newRouteNode()
				n.literals[s] = next
			}
			n = next
			continue
		}
		if i == len(segs)-1 && spanning(s) {
			n.tail[op.method] = op
			if s == "{path}" || op.id == opListMatchingRefs {
				// A file path may be empty (the root), and so may the
				// prefix of matching-refs/ (every ref: captured,
				// git-rest).
				n.root[op.method] = op
			}
		}
		if n.param == nil {
			n.param = newRouteNode()
		}
		n = n.param
	}
	n.ops[op.method] = op
}

// match finds the operation for a method and an (escaped) request path.
func (r *router) match(method, path string) (operation, bool) {
	return r.root.match(method, segments(path))
}

func (n *routeNode) match(method string, segs []string) (operation, bool) {
	if len(segs) == 0 {
		op, ok := n.ops[method]
		return op, ok
	}
	if next, ok := n.literals[segs[0]]; ok {
		if op, ok := next.match(method, segs[1:]); ok {
			return op, true
		}
	}
	if segs[0] == "" {
		if len(segs) == 1 {
			op, ok := n.root[method] // a trailing slash: an empty file path
			return op, ok
		}
		return operation{}, false // a parameter never matches an empty segment
	}
	if n.param != nil {
		if op, ok := n.param.match(method, segs[1:]); ok {
			return op, true
		}
	}
	op, ok := n.tail[method]
	if last := len(segs) - 1; slices.Contains(segs[:last], "") || segs[last] == "" && op.id != opListMatchingRefs {
		// Nor does a spanning one span an empty segment, but for a
		// matching-refs prefix that ends in a slash (heads/feature/).
		return operation{}, false
	}
	return op, ok
}

func segments(path string) []string {
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

// spanning reports whether a final template parameter may hold slashes: a
// file path (/contents/{path}), a ref or branch name (heads/main,
// feature/x), a tree-ish (get-tree of heads/main; captured git-rest 125),
// or a compare range (main...feature/x). Believed from GitHub's docs; any
// other parameter is one segment.
func spanning(param string) bool {
	switch param {
	case "{path}", "{ref}", "{branch}", "{basehead}", "{tree_sha}":
		return true
	}
	return false
}

// spanEscaped is an escaped request path with the segments a spanning final
// parameter took joined by %2F, as one segment: ogen's router matches a
// parameter to one segment, and unescapes it to the name with its slashes
// (heads/feature/x). Any other path is returned as it is.
func spanEscaped(template, path string) string {
	tsegs, psegs := segments(template), segments(path)
	if len(tsegs) == 0 || !spanning(tsegs[len(tsegs)-1]) || len(psegs) <= len(tsegs) {
		return path
	}
	n := len(tsegs) - 1
	return "/" + strings.Join(psegs[:n], "/") + "/" + strings.Join(psegs[n:], "%2F")
}

// opListMatchingRefs is git/list-matching-refs, whose prefix may be empty.
const opListMatchingRefs = "git/list-matching-refs"

// everyRefStandIn is the prefix ogen is given for an empty one: the handler
// reads exchange.everyRef instead.
const everyRefStandIn = "-"

// everyRefPath is the path to give ogen: matching-refs/ with an empty
// prefix lists every ref (captured: git-rest 051, and GET /git/refs, its
// alias), but ogen's router needs the parameter, so it gets a stand-in and
// the exchange says so.
func (x *exchange) everyRefPath(path string) string {
	switch {
	case x.op.id == opListMatchingRefs && strings.HasSuffix(path, "/matching-refs/"):
		x.everyRef = true
	case x.op.id == opReposGetContent && strings.HasSuffix(path, "/contents/"):
		// The root directory (captured: git-rest 281), as for every ref.
		x.rootContents = true
	default:
		return path
	}
	return path + everyRefStandIn
}

// refsListAlias is GET /repos/{owner}/{repo}/git/refs, which isn't in
// GitHub's description but lists every ref, as matching-refs/ does
// (captured: git-rest 056 and 387, 200 with the list).
func refsListAlias(method, path string) (string, bool) {
	segs := segments(path)
	if method == http.MethodGet && len(segs) == 4 && segs[0] == pathRepos && segs[3] == "contents" {
		// GET /repos/{owner}/{repo}/contents is the root directory too
		// (captured: git-rest 282).
		return "/repos/" + segs[1] + "/" + segs[2] + "/contents/", true
	}
	if method != http.MethodGet || len(segs) != 5 || segs[0] != "repos" || segs[3] != "git" || segs[4] != "refs" {
		return "", false
	}
	return "/repos/" + segs[1] + "/" + segs[2] + "/git/matching-refs/", true
}

func isParam(seg string) bool {
	return strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}")
}

// OperationID is GitHub's operationId for a request's method and escaped
// path (no query), from the route table every request is matched against,
// and whether GitHub has one: for a test that asks which operations it sent
// (the agreement suite's writes check).
func OperationID(method, path string) (string, bool) {
	op, ok := allRoutes().match(method, path)
	return op.id, ok
}
