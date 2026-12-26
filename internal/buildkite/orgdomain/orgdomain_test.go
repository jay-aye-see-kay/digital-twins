package orgdomain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const (
	alice = "alice@acme.test"
	bob   = "bob@acme.test"
	eve   = "eve@else.test"
	acme  = "acme"
)

func start() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// world is acme, which alice made, and bob and eve, who aren't in it.
func world() *story.World {
	w := story.New(start()).User(alice, "Alice").User(bob, "Bob").User(eve, "Eve")
	w.Organization(acme, "Acme", alice).Token(alice, "hers", "read_user")
	return w.Do(alice, orgdomain.APITokenRevoked{Token: "hers"}).
		Do(alice, issued("live"))
}

func issued(token string) orgdomain.APITokenIssued {
	return orgdomain.APITokenIssued{Token: token, User: alice, Organization: acme, Description: "d", Scopes: []string{}}
}

// refusal is an event of an actor's that the log refuses, by the class of the reason.
type refusal struct {
	name, actor string
	p           eventlog.Payload
	want        error
}

func refusals() []refusal {
	const twin = eventlog.HarnessActor
	token := func(change func(*orgdomain.APITokenIssued)) orgdomain.APITokenIssued {
		p := issued("new")
		change(&p)
		return p
	}
	return []refusal{
		{"an address that isn't one", "x", orgdomain.UserCreated{Email: "x", Name: "X"}, eventlog.ErrInvalid},
		{"no name", "x@y", orgdomain.UserCreated{Email: "x@y"}, eventlog.ErrInvalid},
		{"an address in use, in another case", twin, orgdomain.UserCreated{Email: "Alice@ACME.test", Name: "A"}, eventlog.ErrExists},
		{"signing up someone else", alice, orgdomain.UserCreated{Email: "x@y", Name: "X"}, eventlog.ErrNotAllowed},

		{"a slug in capitals", alice, orgdomain.OrganizationCreated{Slug: "Acme2", Name: "A"}, eventlog.ErrInvalid},
		{"an organization with no name", alice, orgdomain.OrganizationCreated{Slug: "a2"}, eventlog.ErrInvalid},
		{"a slug in use", bob, orgdomain.OrganizationCreated{Slug: acme, Name: "A"}, eventlog.ErrExists},
		{"by nobody", "x@y", orgdomain.OrganizationCreated{Slug: "a2", Name: "A"}, eventlog.ErrReference},

		{"no role", alice, orgdomain.MemberAdded{Organization: acme, User: bob}, eventlog.ErrInvalid},
		{"a member who doesn't administer it", alice, orgdomain.MemberAdded{Organization: acme, User: bob, Role: orgdomain.Member}, orgdomain.ErrNotImplemented},
		{"by one who isn't in it", eve, orgdomain.MemberAdded{Organization: acme, User: bob, Role: orgdomain.Admin}, eventlog.ErrNotAllowed},
		{"to an organization there isn't", alice, orgdomain.MemberAdded{Organization: "b", User: bob, Role: orgdomain.Admin}, eventlog.ErrReference},
		{"of a user there isn't", alice, orgdomain.MemberAdded{Organization: acme, User: "x@y", Role: orgdomain.Admin}, eventlog.ErrReference},
		{"of who is in it", twin, orgdomain.MemberAdded{Organization: acme, User: alice, Role: orgdomain.Admin}, eventlog.ErrExists},

		{"a token of two words", alice, token(func(p *orgdomain.APITokenIssued) { p.Token = "a b" }), eventlog.ErrInvalid},
		{"a token undescribed", alice, token(func(p *orgdomain.APITokenIssued) { p.Description = "" }), eventlog.ErrInvalid},
		{"no word of scopes", alice, token(func(p *orgdomain.APITokenIssued) { p.Scopes = nil }), eventlog.ErrInvalid},
		{"a scope there isn't", alice, token(func(p *orgdomain.APITokenIssued) { p.Scopes = []string{"repo"} }), eventlog.ErrInvalid},
		{"a scope twice", alice, token(func(p *orgdomain.APITokenIssued) { p.Scopes = []string{"graphql", "graphql"} }), eventlog.ErrInvalid},
		{"a token dead when made", alice, token(func(p *orgdomain.APITokenIssued) { p.ExpiresAt = new(start()) }), eventlog.ErrInvalid},
		{"a part of a second", alice, token(func(p *orgdomain.APITokenIssued) { p.ExpiresAt = new(start().Add(time.Hour + time.Millisecond)) }), eventlog.ErrInvalid},
		{"the year 10000, in UTC", alice, token(func(p *orgdomain.APITokenIssued) {
			p.ExpiresAt = new(time.Date(9999, 12, 31, 23, 59, 59, 0, time.FixedZone("", -12*60*60)))
		}), eventlog.ErrInvalid},
		{"a token for someone else", bob, issued("new"), eventlog.ErrNotAllowed},
		{"a token of one who isn't in it", bob, token(func(p *orgdomain.APITokenIssued) { p.User = bob }), eventlog.ErrReference},
		{"a token of an organization there isn't", alice, token(func(p *orgdomain.APITokenIssued) { p.Organization = "b" }), eventlog.ErrReference},
		{"a token in use", alice, issued("live"), eventlog.ErrExists},
		{"a token used before", alice, issued("hers"), eventlog.ErrExists},

		{"revoking what there isn't", alice, orgdomain.APITokenRevoked{Token: "none"}, eventlog.ErrReference},
		{"revoking twice", alice, orgdomain.APITokenRevoked{Token: "hers"}, eventlog.ErrInvalid},
		{"revoking someone else's", bob, orgdomain.APITokenRevoked{Token: "live"}, eventlog.ErrNotAllowed},

		{"a user setting limits", alice, orgdomain.RateLimitsSet{Organization: acme, REST: new(1)}, eventlog.ErrNotAllowed},
		{"limits of nothing", twin, orgdomain.RateLimitsSet{Organization: "b", REST: new(1)}, eventlog.ErrReference},
		{"no limit", twin, orgdomain.RateLimitsSet{Organization: acme}, eventlog.ErrInvalid},
		{"a limit of none", twin, orgdomain.RateLimitsSet{Organization: acme, RESTUser: new(0)}, eventlog.ErrInvalid},
	}
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	for _, c := range refusals() {
		w := world()
		if err := w.Err(); err != nil {
			t.Fatal(err)
		}
		if err := w.Do(c.actor, c.p).Err(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

// TestAllowed: the harness may do for a user what the user may, and one who was added
// may add another.
func TestAllowed(t *testing.T) {
	t.Parallel()
	const twin = eventlog.HarnessActor
	w := world()
	w.Do("ALICE@acme.test", orgdomain.MemberAdded{Organization: acme, User: bob, Role: orgdomain.Admin}).
		Do(bob, orgdomain.MemberAdded{Organization: acme, User: eve, Role: orgdomain.Admin}).
		Do(twin, orgdomain.UserCreated{Email: "x@y", Name: "X"}).
		Do(twin, orgdomain.OrganizationCreated{Slug: "empty", Name: "Empty"}).
		Do(twin, orgdomain.MemberAdded{Organization: "empty", User: "x@y", Role: orgdomain.Admin}).
		Do(twin, issued("by-twin")).
		Do(twin, orgdomain.APITokenRevoked{Token: "by-twin"})
	if err := w.Err(); err != nil {
		t.Error(err)
	}
}
