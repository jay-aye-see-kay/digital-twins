package agreement

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAnonymousGraphQLIsRefused is why anonymous REST is compared with a
// non-member's GraphQL: GraphQL won't talk to a caller with no token (a 403,
// observed 2026-11-29).
func TestAnonymousGraphQLIsRefused(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	r := en.client(t, "", 100).graphql(world.Viewers()[len(world.Viewers())-1], `{ viewer { login } }`)
	if gqlOutcome(t, r) != refused {
		t.Errorf("anonymous GraphQL: %d %s", r.status, r.raw)
	}
}

// aThing is something REST served the owner: where to ask for it, and its
// type, node ID and database ID.
type aThing struct {
	path, login, typ, node string
	id                     float64
}

// thingsInTheWorld reads every user, organisation and repository over REST as
// the owner, who can see them all.
func thingsInTheWorld(cl *client, c cast) []aThing {
	owner := viewerNamed(world.Owner)
	var out []aThing
	add := func(path, login, typ string, cols []column) {
		r := restOne(cl, owner, path, cols)
		if r.outcome != answered {
			return
		}
		f := r.rows[0]
		if typ == "" {
			typ = str(f["type"])
		}
		out = append(out, aThing{path: path, login: login, typ: typ, node: str(f["node_id"]), id: num(f["id"])})
	}
	for _, s := range c.users {
		add("/users/"+s, s, "", userCols)
	}
	for _, s := range c.orgs {
		add("/orgs/"+s, s, "", orgCols)
	}
	for _, s := range c.repos {
		add("/repos/"+s, "", "Repository", repoCols)
	}
	return out
}

// TestNodeIDsResolveToTheSameEntity: a REST node_id is a GraphQL node ID, and
// node(id:) finds exactly what REST shows the viewer, with the same database
// ID. What REST hides from a viewer, node() hides too.
func TestNodeIDsResolveToTheSameEntity(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	things := thingsInTheWorld(en.client(t, "", 100), readCast(en))
	for _, v := range world.Viewers() {
		if v.Login == "" {
			continue // GraphQL refuses it
		}
		t.Run(v.Login, func(t *testing.T) {
			t.Parallel()
			cl := en.client(t, "", 100)
			for _, th := range things {
				seen := cl.get(v, th.path).status == http.StatusOK
				r := cl.graphql(v, fmt.Sprintf(`{ node(id: %q) { __typename id ... on User { databaseId } ... on Organization { databaseId } ... on Repository { databaseId } } }`, th.node))
				got := obj(r.data["node"])
				switch {
				case !seen && got == nil:
				case !seen:
					t.Errorf("%s: node(%s) finds %s, which REST hides", v.Login, th.node, show(got))
				case got == nil:
					t.Errorf("%s: REST shows %s, but node is null: %s", v.Login, th.node, r.raw)
				case got["id"] != th.node || got["__typename"] != th.typ || num(got["databaseId"]) != th.id:
					t.Errorf("%s: node(%s) is %s, want a %s with databaseId %v", v.Login, th.node, show(got), th.typ, th.id)
				}
			}
		})
	}
	t.Run("repositoryOwner", func(t *testing.T) {
		t.Parallel()
		cl := en.client(t, "", 100)
		for _, th := range things {
			if th.login == "" {
				continue
			}
			r := cl.graphql(viewerNamed(world.Owner), fmt.Sprintf(`{ repositoryOwner(login: %q) { id } }`, th.login))
			if got := str(obj(obj(r.data)["repositoryOwner"])["id"]); got != th.node {
				t.Errorf("repositoryOwner(%s) is %q, want %s: %s", th.login, got, th.node, r.raw)
			}
		}
	})
}

// TestPartNodeIDsResolveToTheSameEntity is the same for what has no
// databaseId or no REST read of its own (card 270): the commits REST lists in
// each repository and pull request, and the reactions on each pull request.
// Everything the owner sees is asked for as every viewer: node(id:) finds it
// exactly when REST lists it to them.
func TestPartNodeIDsResolveToTheSameEntity(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	c := readCast(en)
	lists := map[string]string{} // path to the type of what it lists
	for _, s := range c.repos {
		lists["/repos/"+s+"/commits"] = "Commit"
	}
	for _, s := range c.pulls {
		lists[pullREST(s, "/commits")] = "Commit"
		lists[issueREST(s, "/reactions")] = "Reaction"
	}
	cols := []column{{name: "node_id", rest: "node_id"}, {name: "sha", rest: "sha"}, {name: "id", rest: "id"}}
	listed := func(cl *client, v world.Viewer, path string) []fact { return restMany(cl, v, path, cols).rows }
	all := map[string][]fact{}
	found := map[string]int{}
	owner := en.client(t, "", 100)
	for path, typ := range lists {
		all[path] = listed(owner, viewerNamed(world.Owner), path)
		found[typ] += len(all[path])
	}
	if found["Commit"] == 0 || found["Reaction"] == 0 {
		t.Fatalf("nothing to compare: %v", found)
	}
	for _, v := range world.Viewers() {
		if v.Login == "" {
			continue // GraphQL refuses it
		}
		t.Run(v.Login, func(t *testing.T) {
			t.Parallel()
			cl := en.client(t, "", 100)
			for path, typ := range lists {
				seen := listed(cl, v, path)
				for _, th := range all[path] {
					node := str(th["node_id"])
					shown := slices.ContainsFunc(seen, func(f fact) bool { return f["node_id"] == th["node_id"] })
					r := cl.graphql(v, fmt.Sprintf(`{ node(id: %q) { __typename id ... on Commit { oid } ... on Reaction { databaseId } } }`, node))
					got := obj(r.data["node"])
					switch {
					case !shown && got == nil:
					case !shown:
						t.Errorf("%s: node(%s) finds %s, which REST hides", path, node, show(got))
					case got == nil:
						t.Errorf("%s: REST shows %s, but node is null: %s", path, node, r.raw)
					case got["__typename"] != typ || got["id"] != node || str(got["oid"]) != str(th["sha"]) || num(got["databaseId"]) != num(th["id"]):
						t.Errorf("%s: node(%s) is %s, want %s", path, node, show(got), show(th))
					}
				}
			}
		})
	}
}
