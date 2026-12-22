package agreement

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The entities of follows, public keys and social accounts (card 068): the
// lists both APIs serve of a user, and the viewer's follow relations, which
// REST answers with a check (204 or 404) and GraphQL with a flag.

// gqlUser is GraphQL's root for a user by login.
func gqlUser(login string) string { return fmt.Sprintf("user(login: %q)", login) }

// keyCols are a public key as both APIs show it to anyone: the key alone.
// REST's key-simple has the database ID, GraphQL's PublicKey only a node ID.
var keyCols = []column{{name: "key", rest: "key", gql: "key"}}

// socialCols are a social account: its URL and provider (REST's in lower
// case, GraphQL's enum in upper).
var socialCols = []column{
	{name: "url", rest: "url", gql: "url"},
	{name: "provider", rest: "provider", gql: "provider", restMap: upper},
}

var socialOnlyREST []reasoned

// zedKey is an Ed25519 public key made by ssh-keygen for the twin, one the
// base world removed (frank's old key), so a change may add it.
const zedKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHr4c8775h63S26ILKeS2LfRK4aD4U3n3fVnOPjOU0Xf zed"

// checked is a REST check read as a row: one fact if it answered 204, none
// if 404.
func checked(c *client, v world.Viewer, path, name string, value any) result {
	r := c.get(v, path)
	rows := []fact{}
	switch r.status {
	case http.StatusNoContent:
		rows = append(rows, fact{name: value})
	case http.StatusNotFound:
	case http.StatusUnauthorized:
		return result{outcome: unauthenticated, detail: r.raw}
	default:
		c.t.Fatalf("GET %s answered %d: %s", path, r.status, r.raw)
	}
	return result{outcome: answered, rows: rows, detail: strconv.Itoa(r.status)}
}

// flagged is a GraphQL flag read as a row: one fact if it is true.
func flagged(c *client, v world.Viewer, root, field, name string, value any) result {
	res := gqlOne(c, v, root, []column{{name: "flag", gql: field}})
	if res.outcome != answered {
		return res
	}
	rows := []fact{}
	if len(res.rows) == 1 && res.rows[0]["flag"] == true {
		rows = append(rows, fact{name: value})
	}
	res.rows = rows
	return res
}

func socialEntities() []entity {
	return slices.Concat(followLists(), []entity{
		followCheck(), viewerFollows(), followsViewer(), viewerFollowsOrg(),
		{
			name: "user public keys", shard: shardSocial, ops: []string{"users/list-public-keys-for-user"}, nodeType: "PublicKey", gqlCovers: []string{"User.publicKeys"},
			columns: keyCols, subjects: users,
			restOnly: []reasoned{
				{"id", "the key's database ID; GraphQL's PublicKey has only a node ID"},
				{"created_at", "GraphQL's createdAt is null for anyone but the key's owner; REST's public list has it for everyone (captured: org-writes profile 015)"},
				{"last_used", "null: nothing uses a key; GraphQL's accessedAt is the viewer's own keys' alone"},
			},
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/users/"+s+"/keys", keyCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{gqlUser(s), "publicKeys", ""}, keyCols)
			},
		},
		{
			name: "user social accounts", shard: shardSocial, ops: []string{"users/list-social-accounts-for-user"}, nodeType: "SocialAccount", gqlCovers: []string{"User.socialAccounts"},
			columns: socialCols, restOnly: socialOnlyREST, subjects: users,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/users/"+s+"/social_accounts", socialCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{gqlUser(s), "socialAccounts", ""}, socialCols)
			},
		},
		{
			name: "viewer's social accounts", shard: shardSocial, ops: []string{"users/list-social-accounts-for-authenticated-user"}, nodeType: "SocialAccount",
			columns: socialCols, restOnly: socialOnlyREST, subjects: none, anonymous: mustAuthenticate,
			rest: func(c *client, v world.Viewer, _ string, _ variant) result {
				return restMany(c, v, "/user/social_accounts", socialCols)
			},
			graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
				return gqlMany(c, v, connection{"viewer", "socialAccounts", ""}, socialCols)
			},
		},
	})
}

// followLists are the four lists of followers and followings, a user's and
// the viewer's.
func followLists() []entity {
	return []entity{
		{
			name: "user followers", shard: shardSocial, ops: []string{"users/list-followers-for-user"}, nodeType: "User", gqlCovers: []string{"User.followers"},
			columns: simpleUserCols, restOnly: userOnlyREST, subjects: users,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/users/"+s+"/followers", simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{gqlUser(s), "followers", ""}, simpleUserCols)
			},
		},
		{
			name: "user following", shard: shardSocial, ops: []string{"users/list-following-for-user"}, nodeType: "User", gqlCovers: []string{"User.following"},
			columns: simpleUserCols, restOnly: userOnlyREST, subjects: users,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/users/"+s+"/following", simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{gqlUser(s), "following", ""}, simpleUserCols)
			},
		},
		{
			name: "viewer's followers", shard: shardSocial, ops: []string{"users/list-followers-for-authenticated-user"}, nodeType: "User",
			columns: simpleUserCols, restOnly: userOnlyREST, subjects: none, anonymous: mustAuthenticate,
			rest: func(c *client, v world.Viewer, _ string, _ variant) result {
				return restMany(c, v, "/user/followers", simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
				return gqlMany(c, v, connection{"viewer", "followers", ""}, simpleUserCols)
			},
		},
		{
			name: "viewer's following", shard: shardSocial, ops: []string{"users/list-followed-by-authenticated-user"}, nodeType: "User",
			columns: simpleUserCols, restOnly: userOnlyREST, subjects: none, anonymous: mustAuthenticate,
			rest: func(c *client, v world.Viewer, _ string, _ variant) result {
				return restMany(c, v, "/user/following", simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
				return gqlMany(c, v, connection{"viewer", "following", ""}, simpleUserCols)
			},
		},
	}
}

