package hookdomain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const alice = "alice@acme.test"

// told is acme with one webhook, and what more is told.
func told(more func(w *story.World)) error {
	w := story.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).User(alice, "Alice").User("bob@acme.test", "Bob")
	w.Organization("acme", "Acme", alice).Webhook("http://127.0.0.1:1/", "t", hookdomain.EventPing)
	more(w)
	return w.Err() //nolint:wrapcheck // for the test to see
}

// TestServices: what of a service there is to be, for what is done to it.
func TestServices(t *testing.T) {
	t.Parallel()
	first, second := hookdomain.ServiceRef{Organization: "acme", Service: 1}, hookdomain.ServiceRef{Organization: "acme", Service: 2}
	for name, c := range map[string]struct {
		more func(w *story.World)
		want error
	}{
		"one that is there": {func(w *story.World) {
			w.Do(alice, hookdomain.ServiceDisabled{ServiceRef: first}).Do(alice, hookdomain.ServiceUpdated{ServiceRef: first, URL: new("http://x/")}).Do(alice, hookdomain.ServiceEnabled{ServiceRef: first})
		}, nil},
		"a number is never another's": {func(w *story.World) {
			w.Do(alice, hookdomain.ServiceDeleted{ServiceRef: first})
			w.TheOrganization("acme", alice).Webhook("http://x/", "t", hookdomain.EventPing)
			w.Do(alice, hookdomain.ServiceDisabled{ServiceRef: second})
		}, nil},
		"one that isn't": {func(w *story.World) { w.Do(alice, hookdomain.ServiceDisabled{ServiceRef: second}) }, eventlog.ErrReference},
		"one that is gone": {func(w *story.World) {
			w.Do(alice, hookdomain.ServiceDeleted{ServiceRef: first}).Do(alice, hookdomain.ServiceDeleted{ServiceRef: first})
		}, eventlog.ErrReference},
		"on already": {func(w *story.World) { w.Do(alice, hookdomain.ServiceEnabled{ServiceRef: first}) }, eventlog.ErrInvalid},
		"off already": {func(w *story.World) {
			w.Do(alice, hookdomain.ServiceDisabled{ServiceRef: first}).Do(alice, hookdomain.ServiceDisabled{ServiceRef: first})
		}, eventlog.ErrInvalid},
		"by somebody else":   {func(w *story.World) { w.Do("bob@acme.test", hookdomain.ServiceDisabled{ServiceRef: first}) }, eventlog.ErrNotAllowed},
		"changed to nothing": {func(w *story.World) { w.Do(alice, hookdomain.ServiceUpdated{ServiceRef: first, URL: new("")}) }, eventlog.ErrInvalid},
	} {
		if err := told(c.more); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
