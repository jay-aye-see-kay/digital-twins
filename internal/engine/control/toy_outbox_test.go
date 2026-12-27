package control_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The toy with an outbox (internal/engine/outbox): a ring owes the chime a webhook
// signed with a time in it, an answered door owes another service's API a call with a
// token, and what a missed bell sends nobody knows. A chime that fails is tried once
// more, ten seconds later.

// phoned is what came of a call, in the toy's own words.
type phoned struct {
	Call   int64  `json:"call"`
	Ended  string `json:"ended"`
	Code   int    `json:"code,omitempty"`
	Answer string `json:"answer,omitempty"`
}

func (phoned) EventType() eventlog.Type { return "phoned" }
func (phoned) SelfRecorded()            {}
func (phoned) Unscheduled()             {}
func (phoned) Unstepped()               {}
func (p phoned) AttemptOf() int64       { return p.Call }

// phones is phoned's domain, and its projection, which keeps nothing.
type phones struct{}

func (phones) Payloads() []eventlog.Payload { return []eventlog.Payload{phoned{}} }
func (phones) Check(eventlog.Event) error   { return nil }
func (phones) Apply(eventlog.Event)         {}
func (phones) Name() string                 { return "phones" }
func (phones) Types() []eventlog.Type       { return []eventlog.Type{"phoned"} }
func (phones) Schema() []string             { return nil }
func (phones) Systems() []projection.System { return nil }

// phonesModule is the module: both have an Apply.
type phonesModule struct{ phones }

func (phonesModule) Apply(context.Context, *sql.Tx, eventlog.Event) error { return nil }

const (
	chimeSecret = "ding"
	apiToken    = "fake-token-chime"
)

// calling is what the toy knows a call by.
type calling struct {
	Door  string `json:"door"`
	Again bool   `json:"again,omitempty"`
}

// callRules are the toy's outbox.Rules: base is where everyone it calls is.
type callRules struct {
	base string
	box  *outbox.Outbox
	// fault is that of a numbered door's calls.
	fault *outbox.Fault
}

func (r *callRules) Owes(ev eventlog.Event) ([]outbox.Call, error) {
	switch p := ev.Payload.(type) {
	case bellRung:
		if n, err := strconv.Atoi(p.Door); err == nil { // a door with a number wakes as many
			return slices.Repeat([]outbox.Call{{URL: r.base + "/chime", Due: ev.At, Fault: r.fault, About: calling{Door: p.Door}}}, n), nil
		}
		body := fmt.Sprintf(`{"door":%q}`, p.Door)
		return []outbox.Call{{
			URL: r.base + "/chime", Body: []byte(body), Due: ev.At, About: calling{Door: p.Door},
			Stamp: func(at time.Time, body []byte) []outbox.Header {
				stamp := strconv.FormatInt(at.Unix(), 10)
				return []outbox.Header{{Name: "X-Chime-Signature", Value: "timestamp=" + stamp + ",signature=" + chimeSign(stamp, string(body))}}
			},
		}}, nil
	case bellAnswered:
		return []outbox.Call{{
			URL: r.base + "/api/doors/" + p.Door, Body: []byte(`{"state":"answered"}`), Due: ev.At, About: calling{Door: p.Door},
			Headers: []outbox.Header{{Name: "Authorization", Value: "Bearer " + apiToken}, {Name: "Content-Type", Value: "application/json"}},
		}}, nil
	case bellMissed:
		return []outbox.Call{{Due: ev.At, Reason: "nobody knows what a missed bell sends", About: calling{Door: p.Door}}}, nil
	case phoned:
		c, _, err := r.box.Find(p.Call)
		if err != nil {
			return nil, err //nolint:wrapcheck // for the test to see
		}
		if about, ok := c.About.(calling); ok && p.Code >= 500 && !about.Again {
			about.Again = true
			return []outbox.Call{{URL: c.URL, Headers: c.Headers, Body: c.Body, Stamp: c.Stamp, Due: ev.At.Add(10 * time.Second), About: about}}, nil
		}
	}
	return nil, nil
}

func (*callRules) Attempt(call int64, o outbox.Outcome) outbox.Attempt {
	ended := map[outbox.End]string{outbox.Answered: "answered", outbox.Refused: "nobody home", outbox.TimedOut: "gave up"}[o.End]
	return phoned{Call: call, Ended: ended, Code: o.Code, Answer: string(o.Body)}
}

func chimeSign(stamp, body string) string {
	mac := hmac.New(sha256.New, []byte(chimeSecret))
	mac.Write([]byte(stamp + "." + body))
	return hex.EncodeToString(mac.Sum(nil))
}

