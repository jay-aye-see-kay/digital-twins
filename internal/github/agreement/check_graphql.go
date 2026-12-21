package agreement

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A place in a checks query where a row or connection is returned. The
// wrappers let the same connection checks apply to commit, PR and node reads.
type checkQuery struct {
	query string // fmt format with one selection-set placeholder
	path  []string
}

func checkCommitQuery(subject, child string) checkQuery {
	repo, ref, _ := strings.Cut(subject, "@")
	inner := "%s"
	path := []string{"repository", "object"}
	if child != "" {
		inner = child + " { %s }"
		path = append(path, child)
	}
	return checkQuery{
		query: fmt.Sprintf(`{ %s { object(expression: %q) { ... on Commit { %s } } } }`, gqlRepoRoot(repo), "refs/heads/"+ref, inner),
		path:  path,
	}
}

func checkNodeQuery(c *client, s string, kind ids.Kind, typename string) checkQuery {
	c.t.Helper()
	base, id, _ := strings.Cut(s, "#")
	repo, _, _ := strings.Cut(base, "@")
	// Use the owner's REST repository ID to address the node even when the
	// test viewer cannot see the repository. Never use that owner for the
	// check read itself. A nonexistent repository gets a nonexistent ID.
	r := c.get(viewerNamed(world.Owner), "/repos/"+repo)
	repoID := int64(num(obj(r.body)["id"]))
	if repoID == 0 {
		if restOutcome(c.t, r) != notFound {
			c.t.Fatalf("%s: could not find a repository ID: %s", s, r.raw)
		}
		repoID = 999999999
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		c.t.Fatalf("%s: invalid check subject ID: %v", s, err)
	}
	return checkQuery{
		query: fmt.Sprintf(`{ node(id: %q) { ... on %s { %%s } } }`, ids.NodeInRepo(kind, repoID, n), typename),
		path:  []string{"node"},
	}
}

func (q checkQuery) read(c *client, v world.Viewer, sel string, nullable bool) (map[string]any, result) {
	c.t.Helper()
	r := c.graphql(v, fmt.Sprintf(q.query, sel))
	out := result{outcome: gqlOutcome(c.t, r), detail: r.raw, rows: []fact{}}
	if out.outcome != answered {
		return nil, out
	}
	holder := r.data
	for i, key := range q.path {
		val, ok := holder[key]
		if !ok {
			c.t.Fatalf("missing %s in %s", key, r.raw)
		}
		holder = obj(val)
		if holder == nil {
			if !nullable || i != len(q.path)-1 {
				out.outcome = notFound
			}
			return nil, out
		}
	}
	return holder, out
}

func gqlCheckDetail(c *client, v world.Viewer, s string, k ids.Kind, typename string, cols []column) result {
	c.t.Helper()
	o, out := checkNodeQuery(c, s, k, typename).read(c, v, selection(cols, false), false)
	if out.outcome == answered {
		out.rows = append(out.rows, gqlFact(cols, o, nil))
	}
	return out
}

// gqlCheckPages checks both connection views per page, follows cursors, and
// returns raw nodes in order. Connection-wide metadata must hold on every
// page, not just for a query large enough to fit the whole connection.
func gqlCheckPages(c *client, v world.Viewer, q checkQuery, field, args, nodes, metadata string, nullable bool) ([]any, fact, result) {
	c.t.Helper()
	var all []any
	var meta fact
	var firstRaw, after string
	seen := map[string]bool{}
	for {
		page := fmt.Sprintf("first: %d", c.pageSize)
		if after != "" {
			page += fmt.Sprintf(", after: %q", after)
		}
		if args != "" {
			page += ", " + args
		}
		sel := fmt.Sprintf(`%s(%s) { totalCount %s nodes { %s } edges { cursor node { %s } } pageInfo { startCursor endCursor hasNextPage hasPreviousPage } }`, field, page, metadata, nodes, nodes)
		holder, out := q.read(c, v, sel, nullable)
		if holder == nil {
			if after != "" && out.outcome == answered {
				c.t.Fatalf("%s: connection parent disappeared: %s", field, out.detail)
			}
			return nil, nil, out
		}
		conn, info, pageNodes := checkPageParts(c, holder, field, out.detail, seen)
		if info["hasPreviousPage"] != (after != "") {
			c.t.Errorf("%s: wrong hasPreviousPage: %s", field, out.detail)
		}
		pageMeta := fact{}
		for k, value := range conn {
			if k != "edges" && k != "nodes" && k != "pageInfo" {
				pageMeta[k] = value
			}
		}
		if meta == nil {
			meta, firstRaw = pageMeta, out.detail
		} else if d := diffFacts(meta, pageMeta); d != "" {
			c.t.Errorf("%s: metadata changed across pages: %s", field, d)
		}
		all = append(all, pageNodes...)
		if info["hasNextPage"] == false {
			if meta["totalCount"] != float64(len(all)) {
				c.t.Errorf("%s: totalCount %v, got %d nodes", field, meta["totalCount"], len(all))
			}
			out.detail = firstRaw
			return all, meta, out
		}
		if after = str(info["endCursor"]); after == "" || len(seen) > 10000 {
			c.t.Fatalf("%s: invalid continuation: %s", field, out.detail)
		}
	}
}

func checkPageParts(c *client, holder map[string]any, field, raw string, seen map[string]bool) (map[string]any, map[string]any, []any) {
	c.t.Helper()
	conn := obj(holder[field])
	pageNodes, nn := conn["nodes"].([]any)
	edges, ee := conn["edges"].([]any)
	info := obj(conn["pageInfo"])
	if !nn || !ee || len(pageNodes) != len(edges) || info == nil {
		c.t.Fatalf("%s: malformed connection page: %s", field, raw)
	}
	for i, e := range edges {
		edge := obj(e)
		cursor := str(edge["cursor"])
		if cursor == "" || seen[cursor] {
			c.t.Fatalf("%s: missing/repeated cursor: %s", field, raw)
		}
		seen[cursor] = true
		if pageNodes[i] == nil || !reflect.DeepEqual(edge["node"], pageNodes[i]) {
			c.t.Errorf("%s: edge %d disagrees with nodes: %s", field, i, raw)
		}
	}
	if len(edges) != 0 && (info["startCursor"] != obj(edges[0])["cursor"] || info["endCursor"] != obj(edges[len(edges)-1])["cursor"]) {
		c.t.Errorf("%s: pageInfo does not match edge cursors: %s", field, raw)
	}
	return conn, info, pageNodes
}

func checkConnectionCovers(typ string) []string {
	return []string{typ + "Connection.edges", typ + "Connection.nodes", typ + "Connection.pageInfo", typ + "Connection.totalCount", typ + "Edge.cursor", typ + "Edge.node"}
}

func gqlCheckList(c *client, v world.Viewer, q checkQuery, field, args string, cols []column) result {
	c.t.Helper()
	nodes, _, out := gqlCheckPages(c, v, q, field, args, selection(cols, false), "", false)
	for _, n := range nodes {
		out.rows = append(out.rows, gqlFact(cols, obj(n), nil))
	}
	return out
}

var checkAppMissingRepo = difference{
	reason: "REST checks the installation permission before lookup; GraphQL never reaches the check field of a missing repository.",
	reconcile: func(x situation, rest, gql *result) bool {
		if !isBot(x.viewer) || !strings.HasPrefix(x.subject, missingRepo+"@") || rest.outcome != forbidden || gql.outcome != notFound {
			return false
		}
		gql.outcome = forbidden
		return true
	},
}
