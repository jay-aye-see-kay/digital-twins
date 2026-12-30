package hookdomain_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

func user() []eventlog.Draft {
	return []eventlog.Draft{eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "alice"}}}
}

// tell has a twin with one user do the lines.
func tell(t *testing.T, lines string) error {
	t.Helper()
	clk, err := clock.NewManual(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	s := domainstest.New(t, clk, domains.Modules()...)
	for line := range strings.Lines(user + lines) {
		ev, err := s.Proj.Types().Decode([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Tell(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, At: ev.At, Payload: ev.Payload}); err != nil {
			return err //nolint:wrapcheck // for the test to see
		}
	}
	return nil
}

func attempt(at, actor, payload string) string {
	return fmt.Sprintf(`{"at":"2026-01-01T00:%sZ","actor":%q,"type":"webhook_delivery_attempted","payload":%s}`+"\n", at, actor, payload)
}

// TestWhatAnAttemptMayBe: an attempt whose parts disagree, or whose delivery has no cause, is
// refused by name. A second one is refused by the outbox.
func TestWhatAnAttemptMayBe(t *testing.T) {
	t.Parallel()
	const ok = `{"delivery":1001,"status":"OK","status_code":200,"duration":0,"response":{}}`
	for name, tc := range map[string]struct {
		lines []eventlog.Draft
		class error
		want  string
	}{
		"answered":   {lines: []eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: hookdomain.StatusOK, StatusCode: 200, Response: &hookdomain.Response{}}}}},
		"refused":    {lines: []eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: hookdomain.StatusRefused, StatusCode: 502, Duration: 3}}}},
		"a redirect": {lines: []eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, StatusCode: 302, Response: &hookdomain.Response{}}}}},
		"no answer":  {lines: []eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001}}}},
		"timed out":  {lines: []eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 15, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: hookdomain.StatusTimedOut, Duration: 10}}}},
		"timed out with a code": {
			[]eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 15, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: hookdomain.StatusTimedOut, StatusCode: 504, Duration: 10}}}, eventlog.ErrInvalid, "want none and 10",
		},
		"timed out early": {[]eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 15, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: hookdomain.StatusTimedOut, Duration: 9}}}, eventlog.ErrInvalid, "duration 9"},
		"by a user":       {[]eventlog.Draft{eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: hookdomain.StatusOK, StatusCode: 200, Response: &hookdomain.Response{}}}}, eventlog.ErrNotAllowed, "only the harness"},
		"of a later one":  {attempt("00:05", "twin", strings.Replace(ok, "1001", "2001", 1)), eventlog.ErrReference, "webhook delivery 2001"},
		"a wrong status":  {attempt("00:05", "twin", strings.Replace(ok, "200", "500", 1)), eventlog.ErrInvalid, `want "invalid HTTP response"`},
		"a redirect with a status": {
			attempt("00:05", "twin", strings.Replace(ok, "200", "302", 1)), eventlog.ErrInvalid, `want ""`,
		},
		"success unanswered": {[]eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: hookdomain.StatusOK, StatusCode: 200}}}, eventlog.ErrInvalid, "needs a response"},
		"an unknown status":  {[]eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Status: "lost"}}}, eventlog.ErrInvalid, "isn't one GitHub documents"},
		"a code alone":       {[]eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, StatusCode: 502}}}, eventlog.ErrInvalid, "neither"},
		"back in time":       {[]eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001, Duration: -1}}}, eventlog.ErrInvalid, "duration is -1"},
	} {
		err := tell(t, tc.lines...)
		if tc.class == nil {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if !errors.Is(err, tc.class) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// TestAResponseIsSavedExactly, text or not.
func TestAResponseIsSavedExactly(t *testing.T) {
	t.Parallel()
	for _, body := range [][]byte{nil, []byte("<ok> & \x00"), {0xff, 0x00, 'a'}} {
		p := hookdomain.DeliveryAttempted{
			Delivery: 1001, Status: hookdomain.StatusOK, StatusCode: 204,
			Response: hookdomain.NewResponse([]hookdomain.Header{{Name: "A", Value: "1"}, {Name: "A", Value: "2"}}, body, true),
		}
		saved, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var again hookdomain.DeliveryAttempted
		if err := json.Unmarshal(saved, &again); err != nil || !reflect.DeepEqual(again, p) || !bytes.Equal(p.Response.Bytes(), body) {
			t.Errorf("%q: %+v, want %+v (%v)", body, again, p, err)
		}
	}
}

// TestWhoMayAskForARedelivery: an App's bot, as itself, now, of a delivery an
// earlier event may have caused. Whether there is one is the webhook outbox's to
// say (internal/twin).
func TestWhoMayAskForARedelivery(t *testing.T) {
	t.Parallel()
	ask := func(at, actor, more string, delivery int64) string {
		return fmt.Sprintf(`{"at":"2026-01-01T00:%sZ","actor":%q%s,"type":"webhook_redelivery_requested","payload":{"delivery":%d}}`+"\n", at, actor, more, delivery)
	}
	for name, tc := range map[string]struct {
		line  []eventlog.Draft
		class error
		want  string
	}{
		"by a bot":                {line: []eventlog.Draft{eventlog.Draft{Actor: "bot[bot]", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.RedeliveryRequested{Delivery: 1001}}}},
		"by a user":               {[]eventlog.Draft{eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.RedeliveryRequested{Delivery: 1001}}}, eventlog.ErrNotAllowed, `as its bot, not "alice"`},
		"by the harness":          {[]eventlog.Draft{eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.RedeliveryRequested{Delivery: 1001}}}, eventlog.ErrNotAllowed, `as its bot, not "twin"`},
		"through an installation": {[]eventlog.Draft{eventlog.Draft{Actor: "bot[bot]", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Installation: 1, Payload: hookdomain.RedeliveryRequested{Delivery: 1001}}}, eventlog.ErrNotAllowed, "not through an installation"},
		"of a later one":          {[]eventlog.Draft{eventlog.Draft{Actor: "bot[bot]", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.RedeliveryRequested{Delivery: 2001}}}, eventlog.ErrReference, "webhook delivery 2001"},
		"of nothing":              {[]eventlog.Draft{eventlog.Draft{Actor: "bot[bot]", At: time.Date(2026, 1, 1, 0, 0, 5, 0, time.UTC), Payload: hookdomain.RedeliveryRequested{Delivery: -1}}}, eventlog.ErrReference, "webhook delivery -1"},
	} {
		if err := tell(t, tc.line...); !errors.Is(err, tc.class) || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
