package prdomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// The table of docs/domain-branch-protection.md#the-rule, then the corners
// Ruby 2.6's File.fnmatch with FNM_PATHNAME answers the same way.
func TestMatchesBranch(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		patterns, yes, no []string
	}{
		{[]string{"main"}, []string{"main"}, []string{"Main", "mai", "main2", ""}},
		{[]string{"*"}, []string{"main"}, []string{"release/1.0", ".hidden"}},
		{[]string{"*/*"}, []string{"release/1.0"}, []string{"a/b/c", "a/.b"}},
		{[]string{"release/*", "release/**"}, []string{"release/1.0"}, []string{"release/1.0/hotfix", "release", "Release/1.0"}},
		{[]string{"release/**/*"}, []string{"release/1.0", "release/1.0/hotfix"}, []string{"release"}},
		{[]string{"**/*"}, []string{"main", "a/b/c"}, []string{".a/b"}},
		{[]string{"**"}, []string{"main"}, []string{"a/b"}},
		{[]string{"qa**/**/*"}, []string{"qa-1/a/b"}, []string{"qa"}},
		{[]string{"ma?n", "[mn]ain", "[m-n]ain", `ma\in`}, []string{"main"}, []string{"ma/n"}},
		{[]string{"[^m]ain", "[!m]ain", "{main,dev}", "mai[n"}, nil, []string{"main"}},

		{[]string{"{main,dev}"}, []string{"{main,dev}"}, []string{"dev"}},
		{[]string{"[!m]ain", "[^a-m]ain"}, []string{"rain"}, []string{"/ain"}},
		{[]string{"a*c*e"}, []string{"abcde", "ace", "accee"}, []string{"abcd"}},
		{[]string{"**/fix"}, []string{"fix", "a/fix", "a/b/fix"}, []string{"a/fix/b", "a/.b/fix"}},
		{[]string{`\*`}, []string{"*"}, []string{"main"}},
		{[]string{"?"}, []string{"é"}, []string{"ab", "/", "."}},
		{[]string{"v[0-9].[0-9]"}, []string{"v1.0"}, []string{"v1.x", "v10.0"}},
	} {
		for _, p := range c.patterns {
			for _, b := range c.yes {
				if !prdomain.MatchesBranch(p, b) {
					t.Errorf("%q doesn't match %q", p, b)
				}
			}
			for _, b := range c.no {
				if prdomain.MatchesBranch(p, b) {
					t.Errorf("%q matches %q", p, b)
				}
			}
		}
	}
}

// The exact name wins wherever it is; among wildcards, the first made.
func TestEffectivePattern(t *testing.T) {
	t.Parallel()
	patterns := []string{"release/*", "**/*", "release/1.0", "main", "release/1*"}
	for branch, want := range map[string]int{
		"release/1.0": 2, "release/1.1": 0, "release/1.0/fix": 1, "main": 3, "dev": 1, ".x": -1,
	} {
		if got := prdomain.EffectivePattern(patterns, branch); got != want {
			t.Errorf("%s: got %d, want %d", branch, got, want)
		}
	}
}
