package docpages_test

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/docpages"
	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// The description, as the tests here speak of it.
type (
	Description = restdesc.Description
	Operation   = restdesc.Operation
	Node        = restdesc.Node
)

func str(n Node, key string) string {
	s, _ := n[key].(string)
	return s
}

// texts is a list of strings, or nothing.
func texts(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, fmt.Sprint(s))
	}
	return out
}

func sortedKeys(n Node) []string { return slices.Sorted(maps.Keys(n)) }

const specs = "../../../../specs/buildkite"

func load(t *testing.T) (*Description, *docpages.Docs) {
	t.Helper()
	desc, err := restdesc.Load(specs + "/rest.yaml")
	if err != nil {
		t.Fatal(err)
	}
	docs, err := docpages.Read(os.DirFS(specs + "/pages"))
	if err != nil {
		t.Fatal(err)
	}
	return desc, docs
}

// undescribed is the documented endpoints a description has no operation for,
// as "GET /v2/user (user#get-the-current-user)".
func undescribed(ops []Operation, documented []docpages.Endpoint) []string {
	has := map[string]bool{}
	for _, op := range ops {
		has[op.Method+" "+restdesc.Blank(op.Path)] = true
	}
	var out []string
	for _, e := range documented {
		if !has[e.Method+" "+restdesc.Blank(e.Path)] {
			out = append(out, e.Method+" "+e.Path+" ("+e.Page+")")
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// A missing endpoint is named: each operation in turn is taken away.
func TestAMissingEndpointIsNamed(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	documented := docs.Endpoints()
	for i, op := range desc.Operations {
		if extension(op) || op.Believed != "" {
			continue // no page has an endpoint for it
		}
		missing := undescribed(slices.Concat(desc.Operations[:i], desc.Operations[i+1:]), documented)
		if len(missing) == 0 || !strings.HasPrefix(restdesc.Blank(missing[0]), op.Method+" "+restdesc.Blank(op.Path)) {
			t.Errorf("without %s, the missing endpoints are %q", op.ID, missing)
		}
	}
}

// Check tells a body that fits from one that doesn't, by where they part.
func TestCheckNamesTheDifference(t *testing.T) {
	t.Parallel()
	desc, docs := load(t)
	user := func(change func(map[string]any)) any {
		bodies, err := docs.Examples("user#get-the-current-user")
		if err != nil || len(bodies) != 1 {
			t.Fatalf("the user's example: %d, %v", len(bodies), err)
		}
		u, _ := bodies[0].(map[string]any)
		change(u)
		return u
	}
	schema := Node{"$ref": "#/components/schemas/User"}
	for name, c := range map[string]struct {
		change func(map[string]any)
		want   []string
	}{
		"the example":      {func(map[string]any) {}, nil},
		"a missing field":  {func(u map[string]any) { delete(u, "email") }, []string{"$: lacks email"}},
		"an unknown field": {func(u map[string]any) { u["login"] = "x" }, []string{"$: login isn't described"}},
		"a null":           {func(u map[string]any) { u["name"] = nil }, []string{"$.name: null, which isn't allowed"}},
		"a type":           {func(u map[string]any) { u["id"] = 1.0 }, []string{"$.id: integer, want string"}},
	} {
		if got := desc.Check(schema, user(c.change), nil); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if got := desc.Check(Node{"$ref": "#/components/schemas/Artifact"}, map[string]any{"state": "gone"}, nil); !slices.Contains(got, "$.state: gone isn't one of [new error finished deleted expired]") {
		t.Errorf("a state that isn't one: %q", got)
	}
}
