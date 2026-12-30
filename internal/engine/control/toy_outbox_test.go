package control_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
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
)

// The toy with an outbox (internal/engine/outbox): a ring owes the chime a webhook
// signed with a time in it, an answered door owes another service's API a call with a
// token, and what a missed bell sends nobody knows. A door that is removed owes one that
// says how it was, and how many are left. A chime that fails is tried once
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
func (phoned) Unstepped()               {}
func (p phoned) AttemptOf() int64       { return p.Call }

const (
	chimeSecret = "ding"
	apiToken    = "fake-token-chime"
)

// calling is what the toy knows a call by.
type calling struct {
	Door  string `json:"door"`
	Again bool   `json:"again,omitempty"`
}

func (c calling) json() json.RawMessage {
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err)
	}
	return raw
}

// callRules are the toy's outbox.Rules: base is where everyone it calls is.
type callRules struct {
	base  string
	state *projection.Projection
	box   *outbox.Outbox
	// fault is that of a numbered door's calls.
	fault *outbox.Fault
}

// now is a rule that needs nothing of the state before its write.
func now(calls ...outbox.Call) func() ([]outbox.Call, error) {
	return func() ([]outbox.Call, error) { return calls, nil }
}

// count reads a number of the state, as a real rule reads by its twin's readers: as the write
// finds it, and once the write is done, as that leaves it.
func (r *callRules) count(query string, args ...any) (n int, err error) {
	ctx := context.Background()
	db, err := r.state.Read(ctx)
	if err == nil {
		err = db.QueryRowContext(ctx, query, args...).Scan(&n)
	}
	return n, err //nolint:wrapcheck // for the test to see
}

func (r *callRules) Owes(ev eventlog.Event) (func() ([]outbox.Call, error), error) {
	switch p := ev.Payload.(type) {
	case bellRung:
		if n, err := strconv.Atoi(p.Door); err == nil { // a door with a number wakes as many
			return now(slices.Repeat([]outbox.Call{{URL: r.base + "/chime", Due: ev.At, Fault: r.fault, About: calling{Door: p.Door}.json()}}, n)...), nil
		}
		return now(outbox.Call{
			URL: r.base + "/chime", Body: fmt.Appendf(nil, `{"door":%q}`, p.Door), Due: ev.At, About: calling{Door: p.Door}.json(),
		}), nil
	case doorRemoved:
		rings, err := r.count(`SELECT rings FROM doors WHERE name = ?`, p.Door)
		if err != nil {
			return nil, err
		}
		return func() ([]outbox.Call, error) {
			left, err := r.count(`SELECT count(*) FROM doors`)
			return []outbox.Call{r.api(ev, p.Door, fmt.Sprintf(`{"state":"removed","rings":%d,"left":%d}`, rings, left))}, err
		}, nil
	case bellAnswered:
		return now(r.api(ev, p.Door, `{"state":"answered"}`)), nil
	case bellMissed:
		return now(outbox.Call{Due: ev.At, Reason: "nobody knows what a missed bell sends", About: calling{Door: "front"}.json()}), nil
	case phoned:
		c, _, err := r.box.Find(p.Call)
		if err != nil {
			return nil, err //nolint:wrapcheck // for the test to see
		}
		var about calling
		if err := json.Unmarshal(c.About, &about); err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
		if p.Code >= 500 && !about.Again {
			about.Again = true
			return now(outbox.Call{URL: c.URL, Headers: c.Headers, Body: c.Body, Due: ev.At.Add(10 * time.Second), About: about.json()}), nil
		}
	}
	return nil, nil //nolint:nilnil // it owes nobody anything
}

func (r *callRules) api(ev eventlog.Event, door, body string) outbox.Call {
	return outbox.Call{
		URL: r.base + "/api/doors/" + door, Body: []byte(body), Due: ev.At, About: calling{Door: door}.json(),
		Headers: []outbox.Header{{Name: "Authorization", Value: "Bearer " + apiToken}, {Name: "Content-Type", Value: "application/json"}},
	}
}

func (*callRules) Attempt(call int64, o outbox.Outcome) outbox.Attempt {
	ended := map[outbox.End]string{outbox.Answered: "answered", outbox.Refused: "nobody home", outbox.TimedOut: "gave up"}[o.End]
	return phoned{Call: call, Ended: ended, Code: o.Code, Answer: string(o.Body)}
}

func (*callRules) Stamp(c outbox.Call, at time.Time) []outbox.Header {
	if !strings.HasSuffix(c.URL, "/chime") {
		return nil
	}
	stamp := strconv.FormatInt(at.Unix(), 10)
	return []outbox.Header{{Name: "X-Chime-Signature", Value: "timestamp=" + stamp + ",signature=" + chimeSign(stamp, string(c.Body))}}
}

func (*callRules) Swaps(outbox.Call, outbox.Call) bool { return true }

