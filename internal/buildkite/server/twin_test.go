package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TestASlowBodyHoldsNothing: a client that sends its body slowly holds nobody else
// up, whether or not anything asks for the body.
func TestASlowBodyHoldsNothing(t *testing.T) {
	t.Parallel()
	f := at(t)
	const event = `{"actor":"z@x","type":"user_created","payload":{"email":"z@x","name":"Z"}}`
	if status, answer := controltest.SlowBody(t, f.url, http.MethodPost, "/_twin/events", "", event); status != http.StatusOK || !strings.Contains(answer, `"email":"z@x"`) {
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
		{http.MethodGet, "/_twin/events"},
		{http.MethodGet, "/_twin/status"},
		{http.MethodPost, "/_twin/clock"},
		{http.MethodGet, "/_twin/nothing"},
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

// TestBrokenTwin: once the projection can't follow the log, no request gets an answer
// from what it held.
func TestBrokenTwin(t *testing.T) {
	t.Parallel()
	f := at(t)
	if err := f.twin.Close(); err != nil { // the next event finds no database
		t.Fatal(err)
	}
	if got := f.send(http.MethodPost, "/_twin/limits", "", `{"organization":"acme","rest":1}`); got.status != http.StatusInternalServerError {
		t.Fatalf("the event: %d %s", got.status, got.raw)
	}
	for _, path := range []string{"/v2/user", "/v2/nothing"} {
		got := f.send(http.MethodGet, path, "Bearer alice-token", "")
		if got.status != http.StatusInternalServerError || !strings.HasPrefix(got.raw, `{"message":"twin broken: `) {
			t.Errorf("%s: %d %s", path, got.status, got.raw)
		}
	}
	if got := f.send(http.MethodGet, "/_twin/status", "", ""); got.status != http.StatusOK || strings.Contains(got.raw, `"broken":null`) {
		t.Errorf("its status: %d %s", got.status, got.raw)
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
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", RESTUser: new(7)}).
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(9)}).
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "other", REST: new(5)}).
		Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "other", RESTUser: new(3)}), manual(t))
	f.want(f.send(http.MethodGet, "/_twin/limits", "", ""),
		`{"limits":[{"organization":"acme","rest":9,"rest_user":7},{"organization":"other","rest":5,"rest_user":3}]}`)
}
