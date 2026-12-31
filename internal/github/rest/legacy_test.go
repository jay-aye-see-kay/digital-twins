package rest

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// legacyWorld has an account from before 2021, which keeps a legacy node ID
// as GitHub's oldest accounts do (card 086), an organisation from then, and
// a user from after.
func legacyWorld(t *testing.T) *twin.Image {
	t.Helper()
	w := story.New(time.Date(2008, time.January, 1, 0, 0, 0, 0, time.UTC))
	w.User("elder").Token("elder-token", "repo", "read:org")
	w.Org("oldorg", "elder")
	w.At(time.Date(2025, time.March, 1, 0, 0, 0, 0, time.UTC))
	w.User("young").Token("young-token", "repo", "read:org")
	return twintest.Of(t, w)
}

// GitHub's oldest accounts have legacy node IDs in REST (captured, org-users:
// mojombo's MDQ6VXNlcjE=), and the new form with X-Github-Next-Global-ID: 1
// (observed, docs/domain-pull-requests.md); a newer account has the new form
// either way.
func TestOldAccountsKeepLegacyNodeIDs(t *testing.T) {
	t.Parallel()
	f := newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), legacyWorld(t))
	for _, tc := range []struct {
		path, kind string
		next       ids.Kind
		legacy     bool
	}{
		{"/users/elder", "User", ids.User, true},
		{"/orgs/oldorg", "Organization", ids.Organization, true},
		{"/users/oldorg", "Organization", ids.Organization, true},
		{"/users/young", "User", ids.User, false},
	} {
		o := f.get("token:young-token", tc.path).object(t)
		n, _ := o["id"].(float64)
		id := int64(n)
		want := ids.Node(tc.next, id)
		if tc.legacy {
			want = ids.LegacyNode(tc.kind, id)
		}
		if got := o["node_id"]; got != want {
			t.Errorf("%s: node_id %v, want %s", tc.path, got, want)
		}
		next := f.get("token:young-token", tc.path, "X-Github-Next-Global-ID", "1").object(t)
		if got := next["node_id"]; got != ids.Node(tc.next, id) {
			t.Errorf("%s with X-Github-Next-Global-ID: node_id %v, want %s", tc.path, got, ids.Node(tc.next, id))
		}
	}
	// In a list too: GET /users and the organisation's members.
	for _, path := range []string{"/users", "/orgs/oldorg/members"} {
		found := false
		for _, u := range f.get("token:elder-token", path).list(t) {
			if u["login"] != "elder" {
				continue
			}
			found = true
			if n, _ := u["id"].(float64); u["node_id"] != ids.LegacyNode("User", int64(n)) {
				t.Errorf("%s: elder's node_id %v", path, u["node_id"])
			}
		}
		if !found {
			t.Errorf("%s: no elder", path)
		}
	}
}
