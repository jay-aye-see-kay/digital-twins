package agreement

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A commit's statuses (card 139): REST's combined status against GraphQL's
// Commit.status, the same rule both ways (prproj.Combine): the combined
// state and the latest status of each context, in the same order.

var statusContextCols = []column{
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "context", rest: "context", gql: "context"},
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "description", rest: "description", gql: "description"},
	{name: "target_url", rest: "target_url", gql: "targetUrl"},
	// GraphQL's avatarUrl has a default size, 40, which its URL names.
	{name: "avatar_url", rest: "avatar_url", gql: "avatarUrl", gqlMap: func(v any) any {
		s, ok := v.(string)
		if !ok {
			return v
		}
		return strings.Replace(s, "s=40&", "", 1)
	}},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
}

var statusContextOnlyREST = []reasoned{
	{"id", "a status's database ID: GraphQL's StatusContext has none"},
	{"url", "an API URL"},
}

// The checks shard gives acme/api#3's base branch both a required and an
// optional status. REST needs the branch name (not its SHA) to report
// required, while GraphQL needs the pull request to select that same rule.
const requiredStatusBranch = world.RepoAPI + "@main"

var requiredStatusCols = append(slices.Clone(statusContextCols),
	column{name: "required", rest: "required", gql: "isRequired(pullRequestNumber: 3)"},
)

// combinedStatusCols are the combined status itself: its state, its commit
// and how many contexts it has.
var combinedStatusCols = []column{
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "sha", rest: "sha", gql: "commit.oid"},
	{name: "contexts", rest: "total_count", gql: "contexts.context", gqlMap: func(v any) any { return float64(len(list(v))) }},
}

var combinedStatusOnlyREST = []reasoned{
	{"statuses", "compared by the commit statuses entity, context by context"},
	{"repository", "the repository the repository entities compare"},
	{"commit_url", "an API URL"},
	{"url", "an API URL"},
}

// noStatusIsPending: a commit with no statuses has a null Status on GraphQL
// (believed, docs/domain-checks.md C3) where REST's combined status is
// pending with none (believed, from the docs).
var noStatusIsPending = difference{
	reason: "GraphQL's Commit.status is null for a commit with no statuses, where REST's combined status is pending with no contexts.",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if r["state"] != "PENDING" || r["contexts"] != float64(0) || g["state"] != nil {
				return false
			}
			g["state"], g["sha"] = r["state"], r["sha"]
			return true
		})
	},
}

// statusSubjects are commits with statuses (acme/api#3's head, a pull
// request branch), without, and a branch that isn't there.
var statusSubjects = gitSubjects("main", "rework-config", "no-such-branch")

// gqlCommitStatus reads a subject's commit's status, nil if the commit has
// none; a result for anything but an answer.
func gqlCommitStatus(c *client, v world.Viewer, s, sel string) (map[string]any, string, *result) {
	c.t.Helper()
	repo, rev, _ := strings.Cut(s, "@")
	r := c.graphql(v, fmt.Sprintf(`{ %s { object(expression: %q) { ... on Commit { oid status { %s } } } } }`, gqlRepoRoot(repo), "refs/heads/"+rev, sel))
	if out := gqlOutcome(c.t, r); out != answered {
		return nil, "", &result{outcome: out, detail: r.raw}
	}
	commit := obj(obj(r.data["repository"])["object"])
	if commit == nil {
		return nil, "", &result{outcome: notFound, detail: r.raw}
	}
	return obj(commit["status"]), r.raw, nil
}

func statusEntities() []entity {
	return []entity{
		{
			name: "commit statuses", shard: shardPulls, ops: []string{"repos/get-combined-status-for-ref"}, nodeType: "StatusContext",
			gqlCovers: []string{"Commit.status", "Status.contexts"},
			columns:   statusContextCols, restOnly: statusContextOnlyREST, subjects: statusSubjects,
			rest: restStatusContexts,
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlStatusContexts(c, v, s, statusContextCols)
			},
		},
		{
			name: "required commit statuses", shard: shardChecks, ops: []string{"repos/get-combined-status-for-ref"}, nodeType: "StatusContext",
			columns: requiredStatusCols, restOnly: statusContextOnlyREST,
			subjects: func(cast) []string { return []string{requiredStatusBranch} },
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, branch, _ := strings.Cut(s, "@")
				return readStatusContexts(c, v, repo, branch, requiredStatusCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlStatusContexts(c, v, s, requiredStatusCols)
			},
		},
		{
			name: "commit combined status", shard: shardPulls, ops: []string{"repos/get-combined-status-for-ref"}, nodeType: "Status",
			gqlCovers: []string{"Commit.status", "Status.state", "Status.commit"},
			columns:   combinedStatusCols, restOnly: combinedStatusOnlyREST, subjects: statusSubjects,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				repo, rev, _ := strings.Cut(s, "@")
				sha, failed := restRev(c, v, repo, rev)
				if failed != nil {
					return *failed
				}
				return restOne(c, v, "/repos/"+repo+"/commits/"+sha+"/status?per_page=100", combinedStatusCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				c.t.Helper()
				st, raw, failed := gqlCommitStatus(c, v, s, selection(combinedStatusCols, false))
				if failed != nil {
					return *failed
				}
				return result{outcome: answered, rows: []fact{gqlFact(combinedStatusCols, st, nil)}, detail: raw}
			},
			differences: []difference{noStatusIsPending},
		},
	}
}

// restStatusContexts reads the latest status of each context from one page of
// 100 of REST's combined status: the description declares no Link header on
// it, so its pages aren't followed.
func restStatusContexts(c *client, v world.Viewer, s string, _ variant) result {
	c.t.Helper()
	repo, rev, _ := strings.Cut(s, "@")
	sha, failed := restRev(c, v, repo, rev)
	if failed != nil {
		return *failed
	}
	return readStatusContexts(c, v, repo, sha, statusContextCols)
}

func readStatusContexts(c *client, v world.Viewer, repo, ref string, cols []column) result {
	c.t.Helper()
	r := c.get(v, "/repos/"+repo+"/commits/"+ref+"/status?per_page=100")
	if out := restOutcome(c.t, r); out != answered {
		return result{outcome: out, detail: r.raw}
	}
	out := result{outcome: answered, rows: []fact{}, detail: r.raw}
	for _, item := range list(obj(r.body)["statuses"]) {
		o := obj(item)
		out.rows = append(out.rows, restFact(cols, o))
		out.keys = append(out.keys, keysOf(o)...)
	}
	return out
}

func gqlStatusContexts(c *client, v world.Viewer, s string, cols []column) result {
	c.t.Helper()
	st, raw, failed := gqlCommitStatus(c, v, s, "contexts { "+selection(cols, false)+" }")
	if failed != nil {
		return *failed
	}
	out := result{outcome: answered, rows: []fact{}, detail: raw}
	for _, n := range list(st["contexts"]) {
		out.rows = append(out.rows, gqlFact(cols, obj(n), nil))
	}
	return out
}
