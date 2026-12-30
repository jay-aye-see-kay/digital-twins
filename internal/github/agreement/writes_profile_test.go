package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestProfileWritesReadBackAcrossAPIs (card 080): each profile write, made
// through REST (and changeUserStatus through GraphQL), reads back the same
// through both APIs, as the user, viewer, public key and social account
// entities compare it. Alice writes with a token that also has the key
// scopes.
func TestProfileWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	en.appendEvents(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-profile", Login: "alice", Scopes: []string{"admin:public_key", "admin:ssh_signing_key", "user"}}))
	alice := world.Viewer{Kind: "alice with the key scopes", Login: "alice", Token: "alice-profile"}
	cl := en.client(t, "", 100)
	who := []string{"alice", "bob", "erin", "owen"}
	send := func(step, method, path, body string, status int) map[string]any {
		t.Helper()
		r := cl.send(method, path, alice.Token, "", body)
		if r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		o, _ := r.body.(map[string]any)
		return o
	}
	profile := func() {
		t.Helper()
		entityAgrees(t, en, entityNamed(t, "user"), "alice", who...)
		entityAgrees(t, en, entityNamed(t, "viewer"), "", "alice")
	}

	send("updating the profile", http.MethodPatch, "/user", `{"name":"Alice A.","bio":"Writes the twin.","blog":"","twitter_username":null,"hireable":false}`, http.StatusOK)
	profile()
	send("making the primary address private", http.MethodPatch, "/user/email/visibility", `{"visibility":"private"}`, http.StatusOK)
	profile()

	keys := entityNamed(t, "user public keys")
	key := send("adding a key", http.MethodPost, "/user/keys", `{"title":"Twin","key":"`+zedKey+`"}`, http.StatusCreated)
	entityAgrees(t, en, keys, "alice", who...)
	signing := send("adding a signing key", http.MethodPost, "/user/ssh_signing_keys", `{"title":"Twin signing","key":"`+zedKey+`"}`, http.StatusCreated)
	send("deleting the signing key", http.MethodDelete, fmt.Sprintf("/user/ssh_signing_keys/%v", signing["id"]), "", http.StatusNoContent)
	send("deleting the key", http.MethodDelete, fmt.Sprintf("/user/keys/%v", key["id"]), "", http.StatusNoContent)
	entityAgrees(t, en, keys, "alice", who...)

	social, mine := entityNamed(t, "user social accounts"), entityNamed(t, "viewer's social accounts")
	send("linking an account", http.MethodPost, "/user/social_accounts", `{"account_urls":["https://bsky.app/profile/alice.test"]}`, http.StatusCreated)
	entityAgrees(t, en, social, "alice", who...)
	entityAgrees(t, en, mine, "", "alice")
	send("unlinking two", http.MethodDelete, "/user/social_accounts", `{"account_urls":["https://x.com/alice_author","https://bsky.app/profile/alice.test"]}`, http.StatusNoContent)
	entityAgrees(t, en, social, "alice", who...)
	entityAgrees(t, en, mine, "", "alice")

	// A status is GraphQL's alone; setting it changes nothing the entities
	// compare.
	if g := cl.graphql(alice, `mutation { changeUserStatus(input: {emoji: ":books:", message: "Reading"}) { status { message } } }`); len(g.errors) > 0 {
		t.Fatalf("changeUserStatus: %s", g.raw)
	}
	profile()
}
