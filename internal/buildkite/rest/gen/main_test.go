package main

import (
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
	for _, gone := range []string{`"default"`, `"in": "query"`, `"429"`, `"404"`, `"headers"`, `"security`} {
		if strings.Contains(string(trimmed), gone) {
			t.Errorf("the trimmed description has %s", gone)
		}
	}
	spec, err := ogen.Parse(trimmed)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Agent", "BuildCreate", "Job", "ProviderSettings"} {
		if spec.Components.Schemas[name] == nil {
			t.Errorf("the trimmed description lacks %s", name)
		}
	}
	for _, p := range spec.Components.Schemas["Agent"].Properties {
		if p.Name == "job" && p.Schema.Ref == "" {
			t.Errorf("an agent's job is %+v, and ogen's code of it doesn't compile", p.Schema)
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
		text string
		ids  int
		err  error
	}{
		{"# a comment\n\nuser/get-current-user\n", 1, nil},
		{"user/get-current-user\n# again\nuser/get-current-user\n", 0, ErrServed},
		{"user/get-somebody\n", 0, ErrServed},
	} {
		file := filepath.Join(t.TempDir(), "served.txt")
		if err := os.WriteFile(file, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		ids, err := readServed(file, desc.Operations)
		if len(ids) != c.ids || !errors.Is(err, c.err) {
			t.Errorf("%q: %v, %v", c.text, ids, err)
		}
	}
}
