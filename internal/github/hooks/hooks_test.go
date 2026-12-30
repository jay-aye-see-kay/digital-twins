package hooks_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/hooks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestAResponseIsSavedExactly, text or not.
func TestAResponseIsSavedExactly(t *testing.T) {
	t.Parallel()
	for _, body := range [][]byte{nil, []byte("<ok> & \x00"), {0xff, 0x00, 'a'}} {
		p := hooks.DeliveryAttempted{
			Delivery: 1001, Status: hooks.StatusOK, StatusCode: 204,
			Response: hooks.NewResponse([]hooks.Header{{Name: "A", Value: "1"}, {Name: "A", Value: "2"}}, body, true),
		}
		saved, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var again hooks.DeliveryAttempted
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
		ask   write.Draft
		class error
		want  string
	}{
		"by a bot":                {ask: write.By("bot[bot]", hooks.RedeliveryRequested{Delivery: 1001})},
		"by a user":               {write.By("alice", hooks.RedeliveryRequested{Delivery: 1001}), write.ErrNotAllowed, `as its bot, not "alice"`},
		"by the harness":          {write.By("twin", hooks.RedeliveryRequested{Delivery: 1001}), write.ErrNotAllowed, `as its bot, not "twin"`},
		"through an installation": {write.Draft{Actor: "bot[bot]", Installation: 1, Payload: hooks.RedeliveryRequested{Delivery: 1001}}, write.ErrNotAllowed, "not through an installation"},
		"of a later one":          {write.By("bot[bot]", hooks.RedeliveryRequested{Delivery: 2001}), write.ErrReference, "webhook delivery 2001"},
		"of nothing":              {write.By("bot[bot]", hooks.RedeliveryRequested{Delivery: -1}), write.ErrReference, "webhook delivery -1"},
	} {
		clk, err := clock.NewManual(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		s := domainstest.New(t, clk, domains.Modules()...)
		if _, err := s.Tell(write.By("alice", orgdomain.UserCreated{Login: "alice"})); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Tell(tc.ask); !errors.Is(err, tc.class) || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
