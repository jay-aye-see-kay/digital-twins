package agreement

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The pull request entities REST reads by ID or across a repository: a
// review, a comment and their reactions by ID, the comments of each review,
// and a repository's comments. GraphQL has no root to ask for one of these by
// database ID or across pull requests, so its side reads them nested (a pull
// request's reviews and their comments, a repository's pull requests and
// their comments) and puts them in REST's order; the REST side reads the list
// and then each thing it names, so every ID a list gives is asked for.

// gqlNodes reads the nodes at the end of a path of connections below root
// (and inner, if set), 100 at a time at each level: these entities compare
// what is read, and the paging of each connection is compared by its own
// entity. sel is the selection of the last level.
// nestedPage is the page size of the connection at depth i of a nested
// read: 100 at the top, 40 below it, so three levels and a page of reactions
// stay under GitHub's 500,000-node limit (docs/rate-limits.md), as they must
// on GitHub.
func nestedPage(i int) int {
	if i == 0 {
		return 100
	}
	return 40
}

func gqlNodes(c *client, v world.Viewer, root, inner string, path []string, sel string) ([]map[string]any, result) {
	c.t.Helper()
	body := sel
	for i, field := range slices.Backward(path) {
		body = fmt.Sprintf("%s(first: %d) { totalCount nodes { %s } }", field, nestedPage(i), body)
	}
	if inner != "" {
		body = inner + " { " + body + " }"
	}
	r := c.graphql(v, fmt.Sprintf("{ %s { %s } }", root, body))
	if o := gqlOutcome(c.t, r); o != answered {
		return nil, result{outcome: o, detail: r.raw}
	}
	holder := obj(r.data[segmentKey(root)])
	if inner != "" {
		holder = obj(holder[segmentKey(inner)])
	}
	level := []map[string]any{holder}
	for i, field := range path {
		var next []map[string]any
		for _, h := range level {
			cn := obj(h[field])
			if n, page := int(num(cn["totalCount"])), nestedPage(i); n > page {
				c.t.Fatalf("%s: %d nodes, more than one page of %d: %s", field, n, page, r.raw)
			}
			for _, n := range list(cn["nodes"]) {
				next = append(next, obj(n))
			}
		}
		level = next
	}
	return level, result{outcome: answered, rows: []fact{}, detail: r.raw}
}

// gqlFacts is gqlNodes as rows of cols.
func gqlFacts(c *client, v world.Viewer, root, inner string, path []string, cols []column) result {
	c.t.Helper()
	nodes, out := gqlNodes(c, v, root, inner, path, selection(cols, false))
	for _, n := range nodes {
		out.rows = append(out.rows, gqlFact(cols, n, nil))
	}
	return out
}

// restEach reads the REST list at listPath, then for each element the path
// each gives: one object, or a list if many. The rows are those reads', in
// the list's order.
func restEach(c *client, v world.Viewer, listPath string, each func(item map[string]any) string, many bool, cols []column) result {
	c.t.Helper()
	first, items := c.getPages(v, listPath, "")
	if o := restOutcome(c.t, first); o != answered {
		return result{outcome: o, detail: first.raw}
	}
	out := result{outcome: answered, rows: []fact{}, detail: first.raw}
	for _, it := range items {
		var r result
		if many {
			r = restMany(c, v, each(obj(it)), cols)
		} else {
			r = restOne(c, v, each(obj(it)), cols)
		}
		if r.outcome != answered {
			c.t.Errorf("%s lists an item that %s answers %s: %s", listPath, each(obj(it)), r.outcome, r.detail)
		}
		out.rows = append(out.rows, r.rows...)
		out.keys = append(out.keys, r.keys...)
	}
	out.keys = dedupe(out.keys)
	return out
}

// byID orders rows by id, descending if desc.
func byID(rows []fact, desc bool) {
	slices.SortStableFunc(rows, func(a, b fact) int {
		d := int(num(a["id"]) - num(b["id"]))
		if desc {
			return -d
		}
		return d
	})
}

// byUpdated orders rows by updated_at, then id, descending if desc (the
// twin's tie-break, believed: docs/rest-pull-requests.md).
func byUpdated(rows []fact, desc bool) {
	slices.SortStableFunc(rows, func(a, b fact) int {
		d := strings.Compare(str(a["updated_at"]), str(b["updated_at"]))
		if d == 0 {
			d = int(num(a["id"]) - num(b["id"]))
		}
		if desc {
			return -d
		}
		return d
	})
}

