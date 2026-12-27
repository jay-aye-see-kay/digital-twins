package agreement

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A pull request's timeline (card 128): REST's issues/list-events-for-timeline
// on a pull request against PullRequest.timelineItems, read as the issue
// timeline is (timeline_entities.go) with what a pull request adds: its
// reviews ("reviewed"), its commits ("committed"), its review threads
// ("line-commented", card 128b, compared by their comments' IDs) and its own
// events, a stale approval's dismissal with the commit that made it stale.

// pullTimelineKinds are the REST kind of each GraphQL type the twin puts on
// a pull request's timeline: an issue's, and a pull request's own.
var pullTimelineKinds = func() map[string]string {
	m := maps.Clone(timelineKinds)
	maps.Copy(m, map[string]string{
		"PullRequestReview": "reviewed", "PullRequestCommit": "committed", "MergedEvent": "merged",
		"ReviewRequestedEvent": "review_requested", "ReviewRequestRemovedEvent": "review_request_removed",
		"ReviewDismissedEvent": "review_dismissed", "ReadyForReviewEvent": "ready_for_review", "ConvertToDraftEvent": "convert_to_draft",
		"BaseRefChangedEvent": "base_ref_changed", "HeadRefForcePushedEvent": "head_ref_force_pushed",
		"BaseRefForcePushedEvent": "base_ref_force_pushed", "HeadRefDeletedEvent": "head_ref_deleted",
		"AutomaticBaseChangeSucceededEvent": "automatic_base_change_succeeded",
		"PullRequestReviewThread":           "line-commented",
		"AutoMergeEnabledEvent":             "auto_merge_enabled", "AutoSquashEnabledEvent": "auto_squash_enabled",
		"AutoRebaseEnabledEvent": "auto_rebase_enabled", "AutoMergeDisabledEvent": "auto_merge_disabled",
		"AddedToMergeQueueEvent": "added_to_merge_queue", "RemovedFromMergeQueueEvent": "removed_from_merge_queue",
	})
	return m
}()

// pullTimelineExtras is what each pull request type is asked for besides
// its ID, time and actor.
var pullTimelineExtras = map[string]string{
	"MergedEvent":               "commit { oid }",
	"ReviewRequestedEvent":      "requestedReviewer { ... on User { login } ... on Bot { login } ... on Team { slug } }",
	"ReviewRequestRemovedEvent": "requestedReviewer { ... on User { login } ... on Bot { login } ... on Team { slug } }",
	"ReviewDismissedEvent":      "dismissalMessage previousReviewState review { databaseId } pullRequestCommit { commit { oid } }",
}

// pullTimelineSelection is the GraphQL selection of a pull request's
// timeline's nodes.
func pullTimelineSelection() string {
	var b strings.Builder
	b.WriteString("__typename")
	for _, typ := range slices.Sorted(maps.Keys(pullTimelineKinds)) {
		switch typ {
		case "IssueComment":
			b.WriteString(" ... on IssueComment { id createdAt databaseId body author { login } }")
		case "PullRequestReview":
			b.WriteString(" ... on PullRequestReview { id submittedAt databaseId body state author { login } }")
		case "PullRequestCommit":
			b.WriteString(" ... on PullRequestCommit { commit { id oid } }")
		case "PullRequestReviewThread":
			b.WriteString(" ... on PullRequestReviewThread { id comments(first: 100) { nodes { databaseId } } }")
		default:
			extra := timelineExtras[typ]
			if e, ok := pullTimelineExtras[typ]; ok {
				extra = e
			}
			fmt.Fprintf(&b, " ... on %s { id createdAt actor { login } %s }", typ, extra)
		}
	}
	return b.String()
}

// requestedOf is a review request's reviewer: a user's or bot's login at
// user, or a team's slug at team.
func requestedOf(o map[string]any, user, team string) any {
	if l := loginOf(o, user); l != nil {
		return l
	}
	return pathOf(o, team+".slug")
}

