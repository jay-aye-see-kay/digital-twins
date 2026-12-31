package main

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestDropRequiredOnlyChoice: a request body's anyOf of branches that only
// list required properties (pulls/request-reviewers' "reviewers or
// team_reviewers") is dropped, leaving the one object; a choice of shapes is
// kept, for ogen to generate or refuse.
func TestDropRequiredOnlyChoice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, branches string
		dropped        bool
	}{
		{"required only", `[{"required": ["reviewers"]}, {"required": ["team_reviewers"]}]`, true},
		{"a shape", `[{"required": ["reviewers"]}, {"type": "object", "required": ["team_reviewers"]}]`, false},
		{"a reference", `[{"$ref": "#/components/schemas/x"}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			op, err := decodeObject(strings.NewReader(`{"requestBody": {"content": {"application/json": {"schema": {"type": "object", "anyOf": ` + tc.branches + `}}}}}`))
			if err != nil {
				t.Fatal(err)
			}
			dropRequiredOnlyChoice(op)
			b, err := marshal(op)
			if err != nil {
				t.Fatal(err)
			}
			if got := !strings.Contains(string(b), "anyOf"); got != tc.dropped {
				t.Errorf("dropped %v, want %v: %s", got, tc.dropped, b)
			}
		})
	}
}

// The body is still a typed object with required fields. Only the
// status-dependent branches and the annotation cap move to domain validation.
func TestCheckRunBody(t *testing.T) {
	t.Parallel()
	for _, opID := range []string{"checks/create", "checks/update", "repos/create-in-org"} {
		t.Run(opID, func(t *testing.T) {
			t.Parallel()
			op, err := decodeObject(strings.NewReader(`{"operationId":"` + opID + `","requestBody":{"content":{"application/json":{"schema":{
				"type":"object","required":["name"],"oneOf":[{}],"anyOf":[{}],"discriminator":{"propertyName":"status"},
				"properties":{"name":{"type":"string"},"output":{"properties":{"annotations":{"type":"array","maxItems":50}}}}
			}}}}}`))
			if err != nil {
				t.Fatal(err)
			}
			checkRunBody(op)
			b, err := marshal(op)
			if err != nil {
				t.Fatal(err)
			}
			body := string(b)
			if !strings.Contains(body, `"required"`) || !strings.Contains(body, `"annotations"`) {
				t.Fatalf("lost the typed schema: %s", body)
			}
			for _, key := range []string{"oneOf", "anyOf", "discriminator", "maxItems"} {
				if strings.Contains(body, key) != (opID == "repos/create-in-org") {
					t.Errorf("unexpected %s after trimming %s", key, body)
				}
			}
		})
	}
}

// A PUT of a branch's protection may leave contexts out and send any switch
// as null; what else the description requires stays required (card 167).
func TestProtectionBody(t *testing.T) {
	t.Parallel()
	for _, opID := range []string{"repos/update-branch-protection", "repos/create-in-org"} {
		op, err := decodeObject(strings.NewReader(`{"operationId":"` + opID + `","requestBody":{"content":{"application/json":{"schema":{
			"type":"object","required":["restrictions"],"properties":{
				"required_status_checks":{"type":"object","required":["strict","contexts"]},
				"required_pull_request_reviews":{"type":"object","properties":{"dismiss_stale_reviews":{"type":"boolean"},"count":{"type":"integer"}}},
				"allow_deletions":{"type":"boolean"},"restrictions":{"type":"object"}}
		}}}}}`))
		if err != nil {
			t.Fatal(err)
		}
		protectionBody(op)
		b, err := marshal(op)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Required   []string `json:"required"`
						Properties map[string]struct {
							Nullable   bool     `json:"nullable"`
							Required   []string `json:"required"`
							Properties map[string]struct {
								Nullable bool `json:"nullable"`
							} `json:"properties"`
						} `json:"properties"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		schema, loosened := got.RequestBody.Content["application/json"].Schema, opID == "repos/update-branch-protection"
		reviews := schema.Properties["required_pull_request_reviews"]
		if schema.Properties["allow_deletions"].Nullable != loosened || reviews.Properties["dismiss_stale_reviews"].Nullable != loosened ||
			slices.Contains(schema.Properties["required_status_checks"].Required, "contexts") == loosened {
			t.Errorf("%s: %s", opID, b)
		}
		if !slices.Contains(schema.Required, "restrictions") || !slices.Contains(schema.Properties["required_status_checks"].Required, "strict") ||
			reviews.Nullable || reviews.Properties["count"].Nullable {
			t.Errorf("%s: loosened too much: %s", opID, b)
		}
	}
}