// commentVariants are the orders and filters of a REST comment list, and how
// GraphQL's rows are put in the same order (gql names the order: "id",
// "id desc", "updated", "updated desc") and filtered.
func commentVariants(newestFirst string) []variant {
	since := "2025-05-10T00:00:00Z"
	keepSince := func(f fact) bool { return str(f["updated_at"]) >= since }
	return []variant{
		{name: "default", gql: "id"},
		{name: "newest first", rest: newestFirst, gql: "id desc"},
		{name: "updated", rest: "sort=updated", gql: "updated"},
		{name: "updated desc", rest: "sort=updated&direction=desc", gql: "updated desc"},
		{name: "since", rest: "since=" + since, gql: "id", gqlKeep: keepSince},
		{name: "since, a date alone", rest: "since=2025-05-10", gql: "id", gqlKeep: keepSince},
	}
}

// order puts rows in a variant's order.
func order(rows []fact, vr variant) {
	switch vr.gql {
	case "id desc":
		byID(rows, true)
	case "updated":
		byUpdated(rows, false)
	case "updated desc":
		byUpdated(rows, true)
	default:
		byID(rows, false)
	}
}

// prReviewEntities are the reviews by ID, the comments of each review, a pull
// request's review comments, and each by ID.
func prReviewEntities() []entity {
	reviewsByID := entity{
		name: "pull request reviews by ID", shard: shardReviews, ops: []string{"pulls/get-review"}, nodeType: "PullRequestReview",
		columns: reviewCols, restOnly: reviewOnlyREST, subjects: pulls, differences: []difference{botLogin},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restEach(c, v, pullREST(s, "/reviews"), func(it map[string]any) string {
				return pullREST(s, fmt.Sprintf("/reviews/%.0f", num(it["id"])))
			}, false, reviewCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			return gqlManyIn(c, v, connection{root: root, field: "reviews"}, inner, reviewCols)
		},
	}
	commentsOfReviews := entity{
		name: "comments of each review", shard: shardReviews, ops: []string{"pulls/list-comments-for-review"}, nodeType: "PullRequestReviewComment",
		gqlCovers: []string{"PullRequestReview.comments"},
		columns:   reviewCommentListCols, restOnly: commentOnlyREST, subjects: pulls, differences: []difference{botLogin},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restEach(c, v, pullREST(s, "/reviews"), func(it map[string]any) string {
				return pullREST(s, fmt.Sprintf("/reviews/%.0f/comments", num(it["id"])))
			}, true, reviewCommentListCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			return gqlFacts(c, v, root, inner, []string{"reviews", "comments"}, reviewCommentListCols)
		},
	}
	reviewComments := entity{
		name: "pull request review comments", shard: shardReviewComments, ops: []string{"pulls/list-review-comments"}, nodeType: "PullRequestReviewComment",
		columns: reviewCommentWhereCols, restOnly: commentOnlyREST, subjects: pulls, differences: []difference{botLogin},
		variants: commentVariants("sort=created&direction=desc"),
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			return restMany(c, v, pullREST(s, "/comments?"+vr.rest), reviewCommentWhereCols)
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			root, inner := pullRoots(s)
			out := gqlFacts(c, v, root, inner, []string{"reviews", "comments"}, reviewCommentWhereCols)
			order(out.rows, vr)
			return out
		},
	}
	reviewCommentsByID := entity{
		name: "review comments by ID", shard: shardReviewComments, ops: []string{"pulls/get-review-comment"}, nodeType: "PullRequestReviewComment",
		columns: reviewCommentWhereCols, restOnly: commentOnlyREST, subjects: pulls, differences: []difference{botLogin},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, _, _ := strings.Cut(s, "#")
			return restEach(c, v, pullREST(s, "/comments"), func(it map[string]any) string {
				return fmt.Sprintf("/repos/%s/pulls/comments/%.0f", repo, num(it["id"]))
			}, false, reviewCommentWhereCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			out := gqlFacts(c, v, root, inner, []string{"reviews", "comments"}, reviewCommentWhereCols)
			byID(out.rows, false)
			return out
		},
	}
	return []entity{reviewsByID, commentsOfReviews, reviewComments, reviewCommentsByID}
}

