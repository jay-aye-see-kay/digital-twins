//go:build unix

package scale_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/scale"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// scripted is a line of a saved log that scripts a runner rule.
var scripted = regexp.MustCompile(`(?m)^\{"seq":(\d+),"at":"([^"]+)","actor":"twin","type":"runner_scripted",.*$`)

// TestMonth is a month of pushes whose jobs runner rules run, as a seed and over HTTP: a small
// one, or of as many pushes as TWIN_MONTH says, with what it costs. Told again it is the same
// log, and what that saves loads to the same bytes, with the rules in it or without: what a
// rule had happen is in the log.
func TestMonth(t *testing.T) {
	pushes := 16
	asked := os.Getenv("TWIN_MONTH")
	if asked != "" {
		var err error
		if pushes, err = strconv.Atoi(asked); err != nil {
			t.Fatal(err)
		}
	}
	load := func(what string, seed []byte, at time.Time) string {
		t.Helper()
		return timed(t, what, func() *twin.Twin { return monthTwin(t, seed, at) })
	}
	seed, end := month(t, pushes, true)
	log := load("a seed with rules", seed, end)
	jobs, reports := strings.Count(log, `"type":"check_run_created"`), strings.Count(log, `"type":"check_run_updated"`)
	if jobs < 6*pushes || reports < 2*5*pushes { // each of the first five starts and ends
		t.Errorf("%d jobs were made, with %d reports", jobs, reports)
	}
	if load("its saved log", []byte(log), end) != log {
		t.Error("the saved log loads as another")
	}
	bare := scripted.ReplaceAllString(log, `{"seq":$1,"at":"$2","actor":"twin","type":"token_issued","payload":{"token":"in-place-of-$1","login":"alice","scopes":[]}}`)
	if bare == log || load("that without its rules", []byte(bare), end) != bare {
		t.Error("without the rules it loads as another")
	}

	seed, end = month(t, 0, false)
	live := func() string {
		t.Helper()
		return timed(t, "over HTTP", func() *twin.Twin { return pushedOverHTTP(t, seed, end, pushes) })
	}
	if log = live(); controltest.Events(load("its saved log", []byte(log), end.AddDate(1, 0, 0))) != controltest.Events(log) {
		t.Error("the saved log loads as another")
	}
	if asked == "" && live() != log {
		t.Error("the same requests make another log")
	}
}

// month is a seed of so many pushes, and when it is over.
func month(t *testing.T, pushes int, rules bool) (seed []byte, end time.Time) {
	t.Helper()
	w, err := scale.Month(pushes, rules)
	if err != nil {
		t.Fatal(err)
	}
	if seed, err = w.JSONL(); err != nil {
		t.Fatal(err)
	}
	return seed, w.Now().Add(time.Hour)
}

// timed is the log of a twin, and says what making it cost.
func timed(t *testing.T, what string, do func() *twin.Twin) string {
	t.Helper()
	before := cpu(t)
	tw := do()
	took := cpu(t) - before
	events := tw.Status().Seq
	t.Logf("%-28s %6d events in %5.1f s of CPU, %5.0f a second", what, events, took.Seconds(), float64(events)/took.Seconds())
	var log bytes.Buffer
	if err := tw.Save(&log); err != nil {
		t.Fatal(err)
	}
	return log.String()
}

func monthTwin(t *testing.T, seed []byte, at time.Time) *twin.Twin {
	t.Helper()
	clk, err := clock.NewManual(at)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{
		Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed), RateLimits: ratelimit.Raised(1 << 30),
		Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test")), Feed: rest.NewFeedItems(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	return tw
}

// pushedOverHTTP is a twin of the seed that is given the rules, and then a file at a time.
func pushedOverHTTP(t *testing.T, seed []byte, at time.Time, pushes int) *twin.Twin {
	t.Helper()
	tw := monthTwin(t, seed, at)
	h, err := server.New(tw)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: h}
	for _, body := range scale.MonthlyRules() {
		c.do("", http.MethodPost, "/_twin/runners", json.RawMessage(body), http.StatusOK)
	}
	for n := range pushes {
		path, body, status := fmt.Sprintf("/repos/%s/contents/%s", scale.Repo, scale.File(n%scale.Files)), map[string]string{"message": "Write", "branch": "main", "content": base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(n)))}, http.StatusCreated
		if n >= scale.Files {
			var is struct{ SHA string }
			c.read(path, &is)
			body["sha"], status = is.SHA, http.StatusOK
		}
		c.do(world.Token(world.Owner), http.MethodPut, path, body, status)
		c.do("", http.MethodPost, "/_twin/clock", map[string]string{"advance": scale.Apart(pushes).String()}, http.StatusOK)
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
