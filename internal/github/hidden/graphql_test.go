package hidden

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
)

// crawler walks everything that GraphQL serves as one token, a field at a time: from a
// few roots, what each object found has, and what that has.
type crawler struct {
	*lab
	schema *ast.Schema
	served map[string]bool
	// token asks, whose App has the permission grant.
	token, grant string
	// met are the objects found, by type and what they are.
	met          map[string]bool
	found        leaks
	compare      bool
	front, vault string          // their node IDs
	asked        map[string]bool // each Type.field
	// all is every answer, if it is kept.
	keep bool
	all  strings.Builder
}

// place is where an object was found: the fields to it, each with its arguments, and its type.
type place struct {
	path []string
	typ  string
	// private says that it is, or is in, what isn't public.
	private bool
}

func (l *lab) schema() (*ast.Schema, map[string]bool) {
	l.t.Helper()
	raw, err := os.ReadFile("../graphql/fields.txt")
	if err != nil {
		l.t.Fatal(err)
	}
	served := map[string]bool{}
	for line := range strings.Lines(string(raw)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			served[line] = true
		}
	}
	return exec.NewExecutableSchema(exec.Config{}).Schema(), served
}

func (c *crawler) leaf(f *ast.FieldDefinition) bool {
	k := c.schema.Types[f.Type.Name()].Kind
	return k == ast.Scalar || k == ast.Enum
}

// needs says that a field can't be asked without saying more.
func needs(f *ast.FieldDefinition) bool {
	return slices.ContainsFunc(f.Arguments, func(a *ast.ArgumentDefinition) bool { return a.Type.NonNull && a.DefaultValue == nil })
}

// leaves selects every plain value of a type, each under a name of its type's, as a
// selection on a union can't have one name for two kinds of value.
func (c *crawler) leaves(typ string, drop map[string]bool) string {
	var b strings.Builder
	b.WriteString("__typename")
	for _, f := range c.schema.Types[typ].Fields {
		coord := typ + "." + f.Name
		if c.served[coord] && c.leaf(f) && !needs(f) && !drop[coord] {
			c.asked[coord] = true
			fmt.Fprintf(&b, " %s__%s: %s", typ, f.Name, f.Name)
		}
	}
	return b.String()
}

// possible are the types that a field's value can have and that are served.
func (c *crawler) possible(f *ast.FieldDefinition) []string {
	var out []string
	for _, d := range c.schema.GetPossibleTypes(c.schema.Types[f.Type.Name()]) {
		if slices.ContainsFunc(d.Fields, func(f *ast.FieldDefinition) bool { return c.served[d.Name+"."+f.Name] }) {
			out = append(out, d.Name)
		}
	}
	return out
}

// arguments are what to ask a field with, where that isn't only how many: each value that
// it can have.
func (c *crawler) arguments(coord string) ([]string, bool) {
	with := func(arg string, values []string) []string {
		out := make([]string, len(values))
		for i, v := range values {
			out[i] = arg + ": " + v
		}
		return out
	}
	quoted := func(names ...string) []string {
		out := make([]string, len(names))
		for i, v := range names {
			out[i] = fmt.Sprintf("%q", v)
		}
		return out
	}
	table := map[string][]string{
		"Repository.issue":              with("number", c.values["issue_number"]),
		"Repository.pullRequest":        with("number", c.values["issue_number"]),
		"Repository.issueOrPullRequest": with("number", c.values["issue_number"]),
		"Repository.milestone":          with("number", c.values["milestone_number"]),
		"Repository.label":              with("name", quoted(c.values["name"]...)),
		"Repository.object": append(with("oid", quoted(c.values["sha"]...)),
			with("expression", quoted("main", "main:zqfile-merged.txt", "topic:openfile-topic.txt", "topic:", "v1"))...),
		"Repository.ref":             with("qualifiedName", quoted("main", "topic", "refs/tags/v1", "closes")),
		"Repository.refs":            with("first: 12, refPrefix", quoted("refs/heads/", "refs/tags/")),
		"Repository.mergeQueue":      with("branch", quoted("openqueue", "zqqueue")),
		"Repository.ruleset":         with("databaseId", c.values["ruleset_id"]),
		"Repository.environment":     with("name", quoted(c.values["environment_name"]...)),
		"Repository.release":         with("tagName", quoted(c.values["tag"]...)),
		"Repository.issueType":       with("name", quoted("Bug")),
		"Repository.suggestedActors": {"first: 20, capabilities: [CAN_BE_ASSIGNED]"},
		"Ref.compare":                with("headRef", quoted("topic", "closes")),
		"Commit.file":                with("path", quoted("openfile-topic.txt", "zqfile-topic.txt")),
		"Commit.blame":               with("path", quoted("openfile-topic.txt", "zqfile-topic.txt")),
		"Status.context":             with("name", quoted(c.values["context"]...)),
		"IssueType.issues":           with("first: 20, repositoryId", quoted(c.front, c.vault)),
		"Organization.team":          with("slug", quoted(c.values["team_slug"]...)),
		"Organization.repository":    with("name", quoted("front", "vault", "attic")),
		"User.repository":            with("name", quoted("front", "vault", "attic")),
		"User.organization":          with("login", quoted(c.values["org"]...)),
		"User.topRepositories":       {"first: 20, orderBy: {field: NAME, direction: ASC}"},
	}
	args, ok := table[coord]
	return args, ok
}

