package graphql

import (
	"fmt"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// GitHub's oldest accounts have legacy node IDs in GraphQL as in REST
// (observed, docs/domain-pull-requests.md; card 086), and node(id:) finds an
// account by either form (believed).
func TestOldAccountsKeepLegacyNodeIDs(t *testing.T) {
	t.Parallel()
	w := story.New(time.Date(2008, time.January, 1, 0, 0, 0, 0, time.UTC))
	w.User("elder").Token("elder-token", "repo", "read:org")
	w.Org("oldorg", "elder")
	w.At(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC))
	w.User("young").Token("young-token", "repo", "read:org")
	seed := twintest.Of(t, w)
	f := newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
	for _, tc := range []struct {
		root, login, typeName string
		next                  ids.Kind
		legacy                bool
	}{
		{"user", "elder", "User", ids.User, true},
		{"organization", "oldorg", "Organization", ids.Organization, true},
		{"user", "young", "User", ids.User, false},
	} {
		r := f.ask("token:young-token", fmt.Sprintf(`{ a: %s(login: %q) { id databaseId } }`, tc.root, tc.login))
		a, _ := r.Data.(map[string]any)["a"].(map[string]any)
		n, _ := a["databaseId"].(float64)
		db := int64(n)
		want := ids.Node(tc.next, db)
		if tc.legacy {
			want = ids.LegacyNode(tc.typeName, db)
		}
		if a["id"] != want {
			t.Errorf("%s: id %v, want %s", tc.login, a["id"], want)
		}
		for _, id := range []string{ids.LegacyNode(tc.typeName, db), ids.Node(tc.next, db)} {
			f.ask("token:young-token", fmt.Sprintf(`{ node(id: %q) { id ... on Actor { login } } }`, id)).
				want(t, fmt.Sprintf(`{"node":{"id":%q,"login":%q}}`, want, tc.login))
		}
	}
}
