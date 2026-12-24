package server

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const commentsAPI = ledgerAPI + "/issues/1/comments"

// commentHooks is the reviewer App as it hears of comments, by their text, and
// remembers each delivery's GUID.
type commentHooks struct {
	t     *testing.T
	f     *fixture
	app   *hookApp
	jwt   string
	start int64
	heard []string
	guids []string
}

func newCommentHooks(t *testing.T) *commentHooks {
	t.Helper()
	app := newHookApp(t)
	f, apps := newAppReviewer(t, app.srv.URL)
	h := &commentHooks{t: t, f: f, app: app, jwt: apps.JWT(world.Reviewer), start: f.twin.Status().Seq}
	app.on(func(_ http.ResponseWriter, r *http.Request, _ string, p hookPayload) {
		h.heard = append(h.heard, p.Comment.Body)                    // one is in flight at a time
		h.guids = append(h.guids, r.Header.Get("X-GitHub-Delivery")) //nolint:canonicalheader // as GitHub spells it
	})
	return h
}

func (h *commentHooks) comment(bodies ...string) {
	h.t.Helper()
	for _, body := range bodies {
		readerDecode(h.t, h.f.do(http.MethodPost, commentsAPI, world.Token(world.Alice), fmt.Sprintf(`{"body":%q}`, body)), http.StatusCreated, &struct{}{})
	}
}

// owed are the deliveries there are, by the comment each is about: the last, for
// one that was repeated or sent again.
func (h *commentHooks) owed() map[string]deliveryJSON {
	h.t.Helper()
	out := map[string]deliveryJSON{}
	for _, d := range owedAfter(h.t, h.f, h.start) {
		body, _ := asObject(decodeBody(h.t, d)["comment"])["body"].(string)
		out[body] = d
	}
	return out
}

// deliver sends what is due and checks what the App hears, and how things stand
// then: settled if nextDue is empty.
func (h *commentHooks) deliver(nextDue string, want ...string) {
	h.t.Helper()
	h.heard = nil
	out := deliver(h.t, h.f, "")
	if !slices.Equal(h.heard, want) {
		h.t.Errorf("the App heard %q, want %q", h.heard, want)
	}
	due := ""
	if out.NextDue != nil {
		due = *out.NextDue
	}
	if out.Settled != (nextDue == "") || due != nextDue {
		h.t.Errorf("settled %v and next due %q, want %q", out.Settled, due, nextDue)
	}
}

func (h *commentHooks) advance(seconds int) {
	h.t.Helper()
	readerDecode(h.t, h.f.do(http.MethodPost, "/_twin/clock", "", fmt.Sprintf(`{"advance":"%ds"}`, seconds)), http.StatusOK, &struct{}{})
}

// listed is the App's own list of deliveries, newest first: each one's status.
func (h *commentHooks) listed(want ...string) []deliveryItem {
	h.t.Helper()
	var list []deliveryItem
	readerDecode(h.t, h.f.do(http.MethodGet, deliveriesAPI, h.jwt, ""), http.StatusOK, &list)
	got := make([]string, len(list))
	for i, d := range list {
		got[i] = fmt.Sprintf("%s %d", d.Status, d.StatusCode)
	}
	if !slices.Equal(got, want) {
		h.t.Errorf("listed %q, want %q", got, want)
	}
	return list
}