// calls are the ways to ask a field.
func (c *crawler) calls(typ string, f *ast.FieldDefinition) []string {
	args, ok := c.arguments(typ + "." + f.Name)
	switch {
	case ok:
	case needs(f):
		c.t.Errorf("%s.%s: say what to ask it with (crawler.arguments)", typ, f.Name)
		return nil
	case f.Arguments.ForName("first") != nil:
		args = []string{"first: 20"}
	default:
		return []string{f.Name}
	}
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = f.Name + "(" + a + ")"
	}
	return out
}

// notFound is a refusal that says again what was asked for.
var notFound = regexp.MustCompile(`Could not resolve to a \w+ with the name '[^']*'`)

type gqlAnswer struct {
	Data   any `json:"data"`
	Errors []struct {
		Path []any `json:"path"`
	} `json:"errors"`
}

func (c *crawler) ask(token, query string) (string, gqlAnswer) {
	c.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		c.t.Fatal(err)
	}
	r := c.send(http.MethodPost, "/graphql", token, string(body))
	var out gqlAnswer
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || r.status != http.StatusOK {
		c.t.Fatalf("%s: %d %s", query, r.status, r.body)
	}
	if out.Data == nil && len(out.Errors) > 0 && out.Errors[0].Path == nil {
		c.t.Fatalf("%s: %s", query, r.body)
	}
	return r.body, out
}

func wrap(path []string, selection string) string {
	return "{ " + strings.Join(path, " { ") + " { " + selection + strings.Repeat(" }", len(path)+1)
}

// look asks for a field of an object and the plain values of what it gives, again without
// those that are refused, as one of them can take the rest with it.
func (c *crawler) look(p place, typ, coord, call string, types []string) any {
	c.t.Helper()
	drop := map[string]bool{}
	var last any
	for range 12 {
		selection := "__typename"
		var selectionSb203 strings.Builder
		for _, t := range types {
			selectionSb203.WriteString(" ... on " + t + " { " + c.leaves(t, drop) + " }")
		}
		selection += selectionSb203.String()
		path := slices.Concat(p.path, []string{"... on " + typ, call})
		if len(p.path) == 0 {
			path = []string{call}
		}
		query := wrap(path, selection)
		body, got := c.ask(c.token, query)
		for _, w := range seen(c.grant, notFound.ReplaceAllString(body, "")) {
			c.found.note(coord+" shows "+w+" with "+c.grant, query+"\n\t"+cut(body[max(0, strings.Index(body, w)-150):]))
		}
		if c.compare && !p.private && !strings.Contains(query, vault) && !strings.Contains(query, c.vault) {
			if other, _ := c.ask(blind(c.grant), query); other != body {
				c.found.note(coord+" differs by what the token reaches", query+"\n\t"+differ(body, other))
			}
		}
		if c.keep {
			c.all.WriteString(body)
		}
		again := false
		for _, e := range got.Errors {
			if len(e.Path) == 0 {
				c.t.Fatalf("%s: %s", query, body)
			}
			name, _ := e.Path[len(e.Path)-1].(string)
			if t, f, ok := strings.Cut(name, "__"); ok && !drop[t+"."+f] {
				drop[t+"."+f], again = true, true
			}
		}
		last = got.Data
		if !again {
			break
		}
	}
	return last
}

// objects are those under a list of fields, which an answer has by their names.
func objects(v any, names []string) []map[string]any {
	switch x := v.(type) {
	case []any:
		out := make([]map[string]any, 0, len(x))
		for _, i := range x {
			out = append(out, objects(i, names)...)
		}
		return out
	case map[string]any:
		if len(names) == 0 {
			return []map[string]any{x}
		}
		if strings.HasPrefix(names[0], "... on ") {
			return objects(x, names[1:])
		}
		name, _, _ := strings.Cut(names[0], "(")
		return objects(x[name], names[1:])
	}
	return nil
}

const deepest = 11

// walk goes over what there is from some places, and what is found on the way.
func (c *crawler) walk(from []place) {
	for _, p := range from {
		root, _, _ := strings.Cut(p.path[0], "(")
		c.look(place{private: p.private}, "", "Query."+root, p.path[0], []string{p.typ})
	}
	for len(from) > 0 {
		p := from[0]
		from = from[1:]
		for _, f := range c.schema.Types[p.typ].Fields {
			coord := p.typ + "." + f.Name
			if !c.served[coord] || c.leaf(f) || f.Name == "edges" {
				continue
			}
			types := c.possible(f)
			if len(types) == 0 {
				continue
			}
			c.asked[coord] = true
			for _, call := range c.calls(p.typ, f) {
				from = append(from, c.step(p, coord, call, types)...)
			}
		}
	}
}

