package orgproj_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// profileSteps are story's card 080 events: bob's primary address made
// private, a status limited to acme, another of carol's, and two social
// accounts added at once.
func profileSteps() []step {
	return []step{
		{"bob", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: orgdomain.EmailPrivate}},
		{"bob", orgdomain.UserStatusChanged{Login: "bob", Emoji: ":palm_tree:", Message: "Away", LimitedAvailability: true, Org: "acme"}},
		{"carol", orgdomain.UserStatusChanged{Login: "carol", Message: "Reviewing"}},
		{"carol", orgdomain.UserStatusChanged{Login: "carol"}},
		{"bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob", "https://hachyderm.io/@bob"}}},
	}
}

func statusMessages(p projection.Paged[orgproj.UserStatus]) []string {
	out := make([]string, 0, len(p.Items))
	for _, s := range p.Items {
		out = append(out, s.User.Login+": "+*s.Message)
	}
	return out
}

// TestStatuses: a status is the user's to change, keeps its ID and creation
// while changed, hides once it expires, and is seen by the organisation's
// members alone when limited to it (card 080).
func TestStatuses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	first := w.do("bob", orgdomain.UserStatusChanged{Login: "bob", Message: "Busy", LimitedAvailability: true})
	changed := w.do("bob", orgdomain.UserStatusChanged{Login: "bob", Emoji: ":rocket:", Message: "Shipping", Org: "acme"})
	s, ok, err := rd.Status(ctx, "alice", "bob")
	switch {
	case err != nil || !ok:
		t.Fatalf("alice, a member, sees bob's acme status: %v %v", ok, err)
	case s.ID != first.Seq || !s.CreatedAt.Equal(first.At) || !s.UpdatedAt.Equal(changed.At):
		t.Errorf("a change keeps the status's ID and creation: %+v", s)
	case *s.Emoji != ":rocket:" || *s.Message != "Shipping" || s.LimitedAvailability || s.Org == nil || s.Org.Login != "acme":
		t.Errorf("the status as changed: %+v", s)
	}
	for v, want := range map[orgproj.Viewer]bool{"bob": true, "carol": false, "": false} {
		if _, ok, err := rd.Status(ctx, v, "bob"); err != nil || ok != want {
			t.Errorf("%q sees bob's status limited to acme: %v, want %v (%v)", v, ok, want, err)
		}
	}
	all := orgproj.StatusQuery{Page: projection.PageArgs{Size: 100}}
	if got, err := rd.MemberStatuses(ctx, "carol", "acme", all); err != nil || len(got.Items) != 0 {
		t.Errorf("carol sees no member's status: concealed members, and one limited to acme: %v %v", statusMessages(got), err)
	}
	soon := w.ReadClock().Now.Add(10 * time.Second)
	w.do("alice", orgdomain.UserStatusChanged{Login: "alice", Message: "Back soon", ExpiresAt: &soon})
	w.do("carol", orgdomain.UserStatusChanged{Login: "carol", Message: "Outside"})
	if got, err := rd.MemberStatuses(ctx, "bob", "acme", all); err != nil || !slices.Equal(statusMessages(got), []string{"alice: Back soon", "bob: Shipping"}) {
		t.Errorf("acme's statuses to a member, newest first, carol's not a member's: %v %v", statusMessages(got), err)
	}
	asc := all
	asc.Ascending = true
	if got, err := rd.MemberStatuses(ctx, "bob", "acme", asc); err != nil || !slices.Equal(statusMessages(got), []string{"bob: Shipping", "alice: Back soon"}) {
		t.Errorf("oldest first: %v %v", statusMessages(got), err)
	}
	for range 10 {
		w.do("dave", orgdomain.UserProfileChanged{Login: "dave", Bio: new("ticking")})
	}
	if _, ok, err := rd.Status(ctx, "bob", "alice"); err != nil || ok {
		t.Errorf("alice's status has expired: %v %v", ok, err)
	}
	again := w.do("alice", orgdomain.UserStatusChanged{Login: "alice", Message: "Back"})
	if s, ok, err := rd.Status(ctx, "", "alice"); err != nil || !ok || s.ID != again.Seq || *s.Message != "Back" {
		t.Errorf("a status set after one expired starts afresh: %+v %v %v", s, ok, err)
	}
	w.do("bob", orgdomain.UserStatusChanged{Login: "bob"})
	if _, ok, err := rd.Status(ctx, "bob", "bob"); err != nil || ok {
		t.Errorf("a cleared status is gone: %v %v", ok, err)
	}
}

// TestSocialAccountsAddedAtOnce keep the order they were given, after those
// before, and are removed together.
func TestSocialAccountsAddedAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob"}})
	w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://bob.example", "https://bsky.app/profile/bob"}})
	urls := func() []string {
		got, err := rd.SocialAccounts(ctx, "bob", projection.PageArgs{Size: 100})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(got.Items))
		for _, a := range got.Items {
			out = append(out, a.URL)
		}
		return out
	}
	if got := urls(); !slices.Equal(got, []string{"https://x.com/bob", "https://bob.example", "https://bsky.app/profile/bob"}) {
		t.Errorf("in the order added: %v", got)
	}
	w.do("bob", orgdomain.SocialAccountRemoved{Login: "bob", URLs: []string{"https://X.com/bob", "https://bob.example"}})
	if got := urls(); !slices.Equal(got, []string{"https://bsky.app/profile/bob"}) {
		t.Errorf("two removed at once: %v", got)
	}
}

// TestEmailVisibility: the primary address's visibility changes, and no
// other address gets one.
func TestEmailVisibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic})
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob@home.test", Verified: true})
	w.do("bob", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: orgdomain.EmailPrivate})
	bob, err := rd.User(ctx, "bob")
	if err != nil {
		t.Fatal(err)
	}
	got, err := rd.Emails(ctx, bob)
	if err != nil || len(got) != 2 || got[0].Visibility == nil || *got[0].Visibility != string(orgdomain.EmailPrivate) || got[1].Visibility != nil {
		t.Errorf("the primary's visibility: %+v %v", got, err)
	}
}
