package agreement

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// An issue's timeline (card 100): REST's issues/list-events-for-timeline
// against Issue.timelineItems. The items are of many shapes (REST's `event`
// names the kind, GraphQL's type names it), so each side is read into one
// fact of the common fields (the kind, the node ID, who, when) and what the
// kind has of its own (the label, the milestone's title, the assignee, the
// rename, the lock reason, the close's reason, the issue type, the other
// issue of a link, a comment's body), and compared item by item in order.

// timelineKinds are the REST kind of each GraphQL type that can be on an
// issue's timeline.
var timelineKinds = map[string]string{
	"IssueComment": "commented", "ClosedEvent": "closed", "ReopenedEvent": "reopened", "LabeledEvent": "labeled", "UnlabeledEvent": "unlabeled",
	"MilestonedEvent": "milestoned", "DemilestonedEvent": "demilestoned", "AssignedEvent": "assigned", "UnassignedEvent": "unassigned",
	"LockedEvent": "locked", "UnlockedEvent": "unlocked", "RenamedTitleEvent": "renamed", "MentionedEvent": "mentioned", "SubscribedEvent": "subscribed",
	"CommentDeletedEvent": "comment_deleted", "IssueCommentPinnedEvent": "issue_comment_pinned", "IssueCommentUnpinnedEvent": "issue_comment_unpinned",
	"IssueTypeAddedEvent": "issue_type_added", "IssueTypeChangedEvent": "issue_type_changed", "IssueTypeRemovedEvent": "issue_type_removed",
	"BlockedByAddedEvent": "blocked_by_added", "BlockedByRemovedEvent": "blocked_by_removed", "BlockingAddedEvent": "blocking_added",
	"BlockingRemovedEvent": "blocking_removed", "SubIssueAddedEvent": "sub_issue_added", "SubIssueRemovedEvent": "sub_issue_removed",
	"ParentIssueAddedEvent": "parent_issue_added", "ParentIssueRemovedEvent": "parent_issue_removed", "PinnedEvent": "pinned", "UnpinnedEvent": "unpinned",
}

// timelineExtras is what each GraphQL type is asked for besides its ID,
// time and actor.
var timelineExtras = map[string]string{
	"LabeledEvent": "label { name color }", "UnlabeledEvent": "label { name color }",
	"MilestonedEvent": "milestoneTitle", "DemilestonedEvent": "milestoneTitle",
	"AssignedEvent": "assignee { ... on User { login } }", "UnassignedEvent": "assignee { ... on User { login } }",
	"RenamedTitleEvent": "previousTitle currentTitle", "LockedEvent": "lockReason",
	"ClosedEvent": "stateReason", "ReopenedEvent": "stateReason",
	"IssueTypeAddedEvent": "issueType { name }", "IssueTypeRemovedEvent": "issueType { name }", "IssueTypeChangedEvent": "issueType { name } prevIssueType { name }",
	"ParentIssueAddedEvent": "parent { number }", "ParentIssueRemovedEvent": "parent { number }",
	"BlockedByAddedEvent": "blockingIssue { number }", "BlockedByRemovedEvent": "blockingIssue { number }",
}

// timelineSelection is the GraphQL selection of a timeline's nodes.
func timelineSelection() string {
	var b strings.Builder
	b.WriteString("__typename")
	for _, typ := range slices.Sorted(maps.Keys(timelineKinds)) {
		if typ == "IssueComment" {
			b.WriteString(" ... on IssueComment { id createdAt databaseId body author { login } }")
			continue
		}
		fmt.Fprintf(&b, " ... on %s { id createdAt actor { login } %s }", typ, timelineExtras[typ])
	}
	return b.String()
}

func loginOf(o map[string]any, key string) any {
	v, _ := lookup(o, key+".login", plainKey)
	return v
}

func pathOf(o map[string]any, p string) any {
	v, _ := lookup(o, p, plainKey)
	return v
}

