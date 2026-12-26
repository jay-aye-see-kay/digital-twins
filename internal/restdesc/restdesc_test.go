package restdesc_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// The description is valid, and invalid ones are refused.
func TestInvalidDescriptionsAreRefused(t *testing.T) {
	t.Parallel()
	const head = `{"openapi": "3.0.3", "info": {"title": "t", "version": "1"}, "paths": `
	op := func(id string) string {
		return `{"get": {"operationId": "` + id + `", "responses": {"200": {"description": "OK"}}}}`
	}
	for name, c := range map[string]struct {
		text string
		want error
	}{
		"not YAML":         {"{", restdesc.ErrInvalid},
		"a lost reference": {head + `{"/a": {"get": {"operationId": "a", "responses": {"200": {"$ref": "#/components/responses/x"}}}}}}`, restdesc.ErrInvalid},
		"an operationId":   {head + `{"/a": ` + op("x") + `, "/b": ` + op("x") + `}}`, restdesc.ErrInvalid}, // ogen's own check
		"no operationId":   {head + `{"/a": ` + op("") + `}}`, restdesc.ErrDuplicate},
		"no paths":         {`{"openapi": "3.0.3", "info": {"title": "t", "version": "1"}}`, restdesc.ErrShape},
	} {
		if _, err := restdesc.Parse([]byte(c.text)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// What npm's description has and Buildkite's doesn't: a value of one shape or another, a
// form, a number among the values of a list, a schema of no type, and a value nobody knows.
func TestCheckOfAlternatives(t *testing.T) {
	t.Parallel()
	desc, err := restdesc.Parse([]byte(`{"openapi": "3.0.3", "info": {"title": "t", "version": "1"}, "paths": {
		"/bells": {"get": {"operationId": "bells/get", "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Bell"}}}}}}}},
		"components": {"schemas": {
			"Bell": {"type": "object", "properties": {
				"by": {"anyOf": [{"type": "string"}, {"$ref": "#/components/schemas/Founder"}]},
				"cast": {"type": "string", "pattern": "^\\d{4}$"},
				"rank": {"type": "integer", "enum": [1, 2]},
				"notes": {}}},
			"Founder": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string"}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	bell := desc.Answer(desc.Operations[0], "200")
	for _, c := range []struct {
		body map[string]any
		want []string
		seen string
	}{
		{map[string]any{"by": "Ann", "cast": "1850", "rank": 1.0, "notes": []any{1.0}}, nil, "[Bell. Bell.by Bell.cast Bell.notes Bell.rank]"},
		{map[string]any{"by": map[string]any{"name": "Ann"}, "notes": nil}, nil, "[Bell. Bell.by Bell.notes Founder. Founder.name]"},
		{map[string]any{"by": restdesc.Unknown{}, "cast": restdesc.Unknown{}, "rank": restdesc.Unknown{}}, nil, "[Bell. Bell.by Bell.cast Bell.rank]"},
		{map[string]any{"by": map[string]any{"named": "Ann"}, "cast": "185", "rank": 3.0}, []string{"$.by: object, want string", `$.cast: "185" isn't of the form ^\d{4}$`, "$.rank: 3 isn't one of [1 2]"}, "[Bell. Bell.by Bell.cast Bell.rank]"},
		{map[string]any{"by": nil}, []string{"$.by: null, which isn't allowed"}, "[Bell. Bell.by]"},
	} {
		var seen []string
		got := desc.Check(bell, c.body, func(component, property string, _ any) { seen = append(seen, component+"."+property) })
		slices.Sort(seen)
		if !slices.Equal(got, c.want) || fmt.Sprint(seen) != c.seen {
			t.Errorf("%v: %q, want %q; saw %v", c.body, got, c.want, seen)
		}
	}
}

// A body is told from one that fits, by where they part, and a schema from the component
// it stands for.
func TestCheckNamesTheDifference(t *testing.T) {
	t.Parallel()
	desc, err := restdesc.Parse([]byte(`{"openapi": "3.0.3", "info": {"title": "t", "version": "1"}, "x-of-all": ["y"], "paths": {
		"/bells/{bell.id}": {"get": {"operationId": "bells/get", "x-page": "bells#get", "x-scopes": ["ring"],
			"parameters": [{"name": "bell.id", "in": "path", "required": true, "schema": {"type": "string"}}, {"name": "loud", "in": "query", "schema": {"type": "boolean"}}],
			"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Bell"}}}}}}}},
		"components": {"schemas": {
			"Bell": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string"}, "tone": {"type": "string", "enum": ["high", "low"]},
				"hall": {"nullable": true, "allOf": [{"$ref": "#/components/schemas/Hall"}]}, "rings": {"type": "array", "items": {"type": "integer"}}}},
			"Hall": {"type": "object", "additionalProperties": {"type": "string"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	op := desc.Operations[0]
	if op.Method != http.MethodGet || op.ID != "bells/get" || op.Page != "bells#get" || !op.HasScopes || !slices.Equal(op.Scopes, []string{"ring"}) || !slices.Equal(desc.Query(op), []string{"loud"}) || !slices.Equal(op.Statuses(), []string{"200"}) || restdesc.Blank(op.Path) != "/bells/{}" {
		t.Errorf("the operation is %+v", op)
	}
	if got := desc.Extension("x-of-all"); fmt.Sprint(got) != "[y]" || desc.Extension("x-none") != nil {
		t.Errorf("x-of-all is %v", got)
	}
	bell := desc.Answer(op, "200")
	if name, schema := desc.Component(bell); name != "Bell" || schema["type"] != "object" {
		t.Errorf("the answer is %q, %v", name, schema)
	}
	for _, c := range []struct {
		body string
		want []string
	}{
		{`{"name": "front", "tone": "low", "hall": null, "rings": [1]}`, nil},
		{`{"name": "front", "hall": {"floor": "one"}}`, nil},
		{`{}`, []string{"$: lacks name"}},
		{`{"name": null, "tone": "odd", "rings": ["x"], "hall": {"floor": 1}, "more": 1}`, []string{
			"$.hall.floor: integer, want string", "$: more isn't described", "$.name: null, which isn't allowed", "$.rings[0]: string, want integer", "$.tone: odd isn't one of [high low]",
		}},
		{`[]`, []string{"$: array, want object"}},
	} {
		var body any
		if err := json.Unmarshal([]byte(c.body), &body); err != nil {
			t.Fatal(err)
		}
		if got := desc.Check(bell, body, nil); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.body, got, c.want)
		}
	}
}
