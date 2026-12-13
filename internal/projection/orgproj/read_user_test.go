package orgproj_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

func TestProfile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	bob, err := rd.User(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := rd.Profile(ctx, bob.ID); err != nil || p != (orgproj.Profile{}) {
		t.Errorf("an unset profile is empty: %+v, %v", p, err)
	}
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Company: new("Acme"), Location: new("Hobart"), Hireable: new(false)})
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Blog: new("https://bob.example"), TwitterUsername: new("bobb"), Pronouns: new("he/him")})
	p, err := rd.Profile(ctx, bob.ID)
	if err != nil || *p.Company != "Acme" || *p.Blog != "https://bob.example" || *p.TwitterUsername != "bobb" ||
		*p.Pronouns != "he/him" || p.Hireable == nil || *p.Hireable {
		t.Errorf("the profile keeps each field as last set: %+v, %v", p, err)
	}
	if a, _ := rd.User(ctx, "bob"); a.Location == nil || *a.Location != "Hobart" || !a.UpdatedAt.After(bob.UpdatedAt) {
		t.Errorf("location is the account's, and the change bumped updated_at: %+v", a)
	}
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Company: new("")})
	if p, _ := rd.Profile(ctx, bob.ID); p.Company != nil || *p.Blog != "https://bob.example" {
		t.Errorf("an empty value clears one field only: %+v", p)
	}
	acme, _ := rd.Owner(ctx, "acme")
	if p, err := rd.Profile(ctx, acme.ID); err != nil || p != (orgproj.Profile{}) {
		t.Errorf("an organisation has no user profile: %+v, %v", p, err)
	}
}

func TestEmails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	bob, _ := rd.User(ctx, "bob")
	if got, err := rd.Emails(ctx, bob); err != nil || len(got) != 0 {
		t.Errorf("with no address told, none (not the noreply one): %+v, %v", got, err)
	}
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "old@bob.test", Verified: true})
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic})
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "new@bob.test"})
	got, err := rd.Emails(ctx, bob)
	want := []string{"bob@acme.test", "old@bob.test", "new@bob.test"}
	if err != nil || len(got) != len(want) {
		t.Fatalf("Emails = %+v, %v", got, err)
	}
	for i, e := range got {
		if e.Email != want[i] {
			t.Errorf("address %d = %q, want %q (the primary first, then as told)", i, e.Email, want[i])
		}
	}
	if !got[0].Primary || *got[0].Visibility != "public" || got[2].Verified || got[1].Visibility != nil {
		t.Errorf("flags: %+v", got)
	}
	if pub, err := rd.PublicEmails(ctx, bob); err != nil || len(pub) != 1 || pub[0].Email != "bob@acme.test" {
		t.Errorf("PublicEmails = %+v, %v", pub, err)
	}

	// A new primary demotes the old one, which loses its visibility.
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "old@bob.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPrivate})
	got, _ = rd.Emails(ctx, bob)
	if got[0].Email != "old@bob.test" || *got[0].Visibility != "private" || got[1].Email != "bob@acme.test" || got[1].Primary || got[1].Visibility != nil {
		t.Errorf("after a new primary: %+v", got)
	}
	if pub, _ := rd.PublicEmails(ctx, bob); len(pub) != 0 {
		t.Errorf("a private primary is no public address: %+v", pub)
	}
}

func TestAllAccounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	all, more, err := rd.AllAccounts(ctx, 0, 100)
	if err != nil || more {
		t.Fatalf("AllAccounts = %v, %v", more, err)
	}
	logins := make([]string, 0, len(all))
	for _, a := range all {
		logins = append(logins, a.Login)
	}
	if got := len(logins); got != 5 || logins[0] != "alice" || logins[4] != "acme" {
		t.Errorf("users and organisations in ID order, no bot: %v", logins)
	}
	page, more, err := rd.AllAccounts(ctx, all[1].ID, 2)
	if err != nil || !more || len(page) != 2 || page[0].Login != "carol" || page[1].Login != "dave" {
		t.Errorf("since is exclusive, and more says a page follows: %+v %v %v", page, more, err)
	}
	if page, more, _ := rd.AllAccounts(ctx, all[3].ID, 2); more || len(page) != 1 {
		t.Errorf("the last page: %+v %v", page, more)
	}
}

func TestUserOrg(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	for _, c := range []struct {
		viewer orgproj.Viewer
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
		case !c.ok && !errors.Is(err, orgproj.ErrNotFound):
			t.Errorf("%s doesn't see %s in acme: %v", c.viewer, c.user, err)
		}
	}
	w.do("bob", orgdomain.MembershipPublicised{Org: "acme", Member: "bob"})
	if _, err := rd.UserOrg(ctx, "carol", "bob", "acme"); err != nil {
		t.Errorf("a public membership shows to anyone: %v", err)
	}
}
