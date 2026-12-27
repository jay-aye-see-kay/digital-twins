package graphql

import (
	_ "embed"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// restPermissions names the REST operation that shows what each part of GraphQL
// does; its head says how.
//
//go:embed testdata/rest-permissions.txt
var restPermissions string

type counterpart struct {
	pattern, op, reason string
	used                bool
}

func counterparts(t *testing.T) []*counterpart {
	t.Helper()
	var out []*counterpart
	for line := range strings.Lines(restPermissions) {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cells := strings.Split(line, "|")
		if len(cells) != 3 {
			t.Fatalf("not three cells: %s", line)
		}
		out = append(out, &counterpart{pattern: strings.TrimSpace(cells[0]), op: strings.TrimSpace(cells[1]), reason: strings.TrimSpace(cells[2])})
	}
	return out
}

// asksOf is what an installation token needs for a field, or for any object of a
// type: nil for nothing.
type asksOf map[string]auth.Permissions

// permissionsAsked walks what is implemented from Query, through what asks
// nothing. It notes each field on the way, those that ask something, and each type
// that does: past one of those the token has shown a permission already.
func permissionsAsked(schema *ast.Schema, implemented map[string]bool) asksOf {
	out := asksOf{}
	seen := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		for _, f := range schema.Types[name].Fields {
			coord := name + "." + f.Name
			if !implemented[coord] {
				continue
			}
			out[coord] = fieldPermissions(coord)
			for _, to := range schema.GetPossibleTypes(schema.Types[f.Type.Name()]) {
				if typePermissions(to.Name) == nil {
					if out[coord] == nil {
						walk(to.Name)
					}
				} else if schema.Types[f.Type.Name()].Kind == ast.Object && out[coord] == nil {
					out[coord] = typePermissions(to.Name)
				}
			}
		}
	}
	walk("Query")
	for coord := range implemented { // and the types that ask something
		name, _, _ := strings.Cut(coord, ".")
		if p := typePermissions(name); p != nil {
			out[name] = p
		}
		if p := fieldPermissions(coord); p != nil {
			out[coord] = p
		}
	}
	return out
}

// TestFieldsAskWhatRESTAsks holds the two tables of permissions against each other
// (card 328): what GraphQL asks of an installation token (fieldPermissions,
// typePermissions) and what the REST operation showing the same does (optable).
// Whoever satisfies GraphQL's must satisfy REST's. A field or type that isn't in
// testdata/rest-permissions.txt fails, and so does one that asks less than its
// operation without a reason, and a line that says nothing.
func TestFieldsAskWhatRESTAsks(t *testing.T) {
	t.Parallel()
	implemented, err := implementedFields()
	if err != nil {
		t.Fatal(err)
	}
	ops, err := optable.Load()
	if err != nil {
		t.Fatal(err)
	}
	all := permissionsAsked(exec.NewExecutableSchema(exec.Config{}).Schema(), implemented)
	lines := counterparts(t)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		i := slices.IndexFunc(lines, func(c *counterpart) bool { ok, _ := path.Match(c.pattern, name); return ok })
		if i < 0 {
			t.Errorf("%s asks for %v and has no line in testdata/rest-permissions.txt: which REST operation shows it?", name, all[name])
			continue
		}
		c := lines[i]
		c.used = true
		if c.op == "-" {
			if c.reason == "" {
				t.Errorf("%s has no REST operation, and its line gives no reason", c.pattern)
			}
			continue
		}
		row, ok := ops[c.op]
		if !ok {
			t.Errorf("%s: %s isn't in the operations table", c.pattern, c.op)
			continue
		}
		if row.Permissions.JWT {
			t.Errorf("%s: %s takes an App's JWT, not a token", c.pattern, c.op)
		}
		if !implies(all[name], row.Permissions.Sets) && c.reason == "" {
			t.Errorf("%s asks for %v, and %s for %s", name, all[name], c.op, row.Permissions.Header)
		}
		// A user's issues are of no one repository, which gate.ofPublic never says is public.
		if asks := all[name]; asks != nil && readPublicly(asks) != row.Permissions.Public && c.reason == "" && c.op != "issues/list" {
			t.Errorf("%s asks for %v and may be read of a public repository without: %t; %s: %t", name, asks, readPublicly(asks), c.op, row.Permissions.Public)
		}
	}
	for _, c := range lines {
		if !c.used {
			t.Errorf("the line of %s is about nothing", c.pattern)
		}
	}
}

// implies says a token that has what is asked has what is needed.
func implies(ask, need auth.Permissions) bool {
	if len(ask) == 0 {
		ask = auth.Permissions{{}}
	}
	return !slices.ContainsFunc(ask, func(set map[string]string) bool { return !need.Permits(set) })
}
