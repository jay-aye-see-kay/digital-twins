package server_test

import (
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestASlowBodyHoldsNothing: a client that sends its body slowly holds nobody else
// up, whether or not anything asks for the body.
func TestASlowBodyHoldsNothing(t *testing.T) {
	t.Parallel()
	f := at(t)
	if status, answer := controltest.SlowBody(t, f.url, http.MethodPost, "/__control/clock", "", `{"advance":"1h"}`); status != http.StatusOK || !strings.Contains(answer, `"now":"2026-01-01T02:00:18Z"`) {
		t.Errorf("%d %s", status, answer)
	}
	const queue = `{"key":"slow"}`
	h := piped(t)
	if status, answer := controltest.SlowBody(t, h.url, http.MethodPost, h.linux+"/queues", "Bearer "+all, queue); status != http.StatusCreated || !strings.Contains(answer, `"key":"slow"`) {
		t.Errorf("%d %s", status, answer)
	}
	if status, answer := controltest.SlowBody(t, f.url, http.MethodDelete, "/v2/access-token", "Bearer alice-token", "nothing asks for this"); status != http.StatusNoContent {
		t.Errorf("%d %s", status, answer)
	}
}

// TestDateIsTheClocks on every kind of answer: one written with no status first, one
// with one, one with no body.
func TestDateIsTheClocks(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/__control/status"},
		{http.MethodPost, "/__control/clock"},
		{http.MethodGet, "/__control/nothing"},
		{http.MethodGet, "/v2/user"},
		{http.MethodGet, "/v2/nothing"},
		{http.MethodDelete, "/v2/access-token"},
	} {
		got := f.send(c.method, c.path, "Bearer alice-token", `{"advance":"1h"}`)
		if date, want := got.header.Get("Date"), f.twin.ReadClock().Now.Format(http.TimeFormat); date != want {
			t.Errorf("%s %s, %d: Date %q, want %q", c.method, c.path, got.status, date, want)
		}
	}
}

// TestPathsAreTakenAsAsked: no redirect to what a path would be if it were cleaned.
func TestPathsAreTakenAsAsked(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, path := range []string{"/v2/organizations//builds", "/v2//user", "//v2/user", "/v2/./user", "/v2/organizations/../user", "/v2/user//"} {
		got := f.send(http.MethodGet, path, "Bearer alice-token", "")
		if got.status != http.StatusNotFound || got.raw != `{"message":"Not Found"}` {
			t.Errorf("%s: %d %s", path, got.status, got.raw)
		}
	}
	if got := f.send(http.MethodGet, "/v2/user/", "Bearer alice-token", ""); got.status != http.StatusOK {
		t.Errorf("one slash at the end: %d", got.status)
	}
}

func TestAddressesFollowAProxy(t *testing.T) {
	t.Parallel()
	f := at(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.url+"/v2/organizations/acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "bk.test"
	req.Header.Set("Authorization", "Bearer alice-token")
	req.Header.Set("X-Forwarded-Proto", "https")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, resp).object(t)["url"]; got != "https://bk.test/v2/organizations/acme" {
		t.Errorf("behind a proxy that takes https: %v", got)
	}
}

// TestAddressesInAnyCase: a user is one whichever case their address is told in, and
// is shown as they signed up.
func TestAddressesInAnyCase(t *testing.T) {
	t.Parallel()
	w := base().User("Zoe@Acme.Test", "Zoe")
	w.Do(alice, orgdomain.MemberAdded{Organization: "acme", User: "ZOE@acme.test", Role: orgdomain.Admin})
	w.Organization("zoes", "Zoe's", "zoe@ACME.test").Token("zoe@acme.test", "zoe-token", readUser)
	f := serve(t, w, manual(t))
	if got := f.ask("user/get-current-user", "/v2/user", "zoe-token", http.StatusOK).object(t)["email"]; got != "Zoe@Acme.Test" {
		t.Errorf("her address is %v", got)
	}
}

// TestOneLimitKeepsTheOther, whichever is set first.
func TestOneLimitKeepsTheOther(t *testing.T) {
	t.Parallel()
	f := serve(t, base().
		Do(write.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", RESTUser: new(7)}).
		Do(write.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(9)}).
		Do(write.HarnessActor, orgdomain.RateLimitsSet{Organization: "other", REST: new(5)}).
		Do(write.HarnessActor, orgdomain.RateLimitsSet{Organization: "other", RESTUser: new(3)}), manual(t))
	for token, want := range map[string]string{"alice-token": "9 7", "bob-elsewhere": "5 3"} {
		h := f.send(http.MethodGet, "/v2/access-token", "Bearer "+token, "").header
		if got := h.Get("Ratelimit-Limit") + " " + h.Get("Ratelimit-User-Limit"); got != want {
			t.Errorf("%s: %s, want %s", token, got, want)
		}
	}
}

