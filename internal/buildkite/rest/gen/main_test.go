package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ogen-go/ogen"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/restdesc"
)

func description(t *testing.T) ([]byte, *restdesc.Description) {
	t.Helper()
	data, err := os.ReadFile("../../../../specs/buildkite/rest.yaml")
	if err != nil {
		t.Fatal(err)
	}
	desc, err := restdesc.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return data, desc
}

// Every operation can be trimmed, whether or not it is served yet, and what is left
// is valid and has nothing that the twin decides by hand.
func TestTrimEveryOperation(t *testing.T) {
	t.Parallel()
	data, desc := description(t)
	var all []string
	for _, op := range desc.Operations {
		if _, ok := op.Node["responses"].(restdesc.Node)["default"]; !ok { // one without a success isn't described yet
			all = append(all, op.ID)
		}
	}
	trimmed, err := trim(data, all)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restdesc.Parse(trimmed); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{`"default"`, `"in": "query"`, `"429"`, `"404"`, `"headers"`, `"security`, `"requestBody"`} {
		if strings.Contains(string(trimmed), gone) {
			t.Errorf("the trimmed description has %s", gone)
		}
	}
	spec, err := ogen.Parse(trimmed)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Agent", "Build", "Job", "ProviderSettings"} {
		if spec.Components.Schemas[name] == nil {
			t.Errorf("the trimmed description lacks %s", name)
		}
	}
	for _, p := range spec.Components.Schemas["Agent"].Properties {
		if p.Name == "job" && (!p.Schema.Nullable || p.Schema.AllOf[0].Ref != "#/components/schemas/AgentJob") {
			t.Errorf("an agent's job is %+v, which can't be null or holds an agent again", p.Schema)
		}
	}
}

func TestTrimKeepsWhatIsServed(t *testing.T) {
	t.Parallel()
	data, _ := description(t)
	trimmed, err := trim(data, []string{"user/get-current-user"})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := ogen.Parse(trimmed)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Paths) != 1 || spec.Paths["/v2/user"].Get == nil || len(spec.Components.Schemas) != 1 || spec.Components.Schemas["User"] == nil {
		t.Errorf("trimmed to one operation:\n%s", trimmed)
	}
}

func TestServedList(t *testing.T) {
	t.Parallel()
	_, desc := description(t)
	for _, c := range []struct {
		text      string
		ids, hand int
		err       error
	}{
		{"# a comment\n\nuser/get-current-user\n", 1, 0, nil},
		{"user/get-current-user\njobs/get-job-log by hand\n", 2, 1, nil},
		{"user/get-current-user\n# again\nuser/get-current-user\n", 0, 0, ErrServed},
		{"user/get-somebody\n", 0, 0, ErrServed},
	} {
		file := filepath.Join(t.TempDir(), "served.txt")
		if err := os.WriteFile(file, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		ids, hand, err := readServed(file, desc.Operations)
		if len(ids) != c.ids || len(hand) != c.hand || !errors.Is(err, c.err) {
			t.Errorf("%q: %v, %v, %v", c.text, ids, hand, err)
		}
	}
}

// TestBodyTable: every body of the description can be told, and one that the table
// has no form for isn't told wrong.
func TestBodyTable(t *testing.T) {
	t.Parallel()
	_, desc := description(t)
	all := make([]string, 0, len(desc.Operations))
	bodies := 0
	for _, op := range desc.Operations {
		all = append(all, op.ID)
		if op.Body() != nil {
			bodies++
		}
	}
	table, err := bodyTable(desc, all)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(table), "listed: "); got != bodies || bodies < 10 {
		t.Errorf("%d bodies in the table, and %d in the description", got, bodies)
	}
	if !strings.Contains(string(table), `"builds/create-build": {listed: true, shape: shape{kind: "object", required: []string{"commit", "branch"}`) {
		t.Errorf("a build's body isn't told as its page has it:\n%s", table)
	}
	for name, schema := range map[string]restdesc.Node{
		"no type":    {"properties": restdesc.Node{}},
		"in a loop":  {"$ref": "#/components/schemas/Job"},
		"nested bad": {"type": "array", "items": restdesc.Node{}},
	} {
		if err := writeShape(&bytes.Buffer{}, desc, schema, nil); !errors.Is(err, ErrBody) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