// Clients may send what the description doesn't have, and the twin may not answer it: so a schema
// that only an answer reaches refuses other properties, one that a body reaches too keeps them,
// and one that says it for itself is left alone.
func TestBodiesAndAnswers(t *testing.T) {
	t.Parallel()
	spec, err := decodeObject(strings.NewReader(`{"paths": {"/x": {"post": {
		"requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {
			"at": {"type": "string", "format": "date-time", "default": "now"}, "config": {"$ref": "#/components/schemas/both"}}}}}},
		"responses": {
			"200": {"content": {"application/json": {"schema": {"type": "object", "properties": {
				"items": {"type": "array", "items": {"$ref": "#/components/schemas/answer"}}, "config": {"$ref": "#/components/schemas/both"}}}}}},
			"422": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/error"}}}}}}}},
		"components": {"schemas": {
			"answer": {"type": "object", "properties": {"at": {"type": "string", "format": "date-time"}, "id": {"type": "integer", "format": "int64"},
				"map": {"type": "object", "properties": {"a": {}}, "additionalProperties": {"type": "string"}}}},
			"both": {"type": "object", "properties": {"on": {"type": "string", "format": "date-time", "pattern": "x"}}},
			"error": {"type": "object", "properties": {"message": {"type": "string"}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := bodiesAndAnswers(spec); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"paths":{"/x":{"post":{` +
		`"requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{` +
		`"at":{"type":"string","format":"date-time"},"config":{"$ref":"#/components/schemas/both"}}}}}},` +
		`"responses":{` +
		`"200":{"content":{"application/json":{"schema":{"type":"object","properties":{` +
		`"items":{"type":"array","items":{"$ref":"#/components/schemas/answer"}},"config":{"$ref":"#/components/schemas/both"}},"additionalProperties":false}}}},` +
		`"422":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/error"}}}}}}}},` +
		`"components":{"schemas":{` +
		`"answer":{"type":"object","properties":{"at":{"type":"string"},"id":{"type":"integer","format":"int64"},` +
		`"map":{"type":"object","properties":{"a":{}},"additionalProperties":{"type":"string"}}},"additionalProperties":false},` +
		`"both":{"type":"object","properties":{"on":{"type":"string","format":"date-time"}},"additionalProperties":true},` +
		`"error":{"type":"object","properties":{"message":{"type":"string"}}}}}}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

// Of the description that is served, only the request bodies that GitHub's own closes refuse a
// property they don't have.
func TestRequestsAreOpen(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := decodeObject(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	paths, err := spec.child("paths")
	if err != nil {
		t.Fatal(err)
	}
	var closed []string
	for _, path := range paths.keys {
		item, err := paths.child(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, method := range item.keys {
			op, err := item.child(method)
			if err != nil {
				continue // the path's parameters
			}
			body, err := op.child("requestBody")
			if err != nil {
				continue
			}
			schemas, err := schemasOf(spec, []*object{body})
			if err != nil {
				t.Fatal(err)
			}
			for s := range schemas {
				if v, ok := s.get("additionalProperties"); ok && v == false {
					closed = append(closed, op.str("operationId"))
				}
			}
		}
	}
	slices.Sort(closed)
	if want := []string{
		"issues/create", "issues/update", // an item of issue_field_values
		"repos/create-or-update-environment", "repos/create-webhook", "repos/update-webhook-config-for-repo",
	}; !slices.Equal(closed, want) {
		t.Errorf("closed: %q, want %q", closed, want)
	}
}
