package main

import (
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
