package orgdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// refuser checks that an event is refused with a sentinel.
func refuser(t *testing.T, w *world) func(actor string, p eventlog.Payload, want error, what string) {
	t.Helper()
	return func(actor string, p eventlog.Payload, want error, what string) {
		t.Helper()
		if err := w.try(actor, p); !errors.Is(err, want) {
			t.Errorf("%s: error = %v, want %v", what, err, want)
		}
	}
}

func (w *world) blocked(by, user string) bool {
	w.t.Helper()
	return len(w.log.Strings(`SELECT u.login FROM blocks b JOIN actors o ON o.id = b.blocker_id JOIN actors u ON u.id = b.user_id WHERE o.login_key = ? AND u.login_key = ?`, orgdomain.Fold(by), orgdomain.Fold(user))) == 1
}

// TestBlockRules: who may block, whom, and what an organisation's block
// takes and refuses afterwards (card 078).
func TestBlockRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	refused := refuser(t, w)
	refused("bob", orgdomain.UserBlocked{Blocker: "acme", User: "dave"}, eventlog.ErrNotAllowed, "a member blocking for the organisation")
	refused("alice", orgdomain.UserBlocked{Blocker: "acme", User: "bob"}, eventlog.ErrInvalid, "blocking a member")
	refused("alice", orgdomain.UserBlocked{Blocker: "acme", User: "nobody"}, eventlog.ErrReference, "blocking no one")
	refused("alice", orgdomain.UserBlocked{Blocker: "acme", User: "acme"}, eventlog.ErrReference, "blocking an organisation")
	refused("carol", orgdomain.UserBlocked{Blocker: "carol", User: "carol"}, eventlog.ErrInvalid, "blocking yourself")
	refused("carol", orgdomain.UserBlocked{Blocker: "dave", User: "bob"}, eventlog.ErrNotAllowed, "blocking for someone else")
	refused("alice", orgdomain.UserUnblocked{Blocker: "acme", User: "dave"}, eventlog.ErrReference, "unblocking someone not blocked")

	// An outside collaborator and a pending invitee lose both when blocked.
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Write})
	w.do("alice", orgdomain.CollaboratorInvited{Repo: "acme/web", User: "dave", Permission: orgdomain.Write})
	w.do("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember})
	w.do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"})
	w.do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "carol"})
	if !w.blocked("ACME", "Dave") {
		t.Error("Blocked: acme hasn't blocked dave")
	}
	if w.reads("dave", "acme/api") {
		t.Error("dave still reads acme/api after the block")
	}
	refused("dave", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/web", User: "dave"}, eventlog.ErrReference, "accepting a cancelled repository invitation")
	refused("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"}, eventlog.ErrReference, "accepting a cancelled membership invitation")
	refused("alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"}, eventlog.ErrExists, "blocking twice")
	for what, p := range map[string]eventlog.Payload{
		"adding them as a collaborator":     orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Read},
		"inviting them as a collaborator":   orgdomain.CollaboratorInvited{Repo: "acme/api", User: "dave", Permission: orgdomain.Read},
		"inviting them to the organisation": orgdomain.MemberInvited{Org: "acme", Invitee: "dave", Role: orgdomain.RoleMember},
	} {
		err := w.try("alice", p)
		if !errors.Is(err, eventlog.ErrInvalid) || !errors.Is(err, orgdomain.ErrBlocked) {
			t.Errorf("%s once blocked: error = %v, want ErrInvalid and ErrBlocked", what, err)
		}
	}
	// Unblocked, they can be invited again; nothing comes back by itself.
	w.do("alice", orgdomain.UserUnblocked{Blocker: "acme", User: "dave"})
	if w.blocked("acme", "dave") || w.reads("dave", "acme/api") {
		t.Error("unblocking restored something")
	}
	w.do("alice", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "dave", Permission: orgdomain.Read})
}

// TestBlockCancelsInvitationsSent: a block that takes an admin
// collaborator's grant also cancels the invitations they sent to that
// repository, as CollaboratorRemoved does (card 075).
func TestBlockCancelsInvitationsSent(t *testing.T) {
	t.Parallel()

	w := base(t)
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Admin})
	w.do("dave", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "carol", Permission: orgdomain.Read})
	w.do("alice", orgdomain.UserBlocked{Blocker: "acme", User: "dave"})
	if err := w.try("carol", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/api", User: "carol"}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("accepting the blocked admin's invitation: error = %v, want ErrReference", err)
	}
}

// TestUserBlockRules: a user's block takes the blocked user's grants on the
// blocker's repositories and the blocker's on theirs, and keeps them out of the
// blocker's repositories and organisations.
func TestUserBlockRules(t *testing.T) {
	t.Parallel()

	w := base(t)
	refused := refuser(t, w)
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "tools", Visibility: orgdomain.Private})
	w.do("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "bob", Permission: orgdomain.Write})
	w.do("alice", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.Write})
	w.do("bob", orgdomain.UserBlocked{Blocker: "bob", User: "dave"})
	if p := w.role("bob", "dave/tools"); p != orgdomain.None {
		t.Errorf("bob blocking dave left bob's own grant on dave's repository: %q", p)
	}
	if p := w.role("dave", "acme/api"); p != orgdomain.Write {
		t.Errorf("bob blocking dave took dave's grant on his organisation's repository: %q", p)
	}
	refused("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "bob", Permission: orgdomain.Write}, orgdomain.ErrBlocked, "adding the user who blocked them")
	w.do("bob", orgdomain.UserUnblocked{Blocker: "bob", User: "dave"})
	if p := w.role("bob", "dave/tools"); p != orgdomain.None {
		t.Errorf("unblocking gave bob back %q", p)
	}
	w.do("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "bob", Permission: orgdomain.Write})
	w.do("dave", orgdomain.UserBlocked{Blocker: "dave", User: "bob"})
	if w.reads("bob", "dave/tools") {
		t.Error("bob still reads dave/tools after dave blocked him")
	}
	refused("dave", orgdomain.CollaboratorAdded{Repo: "dave/tools", User: "bob", Permission: orgdomain.Write}, orgdomain.ErrBlocked, "adding a user the owner blocked")
	w.do("alice", orgdomain.UserBlocked{Blocker: "alice", User: "carol"})
	refused("alice", orgdomain.MemberInvited{Org: "acme", Invitee: "carol", Role: orgdomain.RoleMember}, orgdomain.ErrBlocked, "inviting a user an owner blocked")
	// A member may block a fellow member for themselves.
	w.do("alice", orgdomain.UserBlocked{Blocker: "alice", User: "bob"})
}