// timelineRESTFact reads one REST timeline item.
func timelineRESTFact(o map[string]any) fact {
	kind, _ := o["event"].(string)
	f := fact{"event": kind, "node_id": o["node_id"], "actor": loginOf(o, "actor"), "created_at": o["created_at"]}
	switch kind {
	case "commented":
		f["body"], f["comment_id"] = o["body"], o["id"]
	case "labeled", "unlabeled":
		f["label"], f["color"] = pathOf(o, "label.name"), pathOf(o, "label.color")
	case "milestoned", "demilestoned":
		f["milestone"] = pathOf(o, "milestone.title")
	case "assigned", "unassigned":
		f["assignee"] = loginOf(o, "assignee")
	case "renamed":
		f["from"], f["to"] = pathOf(o, "rename.from"), pathOf(o, "rename.to")
	case "locked":
		f["lock_reason"], _ = lockReason(o["lock_reason"], true)
	case "closed", "reopened":
		f["state_reason"], _ = upper(o["state_reason"], true)
	case "issue_type_added", "issue_type_removed":
		f["type"] = pathOf(o, "issue_type.name")
		if kind == "issue_type_removed" {
			f["type"] = pathOf(o, "prev_issue_type.name")
		}
	case "issue_type_changed":
		f["type"], f["prev_type"] = pathOf(o, "issue_type.name"), pathOf(o, "prev_issue_type.name")
	case "parent_issue_added", "parent_issue_removed":
		f["other"] = pathOf(o, "parent_issue.number")
	case "blocked_by_added", "blocked_by_removed":
		f["other"] = pathOf(o, "blocked_by.number")
	}
	return f
}

// timelineGQLFact reads one GraphQL timeline node.
func timelineGQLFact(n map[string]any) fact {
	typ, _ := n["__typename"].(string)
	kind := timelineKinds[typ]
	f := fact{"event": kind, "node_id": n["id"], "created_at": n["createdAt"]}
	if kind == "commented" {
		f["actor"], f["body"], f["comment_id"] = loginOf(n, "author"), n["body"], n["databaseId"]
		return f
	}
	f["actor"] = loginOf(n, "actor")
	switch kind {
	case "labeled", "unlabeled":
		f["label"], f["color"] = pathOf(n, "label.name"), pathOf(n, "label.color")
	case "milestoned", "demilestoned":
		f["milestone"] = n["milestoneTitle"]
	case "assigned", "unassigned":
		f["assignee"] = loginOf(n, "assignee")
	case "renamed":
		f["from"], f["to"] = n["previousTitle"], n["currentTitle"]
	case "locked":
		f["lock_reason"] = n["lockReason"]
	case "closed", "reopened":
		f["state_reason"] = n["stateReason"]
	case "issue_type_added", "issue_type_removed":
		f["type"] = pathOf(n, "issueType.name")
	case "issue_type_changed":
		f["type"], f["prev_type"] = pathOf(n, "issueType.name"), pathOf(n, "prevIssueType.name")
	case "parent_issue_added", "parent_issue_removed":
		f["other"] = pathOf(n, "parent.number")
	case "blocked_by_added", "blocked_by_removed":
		f["other"] = pathOf(n, "blockingIssue.number")
	}
	return f
}

// timelineREST reads an issue's whole timeline over REST.
func timelineREST(c *client, v world.Viewer, s string, _ variant) result {
	return timelineRESTWith(c, v, s, timelineRESTFact)
}

// timelineRESTWith reads a whole timeline over REST, each item through
// factOf.
func timelineRESTWith(c *client, v world.Viewer, s string, factOf func(map[string]any) fact) result {
	c.t.Helper()
	first, items := c.getPages(v, issueREST(s, "/timeline"), "")
	if out := restOutcome(c.t, first); out != answered {
		return result{outcome: out, detail: first.raw}
	}
	out := result{outcome: answered, rows: []fact{}, detail: first.raw}
	for _, it := range items {
		o := obj(it)
		out.rows = append(out.rows, factOf(o))
		out.keys = append(out.keys, keysOf(o)...)
	}
	out.keys = dedupe(out.keys)
	return out
}

// timelineGraphQL reads an issue's whole timeline over GraphQL.
func timelineGraphQL(c *client, v world.Viewer, s string, _ variant) result {
	root, inner := issueRoots(s)
	return timelineGraphQLWith(c, v, s, root, inner, timelineSelection(), timelineGQLFact)
}

