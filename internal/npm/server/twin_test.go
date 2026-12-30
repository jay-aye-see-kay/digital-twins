package server_test

import (
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
)

// TestASlowBodyHoldsNothing: a client that sends its body slowly holds nobody else up.
func TestASlowBodyHoldsNothing(t *testing.T) {
	t.Parallel()
	f := at(t)
	if status, answer := controltest.SlowBody(t, f.url, http.MethodPost, "/__control/clock", "", `{"advance":"1h"}`); status != http.StatusOK || !strings.Contains(answer, `"now":"2026-01-01T02:00:00Z"`) {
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
	if got := f.send(http.MethodPost, "/__control/clock", "", `"`+large); got.status != http.StatusRequestEntityTooLarge {
		t.Errorf("to the control plane: %d", got.status)
	}
}

// TestDateIsTheClocks on every kind of answer of both origins.
func TestDateIsTheClocks(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, c := range []struct{ method, url string }{
		{http.MethodGet, f.url + "/__control/status"},
		{http.MethodPost, f.url + "/__control/clock"},
		{http.MethodGet, f.url + "/__control/nothing"},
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
	if got := f.send(http.MethodGet, "/__control/status", "", ""); got.status != http.StatusOK {
		t.Errorf("the registry's: %d %s", got.status, got.raw)
	}
	if got := f.via(http.DefaultClient, http.MethodGet, f.downloads+"/__control/status", "", ""); got.status != http.StatusNotImplemented {
		t.Errorf("the downloads API's: %d %s", got.status, got.raw)
	}
}

// TestAFailureIsTheTwinsOwn: one while a request is served is in words npm has none of.
func TestAFailureIsTheTwinsOwn(t *testing.T) {
	t.Parallel()
	f := at(t)
	if err := f.twin.Close(); err != nil { // and nothing has told the twin yet
		t.Fatal(err)
	}
	for _, url := range []string{f.url + whoami, f.url + "/", f.url + "/web", f.downloads + "/downloads/point/last-day"} {
		got := f.via(http.DefaultClient, http.MethodGet, url, "Bearer alice-session", "")
		if got.status != http.StatusInternalServerError || !strings.HasPrefix(got.raw, `{"error":"twin error: `) || !strings.Contains(got.raw, `,"message":"twin error: `) {
			t.Errorf("%s: %d %s", url, got.status, got.raw)
		}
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

// TestABusyWorldGoesOn: a twin with counts that are yet to be shown, downloads of today and a
// clock that steps, dumped and loaded, answers what comes next as the first does.
func TestABusyWorldGoesOn(t *testing.T) {
	t.Parallel()
	clk, err := clock.NewStep(time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	const tarball = "/web/-/web-1.0.0.tgz"
	first := serve(t, old().Publish("ann", pack("web", "1.1.0")).At(time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)).Do("ann", ci("ann", "*")).
		Do(harness, countdomain.ConsistencySet{DownloadsDelay: new(int64(6 * 3600))}).Do(harness, told("web", "2026-12-24", countdomain.All("1.0.0"), 3, 4)), clk)
	if got, _ := first.publish("ann-ci", "web", document(t, pack("web", "1.2.0"), nil)); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.raw)
	}
	first.send(http.MethodGet, tarball, "", "")
	first.via(http.DefaultClient, http.MethodGet, first.downloads+"/downloads/point/last-day", "", "") // which numbers the answers after it
	img, err := first.twin.Image()
	if err != nil {
		t.Fatal(err)
	}
	second := serveTwin(t, twin.Config{From: projection.ImageOf(img.Bytes())})
	steps := []struct{ method, path, body string }{
		{http.MethodGet, tarball, ""},
		{http.MethodGet, "/web", ""},
		{http.MethodPut, "/web", document(t, pack("web", "1.3.0"), nil)},
		{http.MethodPut, "/web", document(t, pack("web", "1.3.0"), nil)}, // which is there
		{http.MethodPost, "/__control/clock", `{"advance":"13h"}`},
		{http.MethodGet, "/downloads/range/last-week/web", ""},
		{http.MethodPost, "/__control/clock", `{"advance":"24h"}`},
		{http.MethodGet, "/downloads/range/last-week/web", ""},
		{http.MethodGet, "/versions/web/last-week", ""},
		{http.MethodPut, "/other", document(t, pack("other", "1.0.0"), nil)},
		{http.MethodGet, "/other", ""},
		{http.MethodGet, "/__control/status", ""},
	}
	for _, s := range steps {
		ask := func(f *fixture) string {
			url := f.url
			if strings.HasPrefix(s.path, "/downloads/") || strings.HasPrefix(s.path, "/versions/") {
				url = f.downloads
			}
			got := f.via(http.DefaultClient, s.method, url+s.path, "Bearer ann-ci", s.body)
			got.header.Del("ETag") // which is of a body with the server's address
			return strings.ReplaceAll(fmt.Sprintf("%d %v %s", got.status, got.header, got.raw), f.url, "http://twin")
		}
		if a, b := ask(first), ask(second); a != b || strings.HasPrefix(a, "5") {
			t.Errorf("%s %s: the first answers\n%s\nand the second\n%s", s.method, s.path, a, b)
		}
	}
	was, is := strings.Split(first.everything(), "\n"), strings.Split(second.everything(), "\n")
	for i := range min(len(was), len(is)) {
		if a, b := strings.ReplaceAll(was[i], first.url, "http://twin"), strings.ReplaceAll(strings.ReplaceAll(is[i], second.url, "http://twin"), first.url, "http://twin"); a != b {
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
	state, err := engine.NewState(img, twin.Modules(pkgdomain.NewTarballs())...)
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

// TestAFaultLeavesNothing: a publish whose write fails, and a request to /__control whose second
// does, is the twin's own 500, and leaves nothing.
func TestAFaultLeavesNothing(t *testing.T) {
	t.Parallel()
	f := at(t)
	for _, c := range []struct {
		nth                       int
		method, path, token, body string
	}{
		{2, http.MethodPut, "/__control/orgs/umbrella", "", `{"owner":"alice","members":{"bob":"developer"}}`},
		{1, http.MethodPut, path("@acme/web"), "Bearer bob-ci", document(t, pack("@acme/web", "1.0.0"), pkgdomain.Public)},
	} {
		f.writes.LeavesNothing(t, c.nth, f.everything, func() (int, string) {
			got := f.send(c.method, c.path, c.token, c.body)
			return got.status, got.raw
		})
	}
}
