package hookdomain_test

import (
	"bytes"
	"encoding/json"
	"errors"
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
	for name, tc := range map[string]struct {
		ask   eventlog.Draft
		class error
		want  string
	}{
		"by a bot":                {ask: eventlog.By("bot[bot]", hookdomain.RedeliveryRequested{Delivery: 1001})},
		"by a user":               {eventlog.By("alice", hookdomain.RedeliveryRequested{Delivery: 1001}), eventlog.ErrNotAllowed, `as its bot, not "alice"`},
		"by the harness":          {eventlog.By("twin", hookdomain.RedeliveryRequested{Delivery: 1001}), eventlog.ErrNotAllowed, `as its bot, not "twin"`},
		"through an installation": {eventlog.Draft{Actor: "bot[bot]", Installation: 1, Payload: hookdomain.RedeliveryRequested{Delivery: 1001}}, eventlog.ErrNotAllowed, "not through an installation"},
		"of a later one":          {eventlog.By("bot[bot]", hookdomain.RedeliveryRequested{Delivery: 2001}), eventlog.ErrReference, "webhook delivery 2001"},
		"of nothing":              {eventlog.By("bot[bot]", hookdomain.RedeliveryRequested{Delivery: -1}), eventlog.ErrReference, "webhook delivery -1"},
	} {
		clk, err := clock.NewManual(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		s := domainstest.New(t, clk, domains.Modules()...)
		if _, err := s.Tell(eventlog.By("alice", orgdomain.UserCreated{Login: "alice"})); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Tell(tc.ask); !errors.Is(err, tc.class) || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
