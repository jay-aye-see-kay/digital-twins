package ratelimit_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// rows are a state's, outside a request.
type rows struct{ *projection.Projection }

func (r rows) UseUp(fn func(tx projection.Tx) error) error {
	return r.Atomically(fn) //nolint:wrapcheck // for the test to see
}

func TestTwoUsersShareTheirOrganizationsLimit(t *testing.T) {
	t.Parallel()
	p, err := projection.New(ratelimit.Module())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close() //nolint:errcheck // a test's
	l := ratelimit.New(rows{p})
	request := func(at time.Time, organization, user int64, counts bool) (rest, restUser ratelimit.Limit) {
		t.Helper()
		rest, restUser, err := l.Request(at, organization, user, 3, 2, counts)
		if err != nil {
			t.Fatal(err)
		}
		return rest, restUser
	}
	at := time.Date(2026, 1, 1, 0, 0, 18, 0, time.UTC)
	const acme, other, alice, bob = 1, 2, 3, 4
	if rest, user := request(at, acme, alice, false); rest.Current != 0 || user.Current != 0 {
		t.Errorf("one that doesn't count: %+v, %+v", rest, user)
	}
	for range 2 {
		request(at, acme, alice, true)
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
		rest, user := request(c.at, c.organization, c.user, true)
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