// checkFaultReplay loads the saved log on another twin: the same deliveries,
// faults and attempts included, and what each rule matched and faulted, and no
// call to the App.
func checkFaultReplay(t *testing.T, f *fixture, app *hookApp) {
	t.Helper()
	app.on(func(_ http.ResponseWriter, _ *http.Request, name string, _ hookPayload) {
		t.Errorf("a replay sent %s", name)
	})
	again := serveEventsAs(t, f.srv.URL, []byte(f.do(http.MethodGet, "/_twin/events", "", "").body), f.twin.ReadClock().Now)
	was, is := owedAfter(t, f, 0), owedAfter(t, again, 0)
	for i := range was {
		if was[i].State == "withheld" {
			was[i].State = "past" // it keeps its reason (docs/webhooks.md#replay)
		}
	}
	if !reflect.DeepEqual(was, is) {
		t.Errorf("replayed:\n%+v\nwas\n%+v", is, was)
	}
	if was, is := f.do(http.MethodGet, "/_twin/faults", "", "").body, again.do(http.MethodGet, "/_twin/faults", "", "").body; was != is {
		t.Errorf("replayed, the rules are %s\nwere %s", is, was)
	}
	if out := deliver(t, again, ""); len(out.Delivered) != 0 || !out.Settled {
		t.Errorf("the replay delivers %q, settled %v", names(out.Delivered), out.Settled)
	}
}

const okay = "OK 200"

// TestDeliveryFaults scripts each effect on the second of three comments and
// checks what the App hears and when, how the harness knows, and what GitHub's
// deliveries API shows the App of it. The effects are the harness's own; that
// GitHub delivers late, out of order or not at all to an App that is down is in
// https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/troubleshooting-webhooks
func TestDeliveryFaults(t *testing.T) {
	t.Parallel()
	for name, check := range map[string]func(h *commentHooks){
		`"drop"`:               (*commentHooks).dropped,
		`"delay","seconds":60`: (*commentHooks).delayed,
		`"reorder"`:            (*commentHooks).reordered,
		`"duplicate"`:          (*commentHooks).duplicated,
		`"delivery_timeout"`:   (*commentHooks).timedOut,
		`"connection_failed"`:  (*commentHooks).unreachable,
	} {
		t.Run(strings.Trim(strings.Split(name, ",")[0], `"`), func(t *testing.T) {
			t.Parallel()
			h := newCommentHooks(t)
			rule := h.f.script(`{"webhook":{"event":"issue_comment","action":"created","app":"reviewer"},"after":1,"times":1,"effect":` + name + `}`)
			h.start = rule
			h.comment("one", "two", "three")
			first := owedAfter(t, h.f, h.start)[1]
			if first.Fault == nil || first.Fault.Rule != rule || h.owed()["one"].Fault != nil {
				t.Errorf("the second's fault: %+v", first.Fault)
			}
			check(h)
			if rules := h.f.faults(); len(rules) != 1 || rules[0].Matched < 3 || rules[0].Fired != 1 {
				t.Errorf("counted %+v", rules)
			}
			checkFaultReplay(t, h.f, h.app)
		})
	}
}

// dropped: the second comment is lost. GitHub has no sign of it, so the App can
// only find out by looking.
func (h *commentHooks) dropped() {
	h.t.Helper()
	h.deliver("", "one", "three")
	two := h.owed()["two"]
	if two.State != "dropped" || two.Attempt != nil {
		h.t.Errorf("%+v", two)
	}
	h.listed(okay, okay)
	if r := h.f.do(http.MethodGet, fmt.Sprintf("%s/%d", deliveriesAPI, two.ID), h.jwt, ""); r.status != http.StatusNotFound {
		h.t.Errorf("GitHub shows it: %d %s", r.status, r.body)
	}
	if r := redeliver(h.f, h.jwt, two.ID); r.status != http.StatusNotFound {
		h.t.Errorf("it can be redelivered: %d %s", r.status, r.body)
	}
	refusedLines(h.t, h.f, "to redeliver it", fmt.Sprintf(redeliveryLine, "reviewer[bot]", two.ID), "dropped it")
}

// delayed: the second comment comes late, once the clock is there.
func (h *commentHooks) delayed() {
	h.t.Helper()
	due := h.owed()["two"].Due
	if one := h.owed()["one"].Due; due <= one {
		h.t.Fatalf("due %s, and the one before %s", due, one)
	}
	h.deliver(due, "one", "three")
	h.listed(okay, okay)
	if r := h.f.do(http.MethodGet, fmt.Sprintf("%s/%d", deliveriesAPI, h.owed()["two"].ID), h.jwt, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "W39") {
		h.t.Errorf("before it is sent: %d %s", r.status, r.body)
	}
	h.advance(57) // the clock is past the third comment's second
	h.deliver(due)
	h.advance(1)
	h.deliver("", "two")
	h.listed(okay, okay, okay)
}