// prCommentEntities are the issue comments by ID and the reactions on both
// kinds of comment.
func prCommentEntities() []entity {
	commentsByID := entity{
		name: "issue comments by ID", shard: shardComments, ops: []string{"issues/get-comment"}, nodeType: "IssueComment",
		columns: issueCommentCols, restOnly: commentOnlyREST, subjects: pulls,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, _, _ := strings.Cut(s, "#")
			return restEach(c, v, issueREST(s, "/comments"), func(it map[string]any) string {
				return fmt.Sprintf("/repos/%s/issues/comments/%.0f", repo, num(it["id"]))
			}, false, issueCommentCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			return gqlManyIn(c, v, connection{root: root, field: "comments"}, inner, issueCommentCols)
		},
	}
	commentReactions := entity{
		name: "issue comment reactions", shard: shardComments, ops: []string{"reactions/list-for-issue-comment"}, nodeType: "Reaction",
		gqlCovers: []string{"IssueComment.reactions"},
		columns:   reactionCols, subjects: pulls,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, _, _ := strings.Cut(s, "#")
			return restEach(c, v, issueREST(s, "/comments"), func(it map[string]any) string {
				return fmt.Sprintf("/repos/%s/issues/comments/%.0f/reactions", repo, num(it["id"]))
			}, true, reactionCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			return gqlFacts(c, v, root, inner, []string{"comments", "reactions"}, reactionCols)
		},
	}
	reviewCommentReactions := entity{
		name: "review comment reactions", shard: shardReviewComments, ops: []string{"reactions/list-for-pull-request-review-comment"}, nodeType: "Reaction",
		gqlCovers: []string{"PullRequestReviewComment.reactions"},
		columns:   reactionCols, subjects: pulls,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, _, _ := strings.Cut(s, "#")
			return restEach(c, v, pullREST(s, "/comments"), func(it map[string]any) string {
				return fmt.Sprintf("/repos/%s/pulls/comments/%.0f/reactions", repo, num(it["id"]))
			}, true, reactionCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			comments, out := gqlNodes(c, v, root, inner, []string{"reviews", "comments"},
				"databaseId reactions(first: 100) { nodes { "+selection(reactionCols, false)+" } }")
			slices.SortStableFunc(comments, func(a, b map[string]any) int { return int(num(a["databaseId"]) - num(b["databaseId"])) })
			for _, cm := range comments {
				for _, n := range list(obj(cm["reactions"])["nodes"]) {
					out.rows = append(out.rows, gqlFact(reactionCols, obj(n), nil))
				}
			}
			return out
		},
	}
	return []entity{commentsByID, commentReactions, reviewCommentReactions}
}

// prRepoCommentEntities are a repository's comments of both kinds, across its
// pull requests.
func prRepoCommentEntities() []entity {
	repoComments := entity{
		name: "repository issue comments", shard: shardComments, ops: []string{"issues/list-comments-for-repo"}, nodeType: "IssueComment",
		columns: issueCommentCols, restOnly: commentOnlyREST, subjects: repos,
		differences: []difference{plainIssuesRESTOnly},
		variants:    commentVariants("direction=desc"),
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			return restMany(c, v, "/repos/"+s+"/issues/comments?"+vr.rest, issueCommentCols)
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			out := gqlFacts(c, v, gqlRepoRoot(s), "", []string{"pullRequests", "comments"}, issueCommentCols)
			order(out.rows, vr)
			return out
		},
	}
	repoReviewComments := entity{
		name: "repository review comments", shard: shardPullParts, ops: []string{"pulls/list-review-comments-for-repo"}, nodeType: "PullRequestReviewComment",
		columns: reviewCommentWhereCols, restOnly: commentOnlyREST, subjects: repos, differences: []difference{botLogin},
		variants: commentVariants("sort=created&direction=desc"),
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			return restMany(c, v, "/repos/"+s+"/pulls/comments?"+vr.rest, reviewCommentWhereCols)
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			out := gqlFacts(c, v, gqlRepoRoot(s), "", []string{"pullRequests", "reviews", "comments"}, reviewCommentWhereCols)
			order(out.rows, vr)
			return out
		},
	}
	return []entity{repoComments, repoReviewComments}
}