func chimeSign(stamp, body string) string {
	mac := hmac.New(sha256.New, []byte(chimeSecret))
	mac.Write([]byte(stamp + "." + body))
	return hex.EncodeToString(mac.Sum(nil))
}

type callingToy struct {
	*toy

	box   *outbox.Outbox
	rules *callRules
	h     http.Handler
}

func newCallingToy(t *testing.T, clk *clock.Clock, base string) *callingToy {
	t.Helper()
	return callingToyOf(t, nil, clk, base)
}

// callingToyOf is one that goes on from an image, with a clock or, if that is nil, the image's.
func callingToyOf(t *testing.T, from *projection.Image, clk *clock.Clock, base string) *callingToy {
	t.Helper()
	state, err := engine.NewState(from, doorbells(), projection.Module{Name: "phones", Payloads: []eventlog.Payload{phoned{}}}, outbox.Module())
	if err != nil {
		t.Fatal(err)
	}
	rules := &callRules{base: base, state: state}
	if rules.box, err = outbox.New(state, rules, outbox.Config{Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	tw := toyOf(t, engine.Config{Clock: clk, State: state, Around: []projection.Around{rules.box.Around}})
	rules.box.Begin(tw.held)
	return &callingToy{toy: tw, box: rules.box, rules: rules, h: control.New(tw.Shell, rules.box.Waiting, rules.box.Routes(func(c outbox.Call, whole bool) any {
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

// TestWhatFallsDueInBetween: what a clock that runs passes between a dump and what goes on from
// it owes its calls like any other. It isn't past, as what a seed brings on is.
func TestWhatFallsDueInBetween(t *testing.T) {
	t.Parallel()
	first := newCallingToy(t, manualAt(t, start()), "http://127.0.0.1:1")
	first.did(t, "owner", doorAdded{Door: "front"})
	first.did(t, "visitor", bellRung{Door: "front"})
	// Which is a dump whose clock ran on for longer than nobody answers.
	if err := first.state.Atomically(func(tx projection.Tx) error {
		tx.Exec(`UPDATE clock SET now = ?`, projection.FormatTime(start().Add(2*patience)))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	img, err := first.state.Image(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	calls, err := callingToyOf(t, img, nil, "http://127.0.0.1:1").box.Read()
	if err != nil || len(calls) != 2 || calls[1].State != outbox.Withheld {
		t.Errorf("%+v, %v", calls, err)
	}
}

// TestToyOutbox: a twin with rules of its own owes calls with its own signature or
// credential, records what came of each as a write of its own, and follows a failure with
// what its rules say.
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
	tw := newCallingToy(t, stepFrom(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), they.url)
	c := caller{t, tw.h}
	c.want(200, `bell_answered`, "POST", "/__control/events", frontDoor+"\n"+ringFront+"\n"+openFront)
	c.want(200, `{"settled":false,"next_due":"2026-01-01T00:00:01Z","deliveries":[{"about":{"door":"front"},"body":"{\"door\":\"front\"}","id":2001,"reason":"","state":"owed"},{"about":{"door":"front"},"body":"{\"state\":\"answered\"}","id":3001,`,
		"GET", "/__control/webhooks", "")

	// The chime fails, which its attempt makes another call of, due later.
	c.want(200, `{"delivered":[{"about":{"door":"front"},"came":{"call":2001,"ended":"answered","code":503,"answer":"out of puff"},"id":2001,"state":"attempted"},{"about":{"door":"front"},"came":{"call":3001,"ended":"answered","code":201,"answer":"ding"},"id":3001,"state":"attempted"}],"settled":false,"next_due":"2026-01-01T00:00:13Z","withheld":[],"blocked":[],"seq":5}`,
		"POST", "/__control/webhooks/deliver", "")
	c.want(200, `"settled":false`, "POST", "/__control/webhooks/deliver", "")
	c.want(200, ``, "POST", "/__control/clock", `{"advance":"10s"}`)
	c.want(200, `"delivered":[{"about":{"door":"front","again":true},"came":{"call":4001,`, "POST", "/__control/webhooks/deliver", "")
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
	c.want(200, ``, "POST", "/__control/events", ringFront)
	c.want(200, ``, "POST", "/__control/webhooks/deliver", "")
	c.want(200, ``, "POST", "/__control/clock", `{"advance":"2m"}`)
	c.want(200, `"withheld":[{`, "POST", "/__control/webhooks/wait", `{"timeout":1}`)
	c.want(422, `only the twin records this event`, "POST", "/__control/events", `{"actor":"twin","type":"phoned","payload":{"call":2001,"ended":"answered"}}`)

	c.want(200, ``, "POST", "/__control/events", ringFront) // left owed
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
		tw := newCallingToy(t, stepFrom(t, start()), "http://127.0.0.1:9")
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
		if err := json.Unmarshal([]byte(c.want(200, contains, "GET", "/__control/webhooks"+query, "")), &page); err != nil {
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
	if got := c.want(200, `"id":2001`, "GET", "/__control/webhooks?bodies=false", ""); strings.Contains(got, `"body"`) {
		c.t.Errorf("without bodies: %s", got)
	}
	for _, bad := range []string{"limit=0", "limit=x", "after=-1", "state=sent", "state=", "bodies=no", "page=2", "limit=1&limit=2"} {
		c.want(400, `want after=ID, limit=n, state=owed,blocked or bodies=false`, "GET", "/__control/webhooks?"+bad, "")
	}
}

// TestToyOwesWhatWasAndIs: a rule reads the state on each side of its write, and another
// write in the same transaction. What is rolled back owes nothing.
func TestToyOwesWhatWasAndIs(t *testing.T) {
	t.Parallel()
	they := newCalled(t)
	tw := newCallingToy(t, stepFrom(t, start()), they.url)
	tw.did(t, "owner", doorAdded{Door: "front"}, doorAdded{Door: "back"})
	ringAndRemove := []eventlog.Draft{{Actor: "visitor", Payload: bellRung{Door: "front"}}, {Actor: "owner", Payload: doorRemoved{Door: "front"}}}
	if _, failed, err := tw.Do(append(ringAndRemove, ringAndRemove...)...); failed != 2 {
		t.Fatalf("a ring at a door that is gone: %d, %v", failed, err)
	}
	if _, _, err := tw.Do(ringAndRemove...); err != nil {
		t.Fatal(err)
	}
	(caller{t, tw.h}).want(200, `"settled":true`, "POST", "/__control/webhooks/deliver", "")
	want := []string{`POST /chime {"door":"front"}`, `POST /api/doors/front {"state":"removed","rings":1,"left":1}`}
	if got := they.received(); !slices.Equal(got, want) {
		t.Errorf("called %q, want %q", got, want)
	}
}

// TestToyOutboxOnAWallClock: the toy calls by itself, and who it calls may use it
// before it answers, while others do too.
func TestToyOutboxOnAWallClock(t *testing.T) {
	t.Parallel()
	they := newCalled(t)
	tw := newCallingToy(t, clock.NewWall(), they.url)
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
	c.want(200, ``, "POST", "/__control/events", frontDoor)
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
	c.want(200, `"settled":true`, "POST", "/__control/webhooks/wait", `{"timeout":60}`)
	if got := len(they.received()); got != 2*rings {
		t.Errorf("%d calls, want one for each of %d rings and one for each answer", got, rings)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

// TestToyIsLetRun: a history is told on a simulated clock, where nothing is sent but on
// request, and then the clock is let run from there: the toy sends what was owed, and from then
// on by itself.
func TestToyIsLetRun(t *testing.T) {
	t.Parallel()
	they := newCalled(t)
	tw := newCallingToy(t, stepFrom(t, start()), they.url)
	c := caller{t, tw.h}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- tw.box.KeepDelivering(ctx) }()

	c.want(200, ``, "POST", "/__control/events", frontDoor+"\n"+ringFront)
	c.want(408, `unless the clock runs, only POST`, "POST", "/__control/webhooks/wait", `{"timeout":1}`)
	c.want(200, `"webhooks_waiting":1`, "GET", "/__control/status", "")
	c.want(200, ``, "POST", "/__control/webhooks/deliver", "")
	c.want(200, ``, "POST", "/__control/events", ringFront)
	c.want(200, `{"now":"2026-01-31T00:00:03Z","running":false,"step_seconds":1}`, "POST", "/__control/clock", `{"advance":"720h"}`)
	for _, bad := range []string{`{}`, `{"run":false}`, `{"run":true,"advance":"1s"}`, `{"run":"yes"}`} {
		c.want(400, `want exactly one of`, "POST", "/__control/clock", bad)
	}
	c.want(200, `,"running":true,"step_seconds":0}`, "POST", "/__control/clock", `{"run":true}`)
	c.want(200, `"settled":true`, "POST", "/__control/webhooks/wait", "")
	c.want(200, `"webhooks_waiting":0`, "GET", "/__control/status", "")
	c.want(409, `the clock runs, so the twin sends webhook deliveries by itself`, "POST", "/__control/webhooks/deliver", "")
	c.want(200, `"now":"2026-02-01T`, "POST", "/__control/clock", `{"set":"2026-02-01T00:00:00Z"}`) // it can still be moved
	c.want(200, ``, "POST", "/__control/events", openFront)
	c.want(200, `"settled":true`, "POST", "/__control/webhooks/wait", "")
	want := []string{`POST /chime {"door":"front"}`, `POST /chime {"door":"front"}`, `POST /api/doors/front {"state":"answered"}`}
	if got := they.received(); !slices.Equal(got, want) {
		t.Errorf("called %q, want %q", got, want)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}
