package orgdomain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// profileSteps are story's card 080 events: bob's primary address made
// private, and a status limited to acme that expires, then cleared.
func profileSteps() []step {
	soon := start().Add(24 * time.Hour)
	return []step{
		{"bob", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: orgdomain.EmailPrivate}},
		{"bob", orgdomain.UserStatusChanged{Login: "bob", Emoji: ":palm_tree:", Message: "Away", LimitedAvailability: true, ExpiresAt: &soon, Org: "acme"}},
		{"bob", orgdomain.UserStatusChanged{Login: "bob"}},
	}
}

func profileRejections() []rejection {
	return []rejection{
		{"only you set your email visibility", "alice", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: orgdomain.EmailPublic}, eventlog.ErrNotAllowed},
		{"an email visibility is public or private", "bob", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: "secret"}, eventlog.ErrInvalid},
		{"an email visibility needs a primary address", "bob", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: orgdomain.EmailPublic}, eventlog.ErrReference},
		{"only you set your status", "alice", orgdomain.UserStatusChanged{Login: "bob", Message: "hi"}, eventlog.ErrNotAllowed},
		{"a cleared status has no organisation", "bob", orgdomain.UserStatusChanged{Login: "bob", Org: "acme"}, eventlog.ErrInvalid},
		{"a status is limited to an organisation that exists", "bob", orgdomain.UserStatusChanged{Login: "bob", Message: "hi", Org: "nowhere"}, eventlog.ErrReference},
		{"a status is limited to your own organisation", "carol", orgdomain.UserStatusChanged{Login: "carol", Message: "hi", Org: "acme"}, eventlog.ErrInvalid},
		{"several social accounts, none twice", "bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob", "https://X.com/bob"}}, eventlog.ErrInvalid},
		{"at least one social account", "bob", orgdomain.SocialAccountAdded{Login: "bob"}, eventlog.ErrInvalid},
	}
}

func TestRejectedProfileEvents(t *testing.T) {
	t.Parallel()
	for _, r := range profileRejections() {
		w := base(t)
		if err := w.try(r.actor, r.p); !errors.Is(err, r.want) {
			t.Errorf("%s: got %v, want %v", r.name, err, r.want)
		}
	}
}

// TestProfileRules: the visibility follows the primary address, a status
// may be set and cleared, and several social accounts are added and removed
// at once, five being too many.
func TestProfileRules(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "bob@acme.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic})
	w.do("bob", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: orgdomain.EmailPrivate})
	w.do("bob", orgdomain.UserEmailSet{Login: "bob", Email: "BOB@acme.test", Verified: true})
	if err := w.try("bob", orgdomain.UserEmailVisibilitySet{Login: "bob", Visibility: orgdomain.EmailPublic}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("the primary address told again as not primary: %v", err)
	}
	w.do("bob", orgdomain.UserStatusChanged{Login: "bob", LimitedAvailability: true})
	w.do("bob", orgdomain.UserStatusChanged{Login: "bob"})

	w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob", "https://github.blog", "https://bsky.app/profile/bob"}})
	if err := w.try("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://reddit.com/u/bob", "https://twitch.tv/bob"}}); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("a fifth account in a list: %v", err)
	}
	if err := w.try("bob", orgdomain.SocialAccountRemoved{Login: "bob", URLs: []string{"https://X.COM/bob", "https://reddit.com/u/bob"}}); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("removing one linked and one not: %v", err)
	}
	w.do("bob", orgdomain.SocialAccountRemoved{Login: "bob", URLs: []string{"https://X.COM/bob", "https://github.blog"}})
	w.do("bob", orgdomain.SocialAccountAdded{Login: "bob", URLs: []string{"https://x.com/bob", "https://reddit.com/u/bob", "https://twitch.tv/bob"}})
}