// TestABusyWorldGoesOn: a twin with webhooks owed, one that failed, a rule half used, a job that
// it runs and a rate limit half spent, dumped and loaded, answers what comes next as the first
// does, and sends the same.
func TestABusyWorldGoesOn(t *testing.T) {
	t.Parallel()
	h, bot := hearing(t), receive(t)
	h.hook(allEvents(bot.url), "")
	bot.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }
	h.deliver()
	bot.heard()
	bot.answer = nil
	h.rule(`{"times":3,"run_for":60,"outcome":{"exit_status":0,"log":"fine"}}`)
	const gated = pipelines + "/gated/builds"
	h.tell("builds/create-build", gated, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.tell("builds/create-build", builds, all, `{"commit":"HEAD","branch":"main"}`, http.StatusCreated)
	h.advance(20 * time.Second)

	img, err := h.twin.Image()
	if err != nil {
		t.Fatal(err)
	}
	second := loadConfig(t, twin.Config{From: statedb.ImageOf(img.Bytes())})
	link := orgJobs + fmt.Sprint(jobsOf(t, h.ask("builds/get-build", builds+"/1", all, http.StatusOK).object(t))[0]["id"]) + "/log"
	second.ask("builds/get-build", builds+"/1", all, http.StatusOK)
	steps := []struct{ method, path, body string }{
		{http.MethodGet, "/v2/access-token", ""},
		{http.MethodGet, "/__control/webhooks", ""},
		{http.MethodPost, "/__control/webhooks/deliver", `{"max":2}`},
		{http.MethodPost, "/__control/clock", `{"advance":"50s"}`},
		{http.MethodGet, link, ""},
		{http.MethodPost, gated, `{"commit":"HEAD","branch":"main"}`},
		{http.MethodPost, "/__control/clock", `{"advance":"2h"}`},
		{http.MethodPost, "/__control/webhooks/deliver", ""},
		{http.MethodGet, "/v2/builds?per_page=100", ""},
		{http.MethodGet, control.RunnersPath, ""},
		{http.MethodGet, "/__control/status", ""},
	}
	for _, s := range steps {
		ask := func(f *fixture) string {
			got := f.send(s.method, s.path, "Bearer "+all, s.body)
			sent := bot.heard()
			said := append(make([]string, 0, 1+len(sent)), fmt.Sprintf("%d %v %s", got.status, got.header, got.raw))
			for _, one := range sent {
				one.header.Del("Content-Length") // the two servers' addresses may not be as long
				said = append(said, fmt.Sprintf("sent %v %s", one.header, one.raw))
			}
			return strings.ReplaceAll(strings.ReplaceAll(strings.Join(said, "\n"), f.url, "http://twin"), h.url, "http://twin") // what was made before the dump has the first's
		}
		if a, b := ask(h.fixture), ask(second); a != b || strings.HasPrefix(a, "5") {
			t.Errorf("%s %s: the first answers\n%s\nand the second\n%s", s.method, s.path, a, b)
		}
	}
	was, is := strings.Split(h.everything(), "\n"), strings.Split(second.everything(), "\n")
	for i := range min(len(was), len(is)) {
		if a, b := strings.ReplaceAll(was[i], h.url, "http://twin"), strings.ReplaceAll(strings.ReplaceAll(is[i], second.url, "http://twin"), h.url, "http://twin"); a != b {
			t.Fatalf("the first has\n%s\nand the second\n%s", a, b)
		}
	}
	if len(was) != len(is) {
		t.Errorf("the first has %d rows, and the second %d", len(was), len(is))
	}
}

// everything is all that the twin's state has.
func (f *fixture) everything() string {
	f.t.Helper()
	img, err := f.twin.Image()
	if err != nil {
		f.t.Fatal(err)
	}
	state, err := engine.NewState(img, twin.Modules()...)
	if err != nil {
		f.t.Fatal(err)
	}
	defer state.Close() //nolint:errcheck // a test's
	all, err := state.Dump(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	return all
}

// TestAFaultLeavesNothing: a request to the API whose write fails, and one to /__control whose
// second does, is the twin's own 500, and leaves nothing: not what it spent, nor the first write.
func TestAFaultLeavesNothing(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, c := range []struct {
		nth                       int
		method, path, token, body string
	}{
		{2, http.MethodPut, "/__control/orgs/umbrella", "", `{"owner":"` + alice + `","name":"Umbrella","clusters":{"Default cluster":{"default_queue":"default"}}}`},
		{1, http.MethodDelete, "/v2/access-token", "Bearer alice-token", ""},
	} {
		f.writes.LeavesNothing(t, c.nth, f.everything, func() (int, string) {
			got := f.send(c.method, c.path, c.token, c.body)
			if mark := got.header.Get("X-Twin-Fault"); mark != "" {
				t.Errorf("its mark is sent: %s", mark)
			}
			return got.status, got.raw
		})
	}
}

// TestAFailedReadLeavesNothing: a read has no error to give, so one that fails ends the request
// wherever that is, in the twin's own 500, and the request counts for nothing.
func TestAFailedReadLeavesNothing(t *testing.T) {
	t.Parallel()
	f := piped(t)
	left := func() int {
		t.Helper()
		n, err := strconv.Atoi(f.ask("organizations/list-organizations", "/v2/organizations", all, http.StatusOK).header.Get("Ratelimit-Remaining"))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := left()
	if err := f.twin.Exclusive(func() error {
		return f.twin.Ask(t.Context(), func(db statedb.DB) error {
			_, err := statedb.QueryAll(t.Context(), db, statedb.Column[string], `ALTER TABLE pipelines RENAME TO gone`)
			return err
		})
	}); err != nil {
		t.Fatal(err)
	}
	got := f.send(http.MethodGet, "/v2/organizations/acme/pipelines", "Bearer "+all, "")
	if got.status != http.StatusInternalServerError || !strings.HasPrefix(got.raw, `{"message":"twin error: `) || !strings.Contains(got.raw, "no such table") || got.header.Get("X-Twin-Fault") != "" {
		t.Errorf("%d %s %v", got.status, got.raw, got.header)
	}
	if after := left(); after != before-1 {
		t.Errorf("%d requests were left, and now %d", before, after)
	}
}