// missingIsNoFollow: REST's follow checks answer 404 for an account that
// doesn't exist as for one that doesn't follow; GraphQL's user(login:) and
// organization(login:) are NOT_FOUND for a missing one.
var missingIsNoFollow = difference{
	reason: "REST's follow check answers 404 whether the account is missing or doesn't follow (GitHub's description: 404 if not followed), read as no follow; GraphQL's user(login:) or organization(login:) is NOT_FOUND for a missing one. Only for a subject that doesn't exist.",
	reconcile: func(x situation, rest, gql *result) bool {
		first, _, _ := strings.Cut(x.subject, "/")
		if (first != missingUser && first != missingOrg) || rest.outcome != answered || len(rest.rows) != 0 || gql.outcome != notFound {
			return false
		}
		*gql = result{outcome: answered, rows: []fact{}, detail: gql.detail}
		return true
	},
}

// signedInUser keeps the viewers that are users: a check of the viewer's
// follows has no answer for an App's bot, and one of who follows the viewer
// none for the anonymous caller either.
func signedInUser(v world.Viewer) bool { return v.Login != "" && !isBot(v) }

// notBot leaves out the App's bot, which REST's /user/... reads refuse (it
// isn't a user) and GraphQL's viewer reads answer for its Bot: the two say
// nothing comparable.
func notBot(v world.Viewer) bool { return !isBot(v) }

// anyoneTwo keeps the anonymous caller and one signed-in non-member: whom a
// user follows is public, the same to every viewer, and every pair of users
// times every viewer would be the costliest entity in the suite.
func anyoneTwo(v world.Viewer) bool { return v.Login == "" || v.Login == world.Erin }

// userPairs is every user with every other user, as "user/other".
func userPairs(c cast) []string {
	var out []string
	for _, a := range c.users {
		for _, b := range c.users {
			if a != b {
				out = append(out, a+"/"+b)
			}
		}
	}
	return out
}

// followCheck is REST's "does a follow b" against b in a's following.
func followCheck() entity {
	cols := []column{{name: "login", rest: "login", gql: "login"}}
	return entity{
		name: "follow check", shard: shardSocial, ops: []string{"users/check-following-for-user"}, nodeType: "User",
		columns: cols, restOnly: []reasoned{{"*", "the check has no body"}}, subjects: userPairs,
		viewers: anyoneTwo, differences: []difference{missingIsNoFollow},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			a, b, _ := strings.Cut(s, "/")
			return checked(c, v, "/users/"+a+"/following/"+b, "login", b)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			a, b, _ := strings.Cut(s, "/")
			res := gqlMany(c, v, connection{gqlUser(a), "following", ""}, cols)
			rows := []fact{}
			for _, f := range res.rows {
				if f["login"] == b {
					rows = append(rows, f)
				}
			}
			res.rows = rows
			return res
		},
	}
}

// viewerFollows is GET /user/following/{user} against User.viewerIsFollowing.
func viewerFollows() entity {
	cols := []column{{name: "follows", gql: "viewerIsFollowing"}}
	return entity{
		name: "viewer follows user", shard: shardSocial, ops: []string{"users/check-person-is-followed-by-authenticated"}, nodeType: "User",
		columns: cols, restOnly: []reasoned{{"*", "the check has no body"}}, subjects: users, anonymous: mustAuthenticate,
		viewers: notBot, differences: []difference{missingIsNoFollow},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return checked(c, v, "/user/following/"+s, "follows", true)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return flagged(c, v, gqlUser(s), "viewerIsFollowing", "follows", true)
		},
	}
}

// followsViewer is GET /users/{user}/following/{viewer} against
// User.isFollowingViewer.
func followsViewer() entity {
	cols := []column{{name: "follows", gql: "isFollowingViewer"}}
	return entity{
		name: "user follows viewer", shard: shardSocial, ops: []string{"users/check-following-for-user"}, nodeType: "User",
		columns: cols, restOnly: []reasoned{{"*", "the check has no body"}}, subjects: users,
		viewers: signedInUser, differences: []difference{missingIsNoFollow},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return checked(c, v, "/users/"+s+"/following/"+v.Login, "follows", true)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return flagged(c, v, gqlUser(s), "isFollowingViewer", "follows", true)
		},
	}
}

// viewerFollowsOrg is GET /user/following/{org} against
// Organization.viewerIsFollowing.
func viewerFollowsOrg() entity {
	cols := []column{{name: "follows", gql: "viewerIsFollowing"}}
	return entity{
		name: "viewer follows organization", shard: shardSocial, ops: []string{"users/check-person-is-followed-by-authenticated"}, nodeType: "Organization",
		columns: cols, restOnly: []reasoned{{"*", "the check has no body"}}, subjects: orgs, anonymous: mustAuthenticate,
		viewers: notBot, differences: []difference{missingIsNoFollow},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return checked(c, v, "/user/following/"+s, "follows", true)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return flagged(c, v, gqlOrg(s), "viewerIsFollowing", "follows", true)
		},
	}
}
