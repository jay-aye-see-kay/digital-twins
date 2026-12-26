package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const waitPath = "/_twin/webhooks/wait"

// timer is a wait on real time that the twin asked for, which ends when the
// test says so.
type timer struct {
	d    time.Duration
	fire func()
}

// wallTwin is the reviewer App's twin on a wall clock, calling the App by
// itself, with the time its timers wait for passed by the test.
type wallTwin struct {
	*fixture
	// timers are those the twin asked for, but for a wait's: a request to wait
	// and the delivery it waits for ask in either order. A wait never times out.
	timers chan timer
	// stop ends the sending, as a server's shutdown does, and waits for the end,
	// which is to be a clean one.
	stop func()
}

func newWallTwin(t *testing.T, hookURL string) *wallTwin {
	t.Helper()
	w, err := world.AppReviewer(hookURL)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	return newWallTwinFrom(t, seed, time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC))
}

// newWallTwinFrom is newWallTwin with a log of its own, at a moment that stands
// still.
func newWallTwinFrom(t *testing.T, seed []byte, now time.Time) *wallTwin {
	t.Helper()
	timers := make(chan timer, 1000) // more than any test asks for
	f := serveTwin(t, "", seed, twin.Config{
		Clock: clock.NewWallFrom(func() time.Time { return now }),
		Timers: func(d time.Duration, fire func()) func() {
			if d != waitTimeout {
				timers <- timer{d, fire}
			}
			return func() {}
		},
	})
	return &wallTwin{fixture: f, timers: timers, stop: twintest.KeepDelivering(t, f.twin)}
}

func waitFor(t *testing.T, f *fixture, body string, status int) waitJSON {
	t.Helper()
	var out struct { // Event has no UnmarshalJSON
		waitJSON

		Event any `json:"event"`
	}
	readerDecode(t, f.do(http.MethodPost, waitPath, "", body), status, &out)
	return out.waitJSON
}

const (
	settled = `{"settled":true,"timeout":60}`
	// waitTimeout is the timeout of settled, and of every wait on a wallTwin, by
	// which its timer is told from a delivery's.
	waitTimeout = 60 * time.Second
)

// TestWebhookTimesOut is an App that never answers one delivery, on a wall
// clock: GitHub's 10 seconds pass, the twin hangs up and records a timeout, and
// sends the next. The saved log shows the same and calls nobody. Offline and
// believed, not a recording:
// https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks#respond-within-10-seconds
func TestWebhookTimesOut(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f := newWallTwin(t, app.srv.URL)
	start := f.twin.Status().Seq
	app.on(func(w http.ResponseWriter, r *http.Request, name string, _ hookPayload) {
		if name != "installation deleted" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		// A status alone isn't an answer: the body never ends.
		w.WriteHeader(http.StatusOK)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		limit := <-f.timers
		if limit.d != 10*time.Second {
			t.Errorf("the App has %s to answer", limit.d)
		}
		limit.fire()
		<-r.Context().Done() // the twin hung up
	})
	reinstall(t, f.fixture)
	out := waitFor(t, f.fixture, settled, http.StatusOK)
	if got, want := app.received(), []string{"installation deleted", "installation created"}; !out.Settled || !slices.Equal(got, want) {
		t.Errorf("the App got %q, want %q (%+v)", got, want, out)
	}
	owed := owedAfter(t, f.fixture, start)
	if a := owed[0].Attempt; a == nil || a.Status == nil || *a.Status != "timed out" || a.StatusCode != nil || a.Duration != 10 || a.Response != nil || !strings.Contains(owed[0].Reason, "W3") {
		t.Errorf("the one that hung: %+v, %q", a, owed[0].Reason)
	}
	if a := owed[1].Attempt; a == nil || a.Status == nil || *a.Status != "OK" || *a.StatusCode != http.StatusAccepted {
		t.Errorf("the next: %+v", a)
	}
	if r := f.do(http.MethodPost, deliverPath, "", ""); r.status != http.StatusConflict || !strings.Contains(r.body, waitPath) {
		t.Errorf("deliver on a wall clock: %d %s, want a 409 that names wait", r.status, r.body)
	}
	checkSilentReplay(t, f.fixture, app)
}

