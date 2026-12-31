package agreement

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
	en.tell(write.By("alice", prdomain.IssueOpened{Repo: "acme/api", Title: "Everything", Body: "cc @bob", Labels: []string{"bug"}, Assignees: []string{"bob"}, Milestone: 1, Type: "Bug"}))
	cast := readCast(en)
	subject := cast.issues[len(cast.issues)-1]
	number := numberOf(t, subject)
	entityAgrees(t, en, timeline, subject, who...)
	en.tell(write.By("alice", prdomain.IssueEdited{Repo: "acme/api", Number: number, Title: new("Everything, renamed")}),
		write.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: number, Reason: "too heated"}), write.By("alice", prdomain.IssueUnlocked{Repo: "acme/api", Number: number}),
		write.By("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: number, Type: "Feature"}), write.By("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: number}),
		write.By("alice", prdomain.IssueClosed{Repo: "acme/api", Number: number, Reason: "not_planned"}), write.By("alice", prdomain.IssueReopened{Repo: "acme/api", Number: number}),
		write.By("alice", prdomain.IssueClosed{Repo: "acme/api", Number: number, Reason: "duplicate", DuplicateOf: 13}), write.By("alice", prdomain.IssueReopened{Repo: "acme/api", Number: number}),
		write.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: number, Body: "one"}), write.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: number, Body: "two"}),
		write.By("alice", prdomain.IssuePinned{Repo: "acme/api", Number: number}), write.By("alice", prdomain.IssueUnpinned{Repo: "acme/api", Number: number}),
		write.By("alice", prdomain.SubIssueAdded{Repo: "acme/api", Number: number, SubRepo: "acme/api", SubNumber: 13}),
		write.By("alice", prdomain.BlockedByAdded{Repo: "acme/api", Number: number, BlockerRepo: "acme/api", BlockerNumber: 14}),
		write.By("alice", prdomain.IssueUnassigned{Repo: "acme/api", Number: number, User: "bob"}), write.By("alice", prdomain.IssueUnlabeled{Repo: "acme/api", Number: number, Label: "bug"}), write.By("alice", prdomain.IssueDemilestoned{Repo: "acme/api", Number: number}))
	entityAgrees(t, en, timeline, subject, who...)
	// A comment another deletes, and the pin events of a comment.
	one := en.client(t, "", 100).get(viewerNamed("alice"), issueREST(subject, "/comments"))
	id := int64(num(obj(list(one.body)[0])["id"]))
	en.tell(write.By("alice", prdomain.IssueCommentPinned{Repo: "acme/api", Number: number, Comment: id}), write.By("alice", prdomain.IssueCommentUnpinned{Repo: "acme/api", Number: number, Comment: id}),
		write.By("alice", prdomain.IssueCommentDeleted{Repo: "acme/api", Number: number, Comment: id}))
	entityAgrees(t, en, timeline, subject, who...)
}
