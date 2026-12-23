package scope

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

const root = "../.."

func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel)) //nolint:gosec // G304: repository files
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func load(t *testing.T) ([]Op, []Field) {
	t.Helper()
	ops, err := LoadOperations(root)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := LoadFields(root)
	if err != nil {
		t.Fatal(err)
	}
	return ops, fields
}

// TestListsAreFresh fails when docs/scope/ isn't what the rules and the specs
// say now: run mise run gen.
func TestListsAreFresh(t *testing.T) {
	t.Parallel()
	ops, fields := load(t)
	if read(t, "docs/scope/rest.txt") != RenderOperations(ops) {
		t.Error("docs/scope/rest.txt is stale: run mise run gen")
	}
	if read(t, "docs/scope/graphql.txt") != RenderFields(fields) {
		t.Error("docs/scope/graphql.txt is stale: run mise run gen")
	}
}

// TestEveryOperationIsClassified checks the invariants the doc relies on: a
// milestone, status and profile for each, a reason for what isn't in, and
// every implemented operation in scope.
func TestEveryOperationIsClassified(t *testing.T) {
	t.Parallel()
	ops, _ := load(t)
	if len(ops) < 1000 {
		t.Fatalf("%d operations, want all of GitHub's", len(ops))
	}
	implemented := map[string]bool{}
	for _, id := range optable.Must().REST() {
		implemented[id] = true
	}
	for _, o := range ops {
		switch o.Viewers {
		case ViewRead, ViewWrite, ViewSelf, ViewApp:
		default:
			t.Errorf("%s: viewer profile %q", o.ID, o.Viewers)
		}
		if o.Status != In && o.Reason == "" {
			t.Errorf("%s is %s with no reason", o.ID, o.Status)
		}
		if o.Milestone == 0 && o.Status != Later {
			t.Errorf("%s is in no milestone but %s", o.ID, o.Status)
		}
		if implemented[o.ID] {
			delete(implemented, o.ID)
			if o.Status != In && !o.Deprecated {
				t.Errorf("%s is implemented but %s: %s", o.ID, o.Status, o.Reason)
			}
		}
	}
	for id := range implemented {
		t.Errorf("the operations table lists %s, which GitHub's description doesn't", id)
	}
}

func TestViewerProfilesFollowTheRulesOfThumb(t *testing.T) {
	t.Parallel()
	ops, _ := load(t)
	want := map[string]string{
		"orgs/get": ViewRead, "orgs/update": ViewWrite, "users/get-authenticated": ViewSelf, "users/get-by-id": ViewRead,
		"apps/get-authenticated": ViewApp, "apps/list-repos-accessible-to-installation": ViewApp, "apps/get-org-installation": ViewApp,
		"repos/delete": ViewWrite, "activity/star-repo-for-authenticated-user": ViewSelf,
	}
	for _, o := range ops {
		if w, ok := want[o.ID]; ok {
			if o.Viewers != w {
				t.Errorf("%s: profile %s, want %s", o.ID, o.Viewers, w)
			}
			delete(want, o.ID)
		}
	}
	for id := range want {
		t.Errorf("no operation %s", id)
	}
}

func TestMatcherPrefersTheMostSpecificTemplate(t *testing.T) {
	t.Parallel()
	ops, _ := load(t)
	m := NewMatcher(ops)
	for _, c := range []struct{ method, path, id string }{
		{"GET", "/user/repos?per_page=1", "repos/list-for-authenticated-user"},
		{"GET", "/user/123", "users/get-by-id"},
		{"GET", "/user", "users/get-authenticated"},
		{"GET", "/repos/o/r/contents/a/b/c.txt", "repos/get-content"},
		{"GET", "/repos/o/r/git/ref/heads/feature/x", "git/get-ref"},
		{"GET", "/repos/o/r/compare/main...topic", "repos/compare-commits"},
		{"PUT", "/repos/o/r/pulls/3/merge", "pulls/merge"},
		{"GET", "/orgs/o/members/u", "orgs/check-membership-for-user"},
	} {
		got, ok := m.Match(c.method, c.path)
		if !ok || got.ID != c.id {
			t.Errorf("%s %s = %q (%v), want %s", c.method, c.path, got.ID, ok, c.id)
		}
	}
	if _, ok := m.Match("GET", "/no/such/route"); ok {
		t.Error("an unknown route matched")
	}
	// Every operation matches its own template filled in.
	fill := regexp.MustCompile(`\{[^}]+\}`)
	for _, o := range ops {
		got, ok := m.Match(o.Method, fill.ReplaceAllString(o.Path, "x"))
		if !ok {
			t.Errorf("%s: %s %s matches nothing", o.ID, o.Method, o.Path)
			continue
		}
		if got.Method != o.Method {
			t.Errorf("%s matched %s", o.ID, got.ID)
		}
	}
}

