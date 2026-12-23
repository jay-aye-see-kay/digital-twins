package hookdomain_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
)

const user = `{"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{"login":"alice"}}` + "\n"

func load(t *testing.T, lines string) (*eventlog.Log, error) {
	t.Helper()
	clk, err := clock.NewStep(time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.Load(strings.NewReader(user+lines), clk, domains.All)
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}
	return l, nil
}

func attempt(at, actor, payload string) string {
	return fmt.Sprintf(`{"at":"2026-01-01T00:%sZ","actor":%q,"type":"webhook_delivery_attempted","payload":%s}`+"\n", at, actor, payload)
}

// TestWhatAnAttemptMayBe: an attempt whose parts disagree, whose delivery has
// no cause or that has had one, or that is dated ahead, is refused by name.
func TestWhatAnAttemptMayBe(t *testing.T) {
	t.Parallel()
	const ok = `{"delivery":1001,"status":"OK","status_code":200,"duration":0,"response":{}}`
	for name, tc := range map[string]struct {
		lines string
		class error
		want  string
	}{
		"answered":   {lines: attempt("00:05", "twin", ok)},
		"refused":    {lines: attempt("00:05", "twin", `{"delivery":1001,"status":"failed to connect to network","status_code":502,"duration":3}`)},
		"a redirect": {lines: attempt("00:05", "twin", `{"delivery":1001,"status_code":302,"duration":0,"response":{}}`)},
		"no answer":  {lines: attempt("00:05", "twin", `{"delivery":1001,"duration":0}`)},
		"timed out":  {lines: attempt("00:15", "twin", `{"delivery":1001,"status":"timed out","duration":10}`)},
		"timed out with a code": {
			attempt("00:15", "twin", `{"delivery":1001,"status":"timed out","status_code":504,"duration":10}`), eventlog.ErrInvalid, "want none and 10",
		},
		"timed out early": {attempt("00:15", "twin", `{"delivery":1001,"status":"timed out","duration":9}`), eventlog.ErrInvalid, "duration 9"},
		"by a user":       {attempt("00:05", "alice", ok), eventlog.ErrNotAllowed, "only the harness"},
		"twice":           {attempt("00:05", "twin", ok) + attempt("00:05", "twin", ok), eventlog.ErrExists, "delivery 1001 has had its one attempt"},
		"of a later one":  {attempt("00:05", "twin", strings.Replace(ok, "1001", "2001", 1)), eventlog.ErrReference, "webhook delivery 2001"},
		"in the future":   {attempt("02:00", "twin", ok), eventlog.ErrInvalid, "can't be scheduled"},
		"a wrong status":  {attempt("00:05", "twin", strings.Replace(ok, "200", "500", 1)), eventlog.ErrInvalid, `want "invalid HTTP response"`},
		"a redirect with a status": {
			attempt("00:05", "twin", strings.Replace(ok, "200", "302", 1)), eventlog.ErrInvalid, `want ""`,
		},
		"success unanswered": {attempt("00:05", "twin", `{"delivery":1001,"status":"OK","status_code":200,"duration":0}`), eventlog.ErrInvalid, "needs a response"},
		"an unknown status":  {attempt("00:05", "twin", `{"delivery":1001,"status":"lost","duration":0}`), eventlog.ErrInvalid, "isn't one GitHub documents"},
		"a code alone":       {attempt("00:05", "twin", `{"delivery":1001,"status_code":502,"duration":0}`), eventlog.ErrInvalid, "neither"},
		"back in time":       {attempt("00:05", "twin", `{"delivery":1001,"duration":-1}`), eventlog.ErrInvalid, "duration is -1"},
	} {
		_, err := load(t, tc.lines)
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
	l, err := load(t, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = l.Append(eventlog.Draft{Actor: "twin", At: time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), Payload: hookdomain.DeliveryAttempted{Delivery: 1001}})
	if !errors.Is(err, eventlog.ErrInvalid) || len(l.Pending()) != 0 {
		t.Errorf("appended for later: %v, %d scheduled", err, len(l.Pending()))
	}
}

// TestAResponseIsSavedExactly, text or not.
func TestAResponseIsSavedExactly(t *testing.T) {
	t.Parallel()
	for _, body := range [][]byte{nil, []byte("<ok> & \x00"), {0xff, 0x00, 'a'}} {
		l, err := load(t, "")
		if err != nil {
			t.Fatal(err)
		}
		r := hookdomain.NewResponse([]hookdomain.Header{{Name: "A", Value: "1"}, {Name: "A", Value: "2"}}, body, true)
		if _, err := l.Append(eventlog.Draft{Actor: "twin", Payload: hookdomain.DeliveryAttempted{
			Delivery: 1001, Status: hookdomain.StatusOK, StatusCode: 204, Response: r,
		}}); err != nil {
			t.Fatal(err)
		}
		var saved bytes.Buffer
		if err := l.Save(&saved); err != nil {
			t.Fatal(err)
		}
		again, err := load(t, strings.TrimPrefix(saved.String(), saved.String()[:strings.Index(saved.String(), "\n")+1]))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(again.Events(), l.Events()) || !bytes.Equal(r.Bytes(), body) {
			t.Errorf("%q: %+v, want %+v", body, again.Events()[1], l.Events()[1])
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
		line  string
		class error
		want  string
	}{
		"by a bot":                {line: ask("00:05", "bot[bot]", "", 1001)},
		"by a user":               {ask("00:05", "alice", "", 1001), eventlog.ErrNotAllowed, `as its bot, not "alice"`},
		"by the harness":          {ask("00:05", "twin", "", 1001), eventlog.ErrNotAllowed, `as its bot, not "twin"`},
		"through an installation": {ask("00:05", "bot[bot]", `,"installation":1`, 1001), eventlog.ErrNotAllowed, "not through an installation"},
		"of a later one":          {ask("00:05", "bot[bot]", "", 2001), eventlog.ErrReference, "webhook delivery 2001"},
		"of nothing":              {ask("00:05", "bot[bot]", "", -1), eventlog.ErrReference, "webhook delivery -1"},
		"in the future":           {ask("02:00", "bot[bot]", "", 1001), eventlog.ErrInvalid, "can't be scheduled"},
	} {
		if _, err := load(t, tc.line); !errors.Is(err, tc.class) || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
