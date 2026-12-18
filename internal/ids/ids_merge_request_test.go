package ids_test

import (
	"regexp"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// TestMergeRequestUUID: an asynchronous merge request's UUID is a version 4
// UUID, the same for the same sequence and different for different ones.
func TestMergeRequestUUID(t *testing.T) {
	t.Parallel()
	v4 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]int64{}
	for seq := range int64(1000) {
		u := ids.MergeRequestUUID(seq)
		if !v4.MatchString(u) {
			t.Fatalf("seq %d: %q isn't a version 4 UUID", seq, u)
		}
		if u != ids.MergeRequestUUID(seq) {
			t.Fatalf("seq %d: not deterministic", seq)
		}
		if other, ok := seen[u]; ok {
			t.Fatalf("seqs %d and %d share %s", other, seq, u)
		}
		seen[u] = seq
	}
}
