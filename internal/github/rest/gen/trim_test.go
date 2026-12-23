package main

import (
	"encoding/json"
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
