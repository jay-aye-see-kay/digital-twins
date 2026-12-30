//go:build unix

package scale_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/scale"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestMonth is a month of pushes whose jobs runner rules run, told and over HTTP: a small
// one, or of as many pushes as TWIN_MONTH says, with what it costs. Told again it makes the same
// writes.
func TestMonth(t *testing.T) {
	pushes := 16
	asked := os.Getenv("TWIN_MONTH")
	if asked != "" {
		var err error
		if pushes, err = strconv.Atoi(asked); err != nil {
			t.Fatal(err)
		}
	}
	load := func(what string, writes []eventlog.Draft, at time.Time) string {
		t.Helper()
		return timed(t, what, func() *twintest.Twin { return monthTwin(t, writes, at) })
	}
	writes, end := month(t, pushes, true)
	log := load("told with rules", writes, end)
	jobs, reports := strings.Count(log, " check_run_created "), strings.Count(log, " check_run_updated ")
	if jobs < 6*pushes || reports < 2*5*pushes { // each of the first five starts and ends
		t.Errorf("%d jobs were made, with %d reports", jobs, reports)
	}
	writes, end = month(t, 0, false)
	live := func() string {
		t.Helper()
		return timed(t, "over HTTP", func() *twintest.Twin { return pushedOverHTTP(t, writes, end, pushes) })
	}
	if log = live(); asked == "" && live() != log {
		t.Error("the same requests make other writes")
	}
}

// month is the writes of so many pushes, and when it is over.
func month(t *testing.T, pushes int, rules bool) (writes []eventlog.Draft, end time.Time) {
	t.Helper()
	w, err := scale.Month(pushes, rules)
	if err != nil {
		t.Fatal(err)
	}
	told, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range told {
		writes = append(writes, ev.Draft())
	}
	return writes, w.Now().Add(time.Hour)
}

// timed is all that a twin wrote, and says what making it cost.
func timed(t *testing.T, what string, do func() *twintest.Twin) string {
	t.Helper()
	before := cpu(t)
	tw := do()
	took := cpu(t) - before
	events := tw.Status().Seq
	t.Logf("%-28s %6d events in %5.1f s of CPU, %5.0f a second", what, events, took.Seconds(), float64(events)/took.Seconds())
	return tw.Written()
}

func monthTwin(t *testing.T, writes []eventlog.Draft, at time.Time) *twintest.Twin {
	t.Helper()
	clk, err := clock.NewManual(writes[0].At)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{
		Clock: clk, Rand: rng.New(1), RateLimits: ratelimit.Raised(1 << 30),
		Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test")), Feed: rest.NewFeedItems(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	tw.Tell(t, writes...)
	if _, err := tw.SetClock(at); err != nil {
		t.Fatal(err)
	}
	return tw
}

// pushedOverHTTP is a twin of the writes that is given the rules, and then a file at a time.
func pushedOverHTTP(t *testing.T, writes []eventlog.Draft, at time.Time, pushes int) *twintest.Twin {
	t.Helper()
	tw := monthTwin(t, writes, at)
	h, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: h}
	for _, body := range scale.MonthlyRules() {
		c.do("", http.MethodPost, "/__control/runners", json.RawMessage(body), http.StatusOK)
	}
	for n := range pushes {
		path, body, status := fmt.Sprintf("/repos/%s/contents/%s", scale.Repo, scale.File(n%scale.Files)), map[string]string{"message": "Write", "branch": "main", "content": base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(n)))}, http.StatusCreated
		if n >= scale.Files {
			var is struct{ SHA string }
			c.read(path, &is)
			body["sha"], status = is.SHA, http.StatusOK
		}
		c.do(world.Token(world.Owner), http.MethodPut, path, body, status)
		c.do("", http.MethodPost, "/__control/clock", map[string]string{"advance": scale.Apart(pushes).String()}, http.StatusOK)
	}
	var page struct {
		Runs []struct{ Conclusion string } `json:"workflow_runs"`
	}
	c.read("/repos/"+scale.Repo+"/actions/runs?per_page=100", &page)
	for _, r := range page.Runs {
		if r.Conclusion != string(prdomain.ConclusionSuccess) && r.Conclusion != string(prdomain.ConclusionFailure) {
			t.Fatalf("a run is %+v", r)
		}
	}
	return tw
}
