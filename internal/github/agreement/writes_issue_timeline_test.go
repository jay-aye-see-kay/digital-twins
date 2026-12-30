package agreement

import (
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
	number := numberOf(t, subject)
	entityAgrees(t, en, timeline, subject, who...)
	en.appendEvents(eventlog.By("alice", prdomain.IssueEdited{Repo: "acme/api", Number: number, Title: new("Everything, renamed")}),
		eventlog.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: number, Reason: "too heated"}), eventlog.By("alice", prdomain.IssueUnlocked{Repo: "acme/api", Number: number}),
		eventlog.By("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: number, Type: "Feature"}), eventlog.By("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: number}),
		eventlog.By("alice", prdomain.IssueClosed{Repo: "acme/api", Number: number, Reason: "not_planned"}), eventlog.By("alice", prdomain.IssueReopened{Repo: "acme/api", Number: number}),
		eventlog.By("alice", prdomain.IssueClosed{Repo: "acme/api", Number: number, Reason: "duplicate", DuplicateOf: 13}), eventlog.By("alice", prdomain.IssueReopened{Repo: "acme/api", Number: number}),
		eventlog.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: number, Body: "one"}), eventlog.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: number, Body: "two"}),
		eventlog.By("alice", prdomain.IssuePinned{Repo: "acme/api", Number: number}), eventlog.By("alice", prdomain.IssueUnpinned{Repo: "acme/api", Number: number}),
		eventlog.By("alice", prdomain.SubIssueAdded{Repo: "acme/api", Number: number, SubRepo: "acme/api", SubNumber: 13}),
		eventlog.By("alice", prdomain.BlockedByAdded{Repo: "acme/api", Number: number, BlockerRepo: "acme/api", BlockerNumber: 14}),
		eventlog.By("alice", prdomain.IssueUnassigned{Repo: "acme/api", Number: number, User: "bob"}), eventlog.By("alice", prdomain.IssueUnlabeled{Repo: "acme/api", Number: number, Label: "bug"}), eventlog.By("alice", prdomain.IssueDemilestoned{Repo: "acme/api", Number: number}))
	entityAgrees(t, en, timeline, subject, who...)
	// A comment another deletes, and the pin events of a comment.
	one := en.client(t, "", 100).get(viewerNamed("alice"), issueREST(subject, "/comments"))
	id := int64(num(obj(list(one.body)[0])["id"]))
	en.appendEvents(eventlog.By("alice", prdomain.IssueCommentPinned{Repo: "acme/api", Number: number, Comment: id}), eventlog.By("alice", prdomain.IssueCommentUnpinned{Repo: "acme/api", Number: number, Comment: id}),
		eventlog.By("alice", prdomain.IssueCommentDeleted{Repo: "acme/api", Number: number, Comment: id}))
	entityAgrees(t, en, timeline, subject, who...)
}