// step asks one field and gives where there is something not met before.
func (c *crawler) step(p place, coord, call string, types []string) []place {
	data := c.look(p, p.typ, coord, call, types)
	path := slices.Concat(p.path, []string{"... on " + p.typ, call})
	if len(p.path) == 0 {
		path = []string{call}
	}
	if len(path) > deepest*2 {
		return nil
	}
	fresh := map[string]bool{}
	for _, o := range objects(data, path) {
		typ := at(o, "__typename")
		what, err := json.Marshal(o)
		if err != nil {
			c.t.Fatal(err)
		}
		if id := at(o, typ+"__id"); id != "" {
			what = []byte(id)
		}
		key := typ + " " + string(what)
		if strings.HasSuffix(typ, "Connection") || typ == "PageInfo" {
			key = typ + " " + coord + " " + strings.Join(p.path, "/") // its nodes say
		}
		if !c.met[key] {
			c.met[key], fresh[typ] = true, true
		}
	}
	var out []place
	for _, typ := range slices.Sorted(maps.Keys(fresh)) {
		out = append(out, place{path: path, typ: typ, private: p.private || typ == "Organization" || typ == "Repository" && len(p.path) > 0})
	}
	return out
}

func (l *lab) crawl(grant string) *crawler {
	schema, served := l.schema()
	id := func(repo string) string { return at(l.act(http.MethodGet, "/repos/"+repo, ""), "node_id") }
	return &crawler{lab: l, front: id(front), vault: id(vault), schema: schema, served: served, token: reaching(grant), grant: grant, met: map[string]bool{}, found: leaks{},
		asked: map[string]bool{}}
}

func repository(full string) string {
	o, n, _ := strings.Cut(full, "/")
	return fmt.Sprintf("repository(owner: %q, name: %q)", o, n)
}

// roots are where to begin: what is public first, so that what is met on the way from
// there is read from there.
func (l *lab) roots() []place {
	out := []place{
		{path: []string{repository(front)}, typ: "Repository"},
		{path: []string{repository("acme/made")}, typ: "Repository"},
	}
	for _, r := range l.queries("search/issues-and-pull-requests") {
		q := strings.ReplaceAll(strings.TrimPrefix(r, "?q="), "+", " ")
		out = append(out, place{path: []string{fmt.Sprintf("search(type: ISSUE, first: 20, query: %q)", q)}, typ: "SearchResultItemConnection", private: strings.Contains(q, vault)})
	}
	return append(out,
		place{path: []string{`organization(login: "acme")`}, typ: "Organization", private: true},
		place{path: []string{`user(login: "owen")`}, typ: "User", private: true},
		place{path: []string{repository(vault)}, typ: "Repository", private: true},
		place{path: []string{repository(annex)}, typ: "Repository", private: true},
		place{path: []string{repository(attic)}, typ: "Repository", private: true})
}

// node is an object with a node ID.
type node struct{ typ, id string }

// TestGraphQL: every field that GraphQL serves, asked by a token of each App of every object
// it comes to, from public and private repositories, an organisation, a user, a search and
// by each node ID, shows of what is private only what its permission does; and to one with
// none all that is come to from what is public is as to one that doesn't reach the private.
func TestGraphQL(t *testing.T) {
	t.Parallel()
	// Every lab has the same IDs, so its owner looks for what there is once.
	all := newLab(t).crawl("")
	all.token, all.keep = owner, true
	all.walk(all.roots())
	var nodes []node
	for _, key := range slices.Sorted(maps.Keys(all.met)) {
		if typ, id, _ := strings.Cut(key, " "); all.served[typ+".id"] && !strings.ContainsAny(id, "{ ") {
			nodes = append(nodes, node{typ, id})
		}
	}
	saw := all.all.String()
	for _, m := range marks() {
		if !strings.Contains(saw, m.word) && !slices.Contains([]string{"zqlog", "zqartifact", "zqgroup", "zqpolicy", "zqrelease", "zqasset"}, m.word) { // which GraphQL has nothing of, a release not yet (docs/domain-releases.md)
			t.Errorf("not even its owner is shown %s: nothing is tried by it", m.word)
		}
	}
	for _, g := range grants() {
		if g == actions || g == administration || g == members {
			continue // which show nothing of the marks here (rest-permissions.txt), and are asked over REST
		}
		t.Run(g, func(t *testing.T) {
			t.Parallel()
			c := newLab(t).crawl(g)
			c.compare = g == nothing
			c.walk(c.roots())
			c.byID(nodes)
			if len(c.asked) < 1000 || len(c.met) < 1000 {
				t.Errorf("only %d fields asked, and %d objects met", len(c.asked), len(c.met))
			}
			c.found.report(t)
		})
	}
}

// byID asks for each node there is by its ID, and goes on from the first of each type.
func (c *crawler) byID(nodes []node) {
	typ := ""
	for _, n := range nodes {
		p := place{path: []string{fmt.Sprintf("node(id: %q)", n.id)}, typ: n.typ, private: true}
		c.look(place{private: true}, "", "node of a "+n.typ, p.path[0], []string{n.typ})
		if n.typ != typ {
			typ = n.typ
			c.walk([]place{p})
		}
	}
}