// reordered: the second comment comes after the one that follows it.
func (h *commentHooks) reordered() {
	h.t.Helper()
	h.deliver("", "one", "three", "two")
	list := h.listed(okay, okay, okay)
	if two := h.owed()["two"]; list[0].ID != two.ID || list[0].ID >= list[1].ID {
		h.t.Errorf("the newest is %d, want %d", list[0].ID, two.ID)
	}
}

// duplicated: the second comment comes twice, with one GUID.
func (h *commentHooks) duplicated() {
	h.t.Helper()
	h.guids = nil
	h.deliver("", "one", "two", "two", "three")
	if h.guids[1] != h.guids[2] || h.guids[0] == h.guids[1] {
		h.t.Errorf("GUIDs %q", h.guids)
	}
	list := h.listed(okay, okay, okay, okay)
	if a, b := list[1], list[2]; a.GUID != b.GUID || a.ID != b.ID+1 || a.Redelivery || h.owed()["two"].DuplicateOf != b.ID {
		h.t.Errorf("%+v and %+v", a, b)
	}
}

// timedOut: the second comment is heard, and recorded as if it had not been
// answered. What GitHub shows of that is not known (W3), so its API refuses it by
// name.
func (h *commentHooks) timedOut() {
	h.t.Helper()
	h.deliver("", "one", "two", "three")
	two := h.owed()["two"]
	if a := two.Attempt; a == nil || *a.Status != "timed out" || a.StatusCode != nil || a.Response != nil || a.Duration != 10 {
		h.t.Errorf("%+v", a)
	}
	for _, path := range []string{deliveriesAPI, fmt.Sprintf("%s/%d", deliveriesAPI, two.ID)} {
		if r := h.f.do(http.MethodGet, path, h.jwt, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "(W3)") {
			h.t.Errorf("GET %s: %d %s", path, r.status, r.body)
		}
	}
	if r := redeliver(h.f, h.jwt, two.ID); r.status != http.StatusAccepted {
		h.t.Fatalf("%d %s", r.status, r.body)
	}
	h.deliver("", "two")
}

// unreachable: the second comment isn't heard, as if the App were down, and
// GitHub's script gets it back.
func (h *commentHooks) unreachable() {
	h.t.Helper()
	h.deliver("", "one", "three")
	h.listed(okay, "failed to connect to network 502", okay)
	if asked, _ := redeliverFailed(h.t, h.f, h.jwt, time.Time{}); asked != 1 {
		h.t.Errorf("the script asked for %d", asked)
	}
	h.deliver("", "two")
	if list := h.listed(okay, okay, "failed to connect to network 502", okay); !list[0].Redelivery || list[0].GUID != list[2].GUID {
		h.t.Errorf("sent again: %+v", list[0])
	}
}

