package orgdb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

func TestProfile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgdb.NewReader(w.state)
	bob, err := rd.User(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if p := rd.Profile(ctx, bob.ID); p != (orgdb.Profile{}) {
		t.Errorf("an unset profile is empty: %+v", p)
	}
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Company: new("Acme"), Location: new("Hobart"), Hireable: new(false)})
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Blog: new("https://bob.example"), TwitterUsername: new("bobb"), Pronouns: new("he/him")})
	p := rd.Profile(ctx, bob.ID)
	if *p.Company != "Acme" || *p.Blog != "https://bob.example" || *p.TwitterUsername != "bobb" || *p.Pronouns != "he/him" || p.Hireable == nil || *p.Hireable {
		t.Errorf("the profile keeps each field as last set: %+v", p)
	}
	if a, _ := rd.User(ctx, "bob"); a.Location == nil || *a.Location != "Hobart" || !a.UpdatedAt.After(bob.UpdatedAt) {
		t.Errorf("location is the account's, and the change bumped updated_at: %+v", a)
	}
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Company: new("")})
	if p := rd.Profile(ctx, bob.ID); p.Company != nil || *p.Blog != "https://bob.example" {
		t.Errorf("an empty value clears one field only: %+v", p)
	}
	acme, _ := rd.Owner(ctx, "acme")
	if p := rd.Profile(ctx, acme.ID); p != (orgdb.Profile{}) {
		t.Errorf("an organisation has no user profile: %+v", p)
	}
}

func TestEmails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgdb.NewReader(w.state)
	bob, _ := rd.User(ctx, "bob")
	if got := rd.Emails(ctx, bob); len(got) != 0 {
		t.Errorf("with no address told, none (not the noreply one): %+v", got)
	}
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "old@bob.test", Verified: true})
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic})
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "new@bob.test"})
	got := rd.Emails(ctx, bob)
	want := []string{"bob@acme.test", "old@bob.test", "new@bob.test"}
	if len(got) != len(want) {
		t.Fatalf("Emails = %+v", got)
	}
	for i, e := range got {
		if e.Email != want[i] {
			t.Errorf("address %d = %q, want %q (the primary first, then as told)", i, e.Email, want[i])
		}
	}
	if !got[0].Primary || *got[0].Visibility != "public" || got[2].Verified || got[1].Visibility != nil {
		t.Errorf("flags: %+v", got)
	}
	if pub := rd.PublicEmails(ctx, bob); len(pub) != 1 || pub[0].Email != "bob@acme.test" {
		t.Errorf("PublicEmails = %+v", pub)
	}

	// A new primary demotes the old one, which loses its visibility.
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "old@bob.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPrivate})
	got = rd.Emails(ctx, bob)
	if got[0].Email != "old@bob.test" || *got[0].Visibility != "private" || got[1].Email != "bob@acme.test" || got[1].Primary || got[1].Visibility != nil {
		t.Errorf("after a new primary: %+v", got)
	}
	if pub := rd.PublicEmails(ctx, bob); len(pub) != 0 {
		t.Errorf("a private primary is no public address: %+v", pub)
	}
}

func TestAllAccounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgdb.NewReader(w.state)
	all, more := rd.AllAccounts(ctx, 0, 100)
	if more {
		t.Fatalf("AllAccounts = %v", more)
	}
	logins := make([]string, 0, len(all))
	for _, a := range all {
		logins = append(logins, a.Login)
	}
	if got := len(logins); got != 5 || logins[0] != "alice" || logins[4] != "acme" {
		t.Errorf("users and organisations in ID order, no bot: %v", logins)
	}
	page, more := rd.AllAccounts(ctx, all[1].ID, 2)
	if !more || len(page) != 2 || page[0].Login != "carol" || page[1].Login != "dave" {
		t.Errorf("since is exclusive, and more says a page follows: %+v %v", page, more)
	}
	if page, more := rd.AllAccounts(ctx, all[3].ID, 2); more || len(page) != 1 {
		t.Errorf("the last page: %+v %v", page, more)
	}
}

func TestUserOrg(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgdb.NewReader(w.state)
	for _, c := range []struct {
		viewer orgdb.Viewer
		user   string
		ok     bool
	}{
		{"bob", "bob", true},      // the user themself
		{"alice", "bob", true},    // a fellow member sees a concealed membership
		{"carol", "bob", false},   // a non-member doesn't
		{"", "bob", false},        // nor does anyone anonymous
		{"alice", "carol", false}, // not a member at all
	} {
		o, err := rd.UserOrg(ctx, c.viewer, c.user, "ACME")
		switch {
		case c.ok && (err != nil || o.Login != "acme"):
			t.Errorf("%s sees %s in acme: %+v, %v", c.viewer, c.user, o, err)
		case !c.ok && !errors.Is(err, orgdb.ErrNotFound):
			t.Errorf("%s doesn't see %s in acme: %v", c.viewer, c.user, err)
		}
	}
	w.do("bob", orgdomain.MembershipPublicised{Org: "acme", Member: "bob"})
	if _, err := rd.UserOrg(ctx, "carol", "bob", "acme"); err != nil {
		t.Errorf("a public membership shows to anyone: %v", err)
	}
}