// TestFaultsOnAWallClock: the twin that sends by itself has the same faults, and
// settles. A push owes a push, a pull_request and then a check_suite in one tick;
// the first is held back until the next has gone. How it waits for one that is due later is
// internal/twin's TestReorderedOnAWallClock.
func TestFaultsOnAWallClock(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f := newWallTwin(t, app.srv.URL)
	for _, rule := range []string{
		`{"webhook":{"app":"reviewer"},"times":1,"effect":"reorder"}`,
		`{"webhook":{"event":"check_suite"},"effect":"duplicate"}`,
		`{"webhook":{"event":"issue_comment"},"times":1,"effect":"drop"}`,
		`{"webhook":{"event":"issue_comment"},"after":1,"times":1,"effect":"connection_failed"}`,
		`{"webhook":{"event":"issue_comment"},"after":2,"effect":"delivery_timeout"}`,
	} {
		f.script(rule)
	}
	start := f.twin.Status().Seq
	h := &pullHooks{t: t, f: f.fixture}
	h.put(world.Alice, "skip-voided", "a.go")
	waitFor(t, f.fixture, settled, http.StatusOK)
	for range 3 {
		h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues/1/comments", `{"body":"Ready"}`)
	}
	if out := waitFor(t, f.fixture, settled, http.StatusOK); !out.Settled || out.NextDue != nil {
		t.Errorf("%+v", out)
	}
	if got, want := app.received(), []string{"pull_request synchronize", "push", "check_suite requested", "check_suite requested", "issue_comment created"}; !slices.Equal(got, want) {
		t.Errorf("the App got %q, want %q", got, want)
	}
	var statuses []string
	for _, d := range owedAfter(t, f.fixture, start) {
		if d.Event == "issue_comment" {
			status := d.State
			if d.Attempt != nil {
				status = *d.Attempt.Status
			}
			statuses = append(statuses, status)
		}
	}
	if want := []string{"dropped", "failed to connect to network", "timed out"}; !slices.Equal(statuses, want) {
		t.Errorf("the comments' deliveries: %q, want %q", statuses, want)
	}
	f.stop()
	checkFaultReplay(t, f.fixture, app)
}

// TestStoppedInFlight stops the sending while the App has a delivery: it is hung
// up on, nothing is recorded, and what is owed stays owed. A twin made from the
// saved log owes nothing until it is asked, and then sends just those.
func TestStoppedInFlight(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f := newWallTwin(t, app.srv.URL)
	start := f.twin.Status().Seq
	reached, hungUp := make(chan struct{}), make(chan struct{})
	app.on(func(_ http.ResponseWriter, r *http.Request, _ string, _ hookPayload) {
		close(reached)
		<-r.Context().Done()
		close(hungUp)
	})
	reinstall(t, f.fixture)
	seq := f.twin.Status().Seq
	<-reached
	f.stop()
	<-hungUp
	if got, want := names(ofEvents(owedAfter(t, f.fixture, start), installationEvents())), []string{"reviewer installation deleted owed", "reviewer installation created owed"}; !slices.Equal(got, want) || f.twin.Status().Seq != seq {
		t.Errorf("left %q, want %q; the last event is %d, was %d", got, want, f.twin.Status().Seq, seq)
	}
	app.on(nil)
	app.received()
	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	again := serveEventsAs(t, f.srv.URL, []byte(saved), f.twin.ReadClock().Now)
	if out := deliver(t, again, ""); len(out.Delivered) != 0 || !out.Settled {
		t.Errorf("the saved log owes %q", names(out.Delivered))
	}
	if out := deliver(t, again, fmt.Sprintf(`{"from_sequence":%d}`, start+1)); len(out.Delivered) != 2 || !out.Settled || len(app.received()) != 2 {
		t.Errorf("asked to go on: %+v", out)
	}
}