// TestDeliveryRulesOverlap: as for API calls, every rule that matches a delivery
// counts it, and the oldest whose window holds it fires. A redelivery is counted,
// a duplicate and one that can't be made aren't, and calls and deliveries don't
// count against each other's rules.
func TestDeliveryRulesOverlap(t *testing.T) {
	t.Parallel()
	h := newCommentHooks(t)
	call := h.f.script(`{"path":"/**","after":1000,"effect":"timeout"}`)
	drops := h.f.script(`{"webhook":{"event":"issue_comment"},"times":2,"effect":"drop"}`)
	fails := h.f.script(`{"webhook":{},"after":1,"times":2,"effect":"connection_failed"}`)
	twice := h.f.script(`{"webhook":{"action":"created"},"after":3,"effect":"duplicate"}`)
	none := h.f.script(`{"webhook":{"app":"critic"},"effect":"drop"}`)
	h.comment("one", "two", "three", "four")
	h.deliver("", "four", "four")
	want := []faultState{
		{call, "timeout", 4, 0},
		{drops, "drop", 4, 2},
		{fails, "connection_failed", 4, 1}, // the second is in its window, and dropped
		{twice, "duplicate", 4, 1},
		{none, "drop", 0, 0},
	}
	check := func(when string) {
		t.Helper()
		if got := h.f.faults(); !slices.Equal(got, want) {
			t.Errorf("%s: %+v, want %+v", when, got, want)
		}
	}
	check("four comments")

	if r := redeliver(h.f, h.jwt, h.owed()["three"].ID); r.status != http.StatusAccepted {
		t.Fatalf("%d %s", r.status, r.body)
	}
	h.deliver("", "three", "three")
	want[0].Matched++ // the asking is a call
	for i := 1; i < 4; i++ {
		want[i].Matched++
	}
	want[3].Fired++
	check("one sent again")
	tell(t, h.f, `{"actor":"reviewer[bot]","type":"app_webhook_configured","payload":{"app":"reviewer","url":"`+h.app.srv.URL+`/b"}}`) // a ping withheld, W9
	check("one that can't be made")

	h.f.do(http.MethodDelete, "/_twin/faults", "", "")
	h.comment("five")
	h.deliver("", "five")

	// sponsorship is one of GitHub's events the twin is furthest from sending, so
	// that no family built needs another named here.
	for rule, want := range map[string]struct {
		status int
		words  string
	}{
		`{"webhook":{},"effect":"timeout"}`:                    {http.StatusUnprocessableEntity, "delivery_timeout"},
		`{"path":"/user","effect":"drop"}`:                     {http.StatusUnprocessableEntity, "bad_gateway"},
		`{"webhook":{"event":"sponsorship"},"effect":"drop"}`:  {http.StatusUnprocessableEntity, `\"sponsorship\" isn't a webhook event the twin sends`},
		`{"webhook":{"name":"issue_comment"},"effect":"drop"}`: {http.StatusBadRequest, "name"},
	} {
		if r := h.f.do(http.MethodPost, "/_twin/faults", "", rule); r.status != want.status || !strings.Contains(r.body, want.words) {
			t.Errorf("%s: %d %s, want %d with %s", rule, r.status, r.body, want.status, want.words)
		}
	}
}

// TestWebhookDelay: the consistency setting makes every delivery late, by the
// seconds in force at its cause, a redelivery's too, and a rule's delay adds.
func TestWebhookDelay(t *testing.T) {
	t.Parallel()
	h := newCommentHooks(t)
	set := func(seconds int) {
		t.Helper()
		readerDecode(t, h.f.do(http.MethodPost, "/_twin/consistency", "", fmt.Sprintf(`{"webhook_delay":%d}`, seconds)), http.StatusOK, &struct{}{})
	}
	set(30)
	h.comment("one")
	h.f.script(`{"webhook":{},"times":1,"effect":"delay","seconds":5}`)
	h.comment("two")
	set(0)
	h.comment("three")
	h.deliver(h.owed()["one"].Due, "three")
	h.advance(30)
	h.deliver(h.owed()["two"].Due, "one")
	h.advance(5)
	h.deliver("", "two")
	set(30)
	if r := redeliver(h.f, h.jwt, h.owed()["one"].ID); r.status != http.StatusAccepted {
		t.Fatalf("%d %s", r.status, r.body)
	}
	h.deliver(h.owed()["one"].Due)
	h.advance(30)
	h.deliver("", "one")
	checkFaultReplay(t, h.f, h.app)
}