type callingToy struct {
	*engine.Shell

	box   *outbox.Outbox
	rules *callRules
	h     http.Handler
}

func newCallingToy(t *testing.T, clk *clock.Clock, seed, base string) *callingToy {
	t.Helper()
	rules := &callRules{base: base}
	var err error
	if rules.box, err = outbox.New(rules, outbox.Config{Clock: clk, Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	s, held, err := engine.New(engine.Config{
		Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(seed),
		Domains: func() []eventlog.Domain { return append(newDoorbells(), phones{}) }, Modules: []projection.Module{doors{}, phonesModule{}},
		Around: func(*projection.Projection) (before, after []eventlog.Observer, err error) {
			return nil, []eventlog.Observer{rules.box}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rules.box.Loaded(held)
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return &callingToy{Shell: s, box: rules.box, rules: rules, h: control.New(s, rules.box.Routes(func(c outbox.Call, whole bool) any {
		shown := map[string]any{"id": c.ID, "state": c.State, "about": c.About}
		if whole {
			shown["body"], shown["reason"] = string(c.Body), c.Reason
		}
		if c.Recorded != nil {
			shown["came"] = c.Recorded.Payload
		}
		return shown
	}))}
}

// called is who the toy calls, on both ends of its two kinds of call.
type called struct {
	t   *testing.T
	url string

	mu     sync.Mutex
	got    []string
	stamps []string // of the chimes
	answer func(path string) (status int, body string)
}

func newCalled(t *testing.T) *called {
	t.Helper()
	c := &called{t: t, answer: func(string) (int, string) { return http.StatusOK, "" }}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	c.url = srv.URL
	return c
}

func (c *called) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		c.t.Error(err)
	}
	if r.URL.Path == "/chime" {
		stamp, sign, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("X-Chime-Signature"), "timestamp="), ",signature=")
		if sign != chimeSign(stamp, string(body)) {
			c.t.Errorf("signature %q of %s", r.Header.Get("X-Chime-Signature"), body)
		}
	} else if got := r.Header.Get("Authorization"); got != "Bearer "+apiToken {
		c.t.Errorf("credential %q", got)
	}
	c.mu.Lock()
	if stamp, ok := strings.CutPrefix(r.Header.Get("X-Chime-Signature"), "timestamp="); ok {
		c.stamps = append(c.stamps, strings.SplitN(stamp, ",", 2)[0])
	}
	c.got = append(c.got, r.Method+" "+r.URL.Path+" "+string(body))
	answer := c.answer
	c.mu.Unlock()
	status, text := answer(r.URL.Path)
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

func (c *called) received() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.got)
}

const (
	frontDoor = `{"actor":"owner","type":"door_added","payload":{"door":"front"}}`
	ringFront = `{"actor":"visitor","type":"bell_rung","payload":{"door":"front"}}`
	openFront = `{"actor":"owner","type":"bell_answered","payload":{"door":"front"}}`
)