func TestGraphQLScopeIsCountedPerMilestone(t *testing.T) {
	t.Parallel()
	_, fields := load(t)
	byCoord := map[string]Field{}
	for _, f := range fields {
		byCoord[f.Coord] = f
	}
	for coord, want := range map[string]struct {
		milestone int
		status    Status
	}{
		"Organization.login":          {1, In},
		"Repository.issues":           {2, In}, // a milestone 1 type's field returning milestone 2's Issue
		"Repository.object":           {3, In},
		"Repository.pullRequest":      {4, In},
		"Mutation.createIssue":        {2, In},
		"Mutation.mergePullRequest":   {4, In},
		"Mutation.enqueuePullRequest": {6, Later},
		"Repository.packages":         {8, Later}, // returns milestone 8's Package, which is later
		"Query.viewer":                {1, In},
		"Query.search":                {2, In},
	} {
		got, ok := byCoord[coord]
		if !ok || got.Milestone != want.milestone || got.Status != want.status {
			t.Errorf("%s = %+v (%v), want milestone %d %s", coord, got, ok, want.milestone, want.status)
		}
	}
	if f := byCoord["Organization.enterpriseOwners"]; f.Status != Out {
		t.Errorf("Organization.enterpriseOwners = %+v, want out: it returns an Enterprise Cloud type", f)
	}
	if f := byCoord["Repository.discussions"]; f.Status != Later {
		t.Errorf("Repository.discussions = %+v, want later: no milestone models Discussion", f)
	}
}

func TestRuleErrors(t *testing.T) {
	t.Parallel()
	past := strconv.Itoa(Milestones + 1)
	for name, text := range map[string]string{
		"a reason is needed": "1 out orgs/orgs\n",
		"a milestone exists": past + " in orgs/orgs\n",
		"a status is known":  "1 maybe orgs/orgs | x\n",
		"too few fields":     "1 in\n",
		"an unknown option":  "1 in orgs/orgs speed=fast\n",
	} {
		if _, err := parseRules(text); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
	for name, text := range map[string]string{
		"a kind is known":    "thing 1 in X\n",
		"a reason is needed": "type 1 later X\n",
		"a milestone exists": "type " + past + " in X\n",
	} {
		if _, err := parseGraphQLRules(text); err == nil {
			t.Errorf("graphql, %s: parsed", name)
		}
	}
}

// TestDocCountsMatch fails when the counts table in docs/milestones-scope.md
// isn't what the rules produce.
func TestDocCountsMatch(t *testing.T) {
	t.Parallel()
	ops, fields := load(t)
	rest := OperationCounts(ops)
	read, muts := FieldCounts(fields)
	doc := read2(t)
	seen := 0
	for line := range strings.SplitSeq(doc, "\n") {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cells) != 10 {
			continue
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		m := -1
		if cells[0] == "In no milestone yet" {
			m = 0
		} else if n, err := strconv.Atoi(strings.Fields(cells[0] + " x")[0]); err == nil {
			m = n
		}
		if m < 0 || m > Milestones {
			continue
		}
		got := make([]int, 0, len(cells)-1)
		for _, c := range cells[1:] {
			n, err := strconv.Atoi(c)
			if err != nil {
				t.Fatalf("row %q: cell %q", line, c)
			}
			got = append(got, n)
		}
		if m >= len(rest) {
			t.Fatalf("milestone %d", m)
		}
		want := []int{rest[m].In, rest[m].Out, rest[m].Later, read[m].In, read[m].Out, read[m].Later, muts[m].In, muts[m].Out, muts[m].Later}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("milestone %d: doc column %d says %d, the rules say %d", m, i+1, got[i], want[i])
			}
		}
		seen++
	}
	if seen != Milestones+1 {
		t.Errorf("found %d rows in the counts table, want %d", seen, Milestones+1)
	}
}

func read2(t *testing.T) string { t.Helper(); return read(t, "docs/milestones-scope.md") }
