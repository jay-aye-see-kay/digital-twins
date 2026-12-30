package main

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
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// reviewerSeed is a seed file whose reviewer App has its webhook at the URL.
func reviewerSeed(t *testing.T, hookURL string) string {
	t.Helper()
	w, err := world.AppReviewer(hookURL)
	if err != nil {
		t.Fatal(err)
	}
	events, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(seed, events, 0o600); err != nil {
		t.Fatal(err)
	}
	return seed
}

// awaited asks again until something is so, for a minute at most.
func awaited(t *testing.T, is func() bool) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	for !is() {
		if ctx.Err() != nil || t.Failed() {
			t.Fatal("gave up waiting")
		}
	}
}

// checked is whether all of a commit's check runs, of which there are some, are over.
func checked(t *testing.T, repo, ref string) bool {
	t.Helper()
	var checks struct {
		CheckRuns []struct{ Status string } `json:"check_runs"`
	}
	request(t, http.MethodGet, repo+"/commits/"+ref+"/check-runs", world.Token(world.Alice), "", http.StatusOK, &checks)
	return len(checks.CheckRuns) > 0 && !slices.ContainsFunc(checks.CheckRuns, func(c struct{ Status string }) bool { return c.Status != "completed" })
}

// request sends JSON and decodes the answer into out, if it isn't nil. It
// reports what goes wrong and lets the caller go on, so any goroutine may.
func request(t *testing.T, method, url, bearer, body string, want int, out any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Error(err)
		return
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return
	}
	data, err := io.ReadAll(res.Body)
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if err != nil || res.StatusCode != want {
		t.Errorf("%s %s: %d %.400s, %v; want %d", method, url, res.StatusCode, data, err, want)
		return
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Errorf("%s %s: %v: %.400s", method, url, err, data)
		}
	}
}

// reviewer is an App as GitHub asks one to be: it checks a delivery's signature,
// answers 202 and does the work after, on a goroutine of its own.
type reviewer struct {
	t   *testing.T
	api string // set before anything is sent

	queue chan event
	mu    sync.Mutex
	heard []string
}

