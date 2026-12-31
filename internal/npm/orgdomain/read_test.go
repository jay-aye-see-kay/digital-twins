package orgdomain_test

import (
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// TestToken: a token is read as it was issued, with what it didn't say, and one that was
// revoked isn't there.
func TestToken(t *testing.T) {
	t.Parallel()
	p, err := follow(
		t, people(
			by("bob", orgdomain.TokenIssued{Token: "s", User: "bob", Kind: orgdomain.Session}),
			by("bob", orgdomain.TokenIssued{
				Token: "g", User: "bob", Kind: orgdomain.Granular, Name: "ci", Packages: []string{"web"}, Scopes: []string{"@acme", "bob"},
				Orgs: []string{"acme"}, OrgAccess: orgdomain.ReadWrite, Bypass2FA: true, CIDR: []string{"10.1.2.3/8"},
			}),
			by("bob", orgdomain.TokenIssued{Token: "gone", User: "bob", Kind: orgdomain.Session}),
			by("bob", orgdomain.TokenRevoked{Token: "gone"}),
		)...,
	)
	if err != nil {
		t.Fatal(err)
	}
	of := func(value string) (token orgdomain.Token, there bool) {
		if err := p.State.Ask(t.Context(), func(db statedb.DB) error {
			token, there = orgdomain.TokenOf(db, value)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return token, there
	}
	none := []string{}
	for token, want := range map[string]orgdomain.Token{
		"s": {
			ID: 13, User: "bob", Kind: orgdomain.Session, Packages: none, Scopes: none, Orgs: none,
			Access: orgdomain.NoAccess, OrgAccess: orgdomain.NoAccess, CIDR: []netip.Prefix{},
		},
		"g": {
			ID: 14, User: "bob", Kind: orgdomain.Granular, Packages: []string{"web"}, Scopes: []string{"acme", "bob"}, Orgs: []string{"acme"},
			Access: orgdomain.ReadOnly, OrgAccess: orgdomain.ReadWrite, Bypass2FA: true, CIDR: []netip.Prefix{netip.MustParsePrefix("10.1.2.3/8")},
			ExpiresAt: new(npmtest.Start().AddDate(0, 0, 7)),
		},
	} {
		if got, there := of(token); !there || !reflect.DeepEqual(got, want) {
			t.Errorf("%s is\n%+v, %v\nwant\n%+v", token, got, there, want)
		}
	}
	for _, token := range []string{"gone", "none", "", "S", "g "} {
		if _, there := of(token); there {
			t.Errorf("%q is there", token)
		}
	}
}

func TestWhereAndWhenATokenWorks(t *testing.T) {
	t.Parallel()
	ends := npmtest.Start()
	token := orgdomain.Token{ExpiresAt: &ends, CIDR: []netip.Prefix{netip.MustParsePrefix("10.1.2.3/8"), netip.MustParsePrefix("127.0.0.1/32")}}
	if token.Expired(ends.Add(-time.Second)) || !token.Expired(ends) || (orgdomain.Token{}).Expired(ends) {
		t.Error("it works until the second it ends, and one with no end always")
	}
	for address, want := range map[string]bool{"10.9.9.9": true, "127.0.0.1": true, "::ffff:127.0.0.1": true, "127.0.0.2": false, "::1": false} {
		if got := token.From(netip.MustParseAddr(address)); got != want {
			t.Errorf("from %s: %t", address, got)
		}
		if !(orgdomain.Token{}).From(netip.MustParseAddr(address)) {
			t.Errorf("a token of anywhere, from %s", address)
		}
	}
}
