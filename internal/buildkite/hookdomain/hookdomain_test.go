package hookdomain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const alice = "alice@acme.test"

// seed is acme with one webhook, and what more is told.
func seed(t *testing.T, more func(w *story.World)) (string, error) {
	t.Helper()
	w := story.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).User(alice, "Alice").User("bob@acme.test", "Bob")
	w.Organization("acme", "Acme", alice).Webhook("http://127.0.0.1:1/", "t", hookdomain.EventPing)
	if more != nil {
		more(w)
	}
	out, err := w.JSONL()
	return string(out), err
}

// TestAttempts: what can be said to have come of a webhook.
func TestAttempts(t *testing.T) {
	t.Parallel()
	log, err := seed(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	attempt := func(actor, payload string) string {
		return `{"at":"2026-01-01T00:01:00Z","actor":"` + actor + `","type":"webhook_delivery_attempted","payload":` + payload + "}\n"
	}
	const ok = `{"delivery":4001,"ended":"answered","status":200,"duration":0}`
	for name, c := range map[string]struct {
		lines string
		want  error
	}{
		"answered":             {attempt("twin", ok), nil},
		"not text":             {attempt("twin", `{"delivery":4001,"ended":"answered","status":200,"body_base64":"/w==","cut":true,"duration":3}`), nil},
		"timed out":            {attempt("twin", `{"delivery":4001,"ended":"timed_out","duration":10}`), nil},
		"by a user":            {attempt(alice, ok), eventlog.ErrNotAllowed},
		"twice":                {attempt("twin", ok) + attempt("twin", ok), eventlog.ErrExists},
		"of none":              {attempt("twin", strings.Replace(ok, "4001", "0", 1)), eventlog.ErrReference},
		"an unknown end":       {attempt("twin", `{"delivery":4001,"ended":"lost","duration":0}`), eventlog.ErrInvalid},
		"no status":            {attempt("twin", `{"delivery":4001,"ended":"answered","duration":0}`), eventlog.ErrInvalid},
		"a status of nobody's": {attempt("twin", `{"delivery":4001,"ended":"refused","status":500,"duration":0}`), eventlog.ErrInvalid},
		"two bodies":           {attempt("twin", `{"delivery":4001,"ended":"answered","status":200,"body":"x","body_base64":"/w==","duration":0}`), eventlog.ErrInvalid},
		"back in time":         {attempt("twin", `{"delivery":4001,"ended":"refused","duration":-1}`), eventlog.ErrInvalid},
	} {
		clk, err := clock.NewManual(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(log + c.lines)})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if err == nil {
			_ = tw.Close()
		}
	}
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
		if _, err := seed(t, c.more); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