// TestConcurrentDeliveries has people comment at once while the twin calls an
// App that reads each comment before it answers: each is delivered once, in
// order, and every wait ends. go test -race sees the sender beside requests.
func TestConcurrentDeliveries(t *testing.T) {
	t.Parallel()
	const people, each = 4, 5
	app := newHookApp(t)
	f := newWallTwin(t, app.srv.URL)
	start := f.twin.Status().Seq
	var read []int64
	app.on(func(_ http.ResponseWriter, _ *http.Request, _ string, p hookPayload) {
		read = append(read, p.Comment.ID) // one is in flight at a time
		app.call(http.MethodGet, fmt.Sprintf("%s%s/issues/comments/%d", f.srv.URL, ledgerAPI, p.Comment.ID), world.Token(world.Alice), "", http.StatusOK, nil)
	})
	var group sync.WaitGroup
	for person := range people {
		group.Go(func() {
			for n := range each {
				app.call(http.MethodPost, f.srv.URL+ledgerAPI+"/issues/1/comments", world.Token(world.Alice), fmt.Sprintf(`{"body":"%d-%d"}`, person, n), http.StatusCreated, nil)
				app.call(http.MethodPost, f.srv.URL+waitPath, "", fmt.Sprintf(`{"until":{"type":"webhook_delivery_attempted","after":%d},"timeout":60}`, start), http.StatusOK, nil)
				app.call(http.MethodPost, f.srv.URL+waitPath, "", settled, http.StatusOK, nil)
			}
		})
	}
	group.Wait()
	if out := waitFor(t, f.fixture, settled, http.StatusOK); !out.Settled {
		t.Errorf("not settled: %+v", out)
	}
	f.stop() // after which nothing writes read
	if len(read) != people*each || !slices.IsSorted(read) || len(slices.Compact(slices.Clone(read))) != len(read) {
		t.Errorf("the App read %d comments, want %d, each once and in order: %v", len(read), people*each, read)
	}
	for _, d := range owedAfter(t, f.fixture, start) {
		if d.State != "attempted" || d.Attempt.Status == nil || *d.Attempt.Status != "OK" {
			t.Errorf("delivery %d is %s: %+v", d.ID, d.State, d.Attempt)
		}
	}
}

// TestWaitAnswers: what wait answers on a clock whose deliveries the harness
// sends, and what it refuses. How it waits is internal/twin's TestWait.
func TestWaitAnswers(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f, _ := newAppReviewer(t, app.srv.URL)
	start := f.twin.Status().Seq
	if out := waitFor(t, f, settled, http.StatusOK); !out.Settled || out.Seq != start {
		t.Errorf("with nothing owed: %+v", out)
	}
	reinstall(t, f)
	if r := f.do(http.MethodPost, waitPath, "", fmt.Sprintf(`{"until":{"type":"app_installed","after":%d},"timeout":60}`, start)); r.status != http.StatusOK ||
		!strings.Contains(r.body, fmt.Sprintf(`"event":{"seq":%d,`, start+2)) || !strings.Contains(r.body, `"settled":false`) {
		t.Errorf("an event that has come: %d %s", r.status, r.body)
	}
	if out := waitFor(t, f, `{"settled":true,"timeout":1}`, http.StatusRequestTimeout); out.Settled || out.NextDue == nil || !strings.Contains(out.Message, "deliver") {
		t.Errorf("nobody delivers: %+v", out)
	}
	if got := app.received(); len(got) != 0 {
		t.Errorf("wait sent %q", got)
	}
	deliver(t, f, "")
	if out := waitFor(t, f, settled, http.StatusOK); !out.Settled {
		t.Errorf("once delivered: %+v", out)
	}
	for _, body := range []string{
		"", "{}", `{"settled":true}`, `{"timeout":1}`, `{"settled":false,"timeout":1}`, `{"settled":true,"timeout":0}`, `{"settled":true,"timeout":3601}`,
		`{"settled":true,"until":{"type":"app_installed","after":0},"timeout":1}`, `{"until":{"type":"app_installed"},"timeout":1}`,
		`{"until":{"after":1},"timeout":1}`, `{"until":{"type":"app_installed","after":-1},"timeout":1}`, `{"settled":true,"timeout":1} {}`, `{"for":1}`,
	} {
		if r := f.do(http.MethodPost, waitPath, "", body); r.status != http.StatusBadRequest || strings.Contains(r.body, "%!") {
			t.Errorf("%s: %d %s", body, r.status, r.body)
		}
	}
	if r := f.do(http.MethodPost, waitPath, "", `{"until":{"type":"app_instaled","after":0},"timeout":60}`); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a type there isn't: %d %s", r.status, r.body)
	}
	far, _ := newAppReviewer(t, "http://203.0.113.1/")
	reinstall(t, far)
	deliver(t, far, "")
	if r := far.do(http.MethodPost, waitPath, "", settled); r.status != http.StatusConflict || !strings.Contains(r.body, "-webhook-allow 203.0.113.1:80") {
		t.Errorf("a target that isn't allowed: %d %s", r.status, r.body)
	}
	if got := statusFor(twin.ErrWaitStopped); got != http.StatusServiceUnavailable {
		t.Errorf("a twin that stops: %d", got)
	}
	if r := newManual(t).do(http.MethodPost, waitPath, "", settled); r.status != http.StatusNotImplemented {
		t.Errorf("without a renderer: %d %s", r.status, r.body)
	}
}
