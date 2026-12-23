package ids_test

import (
	"regexp"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// TestWebhookGUID: a delivery's GUID has the shape of GitHub's example, the
// same for the same cause and place and different for different ones.
func TestWebhookGUID(t *testing.T) {
	t.Parallel()
	v1 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-1[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for seq := range int64(200) {
		for place := range 5 {
			u := ids.WebhookGUID(seq, place)
			if !v1.MatchString(u) || seen[u] || u != ids.WebhookGUID(seq, place) {
				t.Fatalf("%d, %d: %q", seq, place, u)
			}
			seen[u] = true
		}
	}
}

// TestInstallationNode is a published sample's (docs/webhooks.md, [S12]).
func TestInstallationNode(t *testing.T) {
	t.Parallel()
	if got, want := ids.InstallationNode(1), "MDIzOkludGVncmF0aW9uSW5zdGFsbGF0aW9uMQ=="; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
