package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestIssueLifecycleRules (card 091): a closed issue's reason, an issue's
// type and who can be assigned, on base's acme/api with carol's plain issue
// #2, closed as completed.
func TestIssueLifecycleRules(t *testing.T) {
	t.Parallel()
	world := func() *story.World {
		w := base()
		w.Repo("acme/api").OpenIssue("carol", "A question").Number()
		w.Repo("acme/api").Issue(2).By("carol").Close(prdomain.Completed)
		return w
	}
	reason := func(r prdomain.StateReason) prdomain.IssueReasonChanged {
		return prdomain.IssueReasonChanged{Repo: "acme/api", Number: 2, Reason: r}
	}
	typed := func(name string) prdomain.IssueTypeChanged {
		return prdomain.IssueTypeChanged{Repo: "acme/api", Number: 2, Type: name}
	}
	for _, c := range []struct {
		name  string
		setup func(w *story.World)
		actor string
		p     eventlog.Payload
		err   error // nil: accepted
	}{
		{"the author changes the reason", nil, "carol", reason(prdomain.NotPlanned), nil},
		{"an owner changes the reason", nil, "alice", reason(prdomain.NotPlanned), nil},
		{"someone else may not", nil, "dave", reason(prdomain.NotPlanned), eventlog.ErrNotAllowed},
		{"the same reason", nil, "carol", reason(prdomain.Completed), eventlog.ErrInvalid},
		{"a reason that doesn't close", nil, "carol", reason(prdomain.Reopened), eventlog.ErrInvalid},
		{"an open issue has no reason to change", func(w *story.World) { w.Repo("acme/api").Issue(2).By("carol").Reopen() }, "carol", reason(prdomain.NotPlanned), eventlog.ErrInvalid},
		{"a pull request's reason", nil, "alice", prdomain.IssueReasonChanged{Repo: "acme/api", Number: 1, Reason: prdomain.NotPlanned}, eventlog.ErrInvalid},

		{"triage sets a type", nil, "alice", typed("Bug"), nil},
		{"read may not", nil, "carol", typed("Bug"), eventlog.ErrNotAllowed},
		{"a type the owner hasn't", nil, "alice", typed("Saga"), eventlog.ErrReference},
		{"a disabled type", func(w *story.World) {
			w.Do("alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: defaultTypeID(t, w, "acme", 1), Enabled: new(false)})
		}, "alice", typed("Bug"), eventlog.ErrInvalid},
		{"the type it has", func(w *story.World) { w.Repo("acme/api").Issue(2).By("alice").Type("Bug") }, "alice", typed("bug"), eventlog.ErrInvalid},
		{"clearing a type", func(w *story.World) { w.Repo("acme/api").Issue(2).By("alice").Type("Bug") }, "alice", typed(""), nil},
		{"clearing no type", nil, "alice", typed(""), eventlog.ErrInvalid},
		{"a pull request's type", nil, "alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 1, Type: "Bug"}, eventlog.ErrInvalid},
		{"a member is assignable", nil, "alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 2, User: "carol"}, nil},
		{"a stranger isn't", nil, "alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 2, User: "dave"}, eventlog.ErrNotAllowed},
		// One rule (card 096): write, or a member.
		{"a collaborator with triage isn't", func(w *story.World) {
			w.Do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Triage})
		}, "alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 2, User: "dave"}, eventlog.ErrNotAllowed},
		{"a collaborator with write is", func(w *story.World) {
			w.Do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Write})
		}, "alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 2, User: "dave"}, nil},
		{"nor at the opening", nil, "alice", prdomain.IssueOpened{Repo: "acme/api", Title: "x", Assignees: []string{"dave"}}, eventlog.ErrNotAllowed},
		{"an opening with a type", nil, "alice", prdomain.IssueOpened{Repo: "acme/api", Title: "x", Type: "Feature"}, nil},
	} {
		w := world()
		if c.setup != nil {
			c.setup(w)
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); (c.err == nil && err != nil) || (c.err != nil && !errors.Is(err, c.err)) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// TestIssueRulesAfterBlocksAndDeletedTypes (review fixes for 091): a
// deleted type is no type, and a blocked user can't open an issue in the
// blocker's repositories (believed, GitHub's docs on blocking), on base's
// acme/api with carol's plain issue #2.
func TestIssueRulesAfterBlocksAndDeletedTypes(t *testing.T) {
	t.Parallel()
	typed := func(name string) prdomain.IssueTypeChanged {
		return prdomain.IssueTypeChanged{Repo: "acme/api", Number: 2, Type: name}
	}
	for _, c := range []struct {
		name  string
		setup func(w *story.World)
		actor string
		p     eventlog.Payload
		err   error // nil: accepted
	}{
		{"clearing a deleted type", func(w *story.World) {
			w.Repo("acme/api").Issue(2).By("alice").Type("Bug")
			w.Do("alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: defaultTypeID(t, w, "acme", 1)})
		}, "alice", typed(""), eventlog.ErrInvalid},
		{"a type after its type was deleted", func(w *story.World) {
			w.Repo("acme/api").Issue(2).By("alice").Type("Bug")
			w.Do("alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: defaultTypeID(t, w, "acme", 1)})
		}, "alice", typed("Feature"), nil},

		{"a user the owner blocked may not open", func(w *story.World) {
			w.Do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"})
		}, "dave", prdomain.IssueOpened{Repo: "acme/api", Title: "x"}, orgdomain.ErrBlocked},
		{"another user's block doesn't stop it", func(w *story.World) {
			w.Do("carol", orgdomain.UserBlocked{Blocker: "carol", User: "dave"})
		}, "dave", prdomain.IssueOpened{Repo: "acme/api", Title: "x"}, nil},
		{"a blocked author still closes their own issue", func(w *story.World) {
			w.Repo("acme/api").OpenIssue("dave", "Mine")
			w.Do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"})
		}, "dave", prdomain.IssueClosed{Repo: "acme/api", Number: 3}, nil},
	} {
		w := base()
		w.Repo("acme/api").OpenIssue("carol", "A question").Number()
		if c.setup != nil {
			c.setup(w)
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); (c.err == nil && err != nil) || (c.err != nil && !errors.Is(err, c.err)) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// defaultTypeID is the database ID of an organisation's i'th default issue
// type (1 is Bug), from the sequence of the event that created it.
func defaultTypeID(t *testing.T, w *story.World, org string, i int) int64 {
	t.Helper()
	evs, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if p, ok := ev.Payload.(orgdomain.OrgCreated); ok && p.Login == org {
			return orgdomain.DefaultIssueTypeID(ev.Seq, i)
		}
	}
	t.Fatalf("no org_created for %s", org)
	return 0
}
