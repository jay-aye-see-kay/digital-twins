package ids_test

import (
	"regexp"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
)

func TestUUID(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got := ids.UUID(at, 7, 0)
	// 019b76daa800 is 1767225600000, and the rest begins the SHA-256 of 7/0, but for
	// the version and the variant. A change of it changes the IDs of every saved log.
	if want := "019b76da-a800-49b6-954d-aa8a89aac1ab"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	seen := map[string]bool{got: true}
	for _, other := range []string{ids.UUID(at, 7, 1), ids.UUID(at, 8, 0), ids.UUID(at, 70, 0), ids.UUID(at.Add(time.Second), 7, 0)} {
		if seen[other] {
			t.Errorf("%s twice", other)
		}
		seen[other] = true
	}
	shape := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	for id := range seen {
		if !shape.MatchString(id) {
			t.Errorf("%s isn't a version 4 UUID", id)
		}
	}
}

// TestGraphQL: as the examples of the pages (users.md, organizations.md).
func TestGraphQL(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind       ids.Kind
		uuid, want string
	}{
		{ids.User, "e57fba0f-ab14-4cc0-bb5b-695774ffbfbe", "VXNlci0tLWU1N2ZiYTBmLWFiMTQtNGNjMC1iYjViLTY5NTc3NGZmYmZiZQ=="},
		{ids.Organization, "8a320093-2188-42cb-b9dd-71866ce62b08", "T3JnYW5pemF0aW9uLS0tOGEzMjAwOTMtMjE4OC00MmNiLWI5ZGQtNzE4NjZjZTYyYjA4"},
	} {
		if got := ids.GraphQL(c.kind, c.uuid); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.kind, c.uuid, got, c.want)
		}
	}
}