// TestARunWithFaultsReplays puts six comments through the six effects, with an
// App that answers each it hears of once, and asks again for the one that failed.
// The saved run then shows the same, counts included, and calls nobody; and the
// same steps from the same seed, with the same App, give the same log.
func TestARunWithFaultsReplays(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	hooks := newPullHooks(t, app.srv.URL)
	for i, effect := range []string{`"drop"`, `"delay","seconds":60`, `"reorder"`, `"duplicate"`, `"delivery_timeout"`, `"connection_failed"`} {
		hooks.f.script(fmt.Sprintf(`{"webhook":{"event":"issue_comment"},"after":%d,"times":1,"effect":%s}`, i, effect))
	}
	seed, now := hooks.f.do(http.MethodGet, "/_twin/events", "", "").body, hooks.f.twin.ReadClock().Now
	run := func() (*fixture, []string) {
		f := serveEventsAs(t, "", []byte(seed), now)
		start := f.twin.Status().Seq
		var heard []string
		done := map[string]bool{}
		app.on(func(w http.ResponseWriter, r *http.Request, _ string, p hookPayload) {
			guid := r.Header.Get("X-GitHub-Delivery") //nolint:canonicalheader // as GitHub spells it
			if p.Sender.Type == "Bot" {
				return
			}
			heard = append(heard, p.Comment.Body)
			if !done[guid] {
				done[guid] = true
				app.call(http.MethodPost, f.srv.URL+commentsAPI, hooks.token, fmt.Sprintf(`{"body":"Heard %s"}`, p.Comment.Body), http.StatusCreated, nil)
			}
			w.WriteHeader(http.StatusAccepted)
		})
		h := &commentHooks{t: t, f: f, app: app, start: start}
		h.comment("1", "2", "3", "4", "5", "6")
		six := h.owed()["6"].ID
		if out := deliver(t, f, ""); out.Settled || *out.NextDue != h.owed()["2"].Due {
			t.Errorf("%+v", out)
		}
		h.advance(60)
		if r := redeliver(f, issuerOn(t, f).JWT(world.Reviewer), six); r.status != http.StatusAccepted {
			t.Fatalf("%d %s", r.status, r.body)
		}
		if out := deliver(t, f, ""); !out.Settled {
			t.Errorf("%+v", out)
		}
		return f, heard
	}
	first, heard := run()
	if want := []string{"4", "3", "4", "5", "2", "6"}; !slices.Equal(heard, want) {
		t.Errorf("the App heard %q, want %q", heard, want)
	}
	for _, rule := range first.faults() {
		if rule.Matched != 12 || rule.Fired != 1 { // six, the App's five answers, and the redelivery
			t.Errorf("%+v", rule)
		}
	}
	again, _ := run()
	if was, is := first.do(http.MethodGet, "/_twin/events", "", "").body, again.do(http.MethodGet, "/_twin/events", "", "").body; was != is {
		t.Errorf("run again, the log is\n%s\nwas\n%s", is[len(seed):], was[len(seed):])
	}
	checkFaultReplay(t, first, app)
}

// TestFaultsOfARunCarriedOn: a run saved before it delivered, and carried on,
// has the faults it would have had.
func TestFaultsOfARunCarriedOn(t *testing.T) {
	t.Parallel()
	h := newCommentHooks(t)
	for i, effect := range []string{`"drop"`, `"reorder"`, `"connection_failed"`, `"delivery_timeout"`, `"delay","seconds":60`, `"duplicate"`} {
		h.start = h.f.script(fmt.Sprintf(`{"webhook":{},"after":%d,"times":1,"effect":%s}`, i, effect))
	}
	h.comment("1", "2", "3", "4", "5", "6")
	saved, now := h.f.do(http.MethodGet, "/_twin/events", "", "").body, h.f.twin.ReadClock().Now
	origin, from := h.f.srv.URL, h.start+1
	h.f = serveEventsAs(t, origin, []byte(saved), now)
	h.deliver("")
	h.advance(60)
	out := deliver(t, h.f, fmt.Sprintf(`{"from_sequence":%d}`, from))
	if want := []string{"2", "4", "6", "6", "5"}; !slices.Equal(h.heard, want) || !out.Settled {
		t.Errorf("the App heard %q, want %q (settled %v)", h.heard, want, out.Settled)
	}
	if one, three, four := h.owed()["1"], h.owed()["3"], h.owed()["4"]; one.State != "dropped" || *three.Attempt.Status != "failed to connect to network" || *four.Attempt.Status != "timed out" {
		t.Errorf("%+v\n%+v\n%+v", one, three, four)
	}
}

