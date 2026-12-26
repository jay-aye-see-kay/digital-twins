package ratelimit_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
)

func TestTwoUsersShareTheirOrganizationsLimit(t *testing.T) {
	t.Parallel()
	l := ratelimit.New()
	at := time.Date(2026, 1, 1, 0, 0, 18, 0, time.UTC)
	const acme, other, alice, bob = 1, 2, 3, 4
	if rest, user := l.Request(at, acme, alice, 3, 2, false); rest.Current != 0 || user.Current != 0 {
		t.Errorf("one that doesn't count: %+v, %+v", rest, user)
	}
	for range 2 {
		l.Request(at, acme, alice, 3, 2, true)
	}
	for _, c := range []struct {
		name                   string
		at                     time.Time
		organization, user     int64
		current, userCurrent   int
		reset                  int
		exceeded, userExceeded bool
	}{
		{"a third of hers is refused, and counts", at, acme, alice, 3, 3, 42, false, true},
		{"which leaves him none", at, acme, bob, 4, 1, 42, true, false},
		{"another organization has its own", at, other, alice, 1, 1, 42, false, false},
		{"the last second of the minute", at.Add(41 * time.Second), acme, bob, 5, 2, 1, true, false},
		{"a new minute", at.Add(42 * time.Second), acme, alice, 1, 1, 60, false, false},
	} {
		rest, user := l.Request(c.at, c.organization, c.user, 3, 2, true)
		if want := (ratelimit.Limit{Limit: 3, Current: c.current, Reset: c.reset}); rest != want || rest.Exceeded() != c.exceeded {
			t.Errorf("%s: the organization's %+v, want %+v", c.name, rest, want)
		}
		if want := (ratelimit.Limit{Limit: 2, Current: c.userCurrent, Reset: c.reset}); user != want || user.Exceeded() != c.userExceeded {
			t.Errorf("%s: the user's %+v, want %+v", c.name, user, want)
		}
		if rest.Remaining() != max(0, 3-c.current) {
			t.Errorf("%s: %d remain", c.name, rest.Remaining())
		}
	}
}
