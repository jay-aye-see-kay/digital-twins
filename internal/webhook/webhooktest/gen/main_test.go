package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const testSpec = `{"x-webhooks": {"thing-made": {"post": {"requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/webhook-thing"}}}}}}},
"components": {"schemas": {
"webhook-thing": {"type": "object", "title": "x", "description": "x", "properties": {
	"description": {"type": "string", "description": "a property of that name", "example": "x"}, "thing": {"$ref": "#/components/schemas/thing"}}},
"thing": {"type": "object", "properties": {"parent": {"$ref": "#/components/schemas/thing"}}},
"other": {"type": "string"}, "odd": {"type": "string", "pattern": "x"}}}}`

func decode(t *testing.T) description {
	t.Helper()
	var d description
	if err := json.Unmarshal([]byte(testSpec), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTrim(t *testing.T) {
	t.Parallel()
	got, err := trim("# a comment\nthing made\n", decode(t))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{
"bodies": {
"thing made": "webhook-thing"
},
"schemas": {
"thing": {"properties":{"parent":{"$ref":"thing"}},"type":"object"},
"webhook-thing": {"properties":{"description":{"type":"string"},"thing":{"$ref":"thing"}},"type":"object"}
}
}
`
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTrimRefuses(t *testing.T) {
	t.Parallel()
	for list, want := range map[string]string{
		"thing made\nthing made\n": "listed twice",
		"thing lost\n":             `no webhook "thing lost"`,
	} {
		if _, err := trim(list, decode(t)); !errors.Is(err, errEvents) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", list, err, want)
		}
	}
	// A keyword the validator doesn't check is refused, not ignored.
	if err := reach("odd", decode(t).Components.Schemas, map[string]any{}); !errors.Is(err, errSpec) || !strings.Contains(err.Error(), "pattern") {
		t.Errorf("an unknown keyword: %v", err)
	}
}
