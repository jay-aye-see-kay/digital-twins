package agreement

import (
	"bufio"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
)

// The coverage checks make "every entity in domain.md is compared" a test:
// every REST operation and every GraphQL field the twin serves is compared by
// some entity or named, with the reason it isn't, in its domain's list
// (coverage_<domain>_test.go, coverage_fields_test.go); or the field's type is, in
// gqlLeftOut (coverage_types_test.go). Adding an
// operation or a field without teaching the agreement tests about it fails,
// and so does a reason for one that is compared, isn't served or has another
// reason (checkReasons). What an entity says it compares it must ask for: asked
// (selects.go) holds each to that as the base world is compared.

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
	environmentRESTUnmatched,
	releaseRESTUnmatched,
)

// gqlUnmatched are served GraphQL fields no entity compares, and why, by
// domain.
var gqlUnmatched = slices.Concat(
	orgGQLUnmatched,
	issueGQLUnmatched,
	gitGQLUnmatched,
	pullGQLUnmatched,
	checkGQLUnmatched,
	deploymentGQLUnmatched,
	releaseGQLUnmatched,
	environmentGQLUnmatched,
	commentGQLUnmatched,
	gitObjectGQLUnmatched,
	otherGQLUnmatched,
)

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
			if declared(t, restUnmatched, op) {
				t.Errorf("%s is a write, which needs no restUnmatched line (everyWriteSent checks a writes test sends it)", op)
			}
			continue
		}
		if !compared[op] && !declared(t, restUnmatched, op) {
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
// the twin doesn't serve, or a second one for the same name. One whose name is a glob
// is for all it matches that is served and not compared, and needs one.
func checkReasons(t *testing.T, list []reasoned, compared, served map[string]bool) {
	t.Helper()
	seen := map[string]bool{}
	for _, r := range list {
		if strings.Contains(r.name, "*") {
			used := false
			for name := range served {
				used = used || !compared[name] && matches(t, r.name, name)
			}
			if !used {
				t.Errorf("%s has a reason it isn't compared, and matches nothing served that isn't", r.name)
			}
			continue
		}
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

func declared(t *testing.T, list []reasoned, name string) bool {
	t.Helper()
	for _, r := range list {
		if matches(t, r.name, name) {
			return true
		}
	}
	return false
}

func TestEveryServedGraphQLFieldIsCompared(t *testing.T) {
	t.Parallel()
	compared := map[string]bool{}
	for _, e := range allEntities() {
		for _, c := range e.gqlCovers {
			compared[c] = true
		}
		of := selection(e.columns, false)
		if of == "" {
			continue // its rows are made by hand, of what it says it covers
		}
		fields, err := selects(e.nodeType, of)
		if err != nil {
			t.Fatalf("%s: %v", e.name, err)
		}
		maps.Copy(compared, fields)
	}
	served, used := map[string]bool{}, map[int]bool{}
	for _, coord := range readList(t, "../graphql/fields.txt") {
		served[coord] = true
		if compared[coord] || declared(t, gqlUnmatched, coord) {
			continue
		}
		typ, _, _ := strings.Cut(coord, ".")
		if i := leftOut(t, typ); i >= 0 {
			used[i] = true
			continue
		}
		t.Errorf("GraphQL field %s is served but no entity compares it: add a column or an entity, or the reason it can't be (docs/api-agreement.md)", coord)
	}
	for i, r := range gqlLeftOut {
		if !used[i] {
			t.Errorf("%s is left out, and has no field that needs it", r.name)
		}
	}
	for coord := range compared {
		if !served[coord] {
			t.Errorf("an entity compares %s, which fields.txt doesn't serve", coord)
		}
	}
	checkReasons(t, gqlUnmatched, compared, served)
}
