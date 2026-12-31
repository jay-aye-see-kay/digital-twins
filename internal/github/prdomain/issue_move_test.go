package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// issueWorld is base with plain issue #2 in acme/api, bob's, the org's
// enabled "Spike" and disabled "Old" issue types, acme/web, and acme2/api of
// another owner alice also owns.
var issueWorld = begun(func() *story.World { //nolint:gochecknoglobals // told once, and copied
	w := base()
	w.Do("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Spike", Enabled: true})
	w.Do("alice", orgdomain.IssueTypeCreated{Org: "acme", Name: "Old"})
	w.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public, AutoInit: true})
	w.Do("alice", orgdomain.CollaboratorAdded{Repo: "acme/web", User: "bob", Permission: orgdomain.Write})
	w.Org("acme2", "alice").Repo("api").AutoInit()
	w.Repo("acme/api").OpenIssue("bob", "A plain issue")
	return w
})

// Card 092's rules: types, close reasons, delete and transfer.
func TestIssueMoveRules(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name  string
		actor string
		p     write.Payload
		err   error
	}{
		{"a type without triage", "carol", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 2, Type: "Spike"}, write.ErrNotAllowed},
		{"a type that doesn't exist", "alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 2, Type: "Nope"}, write.ErrReference},
		{"a disabled type", "alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 2, Type: "Old"}, write.ErrInvalid},
		{"a type on a pull request", "alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 1, Type: "Spike"}, write.ErrInvalid},
		{"opening with a disabled type", "alice", prdomain.IssueOpened{Repo: "acme/api", Title: "x", Type: "Old"}, write.ErrInvalid},
		{"closing as it already is", "alice", prdomain.IssueClosed{Repo: "acme/api", Number: 2, Reason: prdomain.Completed}, nil},
		{"deleting without admin", "bob", prdomain.IssueDeleted{Repo: "acme/api", Number: 2}, write.ErrNotAllowed},
		{"deleting a pull request", "alice", prdomain.IssueDeleted{Repo: "acme/api", Number: 1}, write.ErrInvalid},
		{"transferring to another owner", "alice", prdomain.IssueTransferred{Repo: "acme/api", Number: 2, To: "acme2/api"}, write.ErrInvalid},
		{"transferring to itself", "alice", prdomain.IssueTransferred{Repo: "acme/api", Number: 2, To: "acme/api"}, write.ErrInvalid},
		{"transferring without write on the target", "carol", prdomain.IssueTransferred{Repo: "acme/api", Number: 2, To: "acme/web"}, write.ErrNotAllowed},
		{"transferring a pull request", "alice", prdomain.IssueTransferred{Repo: "acme/api", Number: 1, To: "acme/web"}, write.ErrInvalid},
	} {
		w := issueWorld()
		if c.name == "closing as it already is" {
			// Closed once, then the same again.
			w.Do("alice", c.p)
			c.err = write.ErrInvalid
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// A closed issue's reason can change by closing it again, a deleted issue's
// number isn't reused, and a transferred one takes the target's next number.
func TestIssueMovesAllowed(t *testing.T) {
	t.Parallel()

	w := issueWorld()
	w.Do("alice", prdomain.IssueClosed{Repo: "acme/api", Number: 2, Reason: prdomain.Completed})
	w.Do("alice", prdomain.IssueReasonChanged{Repo: "acme/api", Number: 2, Reason: prdomain.NotPlanned})
	w.Do("bob", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 2, Type: "Spike"})
	w.Do("bob", prdomain.IssueTransferred{Repo: "acme/api", Number: 2, To: "acme/web"})
	w.Repo("acme/api").OpenIssue("bob", "Another")
	w.Do("alice", prdomain.IssueDeleted{Repo: "acme/api", Number: 3})
	w.Repo("acme/api").OpenIssue("bob", "And another")
	w.Do("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 4, Type: "Spike"})
	w.Do("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 4})
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
}
