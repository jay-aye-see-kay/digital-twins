package graphql

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 068's fields (docs/graphql-organisation.md). The base world's follows
// are in internal/world's tellSocial: bob, erin and frank follow alice, who
// follows bob and owen; dana follows acme.

func TestFollowConnections(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("erin", `{ user(login: "alice") { followers(first: 10) { totalCount nodes { login } }
		following(first: 10) { totalCount nodes { login } } } }`).
		want(t, `{"user":{"followers":{"totalCount":3,"nodes":[{"login":"bob"},{"login":"erin"},{"login":"frank"}]},`+
			`"following":{"totalCount":2,"nodes":[{"login":"bob"},{"login":"owen"}]}}}`)
	// Pages by cursor.
	r := f.ask("erin", `{ user(login: "alice") { followers(first: 1) { pageInfo { endCursor hasNextPage } } } }`)
	cursor := r.str(t, "user", "followers", "pageInfo", "endCursor")
	f.ask("erin", `{ user(login: "alice") { followers(first: 1, after: "`+cursor+`") { nodes { login } pageInfo { hasNextPage } } } }`).
		want(t, `{"user":{"followers":{"nodes":[{"login":"erin"}],"pageInfo":{"hasNextPage":true}}}}`)
	// dana follows an organisation, which isn't a user she follows.
	f.ask("erin", `{ user(login: "dana") { following(first: 10) { totalCount } } }`).want(t, `{"user":{"following":{"totalCount":0}}}`)
}

func TestFollowFlags(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ user(login: "alice") { isFollowingViewer viewerIsFollowing viewerCanFollow } organization(login: "acme") { viewerIsFollowing } }`
	f.ask("bob", q).want(t, `{"user":{"isFollowingViewer":true,"viewerIsFollowing":true,"viewerCanFollow":true},"organization":{"viewerIsFollowing":false}}`)
	f.ask("owen", q).want(t, `{"user":{"isFollowingViewer":true,"viewerIsFollowing":false,"viewerCanFollow":true},"organization":{"viewerIsFollowing":false}}`)
	f.ask("dana", q).want(t, `{"user":{"isFollowingViewer":false,"viewerIsFollowing":false,"viewerCanFollow":true},"organization":{"viewerIsFollowing":true}}`)
	f.ask("alice", `{ viewer { viewerCanFollow viewerIsFollowing isFollowingViewer } }`).
		want(t, `{"viewer":{"viewerCanFollow":false,"viewerIsFollowing":false,"isFollowingViewer":false}}`)
	f.ask(world.AppBot, `{ user(login: "alice") { isFollowingViewer viewerIsFollowing viewerCanFollow } }`).
		want(t, `{"user":{"isFollowingViewer":false,"viewerIsFollowing":false,"viewerCanFollow":false}}`)
}

// TestBlockedViewerCannotFollow: a user who blocked the viewer can't be
// followed by them, and the block ended the viewer's follow (card 078).
func TestBlockedViewerCannotFollow(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("alice", orgdomain.UserBlocked{Blocker: "alice", User: "bob"}))
	const q = `{ user(login: "alice") { viewerIsFollowing viewerCanFollow } }`
	f.ask("bob", q).want(t, `{"user":{"viewerIsFollowing":false,"viewerCanFollow":false}}`)
	f.ask("erin", q).want(t, `{"user":{"viewerIsFollowing":true,"viewerCanFollow":true}}`)
}

func TestPublicKeys(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ user(login: "alice") { publicKeys(first: 10) { totalCount nodes { id key fingerprint isReadOnly createdAt updatedAt accessedAt } } } }`
	const key = `ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAWuPHGIA9JKBsTH+5IGN/bioNxQJiQVFBhVYFizsGqL`
	const sha = `SHA256:v4z7hgdqBSVfCKxGjUFZPhzID67cAGnFGLnJ8Wfq0qY` // ssh-keygen -lf -E sha256
	// To anyone but alice, the owner-only fields are null.
	r := f.ask("erin", q)
	id := r.str(t, "user", "publicKeys", "nodes", "0", "id")
	if !strings.HasPrefix(id, "PK_") {
		t.Errorf("a key's node ID: %q", id)
	}
	r.want(t, `{"user":{"publicKeys":{"totalCount":1,"nodes":[{"id":"`+id+`","key":"`+key+`","fingerprint":"`+sha+`",`+
		`"isReadOnly":null,"createdAt":null,"updatedAt":null,"accessedAt":null}]}}}`)
	own := f.ask("alice", q)
	created := own.str(t, "user", "publicKeys", "nodes", "0", "createdAt")
	own.want(t, `{"user":{"publicKeys":{"totalCount":1,"nodes":[{"id":"`+id+`","key":"`+key+`","fingerprint":"`+sha+`",`+
		`"isReadOnly":false,"createdAt":"`+created+`","updatedAt":"`+created+`","accessedAt":null}]}}}`)
	// A key resolves by its node ID; a signing key isn't a PublicKey.
	f.ask("erin", `{ node(id: "`+id+`") { ... on PublicKey { key } } }`).want(t, `{"node":{"key":"`+key+`"}}`)
	f.ask("erin", `{ user(login: "bob") { publicKeys(first: 10) { totalCount } } }`).want(t, `{"user":{"publicKeys":{"totalCount":1}}}`)
}

func TestSocialAccounts(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask("erin", `{ user(login: "alice") { socialAccounts(first: 10) { totalCount nodes { provider url displayName } } } }`).
		want(t, `{"user":{"socialAccounts":{"totalCount":3,"nodes":[`+
			`{"provider":"TWITTER","url":"https://x.com/alice_author","displayName":"@alice_author"},`+
			`{"provider":"LINKEDIN","url":"https://www.linkedin.com/in/alice-author","displayName":"linkedin.com/in/alice-author"},`+
			`{"provider":"MASTODON","url":"https://hachyderm.io/@alice","displayName":"@alice@hachyderm.io"}]}}}`)
	f.ask("erin", `{ user(login: "bob") { socialAccounts(first: 10) { nodes { provider displayName } } } }`).
		want(t, `{"user":{"socialAccounts":{"nodes":[{"provider":"GENERIC","displayName":"bob.example/blog"}]}}}`)
}

// str is the string at the path in the reply's data (an index for a list).
func (r reply) str(t *testing.T, path ...string) string {
	t.Helper()
	v := r.Data
	for _, p := range path {
		switch x := v.(type) {
		case map[string]any:
			v = x[p]
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i >= len(x) {
				t.Fatalf("no %s in %s", p, r.Raw)
			}
			v = x[i]
		default:
			t.Fatalf("no %s in %s", p, r.Raw)
		}
	}
	s, ok := v.(string)
	if !ok {
		t.Fatalf("%v is not a string in %s", path, r.Raw)
	}
	return s
}