// pullTimelineRESTFact reads one REST timeline item of a pull request.
func pullTimelineRESTFact(o map[string]any) fact {
	switch kind, _ := o["event"].(string); kind {
	case "reviewed":
		return fact{"event": kind, "node_id": o["node_id"], "actor": loginOf(o, "user"), "created_at": o["submitted_at"],
			"body": o["body"], "state": o["state"], "review_id": o["id"]}
	case "committed":
		return fact{"event": kind, "node_id": o["node_id"], "sha": o["sha"]}
	case "line-commented":
		cs, _ := o["comments"].([]any)
		ids := make([]any, len(cs))
		for i, c := range cs {
			m, _ := c.(map[string]any)
			ids[i] = m["id"]
		}
		return fact{"event": kind, "node_id": o["node_id"], "comments": fmt.Sprint(ids)}
	}
	f := timelineRESTFact(o)
	switch f["event"] {
	case "merged":
		f["commit"] = o["commit_id"]
	case "review_requested", "review_request_removed":
		f["reviewer"] = requestedOf(o, "requested_reviewer", "requested_team")
	case "review_dismissed":
		f["state"], _ = upper(pathOf(o, "dismissed_review.state"), true)
		f["review_id"], f["message"] = pathOf(o, "dismissed_review.review_id"), pathOf(o, "dismissed_review.dismissal_message")
		f["dismissal_commit"] = pathOf(o, "dismissed_review.dismissal_commit_id")
	}
	return f
}

// pullTimelineGQLFact reads one GraphQL timeline node of a pull request.
func pullTimelineGQLFact(n map[string]any) fact {
	switch typ, _ := n["__typename"].(string); typ {
	case "PullRequestReview":
		return fact{"event": "reviewed", "node_id": n["id"], "actor": loginOf(n, "author"), "created_at": n["submittedAt"],
			"body": n["body"], "state": n["state"], "review_id": n["databaseId"]}
	case "PullRequestCommit":
		return fact{"event": "committed", "node_id": pathOf(n, "commit.id"), "sha": pathOf(n, "commit.oid")}
	case "PullRequestReviewThread":
		cs, _ := pathOf(n, "comments.nodes").([]any)
		ids := make([]any, len(cs))
		for i, c := range cs {
			m, _ := c.(map[string]any)
			ids[i] = m["databaseId"]
		}
		return fact{"event": "line-commented", "node_id": n["id"], "comments": fmt.Sprint(ids)}
	}
	typ, _ := n["__typename"].(string)
	kind, ok := pullTimelineKinds[typ]
	if _, issue := timelineKinds[typ]; issue || !ok {
		return timelineGQLFact(n)
	}
	f := fact{"event": kind, "node_id": n["id"], "created_at": n["createdAt"], "actor": loginOf(n, "actor")}
	switch kind {
	case "merged":
		f["commit"] = pathOf(n, "commit.oid")
	case "review_requested", "review_request_removed":
		f["reviewer"] = requestedOf(n, "requestedReviewer", "requestedReviewer")
	case "review_dismissed":
		f["state"], f["review_id"], f["message"] = n["previousReviewState"], pathOf(n, "review.databaseId"), n["dismissalMessage"]
		f["dismissal_commit"] = pathOf(n, "pullRequestCommit.commit.oid")
	}
	return f
}

// pullTimelineOnlyREST are the keys of a pull request's REST timeline items
// GraphQL has no field for, or that the comparison reads from another name.
var pullTimelineOnlyREST = append(slices.DeleteFunc(slices.Clone(timelineOnlyREST), func(r reasoned) bool { return r.name == "commit_id" }),
	reasoned{"review_requester", "who asked for the review, compared as the actor"},
	reasoned{"_links", "a review's web and API links"},
	reasoned{"submitted_at", "a review's, compared as the item's time"},
	reasoned{"author", "a commit's: compared by the pull request commits entity"},
	reasoned{"committer", "a commit's: compared by the pull request commits entity"},
	reasoned{"tree", "a commit's: compared by the git commit entity"},
	reasoned{"message", "a commit's: compared by the pull request commits entity"},
	reasoned{"parents", "a commit's: compared by the git commit entity"},
	reasoned{"verification", "a commit's: compared by the git commit entity"},
)

func pullTimelineEntities() []entity {
	keys := []string{"event", "node_id", "actor", "created_at", "body", "label", "milestone", "assignee", "rename", "lock_reason", "state_reason",
		"issue_type", "prev_issue_type", "parent_issue", "blocked_by", "commit_id", "requested_reviewer", "requested_team", "dismissed_review", "state", "sha", "comments"}
	cols := make([]column, len(keys))
	for i, k := range keys {
		cols[i] = column{name: k, rest: k}
	}
	return []entity{{
		name: "pull request timeline", shard: shardPullParts, ops: []string{"issues/list-events-for-timeline"}, nodeType: "PullRequest", gqlCovers: covers("PullRequest", "timelineItems { edges { node { "+pullTimelineSelection()+" } } }"),
		columns: cols, subjects: pulls, restOnly: pullTimelineOnlyREST,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return timelineRESTWith(c, v, s, pullTimelineRESTFact)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := pullRoots(s)
			return timelineGraphQLWith(c, v, s, root, inner, pullTimelineSelection(), pullTimelineGQLFact)
		},
		differences: []difference{completedIsNull, botLogin},
	}}
}