// TestToyOutbox: a twin with rules of its own owes calls with its own signature or
// credential, records what came of each in its own event, and follows a failure with
// what its rules say. Its saved log makes the same again, and calls nobody.
func TestToyOutbox(t *testing.T) {
	t.Parallel()
	they := newCalled(t)
	fails := true
	they.answer = func(path string) (int, string) {
		if path == "/chime" && fails {
			fails = false
			return http.StatusServiceUnavailable, "out of puff"
		}
		return http.StatusCreated, "ding"
	}
	tw := newCallingToy(t, stepFrom(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), "", they.url)
	c := caller{t, tw.h}
	c.want(200, `bell_answered`, "POST", "/_twin/events", frontDoor+"\n"+ringFront+"\n"+openFront)
	c.want(200, `{"settled":false,"next_due":"2026-01-01T00:00:01Z","deliveries":[{"about":{"door":"front"},"body":"{\"door\":\"front\"}","id":2001,"reason":"","state":"owed"},{"about":{"door":"front"},"body":"{\"state\":\"answered\"}","id":3001,`,
		"GET", "/_twin/webhooks", "")

	// The chime fails, which its attempt makes another call of, due later.
	c.want(200, `{"delivered":[{"about":{"door":"front"},"came":{"call":2001,"ended":"answered","code":503,"answer":"out of puff"},"id":2001,"state":"attempted"},{"about":{"door":"front"},"came":{"call":3001,"ended":"answered","code":201,"answer":"ding"},"id":3001,"state":"attempted"}],"settled":false,"next_due":"2026-01-01T00:00:13Z","withheld":[],"blocked":[],"seq":5}`,
		"POST", "/_twin/webhooks/deliver", "")
	c.want(200, `"settled":false`, "POST", "/_twin/webhooks/deliver", "")
	c.want(200, ``, "POST", "/_twin/clock", `{"advance":"10s"}`)
	c.want(200, `"delivered":[{"about":{"door":"front","again":true},"came":{"call":4001,`, "POST", "/_twin/webhooks/deliver", "")
	want := []string{`POST /chime {"door":"front"}`, `POST /api/doors/front {"state":"answered"}`, `POST /chime {"door":"front"}`}
	if got := they.received(); !slices.Equal(got, want) {
		t.Errorf("called %q, want %q", got, want)
	}
	// A chime says when it was sent, and not when its bell was rung, at 1767225601: two
	// seconds after, as the door had been opened, and again ten seconds after that failed.
	if want := []string{"1767225603", "1767225613"}; !slices.Equal(they.stamps, want) {
		t.Errorf("the chimes are stamped %q, want %q", they.stamps, want)
	}

	// One that the toy can't make is listed and not sent.
	c.want(200, ``, "POST", "/_twin/events", ringFront)
	c.want(200, ``, "POST", "/_twin/webhooks/deliver", "")
	c.want(200, ``, "POST", "/_twin/clock", `{"advance":"2m"}`)
	c.want(200, `"withheld":[{`, "POST", "/_twin/webhooks/wait", `{"settled":true,"timeout":1}`)
	c.want(422, `only the twin records this event`, "POST", "/_twin/events", `{"actor":"twin","type":"phoned","payload":{"call":2001,"ended":"answered"}}`)

	c.want(200, ``, "POST", "/_twin/events", ringFront) // left owed
	replaysTheSame(t, tw, they)
	listsAPage(c)
}

// TestToyOwesTooMany: an event that owes more calls than it has IDs for breaks nothing. The
// last of them says how many aren't sent, a load makes the same, and the next event's have
// IDs of their own.
func TestToyOwesTooMany(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		doors       string
		twice       bool
		made, stand int // the calls, and how many the last stands for, 0 for none
	}{
		{"999", false, 999, 0}, {"1000", false, 999, 2}, {"5000", false, 999, 4002},
		{"499", true, 998, 0}, {"500", true, 999, 1}, {"501", true, 999, 2},
	} {
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		tw := newCallingToy(t, stepFrom(t, start), "", "http://127.0.0.1:9")
		if c.twice {
			tw.rules.fault = &outbox.Fault{ID: 1, Effect: outbox.Duplicate}
		}
		numbered := func(s string) string { return strings.ReplaceAll(s, "front", c.doors) }
		if _, _, err := tw.Append(strings.NewReader(numbered(frontDoor + "\n" + ringFront + "\n" + ringFront))); err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		calls, err := tw.box.Read()
		if err != nil || len(calls) != 2*c.made {
			t.Fatalf("%+v: %d calls, %v", c, len(calls), err)
		}
		for i, call := range calls {
			if want := int64(2+i/c.made)*1000 + int64(i%c.made) + 1; call.ID != want {
				t.Fatalf("%+v: call %d has the ID %d, want %d", c, i, call.ID, want)
			}
		}
		last := calls[c.made-1]
		if stands := strings.Contains(last.Reason, fmt.Sprintf("the last %d of the %s", c.stand, c.doors)); stands != (c.stand > 0) || stands != (last.State == outbox.Withheld) || stands && !strings.HasPrefix(last.Reason, outbox.PastLimit) {
			t.Errorf("%+v: the last is %s: %q", c, last.State, last.Reason)
		}
		if st := tw.Status(); st.Broken != nil {
			t.Errorf("%+v: %v", c, st.Broken)
		}
	}
}

