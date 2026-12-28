package domains_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
)

// emptyIsAbsent are the payload fields whose empty value is lost when an event
// is saved, as omitempty leaves it out. Each may only be asked for its length
// or ranged over, never compared with nil: a field where empty and absent
// differ (a token narrowed to nothing) is omitzero instead.
func emptyIsAbsent() []string {
	return []string{
		"blob.Ref.Data",
		"orgdomain.AppInstallationChanged.Repos",
		"orgdomain.AppInstalled.Repos",
		"orgdomain.AppRegistered.Events",
		"orgdomain.MemberInvited.Teams",
		"orgdomain.TeamCreated.Maintainers",
		"orgdomain.TeamCreated.Repos",
		"orgdomain.TeamReviewAssignmentChanged.Excluded",
		"pkgdomain.ContainerManifestPushed.Layers",
		"pkgdomain.NPMVersionPublished.Manifest",
		"pkgdomain.NPMVersionPublished.Tags",
		"prdomain.ActorList.Apps",
		"prdomain.ActorList.Teams",
		"prdomain.ActorList.Users",
		"prdomain.BranchCommitted.Additions",
		"prdomain.BranchCommitted.Deletions",
		"prdomain.CheckOutput.Annotations",
		"prdomain.CheckOutput.Images",
		"prdomain.CheckRunCreated.Actions",
		"prdomain.CheckRunUpdated.Actions",
		"prdomain.CheckRunUpdated.Artifacts",
		"prdomain.CheckRunUpdated.Steps",
		"prdomain.CheckSuitePreferencesSet.AutoTriggerChecks",
		"prdomain.ChecksRule.Required",
		"prdomain.CommitCreated.Parents",
		"prdomain.CommitsPushed.Objects",
		"prdomain.DeploymentCreated.Payload",
		"prdomain.EnvironmentConfigured.Reviewers",
		"prdomain.IssueOpened.Assignees",
		"prdomain.IssueOpened.Labels",
		"prdomain.JobArtifact.Files",
		"prdomain.JobOutcome.Artifacts",
		"prdomain.JobOutcome.Outputs",
		"prdomain.JobOutcome.Steps",
		"prdomain.PlannedJob.Labels",
		"prdomain.PlannedJob.Matrix",
		"prdomain.PlannedJob.MatrixLabels",
		"prdomain.PlannedJob.Needs",
		"prdomain.PushedCommit.Files",
		"prdomain.RefCreated.Objects",
		"prdomain.RefUpdated.Objects",
		"prdomain.RepositoryDispatched.ClientPayload",
		"prdomain.ReviewStarted.Comments",
		"prdomain.ReviewSubmitted.Comments",
		"prdomain.Ruleset.Bypass",
		"prdomain.Ruleset.Exclude",
		"prdomain.RulesetChecks.Required",
		"prdomain.RulesetRules.Unmodelled",
		"prdomain.WorkflowDispatched.Inputs",
		"runners.Rule[github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain.JobOutcome].Labels",
	}
}

// TestPayloadsKeepEmptyValues: every field of every event payload that can be
// absent (nil) keeps an empty value apart from that when the event is saved
// and loaded, or is listed as one where they mean the same.
func TestPayloadsKeepEmptyValues(t *testing.T) {
	t.Parallel()
	seen, lost := map[reflect.Type]bool{}, map[string]bool{}
	for _, d := range domains.All() {
		for _, p := range d.Payloads() {
			findLost(t, reflect.TypeOf(p), seen, lost)
		}
	}
	got, want := slices.Sorted(maps.Keys(lost)), slices.Sorted(slices.Values(emptyIsAbsent()))
	if !slices.Equal(got, want) {
		t.Errorf("saving loses the empty value of\n%s\nwant only\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// findLost adds the nilable fields of typ, and of the types of the twin's it
// holds, whose empty value doesn't survive JSON.
func findLost(t *testing.T, typ reflect.Type, seen map[reflect.Type]bool, lost map[string]bool) {
	t.Helper()
	switch typ.Kind() { //nolint:exhaustive // the rest hold no other type
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Array:
		findLost(t, typ.Elem(), seen, lost)
		return
	case reflect.Struct:
	default:
		return
	}
	if seen[typ] || !strings.Contains(typ.PkgPath(), "digital-twins") {
		return
	}
	seen[typ] = true
	for i := range typ.NumField() {
		field := typ.Field(i)
		findLost(t, field.Type, seen, lost)
		var empty reflect.Value
		switch field.Type.Kind() { //nolint:exhaustive // the rest can't be nil, so zero is absent
		case reflect.Pointer:
			empty = reflect.New(field.Type.Elem())
		case reflect.Slice:
			empty = reflect.MakeSlice(field.Type, 0, 0)
		case reflect.Map:
			empty = reflect.MakeMap(field.Type)
		default:
			continue
		}
		was, is := reflect.New(typ), reflect.New(typ)
		was.Elem().Field(i).Set(empty)
		saved, err := json.Marshal(was.Interface())
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if err := json.Unmarshal(saved, is.Interface()); err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if is.Elem().Field(i).IsNil() {
			lost[typ.String()+"."+field.Name] = true
		}
	}
}
