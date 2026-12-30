package prdb

import (
	"slices"
	"testing"
)

// TestMentionedLogins: what counts as a mention (believed: the captures only
// name another user, in a body and a comment): an @ and a login, not inside a
// word, an address or a code span, once each.
func TestMentionedLogins(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"Mentions @ghtwin-admin.":           {"ghtwin-admin"},
		"cc @bob, @alice and @bob again":    {"bob", "alice"},
		"@first thing and (@second)":        {"first", "second"},
		"mail me at bob@example.com":        nil,
		"a `@code` span":                    nil,
		"user@host and @@double":            nil,
		"a trailing dash @bob- is not part": {"bob"},
		"":                                  nil,
		"@":                                 nil,
		"email:@bob":                        {"bob"},
	} {
		if got := mentionedLogins(text); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}
