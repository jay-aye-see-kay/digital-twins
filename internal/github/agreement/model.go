package agreement

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"path"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The common model. Each API's representation of a row is mapped onto a fact:
// a map from a common name to a plain JSON value. Two APIs agree on a row when
// the facts are equal. A column says how one common name is read from each
// side, and doubles as the GraphQL selection, so adding a field to the
// comparison is one line.

// fact is one row in the common model.
type fact map[string]any

// column maps one common name to a REST key and a GraphQL path. A column with
// no REST key, or no GraphQL path, isn't compared (declare it with the entity
// as REST-only or GraphQL-only instead).
type column struct {
	name string
	// rest is a dotted key path in the REST object ("owner.login").
	rest string
	// gql is a dotted path of GraphQL fields ("owner.login"). A segment may be
	// aliased and take arguments ("publicRepos:repositories(privacy: PUBLIC)"),
	// and a path starting "edge." is read from the connection's edge, not its node.
	gql string
	// restMap and gqlMap turn what each API said into the common form. restMap
	// also sees whether the key was there at all, and may drop the fact.
	restMap func(v any, present bool) (any, bool)
	gqlMap  func(v any) any
	// absentIsNull reads a REST key that is absent as null: GitHub omits some
	// keys (a repository's `parent`, an unnamed organisation's `name`) where
	// GraphQL says null.
	absentIsNull bool
}

// value maps and returns the REST value of the column in o.
func (c column) restValue(o map[string]any) (any, bool) {
	v, present := lookup(o, c.rest, plainKey)
	if !present && c.absentIsNull {
		v, present = nil, true
	}
	if c.restMap != nil {
		return c.restMap(v, present)
	}
	return v, present
}

// gqlValue maps and returns the GraphQL value of the column from a node and
// the edge it came in (nil if it didn't come in an edge).
func (c column) gqlValue(node, edge map[string]any) any {
	src, p := node, c.gql
	if rest, ok := strings.CutPrefix(p, "edge."); ok {
		src, p = edge, rest
	}
	v, _ := lookup(src, p, segmentKey)
	if c.gqlMap != nil {
		return c.gqlMap(v)
	}
	return v
}

func plainKey(seg string) string { return seg }

// segmentKey is the key a GraphQL segment answers under: its alias, or its
// field name.
func segmentKey(seg string) string {
	if alias, _, ok := strings.Cut(seg, ":"); ok && !strings.Contains(alias, "(") {
		return strings.TrimSpace(alias)
	}
	name, _, _ := strings.Cut(seg, "(")
	return strings.TrimSpace(name)
}

// lookup walks a dotted path. An object that is null on the way down makes
// the value null (present: GraphQL says so). A key that isn't there is absent.
func lookup(o map[string]any, p string, key func(string) string) (any, bool) {
	return lookupIn(o, strings.Split(p, "."), key)
}