// timelineGraphQLWith reads a whole timeline over GraphQL, a page at a time
// with cursors, each node selected by selection and read through factOf, and
// checks what any connection promises.
func timelineGraphQLWith(c *client, v world.Viewer, s, root, inner, selection string, factOf func(map[string]any) fact) result {
	c.t.Helper()
	out := result{outcome: answered, rows: []fact{}}
	after := ""
	var total int
	for pages := 0; ; pages++ {
		if pages > 1000 {
			c.t.Fatalf("%s timelineItems: more than 1000 pages", s)
		}
		args := fmt.Sprintf("first: %d", c.pageSize)
		if after != "" {
			args += fmt.Sprintf(", after: %q", after)
		}
		r := c.graphql(v, fmt.Sprintf(`{ %s { %s { timelineItems(%s) { totalCount filteredCount pageCount pageInfo { hasNextPage endCursor } edges { cursor node { %s } } } } } }`,
			root, inner, args, selection))
		if o := gqlOutcome(c.t, r); o != answered {
			return result{outcome: o, detail: r.raw}
		}
		cn := obj(obj(obj(r.data[segmentKey(root)])[segmentKey(inner)])["timelineItems"])
		for _, e := range list(cn["edges"]) {
			edge := obj(e)
			if str(edge["cursor"]) == "" {
				c.t.Errorf("%s timelineItems: an edge without a cursor: %s", s, r.raw)
			}
			out.rows = append(out.rows, factOf(obj(edge["node"])))
		}
		if int(num(cn["pageCount"])) != len(list(cn["edges"])) || (after == "" && num(cn["filteredCount"]) != num(cn["totalCount"])) || num(cn["filteredCount"]) > num(cn["totalCount"]) {
			c.t.Errorf("%s timelineItems: counts %s", s, r.raw)
		}
		total = int(num(cn["totalCount"]))
		info := obj(cn["pageInfo"])
		out.detail = r.raw
		if after = str(info["endCursor"]); info["hasNextPage"] != true {
			break
		}
	}
	if total != len(out.rows) {
		c.t.Errorf("%s timelineItems: totalCount %d, but %d rows came back over all pages", s, total, len(out.rows))
	}
	return out
}

// completedIsNull reads REST's closed event as GraphQL's: a close as
// completed has state_reason null on REST (captured: issues-rest 211) and
// COMPLETED on GraphQL (captured: issues-graphql 150).
var completedIsNull = difference{
	reason: "A closed event's state_reason is null on REST for a close as completed (captured: issues-rest 211) and COMPLETED on GraphQL (captured: issues-graphql 150, 151).",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if r["event"] == "closed" && r["state_reason"] == nil && g["state_reason"] == "COMPLETED" {
				r["state_reason"] = "COMPLETED"
				return true
			}
			return false
		})
	},
}

// timelineOnlyREST are the keys of REST's timeline items GraphQL has no
// field for, or that the comparison reads from the other side's name.
var timelineOnlyREST = []reasoned{
	{"id", "an event's REST ID: GraphQL has databaseId on a mention and a deleted comment only (tested in internal/github/graphql); a comment's is compared as comment_id"},
	{"url", "the API URL"}, {"*_url", "API and web URLs GraphQL has no field for"},
	{"commit_id", "null until a commit event (milestone 3)"}, {"performed_via_github_app", "REST alone has it: the App of a bot's comment (tested in internal/github/rest), null on every event (every bot's event observed)"},
	{"intent", "GraphQL's intent is not implemented (it returns IssueUpdateIntent, which no milestone models)"},
	{"sub_issue", "null on REST for a sub-issue event (captured: issues-rest 548) where GraphQL names it; tested in internal/github/graphql"},
	{"blocking", "null on REST for a blocking event (captured: issues-rest 548) where GraphQL names the issue; tested in internal/github/graphql"},
	{"user", "a comment's author, compared as the actor"}, {"author_association", "compared by the issue comments entity"},
	{"updated_at", "a comment's: compared by the issue comments entity"}, {"reactions", "compared by the issue comments entity"},
	{"pin", "compared by the issue comments entity"}, {"minimized", "compared by the issue comments entity"},
	{"body_text", "a media type's, which no entity asks for"}, {"body_html", "a media type's, which no entity asks for"},
}

func timelineEntities() []entity {
	// The REST keys the facts read are the columns' roots, for the coverage
	// of REST keys; their GraphQL side is read by timelineSelection.
	keys := []string{"event", "node_id", "actor", "created_at", "body", "label", "milestone", "assignee", "rename", "lock_reason", "state_reason",
		"issue_type", "prev_issue_type", "parent_issue", "blocked_by"}
	cols := make([]column, len(keys))
	for i, k := range keys {
		cols[i] = column{name: k, rest: k}
	}
	return []entity{{
		name: "issue timeline", shard: shardIssues, ops: []string{"issues/list-events-for-timeline"}, nodeType: "Issue", gqlCovers: covers("Issue", "timelineItems { edges { node { "+timelineSelection()+" } } }"),
		columns: cols, subjects: issues, restOnly: timelineOnlyREST,
		rest: timelineREST, graphql: timelineGraphQL,
		differences: []difference{completedIsNull},
	}}
}
