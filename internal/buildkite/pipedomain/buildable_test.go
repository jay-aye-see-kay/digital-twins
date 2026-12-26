package pipedomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
)

// TestMatchBranch has each of the page's examples
// (https://buildkite.com/docs/pipelines/configure/workflows/branch-configuration#branch-pattern-examples).
func TestMatchBranch(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		filter, branch string
		want           bool
	}{
		{"main", "main", true},
		{"main", "main2", false},
		{"!production", "dev", true},
		{"!production", "production", false},
		{"main features/*", "main", true},
		{"main features/*", "features/a/b", true},
		{"main features/*", "feature/a", false},
		{"*-test", "rails-update-test", true},
		{"*-test", "test", false},
		{"stages/* !stages/production", "stages/demo", true},
		{"stages/* !stages/production", "stages/production", false},
		{"stages/* !stages/production", "demo", false},
		{"v*.0", "v1.0", true},
		{"v*.0", "v1.1", false},
		{"v* !v1.*", "v2.3", true},
		{"v* !v1.*", "v1.1", false},

		{"*", "a", true},
		{"", "a", true}, // "all branches (* or blank)"
		{"  ", "a", true},
		{"a*b*c", "a-b-b-c", true},
		{"a*b*c", "a-c", false},
		{"ab*ba", "aba", false}, // nothing is matched twice
		{"a?", "ab", false},
		{"Main", "main", false},
	} {
		if got := pipedomain.MatchBranch(&c.filter, c.branch); got != c.want {
			t.Errorf("%q for %q: %t", c.filter, c.branch, got)
		}
	}
	if !pipedomain.MatchBranch(nil, "a") {
		t.Error("no filter refuses a")
	}
}
