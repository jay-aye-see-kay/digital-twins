package prproj

import (
	"fmt"
	"testing"
)

// TestClosingRefs pins the keyword rules apply_closing.go states (believed:
// GitHub's "Linking a pull request to an issue", no capture yet).
func TestClosingRefs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ body, want string }{
		{"Fixes #12", "[{ 12}]"},
		{"closes: #3 and RESOLVED #4", "[{ 3} { 4}]"},
		{"Close #1, #2", "[{ 1}]"},
		{"fix acme/ops#4", "[{acme/ops 4}]"},
		{"Resolves https://github.com/Acme/Web/issues/9", "[{acme/web 9}]"},
		{"Fixes https://github.com/acme/web/pull/9", "[]"},
		{"prefixes #5, unfixed #6", "[]"},
		{"Fixes #12abc or fixes #13/x", "[]"},
		{"Fixes `#5` and\n```\nfixes #6\n```\nfixes #7.", "[{ 7}]"},
		{"Fixes #8\nfixes #8", "[{ 8}]"},
		{"Fixes#9", "[]"},
	} {
		got := fmt.Sprint(closingRefs(c.body))
		if got == "[]" && c.want == "[]" {
			continue
		}
		if got != c.want {
			t.Errorf("closingRefs(%q) = %s, want %s", c.body, got, c.want)
		}
	}
}
