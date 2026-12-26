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
