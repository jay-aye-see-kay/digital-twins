package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestRemoveOutsideCollaborator (card 076): the owner removing dave is one
// OutsideCollaboratorRemoved and the payload; again is the payload with
// nothing appended; a member is UNPROCESSABLE, a member who isn't an owner
// FORBIDDEN.
func TestRemoveOutsideCollaborator(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-write-org", Login: "alice", Scopes: []string{"repo", "write:org"}}))
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-admin-org", Login: "alice", Scopes: []string{"admin:org", "repo"}}))
	acme := str(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])
	dave := str(obj(obj(f.ask(world.Owner, `{ user(login: "dave") { id } }`).Data)["user"])["id"])
	alice := str(obj(obj(f.ask(world.Owner, `{ user(login: "alice") { id } }`).Data)["user"])["id"])
	remove := func(user string) string {
		return fmt.Sprintf(`mutation { removeOutsideCollaborator(input: {organizationId: %q, userId: %q, clientMutationId: "m1"}) { clientMutationId removedUser { login } } }`, acme, user)
	}
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Owner, remove(dave)) },
		twintest.Want{Actor: world.Owner, Payload: orgdomain.OutsideCollaboratorRemoved{Org: world.Org, User: world.Dave}})
	r.want(t, `{"removeOutsideCollaborator":{"clientMutationId":"m1","removedUser":{"login":"dave"}}}`)
	got := f.ask(world.Owner, `{ organization(login: "acme") { repository(name: "billing") { collaborators(first: 10, affiliation: OUTSIDE) { nodes { login } } } } }`)
	got.want(t, `{"organization":{"repository":{"collaborators":{"nodes":[]}}}}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Owner, remove(dave)) })
	r.want(t, `{"removeOutsideCollaborator":{"clientMutationId":"m1","removedUser":{"login":"dave"}}}`)

	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Owner, remove(alice)) })
	r.wantError(t, typeForbidden, `["removeOutsideCollaborator"]`, msgOutsideIsMember)
	// write:org isn't enough (captured: org-writes-graphql 032); with
	// admin:org, a member who isn't an owner is refused.
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask("token:alice-write-org", remove(dave)) })
	if len(r.Errors) != 1 || str(r.Errors[0]["type"]) != typeInsufficientScopes {
		t.Errorf("a write:org token: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask("token:alice-admin-org", remove(dave)) })
	r.wantError(t, typeForbidden, `["removeOutsideCollaborator"]`, "alice does not have the correct permissions to execute `RemoveOutsideCollaborator`")
}
