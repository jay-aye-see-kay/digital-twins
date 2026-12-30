package prproj_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// TestPayloadsAreWhole: a member of a webhook's payload that no run is told of is said to be
// unknown, so that a file that asks for it is refused and doesn't read null.
func TestPayloadsAreWhole(t *testing.T) {
	t.Parallel()
	const file = "../../webhook/webhooktest/schemas.json"
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var schemas struct {
		Bodies  map[string]string          `json:"bodies"`
		Schemas map[string]json.RawMessage `json:"schemas"`
	}
	if err := json.Unmarshal(text, &schemas); err != nil {
		t.Fatal(err)
	}
	always := []string{"action", "organization", "repository", "sender"}
	for event, given := range map[string][]string{
		"push":                        {"created", "deleted", "forced", "head_commit", "pusher", "ref"},
		"pull_request":                {"after", "assignee", "before", "label", "milestone", "number", "pull_request", "requested_reviewer", "requested_team"},
		"merge_group":                 {"merge_group"},
		"issues":                      {"assignee", "issue", "label", "milestone"},
		"issue_comment":               {"comment", "issue"},
		"pull_request_review":         {"pull_request", "review"},
		"pull_request_review_comment": {"comment", "pull_request"},
		"label":                       {"label"},
		"milestone":                   {"milestone"},
		"branch_protection_rule":      {"rule"},
		"status":                      {"context", "description", "sha", "state", "target_url"},
		"check_run":                   {"check_run"},
		"check_suite":                 {"check_suite"},
		"create":                      {"master_branch", "ref", "ref_type"},
		"delete":                      {"ref", "ref_type"},
		"fork":                        {"forkee"},
		"public":                      nil,
		"watch":                       nil,
		"workflow_run":                {"workflow", "workflow_run"},
	} {
		known := slices.Concat(always, given, prproj.PayloadUnknown(event))
		seen := false
		for body, name := range schemas.Bodies {
			if of, _, _ := strings.Cut(body, " "); of != event {
				continue
			}
			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			}
			if err := json.Unmarshal(schemas.Schemas[name], &schema); err != nil {
				t.Fatal(err)
			}
			for property := range schema.Properties {
				if seen = true; !slices.Contains(known, property) {
					t.Errorf("%s has %s, which nobody is told of", body, property)
				}
			}
		}
		if !seen {
			t.Errorf("%s has no schema in %s", event, file)
		}
	}
}
