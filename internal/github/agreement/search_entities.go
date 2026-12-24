package agreement

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Search (card 273): GET /search/repositories and /search/users against
// Query.search of the same type. The subject is the query, and a variant
// adds a sort: REST's parameters are GraphQL's sort: qualifier. The rows are
// what the repository and user entities compare; what these add is who finds
// what, the count and the order.

func searchEntities() []entity {
	// The first sort is compared both ways, the others descending.
	sorts := func(first string, others ...string) []variant {
		out := make([]variant, 0, len(others)+3)
		out = append(out, variant{name: "best match"}, variant{name: first + " asc", rest: "&sort=" + first + "&order=asc", gql: " sort:" + first + "-asc"})
		for _, k := range append([]string{first}, others...) {
			out = append(out, variant{name: k + " desc", rest: "&sort=" + k, gql: " sort:" + k})
		}
		return out
	}
	queries := func(qs ...string) func(cast) []string { return func(cast) []string { return qs } }
	return []entity{
		{
			name: "search repositories", shard: shardSocial, ops: []string{"search/repos"}, nodeType: "Repository",
			columns: repoCols, restOnly: append([]reasoned{{"score", "REST-only: GraphQL's search gives no score"}}, repoOnlyREST...),
			subjects: queries("stars:>=0 fork:true", "org:acme NOT api", "template:false is:private"),
			variants: sorts("stars", "forks", "updated"),
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restSearch(c, v, "repositories", s, vr, repoCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlSearch(c, v, "REPOSITORY", s+vr.gql, "... on Repository { "+selection(repoCols, false)+" }", repoCols)
			},
			differences: viewerPermissionDifferences(),
		},
		{
			name: "search users", shard: shardSocial, ops: []string{"search/users"}, nodeType: "User",
			columns: simpleUserCols, restOnly: append([]reasoned{{"score", "REST-only: GraphQL's search gives no score"}}, userOnlyREST...),
			subjects: queries("repos:>=0", "acme NOT alice"),
			variants: sorts("followers", "repositories", "joined"),
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restSearch(c, v, "users", s, vr, simpleUserCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				orgSel := slices.DeleteFunc(slices.Clone(simpleUserCols), func(c column) bool { return c.gql == siteAdminField })
				return gqlSearch(c, v, "USER", s+vr.gql,
					"... on User { "+selection(simpleUserCols, false)+" } ... on Organization { "+selection(orgSel, false)+" }", simpleUserCols)
			},
			differences: []difference{orgHasNoSiteAdmin},
		},
	}
}

const siteAdminField = "isSiteAdmin"

// orgHasNoSiteAdmin: only a User has isSiteAdmin; REST's simple user says
// false of an organisation. Only for an organisation's row, and that value.
var orgHasNoSiteAdmin = difference{
	reason: "GraphQL's Organization has no isSiteAdmin, where REST's simple user has site_admin false for an organisation. Only for an organisation.",
	reconcile: func(_ situation, rest, gql *result) bool {
		fired := false
		for _, f := range rest.rows {
			if f["type"] == "Organization" && f["site_admin"] == false {
				delete(f, "site_admin")
				fired = true
			}
		}
		for _, f := range gql.rows {
			if f["type"] == "Organization" && f["site_admin"] == nil {
				delete(f, "site_admin")
			}
		}
		return fired
	},
}

// restSearch reads every page of a REST search, and checks total_count
// against the rows.
func restSearch(c *client, v world.Viewer, kind, q string, vr variant, cols []column) result {
	c.t.Helper()
	p := "/search/" + kind + "?q=" + strings.NewReplacer(" ", "+", ":", "%3A", ">", "%3E", "=", "%3D").Replace(q) + vr.rest
	out := restList(c, v, p, "items", cols)
	if out.outcome != answered {
		return out
	}
	if total := num(obj(c.get(v, fmt.Sprintf("%s&per_page=%d", p, c.pageSize)).body)["total_count"]); int(total) != len(out.rows) {
		c.t.Errorf("%s as %s: total_count %v, but %d rows came back over all pages", p, v.Login, total, len(out.rows))
	}
	return out
}

// gqlSearch reads every page of a GraphQL search, and checks the type's own
// count against the rows, and that the other's is 0.
func gqlSearch(c *client, v world.Viewer, typ, q, sel string, cols []column) result {
	c.t.Helper()
	out := result{outcome: answered, rows: []fact{}}
	own, other := "repositoryCount", "userCount"
	if typ == "USER" {
		own, other = other, own
	}
	after := ""
	for {
		r := c.graphql(v, fmt.Sprintf(`{ search(type: %s, query: %q, first: %d%s) { repositoryCount userCount pageInfo { hasNextPage endCursor } nodes { %s } } }`, typ, q, c.pageSize, after, sel))
		if o := gqlOutcome(c.t, r); o != answered {
			return result{outcome: o, detail: r.raw}
		}
		s := obj(r.data["search"])
		nodes, info := list(s["nodes"]), obj(s["pageInfo"])
		for _, n := range nodes {
			out.rows = append(out.rows, gqlFact(cols, obj(n), nil))
		}
		out.detail = r.raw
		if info["hasNextPage"] != true || len(nodes) == 0 {
			if int(num(s[own])) != len(out.rows) || num(s[other]) != 0 {
				c.t.Errorf("search %q as %s: %s %v and %s %v, but %d rows came back over all pages", q, v.Login, own, s[own], other, s[other], len(out.rows))
			}
			return out
		}
		after = fmt.Sprintf(", after: %q", str(info["endCursor"]))
	}
}
