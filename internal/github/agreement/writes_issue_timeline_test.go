package agreement

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// TestIssueTimelineWritesReadBackAcrossAPIs (card 100): an issue that has
// every kind of event the twin causes (an opening with a label, an assignee,
// a milestone, a type and a mention, then edits, locks, type changes, closes
// of each reason including one as a duplicate, comments one of which another
// deletes, pins, a sub-issue, a dependency, and each undone) has the same
// timeline over REST and GraphQL, for each kind of viewer.
func TestIssueTimelineWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	who := []string{"owen", "alice", "erin", "dave", ""}
	timeline := timelineEntities()[0]
	en.appendEvents(eventlog.By("alice", prdomain.IssueOpened{Repo: "acme/api", Title: "Everything", Body: "cc @bob", Labels: []string{"bug"}, Assignees: []string{"bob"}, Milestone: 1, Type: "Bug"}))
	cast := readCast(en)
	subject := cast.issues[len(cast.issues)-1]
	_, number, _ := strings.Cut(subject, "#")
	e := func(actor, typ, payload string) string {
		if payload != "" {
			payload = "," + payload
		}
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api","number":%s%s}}`+"\n", actor, typ, number, payload)
	}
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(e("alice", "issue_edited", `"title":"Everything, renamed"`) +
		e("alice", "issue_locked", `"reason":"too heated"`) + e("alice", "issue_unlocked", ``) +
		e("alice", "issue_type_changed", `"type":"Feature"`) + e("alice", "issue_type_changed", ``) +
		e("alice", "issue_closed", `"reason":"not_planned"`) + e("alice", "issue_reopened", ``) +
		e("alice", "issue_closed", `"reason":"duplicate","duplicate_of":13`) + e("alice", "issue_reopened", ``) +
		e("bob", "issue_comment_posted", `"body":"one"`) + e("bob", "issue_comment_posted", `"body":"two"`) +
		e("alice", "issue_pinned", ``) + e("alice", "issue_unpinned", ``) +
		e("alice", "sub_issue_added", `"sub_repo":"acme/api","sub_number":13`) +
		e("alice", "blocked_by_added", `"blocker_repo":"acme/api","blocker_number":14`) +
		e("alice", "issue_unassigned", `"user":"bob"`) + e("alice", "issue_unlabeled", `"label":"bug"`) + e("alice", "issue_demilestoned", ``))
	entityAgrees(t, en, timeline, subject, who...)
	// A comment another deletes, and the pin events of a comment.
	one := en.client(t, "", 100).get(viewerNamed("alice"), issueREST(subject, "/comments"))
	id := int64(num(obj(list(one.body)[0])["id"]))
	en.appendEvents(e("alice", "issue_comment_pinned", fmt.Sprintf(`"comment":%d`, id)) + e("alice", "issue_comment_unpinned", fmt.Sprintf(`"comment":%d`, id)) +
		e("alice", "issue_comment_deleted", fmt.Sprintf(`"comment":%d`, id)))
	entityAgrees(t, en, timeline, subject, who...)
}