// lookupIn is lookup from cur, along segs. A list on the way is looked into
// item by item, so "repositoryTopics.nodes.topic.name" is the list of
// names.
func lookupIn(cur any, segs []string, key func(string) string) (any, bool) {
	for i, seg := range segs {
		if cur == nil {
			return nil, true
		}
		if list, ok := cur.([]any); ok {
			out := make([]any, len(list))
			for j, item := range list {
				v, ok := lookupIn(item, segs[i:], key)
				if !ok {
					return nil, false
				}
				out[j] = v
			}
			return out, true
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[key(seg)]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

// restFact reads the row's REST object into a fact.
func restFact(cols []column, o map[string]any) fact {
	f := fact{}
	for _, c := range cols {
		if c.rest == "" {
			continue
		}
		if v, ok := c.restValue(o); ok {
			f[c.name] = v
		}
	}
	return f
}

// gqlFact reads a node (and edge) into a fact.
func gqlFact(cols []column, node, edge map[string]any) fact {
	f := fact{}
	for _, c := range cols {
		if c.gql != "" {
			f[c.name] = c.gqlValue(node, edge)
		}
	}
	return f
}

// selection is the GraphQL selection set (without braces) that fetches the
// columns' fields from a node, or from an edge if edge is true.
func selection(cols []column, edge bool) string {
	root := &selNode{}
	for _, c := range cols {
		p, isEdge := strings.CutPrefix(c.gql, "edge.")
		if c.gql == "" || isEdge != edge {
			continue
		}
		cur := root
		for seg := range strings.SplitSeq(p, ".") {
			cur = cur.child(seg)
		}
	}
	return root.String()
}

type selNode struct {
	seg  string
	kids []*selNode
}

func (n *selNode) child(seg string) *selNode {
	for _, k := range n.kids {
		if k.seg == seg {
			return k
		}
	}
	k := &selNode{seg: seg}
	n.kids = append(n.kids, k)
	return k
}

func (n *selNode) String() string {
	parts := make([]string, len(n.kids))
	for i, k := range n.kids {
		parts[i] = k.seg
		if len(k.kids) > 0 {
			parts[i] += " { " + k.String() + " }"
		}
	}
	return strings.Join(parts, " ")
}

// restRoots are the top-level REST keys the columns read.
func restRoots(cols []column) []string {
	var out []string
	for _, c := range cols {
		if c.rest != "" {
			root, _, _ := strings.Cut(c.rest, ".")
			out = append(out, root)
		}
	}
	return out
}

// gqlRoots are the first GraphQL fields the columns read, by name (not alias).
func gqlRoots(cols []column) []string {
	var out []string
	for _, c := range cols {
		p, ok := strings.CutPrefix(c.gql, "edge.")
		if c.gql == "" || ok {
			continue
		}
		first, _, _ := strings.Cut(p, ".")
		// Strip arguments before looking for an alias: both use colons.
		first, _, _ = strings.Cut(first, "(")
		if _, after, hasAlias := strings.Cut(first, ":"); hasAlias {
			first = after
		}
		name := strings.TrimSpace(first)
		if name != "__typename" {
			out = append(out, name)
		}
	}
	return out
}

// What a read can come to, in terms both APIs share.
type outcome string

const (
	answered        outcome = "ok"
	notFound        outcome = "not found"       // REST 404, GraphQL NOT_FOUND
	forbidden       outcome = "forbidden"       // REST 403, GraphQL FORBIDDEN
	unauthenticated outcome = "unauthenticated" // REST 401
	refused         outcome = "refused"         // GraphQL 403 for a caller with no token
	scopeRefused    outcome = "scopes"          // GraphQL INSUFFICIENT_SCOPES, before anything runs
	// notImplemented is GraphQL's NOT_IMPLEMENTED: never equal to a REST
	// outcome, so only a declared difference can reconcile it (card 090).
	notImplemented outcome = "not implemented"
)

// result is what one API says about one subject for one viewer.
type result struct {
	outcome outcome
	rows    []fact
	// keys are the top-level REST keys seen, for the coverage check.
	keys []string
	// detail is the raw response, for a failure message.
	detail string
}

func restOutcome(t *testing.T, r response) outcome {
	t.Helper()
	switch r.status {
	case http.StatusOK:
		return answered
	case http.StatusNotFound:
		return notFound
	case http.StatusForbidden:
		return forbidden
	case http.StatusUnauthorized:
		return unauthenticated
	case http.StatusNotImplemented:
		return notImplemented // equal only to GraphQL's, as a declared gap (card 100)
	}
	t.Fatalf("REST answered %d, which no agreement can be reached about: %s", r.status, r.raw)
	return ""
}

func gqlOutcome(t *testing.T, r gqlResponse) outcome {
	t.Helper()
	if r.status == http.StatusForbidden && r.data == nil {
		return refused
	}
	if r.status != http.StatusOK {
		t.Fatalf("GraphQL answered %d: %s\nquery: %s", r.status, r.raw, r.query)
	}
	if len(r.errors) == 0 {
		return answered
	}
	first := r.errors[0].Type
	for _, e := range r.errors {
		if e.Type != first {
			t.Fatalf("GraphQL gave errors of more than one type: %s", r.raw)
		}
	}
	switch first {
	case "NOT_FOUND":
		return notFound
	case "FORBIDDEN":
		return forbidden
	case "INSUFFICIENT_SCOPES":
		return scopeRefused
	case "NOT_IMPLEMENTED":
		return notImplemented
	}
	t.Fatalf("GraphQL error %q, which no agreement can be reached about: %s\nquery: %s", first, r.raw, r.query)
	return ""
}

// restOne reads one REST object as one row.
func restOne(c *client, v world.Viewer, p string, cols []column) result {
	c.t.Helper()
	return restOneOf(c, c.get(v, p), cols)
}

// restOneOf is restOne of an answer already read.
func restOneOf(c *client, r response, cols []column) result {
	c.t.Helper()
	if out := restOutcome(c.t, r); out != answered {
		return result{outcome: out, detail: r.raw}
	}
	o := obj(r.body)
	return result{outcome: answered, rows: []fact{restFact(cols, o)}, keys: keysOf(o), detail: r.raw}
}

// restMany reads a REST list as rows, one per element.
func restMany(c *client, v world.Viewer, p string, cols []column) result {
	c.t.Helper()
	return restList(c, v, p, "", cols)
}

// restList is restMany for a body that is an object holding the list (under
// listKey).
func restList(c *client, v world.Viewer, p, listKey string, cols []column) result {
	c.t.Helper()
	first, items := c.getPages(v, p, listKey)
	if out := restOutcome(c.t, first); out != answered {
		return result{outcome: out, detail: first.raw}
	}
	out := result{outcome: answered, rows: []fact{}, detail: first.raw}
	for _, it := range items {
		o := obj(it)
		out.rows = append(out.rows, restFact(cols, o))
		out.keys = append(out.keys, keysOf(o)...)
	}
	return result{outcome: out.outcome, rows: out.rows, keys: dedupe(out.keys), detail: out.detail}
}

// gqlOne reads one GraphQL object (root is the field with its arguments,
// `organization(login: "acme")`) as one row.
func gqlOne(c *client, v world.Viewer, root string, cols []column) result {
	c.t.Helper()
	r := c.graphql(v, fmt.Sprintf("{ %s { %s } }", root, selection(cols, false)))
	if out := gqlOutcome(c.t, r); out != answered {
		return result{outcome: out, detail: r.raw}
	}
	return result{outcome: answered, rows: []fact{gqlFact(cols, obj(r.data[segmentKey(root)]), nil)}, detail: r.raw}
}

// A connection to read: root is an object field with arguments, field the
// connection on it and args its arguments besides the page.
type connection struct{ root, field, args string }

// gqlIn reads one GraphQL object one field below a root object (a pull
// request in its repository) as one row.
func gqlIn(c *client, v world.Viewer, root, inner string, cols []column) result {
	c.t.Helper()
	r := c.graphql(v, fmt.Sprintf("{ %s { %s { %s } } }", root, inner, selection(cols, false)))
	if out := gqlOutcome(c.t, r); out != answered {
		return result{outcome: out, detail: r.raw}
	}
	return result{outcome: answered, rows: []fact{gqlFact(cols, obj(obj(r.data[segmentKey(root)])[segmentKey(inner)]), nil)}, detail: r.raw}
}

// gqlMany reads a whole GraphQL connection, a page at a time with cursors,
// as rows. It also checks what GitHub promises of any connection: totalCount
// counts every row, and the last page says there is no next one.
func gqlMany(c *client, v world.Viewer, conn connection, cols []column) result {
	c.t.Helper()
	return gqlManyIn(c, v, conn, "", cols)
}

// gqlManyIn is gqlMany for a connection on an object one field below the
// root (inner, `pullRequest(number: 3)`, or one in a fragment,
// `object(expression: "main") { ... on Commit`), or on the root itself for
// "".
func gqlManyIn(c *client, v world.Viewer, conn connection, inner string, cols []column) result {
	c.t.Helper()
	nodeSel, edgeSel := selection(cols, false), selection(cols, true)
	out := result{outcome: answered, rows: []fact{}}
	var total int
	after := ""
	for pages := 0; ; pages++ {
		if pages > 1000 {
			c.t.Fatalf("%s.%s: more than 1000 pages: hasNextPage never ends", conn.root, conn.field)
		}
		args := fmt.Sprintf("first: %d", c.pageSize)
		if after != "" {
			args += fmt.Sprintf(", after: %q", after)
		}
		if conn.args != "" {
			args += ", " + conn.args
		}
		node := ""
		if nodeSel != "" {
			node = "node { " + nodeSel + " }"
		}
		body := fmt.Sprintf(`%s(%s) { totalCount pageInfo { hasNextPage endCursor } edges { cursor %s %s } }`, conn.field, args, edgeSel, node)
		if inner != "" {
			// An inner that opens a fragment (`object(...) { ... on
			// Commit`) is closed after the connection.
			body = inner + " { " + body + " }" + strings.Repeat(" }", strings.Count(inner, "{"))
		}
		r := c.graphql(v, fmt.Sprintf(`{ %s { %s } }`, conn.root, body))
		if o := gqlOutcome(c.t, r); o != answered {
			return result{outcome: o, detail: r.raw}
		}
		holder := obj(r.data[segmentKey(conn.root)])
		if inner != "" {
			holder = obj(holder[segmentKey(inner)])
		}
		cn := obj(holder[conn.field])
		for _, e := range list(cn["edges"]) {
			edge := obj(e)
			if str(edge["cursor"]) == "" {
				c.t.Errorf("%s.%s: an edge without a cursor: %s", conn.root, conn.field, r.raw)
			}
			out.rows = append(out.rows, gqlFact(cols, obj(edge["node"]), edge))
		}
		total = int(num(cn["totalCount"]))
		info := obj(cn["pageInfo"])
		out.detail = r.raw
		if after = str(info["endCursor"]); info["hasNextPage"] != true {
			break
		}
	}
	if total != len(out.rows) {
		c.t.Errorf("%s.%s: totalCount %d, but %d rows came back over all pages", conn.root, conn.field, total, len(out.rows))
	}
	return out
}

func num(v any) float64 { n, _ := v.(float64); return n }

func keysOf(o map[string]any) []string {
	out := make([]string, 0, len(o))
	for k := range o {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dedupe(s []string) []string {
	slices.Sort(s)
	return slices.Compact(s)
}

// A difference is a way the two APIs legitimately differ, declared once with
// its reason. reconcile rewrites one or both results into the common form
// and reports whether it did. It applies only under the condition its reason
// gives (who the viewer is, what they may see, which fields differ), which it
// checks, read from facts compared elsewhere (conditions.go), never from
// the output it reconciles. Whatever differs after every declared difference
// has run is a failure, and a declared difference that never applies in the
// base world is a failure too (it is stale).
type difference struct {
	reason string
	// optional says the difference needs a change to the base world to show
	// (a base permission below read), so it needn't apply there.
	optional  bool
	reconcile func(x situation, rest, gql *result) bool
}

// A reasoned names something the comparison leaves out, and why.
type reasoned struct{ name, reason string }

// diffResults describes how two results differ, or "" if they agree.
func diffResults(rest, gql result) string {
	if rest.outcome != gql.outcome {
		return fmt.Sprintf("outcome: REST %s, GraphQL %s", rest.outcome, gql.outcome)
	}
	if len(rest.rows) != len(gql.rows) {
		return fmt.Sprintf("%d rows over REST, %d over GraphQL\n  REST    %s\n  GraphQL %s", len(rest.rows), len(gql.rows), show(rest.rows), show(gql.rows))
	}
	for i := range rest.rows {
		if d := diffFacts(rest.rows[i], gql.rows[i]); d != "" {
			return fmt.Sprintf("row %d: %s", i, d)
		}
	}
	return ""
}

func diffFacts(rest, gql fact) string {
	keys := map[string]bool{}
	for k := range rest {
		keys[k] = true
	}
	for k := range gql {
		keys[k] = true
	}
	var diffs []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		rv, rok := rest[k]
		gv, gok := gql[k]
		if rok != gok || !reflect.DeepEqual(rv, gv) {
			diffs = append(diffs, fmt.Sprintf("%s: REST %s, GraphQL %s", k, showValue(rv, rok), showValue(gv, gok)))
		}
	}
	return strings.Join(diffs, "; ")
}

func showValue(v any, present bool) string {
	if !present {
		return "(absent)"
	}
	return show(v)
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// match reports whether name matches the glob pattern.
func match(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}