type event struct {
	Action       string `json:"action"`
	Installation struct {
		ID int64 `json:"id"`
	} `json:"installation"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	PullRequest struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	} `json:"pull_request"`
}

func (a *reviewer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	mac := hmac.New(sha256.New, []byte(world.ReviewerHookSecret))
	mac.Write(body)
	var e event
	if err != nil || r.Header.Get("X-Hub-Signature-256") != "sha256="+hex.EncodeToString(mac.Sum(nil)) || json.Unmarshal(body, &e) != nil {
		a.t.Errorf("a delivery that isn't the twin's: %v %v", err, r.Header)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	name := strings.TrimSpace(r.Header.Get("X-GitHub-Event") + " " + e.Action) //nolint:canonicalheader // as GitHub spells it
	a.mu.Lock()
	a.heard = append(a.heard, name)
	a.mu.Unlock()
	w.WriteHeader(http.StatusAccepted)
	if name == "pull_request synchronize" {
		a.queue <- e
	}
}

// review makes a token for the installation it was told of, and a check run on
// the new head, which it completes.
func (a *reviewer) review(e event) {
	now := time.Now() //nolint:forbidigo // an App's own clock, against a twin on a wall clock
	jwt, err := auth.SignJWT(appkey.For(world.Reviewer), world.WriterClientID(world.Reviewer), now.Add(-time.Minute), now.Add(9*time.Minute))
	if err != nil {
		a.t.Error(err)
		return
	}
	var token struct{ Token string }
	request(a.t, http.MethodPost, fmt.Sprintf("%s/app/installations/%d/access_tokens", a.api, e.Installation.ID), jwt, "", http.StatusCreated, &token)
	runs := a.api + "/repos/" + e.Repository.FullName + "/check-runs"
	var run struct{ ID int64 }
	request(a.t, http.MethodPost, runs, token.Token, fmt.Sprintf(`{"name":"review","head_sha":%q,"status":"in_progress"}`, e.PullRequest.Head.SHA), http.StatusCreated, &run)
	request(a.t, http.MethodPatch, fmt.Sprintf("%s/%d", runs, run.ID), token.Token, `{"conclusion":"success"}`, http.StatusOK, nil)
}

// TestConsumerReviewsOnAWallClock runs the command as a developer would, on a
// wall clock, with their App beside it. Someone pushes to a pull request; the
// twin tells the App by itself, the App answers 202 and reviews in the
// background, and the test waits for the review's event and then for quiet: no
// sleep and no polling. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks#respond-within-10-seconds
func TestConsumerReviewsOnAWallClock(t *testing.T) {
	t.Parallel()
	app := &reviewer{t: t, queue: make(chan event, 10)}
	srv := httptest.NewServer(app)
	addr, _, stop := runInBackground(t, "-seed-file", reviewerSeed(t, srv.URL+"/webhook"), "-clock", "wall")
	app.api = "http://" + addr
	worked := make(chan struct{})
	go func() {
		defer close(worked)
		for e := range app.queue {
			app.review(e)
		}
	}()

	var after struct {
		Settled  bool
		Withheld []struct{ Event string }
	}
	const ledger = "/repos/" + world.RepoLedger
	request(t, http.MethodPut, app.api+ledger+"/contents/notes.md", world.Token(world.Alice), `{"message":"Take notes","content":"bm90ZXMK","branch":"skip-voided"}`, http.StatusCreated, nil)
	awaited(t, func() bool { return checked(t, app.api+ledger, "skip-voided") })
	request(t, http.MethodPost, app.api+"/_twin/webhooks/wait", "", `{"settled":true,"timeout":60}`, http.StatusOK, &after)
	if !after.Settled {
		t.Errorf("%+v", after)
	}
	app.mu.Lock()
	heard := slices.Clone(app.heard)
	app.mu.Unlock()
	if want := []string{"push", "pull_request synchronize", "check_suite requested", "check_run created", "check_run completed", "check_suite completed"}; !slices.Equal(heard, want) {
		t.Errorf("the App heard %q, want %q", heard, want)
	}
	var checks struct {
		CheckRuns []struct{ Name, Conclusion string } `json:"check_runs"`
	}
	request(t, http.MethodGet, app.api+ledger+"/commits/skip-voided/check-runs", world.Token(world.Alice), "", http.StatusOK, &checks)
	if len(checks.CheckRuns) != 1 || checks.CheckRuns[0].Conclusion != "success" {
		t.Errorf("the head's checks: %+v", checks)
	}
	close(app.queue)
	<-worked
	if err := stop(); err != nil {
		t.Errorf("run returned %v on shutdown", err)
	}
	srv.Close()
}

// goroutines is every goroutine's stack.
func goroutines() string {
	buf := make([]byte, 1<<20)
	return string(buf[:runtime.Stack(buf, true)])
}

// TestStoppingHangsUpOnTheApp stops the command (what SIGTERM does) while an App
// has a delivery that it doesn't answer: the twin's own on a wall clock, a
// deliver's on a step clock. The App is hung up on, who asked is told, and nothing
// of the twin's still runs. Not parallel, as it looks at every goroutine there is.
func TestStoppingHangsUpOnTheApp(t *testing.T) { //nolint:paralleltest // it looks at all goroutines
	for _, clockMode := range []string{"wall", "step"} {
		t.Run(clockMode, func(t *testing.T) {
			reached, hungUp := make(chan struct{}), make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body) // or net/http doesn't see the twin go
				close(reached)
				<-r.Context().Done()
				close(hungUp)
			}))
			defer srv.Close()
			addr, _, stop := runInBackground(t, "-seed-file", reviewerSeed(t, srv.URL), "-clock", clockMode)
			api := "http://" + addr
			request(t, http.MethodPost, api+"/repos/"+world.RepoLedger+"/issues/1/comments", world.Token(world.Alice), `{"body":"Ready?"}`, http.StatusCreated, nil)
			answered := make(chan struct{})
			go func() {
				defer close(answered)
				if clockMode == "wall" {
					return // nobody asked for it
				}
				var refusal struct{ Message string }
				request(t, http.MethodPost, api+"/_twin/webhooks/deliver", "", "", http.StatusServiceUnavailable, &refusal)
				if !strings.Contains(refusal.Message, "deliveries were stopped") {
					t.Errorf("deliver was told %q", refusal.Message)
				}
			}()
			<-reached
			if err := stop(); err != nil {
				t.Errorf("run returned %v", err)
			}
			<-hungUp
			<-answered
			if stacks := goroutines(); strings.Contains(stacks, "/internal/twin.") || strings.Contains(stacks, "/internal/webhook.") {
				t.Errorf("still running:\n%s", stacks)
			}
		})
	}
}
