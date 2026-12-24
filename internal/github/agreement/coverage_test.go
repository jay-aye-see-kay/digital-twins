package agreement

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// The coverage checks make "every entity in domain.md is compared" a test:
// every REST operation the twin serves, and every GraphQL field it serves on
// the types in gqlChecked, is compared by some entity or named, with the
// reason it isn't, in its domain's list (coverage_<domain>_test.go). Adding an
// operation or a field without teaching the agreement tests about it fails,
// and so does a reason for one that is compared, isn't served or has another
// reason (checkReasons).

// restUnmatched are served operations no entity compares, and why, by
// domain. A write (a row of the operations table with events) needs no line: a
// writes test sends it and reads back what it did, which everyWriteSent
// (main_test.go) checks.
var restUnmatched = slices.Concat(
	orgRESTUnmatched,
	issueRESTUnmatched,
	gitRESTUnmatched,
	pullRESTUnmatched,
	checkRESTUnmatched,
	packageRESTUnmatched,
)

// gqlUnmatched are served GraphQL fields no entity compares, and why, by
// domain.
var gqlUnmatched = slices.Concat(
	orgGQLUnmatched,
	issueGQLUnmatched,
	gitGQLUnmatched,
	pullGQLUnmatched,
	checkGQLUnmatched,
)

// gqlChecked are the types whose served fields must all be accounted for.
// Bot is left out: no REST route serves a bot account (backlog), so its
// fields have nothing to be compared with.
var gqlChecked = []string{
	"Query", "Organization", "User", "Repository", "PullRequest",
	"CheckRun", "CheckRunConnection", "CheckRunEdge", "CheckRunStateCount",
	"CheckSuite", "CheckSuiteConnection", "CheckSuiteEdge",
	"CheckAnnotation", "CheckAnnotationConnection", "CheckAnnotationEdge", "CheckAnnotationSpan", "CheckAnnotationPosition",
	"CheckStep", "CheckStepConnection", "CheckStepEdge",
	"Status", "StatusContext", "StatusContextStateCount", "StatusCheckRollup", "StatusCheckRollupContextConnection", "StatusCheckRollupContextEdge",
	"RepositoryRuleset", "RepositoryRule",
	"PullRequestParameters", "DismissalRestriction", "RequiredStatusChecksParameters", "StatusCheckConfiguration", "MergeQueueParameters", "UpdateParameters",
}

func checkedGraphQLField(coord string) bool {
	typ, _, _ := strings.Cut(coord, ".")
	return slices.Contains(gqlChecked, typ) || coord == "Commit.checkSuites" || coord == "Commit.statusCheckRollup" || coord == "Ref.branchProtectionRule" || coord == "Ref.rules"
}

func readList(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // G304: a fixed path to the twin's own list, from the callers below
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryServedOperationIsCompared(t *testing.T) {
	t.Parallel()
	compared := map[string]bool{}
	for _, e := range allEntities() {
		for _, op := range e.ops {
			compared[op] = true
		}
	}
	served := map[string]bool{}
	table := optable.Must()
	for _, op := range table.REST() {
		served[op] = true
		if len(table[op].Events) > 0 {
			if declared(restUnmatched, op) {
				t.Errorf("%s is a write, which needs no restUnmatched line (everyWriteSent checks a writes test sends it)", op)
			}
			continue
		}
		if !compared[op] && !declared(restUnmatched, op) {
			t.Errorf("REST operation %s is served but no entity compares it: add one (docs/api-agreement.md)", op)
		}
	}
	for op := range compared {
		if !served[op] {
			t.Errorf("an entity compares %s, which the operations table doesn't have", op)
		}
	}
	checkReasons(t, restUnmatched, compared, served)
}

// checkReasons fails on a stale reason: for what an entity compares, for what
// the twin doesn't serve, or a second one for the same name.
func checkReasons(t *testing.T, list []reasoned, compared, served map[string]bool) {
	t.Helper()
	seen := map[string]bool{}
	for _, r := range list {
		if compared[r.name] {
			t.Errorf("%s is compared, so it is no longer unmatched", r.name)
		}
		if !served[r.name] {
			t.Errorf("%s has a reason it isn't compared, but isn't served", r.name)
		}
		if seen[r.name] {
			t.Errorf("%s has two reasons it isn't compared: keep one", r.name)
		}
		seen[r.name] = true
	}
}

func declared(list []reasoned, name string) bool {
	for _, r := range list {
		if r.name == name {
			return true
		}
	}
	return false
}

func TestEveryServedGraphQLFieldIsCompared(t *testing.T) {
	t.Parallel()
	compared := map[string]bool{}
	for _, e := range allEntities() {
		for _, root := range gqlRoots(e.columns) {
			compared[e.nodeType+"."+root] = true
		}
		for _, c := range e.gqlCovers {
			compared[c] = true
		}
	}
	served := map[string]bool{}
	for _, coord := range readList(t, "../graphql/fields.txt") {
		served[coord] = true
		if !checkedGraphQLField(coord) {
			continue
		}
		if !compared[coord] && !declared(gqlUnmatched, coord) {
			t.Errorf("GraphQL field %s is served but no entity compares it: add a column or an entity (docs/api-agreement.md)", coord)
		}
	}
	for coord := range compared {
		if checkedGraphQLField(coord) && !served[coord] {
			t.Errorf("an entity compares %s, which fields.txt doesn't serve", coord)
		}
	}
	checkReasons(t, gqlUnmatched, compared, served)
}
