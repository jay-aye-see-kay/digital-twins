//go:build unix

package scale_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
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

// A step's times are the median of batches of calls.
const batches = 5

// TestScale times the twin over worlds of so many events: a small one, which only shows
// that every step works, or those that TWIN_SCALE lists. The times are the process's CPU
// time, not the wall's, since a machine is shared: run it alone in its binary (-run
// TestScale).
func TestScale(t *testing.T) {
	sizes, calls := []string{"700"}, 1
	if asked := os.Getenv("TWIN_SCALE"); asked != "" {
		sizes, calls = strings.Split(asked, ","), 5
	}
	for _, size := range sizes {
		events, err := strconv.Atoi(size)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(size, func(t *testing.T) { timeWorld(t, events, calls) })
	}
}

// cpu is the process's CPU time so far, the garbage collector's and the system's
// included.
func cpu(t *testing.T) time.Duration {
	t.Helper()
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		t.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}

func timeWorld(t *testing.T, events, calls int) {
	t.Helper()
	before := cpu(t)
	w, pulls, err := scale.World(events)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	told := cpu(t) - before
	clk, err := clock.NewStep(w.Now(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	before = cpu(t)
	tw, err := twintest.New(twin.Config{
		Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed), RateLimits: ratelimit.Raised(1 << 30),
		Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test")), Feed: rest.NewFeedItems(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	started := cpu(t) - before
	h, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d events, %d pull requests open: told in %.1f s, started in %.1f s of CPU",
		bytes.Count(seed, []byte("\n")), pulls, told.Seconds(), started.Seconds())
	c := &client{t: t, h: h}
	for _, s := range steps(c, pulls) {
		s.call(0) // what is kept from one call to the next is warm
		took := make([]time.Duration, 0, batches)
		for b := range batches {
			before := cpu(t)
			for n := range calls {
				s.call(1 + b*calls + n)
			}
			took = append(took, (cpu(t)-before)/time.Duration(calls))
		}
		slices.Sort(took)
		t.Logf("%-34s %8.1f ms (%.1f to %.1f)", s.name, ms(took[batches/2]), ms(took[0]), ms(took[batches-1]))
	}
}

func ms(d time.Duration) float64 { return d.Seconds() * 1000 }

type step struct {
	name string
	call func(n int)
}

func steps(c *client, pulls int) []step {
	const repo = "/repos/" + scale.Repo
	var (
		main = c.tip("main")
		head = c.tip(scale.Branch(pulls))
	)
	write := func(token, branch string) func(int) {
		return func(n int) {
			body := map[string]string{
				"message": "Write", "branch": branch, "content": base64.StdEncoding.EncodeToString([]byte(branch + strconv.Itoa(n))),
			}
			c.do(token, http.MethodPut, fmt.Sprintf("%s/contents/written/%s-%d.txt", repo, branch, n), body, http.StatusCreated)
		}
	}
	read := func(path string) func(int) {
		return func(int) { c.do(world.Token(world.Alice), http.MethodGet, repo+path, nil, http.StatusOK) }
	}
	return []step{
		{"read a commit's status", read("/commits/" + head + "/status")},
		{"read a commit's check runs", read("/commits/" + main + "/check-runs?per_page=100")},
		{"read a commit", read("/commits/" + main)},
		{"read a file", read("/contents/" + scale.File(1))},
		{"list 100 commits", read("/commits?per_page=100")},
		{"read a pull request", read(fmt.Sprintf("/pulls/%d", pulls))},
		{"list 100 pull requests", read("/pulls?per_page=100")},
		{"list 100 workflow runs", read("/actions/runs?per_page=100")},
		{"report a status", func(n int) {
			c.do(world.Token(world.Bob), http.MethodPost, repo+"/statuses/"+head, map[string]string{"state": "success", "context": fmt.Sprintf("ci/%d", n)}, http.StatusCreated)
		}},
		{"report a check run", func(n int) {
			body := map[string]string{"name": fmt.Sprintf("check %d", n), "head_sha": head, "status": "completed", "conclusion": "success"}
			c.do(world.CIAppToken, http.MethodPost, repo+"/check-runs", body, http.StatusCreated)
		}},
		{"comment on a pull request", func(int) {
			c.do(world.Token(world.Alice), http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", repo, pulls), map[string]string{"body": "Hello"}, http.StatusCreated)
		}},
		{"push to a pull request's branch", write(world.Token(world.Alice), scale.Branch(pulls))},
		{"push to main", write(world.Token(world.Owner), "main")},
	}
}

type client struct {
	t *testing.T
	h http.Handler
}

func (c *client) tip(branch string) string {
	c.t.Helper()
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := json.Unmarshal(c.do(world.Token(world.Alice), http.MethodGet, "/repos/"+scale.Repo+"/git/ref/heads/"+branch, nil, http.StatusOK), &ref); err != nil {
		c.t.Fatal(err)
	}
	return ref.Object.SHA
}

func (c *client) read(path string, into any) {
	c.t.Helper()
	if err := json.Unmarshal(c.do(world.Token(world.Alice), http.MethodGet, path, nil, http.StatusOK), into); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) do(token, method, path string, body any, want int) []byte {
	c.t.Helper()
	var sent bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&sent).Encode(body); err != nil {
			c.t.Fatal(err)
		}
	}
	r := httptest.NewRequestWithContext(c.t.Context(), method, path, &sent)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != want {
		c.t.Fatalf("%s %s: %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	return w.Body.Bytes()
}
