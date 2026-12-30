package orgdomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

type issueType struct {
	ID      int64
	Name    string
	Enabled bool
}

// issueType is the organisation's type of that name, in any case.
func (w *world) issueType(org, name string) (issueType, bool) {
	w.t.Helper()
	var t issueType
	err := w.log.DB().QueryRowContext(w.t.Context(), `SELECT t.id, t.name, t.enabled FROM issue_types t JOIN actors o ON o.id = t.org_id WHERE o.login_key = ? AND t.name_key = ?`,
		orgdomain.Fold(org), orgdomain.Fold(name)).Scan(&t.ID, &t.Name, &t.Enabled)
	return t, err == nil
}

// TestIssueTypeRules: a new organisation's defaults, who may write its
// types, and the name and colour rules (card 090).
func TestIssueTypeRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	refused := refuser(t, w)
	for i, d := range orgdomain.DefaultIssueTypes() {
		got, ok := w.issueType("ACME", d.Name)
		if !ok || !got.Enabled || got.Name != d.Name {
			t.Errorf("default %q: IssueType = %+v, %v; want it, enabled", d.Name, got, ok)
		}
		if i > 0 {
			prev, _ := w.issueType("acme", orgdomain.DefaultIssueTypes()[i-1].Name)
			if got.ID <= prev.ID {
				t.Errorf("default %q's ID %d isn't above %q's %d", d.Name, got.ID, prev.Name, prev.ID)
			}
		}
	}
	if _, ok := w.issueType("dave", "Bug"); ok {
		t.Error("a user has an issue type")
	}

	refused("bob", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Enabled: true}, eventlog.ErrNotAllowed, "a member creating a type")
	refused("alice", orgdomain.IssueTypeCreated{Org: "dave", Name: "Epic", Enabled: true}, eventlog.ErrReference, "a type for a user")
	refused("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "bug", Enabled: true}, eventlog.ErrExists, "a default's name in another case")
	refused("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "  ", Enabled: true}, eventlog.ErrInvalid, "an empty name")
	refused("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Color: "teal", Enabled: true}, eventlog.ErrInvalid, "a colour GitHub doesn't offer")

	ev := w.do("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Enabled: true})
	epic, ok := w.issueType("acme", "EPIC")
	if !ok || epic.ID != orgdomain.IssueTypeID(ev.Seq) {
		t.Fatalf("Epic: IssueType = %+v, %v; want ID %d", epic, ok, orgdomain.IssueTypeID(ev.Seq))
	}
	if feature, _ := w.issueType("acme", "Feature"); epic.ID <= feature.ID {
		t.Errorf("a created type's ID %d isn't above the defaults' (%d)", epic.ID, feature.ID)
	}
	refused("alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: epic.ID, Name: new("Task")}, eventlog.ErrExists, "renaming onto another type")
	refused("alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: epic.ID + 1000, Name: new("Story")}, eventlog.ErrReference, "updating no type")
	refused("bob", orgdomain.IssueTypeDeleted{Org: "acme", ID: epic.ID}, eventlog.ErrNotAllowed, "a member deleting a type")

	// Renaming to itself in another case is allowed; disabling keeps it.
	w.do("alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: epic.ID, Name: new("epic"), Enabled: new(false)})
	if got, ok := w.issueType("acme", "Epic"); !ok || got.Name != "epic" || got.Enabled {
		t.Errorf("after the update: IssueType = %+v, %v; want epic, disabled", got, ok)
	}
	w.do("alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: epic.ID})
	if _, ok := w.issueType("acme", "epic"); ok {
		t.Error("a deleted type is still there")
	}
	refused("alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: epic.ID}, eventlog.ErrReference, "deleting it twice")
}

// TestIssueTypeByIDNotName: the update and delete name a type by ID, so a
// rename between a handler's read and its append (another type then taking
// the old name) doesn't send the write to the wrong type, and another
// organisation's ID is no type of this one's (card 090's review).
func TestIssueTypeByIDNotName(t *testing.T) {
	t.Parallel()

	w := base(t)
	refused := refuser(t, w)
	ev := w.do("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Enabled: true})
	first := orgdomain.IssueTypeID(ev.Seq)
	// A handler reads Epic (first); meanwhile it is renamed and a new Epic made.
	w.do("alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: first, Name: new("Saga")})
	ev = w.do("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Enabled: true})
	second := orgdomain.IssueTypeID(ev.Seq)
	// The handler's write, by the ID it read, lands on the renamed type.
	w.do("alice", orgdomain.IssueTypeUpdated{Org: "acme", ID: first, Enabled: new(false)})
	if saga, _ := w.issueType("acme", "Saga"); saga.ID != first || saga.Enabled {
		t.Errorf("Saga = %+v; want ID %d, disabled", saga, first)
	}
	if epic, _ := w.issueType("acme", "Epic"); epic.ID != second || !epic.Enabled {
		t.Errorf("the new Epic = %+v; want ID %d, untouched", epic, second)
	}
	w.do("alice", orgdomain.IssueTypeDeleted{Org: "acme", ID: first})
	if _, ok := w.issueType("acme", "Saga"); ok {
		t.Error("Saga is still there")
	}
	if epic, ok := w.issueType("acme", "Epic"); !ok || epic.ID != second {
		t.Errorf("the new Epic = %+v, %v; want it kept", epic, ok)
	}

	w.do("carol", orgdomain.OrgCreated{Login: "other"})
	refused("carol", orgdomain.IssueTypeDeleted{Org: "other", ID: second}, eventlog.ErrReference, "another organisation's type")
}