// listsAPage asks for some of the calls, of which there are 2001, 3001, 4001 (the chime's
// second), 7001, one withheld and one owed. What is settled is said of them all.
func listsAPage(c caller) {
	c.t.Helper()
	ids := func(query, contains string) (out []int64) {
		c.t.Helper()
		var page struct {
			Deliveries []struct {
				ID   int64   `json:"id"`
				Body *string `json:"body"`
			} `json:"deliveries"`
		}
		if err := json.Unmarshal([]byte(c.want(200, contains, "GET", "/_twin/webhooks"+query, "")), &page); err != nil {
			c.t.Fatal(err)
		}
		for _, d := range page.Deliveries {
			out = append(out, d.ID)
		}
		return out
	}
	all := ids("", `{"settled":false,"next_due":"`)
	if len(all) != 6 {
		c.t.Fatalf("the calls are %v", all)
	}
	for _, one := range []struct {
		query, contains string
		want            []int64
	}{
		{"?limit=2", fmt.Sprintf(`"next_after":%d}`, all[1]), all[:2]},
		{fmt.Sprintf("?limit=2&after=%d", all[1]), fmt.Sprintf(`"next_after":%d}`, all[3]), all[2:4]},
		{fmt.Sprintf("?limit=2&after=%d", all[3]), `]}`, all[4:]},
		{fmt.Sprintf("?after=%d", all[5]), `{"settled":false,"next_due":"2026-`, nil},
		{"?after=9223372036854775807", `"deliveries":[]}`, nil},
		{"?after=1", ``, all},
		{"?state=owed", `"state":"owed"`, all[5:]},
		{"?state=owed,withheld&limit=1", `"next_after"`, all[4:5]},
	} {
		if got := ids(one.query, one.contains); !slices.Equal(got, one.want) {
			c.t.Errorf("%s: %v, want %v", one.query, got, one.want)
		}
	}
	if got := c.want(200, `"id":2001`, "GET", "/_twin/webhooks?bodies=false", ""); strings.Contains(got, `"body"`) {
		c.t.Errorf("without bodies: %s", got)
	}
	for _, bad := range []string{"limit=0", "limit=x", "after=-1", "state=sent", "state=", "bodies=no", "page=2", "limit=1&limit=2"} {
		c.want(400, `want after=ID, limit=n, state=owed,blocked or bodies=false`, "GET", "/_twin/webhooks?"+bad, "")
	}
}

func stepFrom(t *testing.T, at time.Time) *clock.Clock {
	t.Helper()
	clk, err := clock.NewStep(at, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return clk
}

// replaysTheSame loads the toy's saved log: it saves to the same bytes, owes the
// same calls with what came of them, and calls nobody.
func replaysTheSame(t *testing.T, tw *callingToy, they *called) {
	t.Helper()
	c := caller{t, tw.h}
	saved := c.want(200, `"type":"phoned"`, "GET", "/_twin/events", "")
	listed := c.want(200, `"state":"owed"`, "GET", "/_twin/webhooks", "")
	before := they.received()
	again := caller{t, newCallingToy(t, stepFrom(t, tw.Status().Clock.Now), saved, they.url).h}
	if got := again.want(200, "", "GET", "/_twin/events", ""); got != saved {
		t.Errorf("the saved log loads to\n%s\nwant\n%s", got, saved)
	}
	// What was owed as the log was saved, or withheld, is the past's.
	_, want, _ := strings.Cut(listed, `"deliveries":`)
	want = strings.NewReplacer(`"state":"owed"`, `"state":"past"`, `"state":"withheld"`, `"state":"past"`).Replace(want)
	if got := again.want(200, `{"settled":true,"next_due":null,`, "GET", "/_twin/webhooks", ""); want == "" || !strings.HasSuffix(got, want) {
		t.Errorf("the saved log owes\n%s\nwant\n%s", got, want)
	}
	again.want(200, `{"delivered":[],"settled":true`, "POST", "/_twin/webhooks/deliver", "")
	if got := they.received(); !slices.Equal(got, before) {
		t.Errorf("the load called %q", got[len(before):])
	}
}

// TestToyOutboxOnAWallClock: the toy calls by itself, and who it calls may use it
// before it answers, while others do too.
func TestToyOutboxOnAWallClock(t *testing.T) {
	t.Parallel()
	they := newCalled(t)
	tw := newCallingToy(t, clock.NewWall(), "", they.url)
	c := caller{t, tw.h}
	they.answer = func(path string) (int, string) {
		if path == "/chime" {
			if _, _, err := tw.Append(strings.NewReader(openFront)); err != nil {
				t.Error(err)
			}
		}
		return http.StatusOK, ""
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- tw.box.KeepDelivering(ctx) }()
	c.want(200, ``, "POST", "/_twin/events", frontDoor)
	const rings = 5
	var ringers sync.WaitGroup
	for range rings {
		ringers.Go(func() {
			if _, _, err := tw.Append(strings.NewReader(ringFront)); err != nil {
				t.Error(err)
			}
			if _, err := tw.box.Read(); err != nil {
				t.Error(err)
			}
		})
	}
	ringers.Wait()
	c.want(200, `"settled":true`, "POST", "/_twin/webhooks/wait", `{"settled":true,"timeout":60}`)
	if got := len(they.received()); got != 2*rings {
		t.Errorf("%d calls, want one for each of %d rings and one for each answer", got, rings)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}
