package emoji_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/emoji"
)

func TestUnicode(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{":books:", "📚", true}, // captured: org-writes-graphql 036
		{":+1:", "👍", true},
		{":thumbsup:", "👍", true},
		{":octocat:", "", false}, // GitHub's own image, not Unicode
		{"books", "", false},
		{"::", "", false},
		{":books", "", false},
		{"📚", "", false},
	} {
		got, ok := emoji.Unicode(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Unicode(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
