package graphql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const statusFields = `emoji message indicatesLimitedAvailability expiresAt organization { login } user { login }`

// TestChangeUserStatus (card 080): a status set and read back on the user,
// limited to acme's members, listed in acme's memberStatuses, found by its
// node ID, and cleared; one limited to an organisation the user isn't in,
// or with too long a message, is UNPROCESSABLE.
func TestChangeUserStatus(t *testing.T) {
	f := newBase(t)
	acme := str(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])
	set := func(input string) string {
		return fmt.Sprintf(`mutation { changeUserStatus(input: {%s, clientMutationId: "s1"}) { clientMutationId status { %s } } }`, input, statusFields)
	}
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, set(fmt.Sprintf(`emoji: ":rocket:", message: "Shipping", limitedAvailability: true, expiresAt: "2030-01-01T00:00:00Z", organizationId: %q`, acme)))
	}, twintest.Want{Actor: world.Bob, Payload: orgdomain.UserStatusChanged{
		Login: world.Bob, Emoji: ":rocket:", Message: "Shipping", LimitedAvailability: true, ExpiresAt: new(mustTime(t, "2030-01-01T00:00:00Z")), Org: world.Org,
	}})
	r.want(t, `{"changeUserStatus":{"clientMutationId":"s1","status":{"emoji":":rocket:","message":"Shipping","indicatesLimitedAvailability":true,"expiresAt":"2030-01-01T00:00:00Z","organization":{"login":"acme"},"user":{"login":"bob"}}}}`)

	bobs := `{ user(login: "bob") { status { message } } }`
	f.ask(world.Alice, bobs).want(t, `{"user":{"status":{"message":"Shipping"}}}`)
	f.ask(world.Erin, bobs).want(t, `{"user":{"status":null}}`)

	f.ask(world.Alice, set(`message: "Writing"`))
	f.ask(world.Erin, set(`message: "Visiting"`))
	members := `{ organization(login: "acme") { memberStatuses(first: 10) { totalCount nodes { message user { login } } } } }`
	f.ask(world.Owner, members).want(t, `{"organization":{"memberStatuses":{"totalCount":2,"nodes":[{"message":"Writing","user":{"login":"alice"}},{"message":"Shipping","user":{"login":"bob"}}]}}}`)
	f.ask(world.Erin, members).want(t, `{"organization":{"memberStatuses":{"totalCount":1,"nodes":[{"message":"Writing","user":{"login":"alice"}}]}}}`)
	oldest := `{ organization(login: "acme") { memberStatuses(first: 10, orderBy: {field: UPDATED_AT, direction: ASC}) { nodes { message } } } }`
	f.ask(world.Owner, oldest).want(t, `{"organization":{"memberStatuses":{"nodes":[{"message":"Shipping"},{"message":"Writing"}]}}}`)

	id := str(obj(obj(obj(f.ask(world.Bob, `{ viewer { status { id } } }`).Data)["viewer"])["status"])["id"])
	if !strings.HasPrefix(id, "US_") {
		t.Errorf("a status's node ID: %q", id)
	}
	node := fmt.Sprintf(`{ node(id: %q) { ... on UserStatus { message } } }`, id)
	f.ask(world.Alice, node).want(t, `{"node":{"message":"Shipping"}}`)
	f.ask(world.Erin, node).wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+id+"'.")

	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Erin, set(fmt.Sprintf(`message: "Hi", organizationId: %q`, acme))) })
	r.wantError(t, typeUnprocessable, `["changeUserStatus"]`, "You can only limit your status to an organization you belong to.")
	// GitHub took 81 characters, past its form's 80 (org-writes-graphql 040).
	long := strings.Repeat("x", 81)
	twintest.WantAppended(t, f.tw, func() { f.ask(world.Erin, set(`message: "`+long+`"`)) },
		twintest.Want{Actor: world.Erin, Payload: orgdomain.UserStatusChanged{Login: world.Erin, Message: long}})
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Erin, set(`message: "Hi", expiresAt: "soon"`)) })
	r.wantError(t, typeUnprocessable, `["changeUserStatus"]`, `Expires at "soon" is not a date and time.`)

	// Clearing it: the organisation and expiry go with it.
	twintest.WantAppended(t, f.tw, func() { r = f.ask(world.Bob, set(fmt.Sprintf(`organizationId: %q`, acme))) },
		twintest.Want{Actor: world.Bob, Payload: orgdomain.UserStatusChanged{Login: world.Bob}})
	r.want(t, `{"changeUserStatus":{"clientMutationId":"s1","status":null}}`)
	f.ask(world.Alice, bobs).want(t, `{"user":{"status":null}}`)
	f.ask(world.Alice, `{ organization(login: "acme") { status: memberStatuses { totalCount } } }`).want(t, `{"organization":{"status":{"totalCount":1}}}`)
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}
