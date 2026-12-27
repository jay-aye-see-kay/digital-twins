package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
)

// TestASlowBodyHoldsNothing: a client that sends its body slowly holds nobody else up.
func TestASlowBodyHoldsNothing(t *testing.T) {
	t.Parallel()
	f := at(t)
	const event = `{"actor":"zoe","type":"user_created","payload":{"name":"zoe","email":"z@x.test"}}`
	if status, answer := controltest.SlowBody(t, f.url, http.MethodPost, "/_twin/events", "", event); status != http.StatusOK || !strings.Contains(answer, `"name":"zoe"`) {
		t.Errorf("%d %s", status, answer)
	}
	if status, answer := controltest.SlowBody(t, f.url, http.MethodPut, "/web", "Bearer bob-gone", "nothing asks for this"); status != http.StatusNotFound || answer != `{"error":"Not found"}` {
		t.Errorf("%d %s", status, answer)
	}
}

// TestTheDownloadsAPITakesABodyWhole, though none of its endpoints has one: a publish that
// is sent there by mistake hears so. SlowBody fails if nothing reads the body.
func TestTheDownloadsAPITakesABodyWhole(t *testing.T) {
	t.Parallel()
	f := at(t)
	if status, answer := controltest.SlowBody(t, f.downloads, http.MethodPut, "/web", "Bearer bob-ci", "a publish"); status != http.StatusNotImplemented {
		t.Errorf("%d %s", status, answer)
	}
}

// TestALargePublishHearsItsRefusal: npm sends all of a package before it reads the answer.
func TestALargePublishHearsItsRefusal(t *testing.T) {
	t.Parallel()
	f := at(t)
	large := strings.Repeat("x", control.MaxBody+1)
	f.want("by nobody", f.send(http.MethodPut, "/web", "", large), http.StatusUnauthorized, noBearer)
	if got := f.send(http.MethodPut, "/@acme%2fweb", "Bearer bob-ci", large); got.status != http.StatusBadRequest || got.raw != `{"error":"Bad Request: malformed JSON"}` {
		t.Errorf("by bob: %d %s", got.status, got.raw)
	}
	if got := f.send(http.MethodPost, "/_twin/events", "", large); got.status != http.StatusRequestEntityTooLarge {
		t.Errorf("to the control plane: %d", got.status)
	}
}

// TestDateIsTheClocks on every kind of answer of both origins.
func TestDateIsTheClocks(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, c := range []struct{ method, url string }{
		{http.MethodGet, f.url + "/_twin/events"},
		{http.MethodPost, f.url + "/_twin/clock"},
		{http.MethodGet, f.url + "/_twin/nothing"},
		{http.MethodGet, f.url + whoami},
		{http.MethodGet, f.url + "/-/npm/v1/tokens"},
		{http.MethodGet, f.url + "/web"},
		{http.MethodGet, f.downloads + "/downloads/point/last-day/web"},
	} {
		got := f.via(http.DefaultClient, c.method, c.url, "Bearer alice-session", `{"advance":"1h"}`)
		if date, want := got.header.Get("Date"), f.twin.ReadClock().Now.Format(http.TimeFormat); date != want {
			t.Errorf("%s %s, %d: Date %q, want %q", c.method, c.url, got.status, date, want)
		}
	}
}

// TestPathsAreTakenAsAsked: no redirect to what a path would be if it were cleaned.
func TestPathsAreTakenAsAsked(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, path := range []string{"//-/whoami", "/-//whoami", "/web/../-/whoami", "/-/whoami//"} {
		if got := f.send(http.MethodGet, path, "Bearer alice-session", ""); got.status != http.StatusNotImplemented {
			t.Errorf("%s: %d %s", path, got.status, got.raw)
		}
	}
	f.want("a tarball of a package called .", f.send(http.MethodGet, "/./-/whoami", "Bearer alice-session", ""), http.StatusNotFound, `{"error":"Not found"}`)
	f.want("one slash at the end", f.send(http.MethodGet, whoami+"/", "Bearer alice-session", ""), http.StatusOK, user("alice"))
}

// TestTheControlPlaneIsOnOneOrigin: the registry's, where no package has its name.
func TestTheControlPlaneIsOnOneOrigin(t *testing.T) {
	t.Parallel()
	f := at(t)
	if got := f.send(http.MethodGet, "/_twin/status", "", ""); got.status != http.StatusOK {
		t.Errorf("the registry's: %d %s", got.status, got.raw)
	}
	if got := f.via(http.DefaultClient, http.MethodGet, f.downloads+"/_twin/status", "", ""); got.status != http.StatusNotImplemented {
		t.Errorf("the downloads API's: %d %s", got.status, got.raw)
	}
}

// TestBrokenTwin: once the projection can't follow the log, no request gets an answer from
// what it held.
func TestBrokenTwin(t *testing.T) {
	t.Parallel()
	f := at(t)
	if err := f.twin.Close(); err != nil { // the next event finds no database
		t.Fatal(err)
	}
	if got := f.send(http.MethodPost, "/_twin/events", "", `{"actor":"zoe","type":"user_created","payload":{"name":"zoe","email":"z@x.test"}}`); got.status != http.StatusInternalServerError {
		t.Fatalf("the event: %d %s", got.status, got.raw)
	}
	for _, url := range []string{f.url + whoami, f.url + "/", f.url + "/web", f.downloads + "/downloads/point/last-day"} {
		got := f.via(http.DefaultClient, http.MethodGet, url, "Bearer alice-session", "")
		if got.status != http.StatusInternalServerError || !strings.HasPrefix(got.raw, `{"error":"twin broken: `) || !strings.Contains(got.raw, `,"message":"twin broken: `) {
			t.Errorf("%s: %d %s", url, got.status, got.raw)
		}
	}
}

// TestAFailureIsTheTwinsOwn: one while a request is served is in words npm has none of.
func TestAFailureIsTheTwinsOwn(t *testing.T) {
	t.Parallel()
	f := at(t)
	if err := f.twin.Close(); err != nil { // and nothing has told the twin yet
		t.Fatal(err)
	}
	if got := f.send(http.MethodGet, whoami, "Bearer alice-session", ""); got.status != http.StatusInternalServerError || !strings.HasPrefix(got.raw, `{"error":"twin `) {
		t.Errorf("%d %s", got.status, got.raw)
	}
}

func TestHeadIsAGetWithoutItsBody(t *testing.T) {
	t.Parallel()
	f := at(t)
	head := f.send(http.MethodHead, whoami, "Bearer alice-session", "")
	if head.status != http.StatusOK || head.raw != "" || head.header.Get("Content-Length") != "20" || head.header.Get("Content-Type") != "application/json" {
		t.Errorf("%d %q %v", head.status, head.raw, head.header)
	}
}
