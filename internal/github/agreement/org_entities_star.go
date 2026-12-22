package agreement

import (
	"net/http"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Stars and watching (card 069): REST's activity/starring and
// activity/watching against GraphQL's stargazers, starredRepositories,
// viewerHasStarred, watchers, watching and viewerSubscription.

// starredOrder are the orders both APIs give a starred list: REST's sort
// (created, its default, descending) and GraphQL's STARRED_AT.
var starredOrder = []variant{
	{name: "newest", gql: "orderBy: {field: STARRED_AT, direction: DESC}"},
	{name: "oldest", rest: "direction=asc", gql: "orderBy: {field: STARRED_AT, direction: ASC}"},
}

func starEntities() []entity {
	countCols := []column{{name: "count", rest: "count", gql: "stargazerCount"}}
	return []entity{
		{
			name: "stargazers", shard: shardStars, ops: []string{"activity/list-stargazers-for-repo"}, nodeType: "User",
			gqlCovers: []string{"Repository.stargazers"},
			columns:   simpleUserCols, restOnly: userOnlyREST, subjects: repos,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/stargazers", simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{gqlRepoRoot(s), "stargazers", ""}, simpleUserCols)
			},
		},
		{
			name: "stargazer count", shard: shardStars, ops: []string{"activity/get-stargazer-count-for-repo"}, nodeType: "Repository",
			columns: countCols, subjects: repos,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, "/repos/"+s+"/stargazers/count", countCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlOne(c, v, gqlRepoRoot(s), countCols)
			},
		},
		{
			name: "user's starred repositories", shard: shardStars, ops: []string{"activity/list-repos-starred-by-user"}, nodeType: "Repository",
			gqlCovers: []string{"User.starredRepositories"},
			columns:   repoCols, restOnly: repoOnlyREST, subjects: users, variants: starredOrder,
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/users/"+s+"/starred?"+vr.rest, repoCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlMany(c, v, connection{gqlUser(s), "starredRepositories", vr.gql}, repoCols)
			},
			differences: optionalAll(viewerPermissionDifferences()),
		},
		{
			name: "viewer's starred repositories", shard: shardStars, ops: []string{"activity/list-repos-starred-by-authenticated-user"}, nodeType: "Repository",
			gqlCovers: []string{"User.starredRepositories"},
			columns:   repoCols, restOnly: repoOnlyREST, subjects: none, variants: starredOrder,
			anonymous: mustAuthenticate, viewers: notBot,
			rest: func(c *client, v world.Viewer, _ string, vr variant) result {
				return restMany(c, v, "/user/starred?"+vr.rest, repoCols)
			},
			graphql: func(c *client, v world.Viewer, _ string, vr variant) result {
				return gqlMany(c, v, connection{"viewer", "starredRepositories", vr.gql}, repoCols)
			},
		},
		viewerCheck("viewer's star", "activity/check-repo-is-starred-by-authenticated-user", "viewerHasStarred", "/user/starred/",
			func(status int, _ map[string]any) any { return status == http.StatusNoContent }),
	}
}

func watchEntities() []entity {
	return []entity{
		{
			name: "watchers", shard: shardStars, ops: []string{"activity/list-watchers-for-repo"}, nodeType: "User",
			gqlCovers: []string{"Repository.watchers"},
			columns:   simpleUserCols, restOnly: userOnlyREST, subjects: repos,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/subscribers", simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{gqlRepoRoot(s), "watchers", ""}, simpleUserCols)
			},
			differences: []difference{privateWatchersNeedPush},
		},
		viewerCheck("viewer's subscription", "activity/get-repo-subscription", "viewerSubscription", "",
			func(status int, body map[string]any) any {
				switch {
				case status != http.StatusOK:
					return "UNSUBSCRIBED"
				case body["ignored"] == true:
					return "IGNORED"
				}
				return "SUBSCRIBED"
			}),
		{
			name: "user's watched repositories", shard: shardStars, ops: []string{"activity/list-repos-watched-by-user"}, nodeType: "Repository",
			gqlCovers: []string{"User.watching"},
			columns:   repoCols, restOnly: repoOnlyREST, subjects: users,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				// A page with none is a 204 with no body (captured): an empty list.
				if r := c.get(v, "/users/"+s+"/subscriptions"); r.status == http.StatusNoContent {
					return result{outcome: answered, rows: []fact{}, detail: "204"}
				}
				return restMany(c, v, "/users/"+s+"/subscriptions", repoCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlMany(c, v, connection{gqlUser(s), "watching", ""}, repoCols)
			},
			differences: optionalAll(viewerPermissionDifferences()),
		},
		{
			name: "viewer's watched repositories", shard: shardStars, ops: []string{"activity/list-watched-repos-for-authenticated-user"}, nodeType: "Repository",
			gqlCovers: []string{"User.watching"},
			columns:   repoCols, restOnly: repoOnlyREST, subjects: none, anonymous: mustAuthenticate, viewers: notBot,
			rest: func(c *client, v world.Viewer, _ string, _ variant) result {
				return restMany(c, v, "/user/subscriptions", repoCols)
			},
			graphql: func(c *client, v world.Viewer, _ string, _ variant) result {
				return gqlMany(c, v, connection{"viewer", "watching", ""}, repoCols)
			},
		},
	}
}

// viewerCheck compares a REST read of the viewer's own relation to a
// repository (path, then the repository: "" for /repos/{owner}/{repo}/
// subscription) with a Repository field of GraphQL's. REST answers 404 both
// for no relation and for a repository the viewer can't read; the second is
// told by reading the repository, so the 404 for no relation is a value
// (state's), not an outcome.
func viewerCheck(name, op, field, prefix string, state func(status int, body map[string]any) any) entity {
	cols := []column{{name: "state", gql: field}}
	return entity{
		name: name, shard: shardStars, ops: []string{op}, nodeType: "Repository", columns: cols, subjects: repos,
		anonymous: mustAuthenticate, viewers: notBot,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			path := prefix + s
			if prefix == "" {
				path = "/repos/" + s + "/subscription"
			}
			r := c.get(v, path)
			switch r.status {
			case http.StatusOK, http.StatusNoContent:
			case http.StatusNotFound:
				if repo := c.get(v, "/repos/"+s); repo.status != http.StatusOK {
					return result{outcome: restOutcome(c.t, repo), detail: repo.raw}
				}
			default:
				return result{outcome: restOutcome(c.t, r), detail: r.raw}
			}
			return result{outcome: answered, rows: []fact{{"state": state(r.status, obj(r.body))}}, detail: strconv.Itoa(r.status) + " " + r.raw}
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			return gqlOne(c, v, gqlRepoRoot(s), cols)
		},
	}
}

// privateWatchersNeedPush: REST lists a private repository's watchers only
// to a viewer with write (captured: org-writes, the list as alpha with
// read); GraphQL's Repository.watchers is believed to show them to anyone
// who sees the repository (not captured).
var privateWatchersNeedPush = difference{
	reason: "REST's activity/list-watchers-for-repo is 404 on a private repository to a viewer below push (captured); GraphQL's watchers are believed to show to any reader. Only for a private repository the viewer sees below push.",
	reconcile: func(x situation, rest, gql *result) bool {
		a := x.access(x.subject)
		if !a.private || a.level == "NONE" || !belowPush(a.level) || rest.outcome != notFound || gql.outcome != answered {
			return false
		}
		*gql = result{outcome: notFound, detail: gql.detail}
		return true
	},
}
