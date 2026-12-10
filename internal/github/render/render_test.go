package render_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/render"
)

func TestText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		body, text string
		ok         bool
	}{
		{"", "", true},
		{"Edited body.", "Edited body.", true},
		// Captured: issues-graphql 11.
		{"Opened by a collaborator.\n\nMentions @ghtwin-admin.", "Opened by a collaborator.\nMentions @ghtwin-admin.", true},
		{"One.\n\nTwo.\n\nThree.", "One.\nTwo.\nThree.", true},
		// Not certain: a soft line break, three newlines, Markdown, an
		// address, a lone @.
		{"One.\nTwo.", "", false},
		{"One.\n\n\nTwo.", "", false},
		{"**bold**", "", false},
		{"mail me@example.com", "", false},
		{"at @ home", "", false},
		{"trailing\n\n", "", false},
	} {
		got, ok := render.Text(c.body)
		if got != c.text || ok != c.ok {
			t.Errorf("Text(%q) = %q, %v; want %q, %v", c.body, got, ok, c.text, c.ok)
		}
	}
	if render.Plain("Hi @bob") {
		t.Error("Plain accepts a mention")
	}
}