// headApp is a reviewer that survives what deliveries do: it remembers each
// GUID it has handled, and takes the head from the API, not from the payload,
// which may be old. It makes one check run for each head it finds.
type headApp struct {
	h        *pullHooks
	app      *hookApp
	done     map[string]bool // by GUID
	reviewed map[string]bool // by head
	told     []string        // the head each payload had
}

func (a *headApp) handle(w http.ResponseWriter, r *http.Request, name string, p hookPayload) {
	guid := r.Header.Get("X-GitHub-Delivery") //nolint:canonicalheader // as GitHub spells it
	if name != "pull_request synchronize" {
		return
	}
	a.told = append(a.told, p.PullRequest.Head.SHA)
	if a.done[guid] {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var now struct{ Head struct{ SHA string } }
	a.app.call(http.MethodGet, fmt.Sprintf("%s%s/pulls/%d", a.h.f.srv.URL, ledgerAPI, p.PullRequest.Number), a.h.token, "", http.StatusOK, &now)
	if !a.reviewed[now.Head.SHA] {
		a.app.call(http.MethodPost, a.h.f.srv.URL+checkRuns, a.h.token, fmt.Sprintf(`{"name":"review","head_sha":%q,"conclusion":"success"}`, now.Head.SHA), http.StatusCreated, nil)
		a.reviewed[now.Head.SHA] = true
	}
	a.done[guid] = true
}

// TestAppSurvivesDisorder is an App whose first synchronize comes twice, and
// whose next two come the wrong way round, so that the last it is told of is a
// head that is gone. It handles each delivery once and asks for the head there
// is, as GitHub advises, and ends with one review of the right head and none of
// the stale one. Offline and believed, not a recording; that GitHub sends one
// twice is the harness's doing:
// https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/troubleshooting-webhooks
// https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks
func TestAppSurvivesDisorder(t *testing.T) {
	t.Parallel()
	const branch = "skip-voided"
	app := newHookApp(t)
	h := newPullHooks(t, app.srv.URL)
	a := &headApp{h: h, app: app, done: map[string]bool{}, reviewed: map[string]bool{}}
	app.on(a.handle)
	h.f.script(`{"webhook":{"event":"pull_request","action":"synchronize"},"times":1,"effect":"duplicate"}`)
	h.f.script(`{"webhook":{"event":"pull_request","action":"synchronize"},"after":1,"times":1,"effect":"reorder"}`)
	push := func(path string) string {
		t.Helper()
		h.put(world.Alice, branch, path)
		return h.tip(branch)
	}
	first := push("a.go")
	if out := deliver(t, h.f, ""); !out.Settled {
		t.Errorf("%+v", out)
	}
	stale, head := push("b.go"), push("c.go")
	if out := deliver(t, h.f, ""); !out.Settled {
		t.Errorf("%+v", out)
	}
	if want := []string{first, first, head, stale}; !slices.Equal(a.told, want) || len(a.done) != 3 {
		t.Errorf("the App was told of %q in %d events, want %q in 3", a.told, len(a.done), want)
	}
	for sha, want := range map[string]int{first: 1, stale: 0, head: 1} {
		runs := h.rest(world.Bob, http.MethodGet, ledgerAPI+"/commits/"+sha+"/check-runs", "")["check_runs"].([]any) //nolint:forcetypeassert // the test's own server
		if len(runs) != want {
			t.Errorf("%s has %d reviews, want %d", sha, len(runs), want)
		}
	}
	checkFaultReplay(t, h.f, app)
}
