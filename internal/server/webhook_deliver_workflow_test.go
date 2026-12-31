package server

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/hooks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// hookApp is a consumer: an App's webhook server, which checks each delivery's
// signature with its own code before it looks at it.
type hookApp struct {
	t   *testing.T
	srv *httptest.Server
	// secret is the webhook's, world.ReviewerHookSecret if empty.
	secret string

	mu     sync.Mutex
	got    []string
	handle func(w http.ResponseWriter, r *http.Request, name string, payload hookPayload)
}

type hookPayload struct {
	Action       string `json:"action"`
	Installation struct {
		ID int64 `json:"id"`
	} `json:"installation"`
	Sender struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"sender"`
	PullRequest struct {
		Number int    `json:"number"`
		NodeID string `json:"node_id"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	} `json:"pull_request"`
	Comment struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
	} `json:"comment"`
	Thread struct {
		NodeID   string `json:"node_id"`
		Comments []struct {
			ID int64 `json:"id"`
		} `json:"comments"`
	} `json:"thread"`
	CheckRun struct {
		ID      int64  `json:"id"`
		HeadSHA string `json:"head_sha"`
	} `json:"check_run"`
	CheckSuite struct {
		HeadSHA string `json:"head_sha"`
	} `json:"check_suite"`
	MergeGroup struct {
		HeadSHA string `json:"head_sha"`
		HeadRef string `json:"head_ref"`
	} `json:"merge_group"`
	WorkflowRun struct {
		ID         int64   `json:"id"`
		RunAttempt int     `json:"run_attempt"`
		HeadBranch string  `json:"head_branch"`
		Conclusion *string `json:"conclusion"`
	} `json:"workflow_run"`
	WorkflowJob struct {
		ID      int64    `json:"id"`
		Name    string   `json:"name"`
		HeadSHA string   `json:"head_sha"`
		Labels  []string `json:"labels"`
	} `json:"workflow_job"`
	Reason string `json:"reason"`
	// Ref, Before, After and Commits are a push's.
	Ref             string     `json:"ref"`
	Before          string     `json:"before"`
	After           string     `json:"after"`
	Commits         []struct{} `json:"commits"`
	RequestedAction struct {
		Identifier string `json:"identifier"`
	} `json:"requested_action"`
}

func newHookApp(t *testing.T) *hookApp {
	t.Helper()
	a := &hookApp{t: t}
	a.srv = httptest.NewServer(a)
	t.Cleanup(a.srv.Close)
	return a
}

// on is what the App does with a delivery from now on, before it answers 200 if
// it hasn't answered. It is given "event action".
func (a *hookApp) on(handle func(w http.ResponseWriter, r *http.Request, name string, payload hookPayload)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.handle = handle
}

// received lists the deliveries so far, and forgets them.
func (a *hookApp) received() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.got
	a.got = nil
	return out
}

func (a *hookApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		a.t.Error(err)
	}
	mac := hmac.New(sha256.New, []byte(cmp.Or(a.secret, world.ReviewerHookSecret)))
	mac.Write(body)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); !hmac.Equal([]byte(want), []byte(r.Header.Get("X-Hub-Signature-256"))) {
		a.t.Errorf("signature %q, want %q", r.Header.Get("X-Hub-Signature-256"), want)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var payload hookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		a.t.Error(err)
	}
	name := strings.TrimSpace(r.Header.Get("X-GitHub-Event") + " " + payload.Action) //nolint:canonicalheader // as GitHub spells it
	a.mu.Lock()
	a.got = append(a.got, name)
	handle := a.handle
	a.mu.Unlock()
	if handle != nil {
		handle(w, r, name, payload)
	}
}

// call is one of the App's API calls from inside its handler, where a test
// can't be ended.
func (a *hookApp) call(method, url, bearer, body string, want int, out any) {
	req, err := http.NewRequestWithContext(a.t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		a.t.Error(err)
		return
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Error(err)
		return
	}
	defer closeBody(a.t, res)
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		a.t.Errorf("%s %s: %d %s, %v", method, url, res.StatusCode, data, err)
		return
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			a.t.Error(err)
		}
	}
}

const deliverPath = "/__control/webhooks/deliver"

func deliver(t *testing.T, f *fixture, body string) deliverJSON {
	t.Helper()
	var out deliverJSON
	readerDecode(t, f.do(http.MethodPost, deliverPath, "", body), http.StatusOK, &out)
	return out
}

// reinstall uninstalls the reviewer App and installs it again: two deliveries.
func reinstall(t *testing.T, f *fixture) {
	t.Helper()
	f.tell(write.By("owen", orgdomain.AppUninstalled{App: "reviewer", Org: "acme"}))
	f.tell(write.By("owen", orgdomain.AppInstalled{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: map[string]string{"metadata": "read"}}))
}

// TestAppCalledBack is an App that, inside its webhook's handler and before it
// answers, makes a token for the installation it is told of and uses the API
// with it. One deliver sends all there is and ends settled. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/using-webhooks/handling-webhook-deliveries
// https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries
func TestAppCalledBack(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f, apps := newAppReviewer(t, app.srv.URL+"/webhook")
	jwt := apps.JWT(world.Reviewer)
	reinstall(t, f)
	before := f.twin.Status()
	app.on(func(w http.ResponseWriter, _ *http.Request, name string, payload hookPayload) {
		if name != "installation created" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var token struct{ Token string }
		app.call(http.MethodPost, fmt.Sprintf("%s/app/installations/%d/access_tokens", f.srv.URL, payload.Installation.ID), jwt, "", http.StatusCreated, &token)
		var reach struct {
			Repositories []struct {
				FullName string `json:"full_name"`
			}
		}
		app.call(http.MethodGet, f.srv.URL+"/installation/repositories", token.Token, "", http.StatusOK, &reach)
		if len(reach.Repositories) != 1 || reach.Repositories[0].FullName != world.RepoLedger {
			t.Errorf("the installation reaches %+v", reach)
		}
		var list webhooksJSON
		app.call(http.MethodGet, f.srv.URL+"/__control/webhooks", "", "", http.StatusOK, &list)
		if last := list.Deliveries[len(list.Deliveries)-1]; last.State != "in_flight" || list.Settled {
			t.Errorf("while it is handled: %s, settled %v", last.State, list.Settled)
		}
		app.call(http.MethodPost, f.srv.URL+deliverPath, "", "", http.StatusConflict, nil)
		w.Header().Set("X-Worker", "1")
		_, _ = w.Write([]byte("reviewed"))
	})
	out := deliver(t, f, "")
	want := []string{"installation deleted", "installation created"}
	if got := app.received(); !slices.Equal(got, want) {
		t.Errorf("the App got %q, want %q", got, want)
	}
	if got := names(out.Delivered); !slices.Equal(got, []string{"reviewer installation deleted attempted", "reviewer installation created attempted"}) {
		t.Fatalf("delivered %q", got)
	}
	after := f.twin.Status()
	if !out.Settled || out.NextDue != nil || out.Withheld == nil || len(out.Withheld)+len(out.Blocked) != 0 || out.Seq != after.Seq {
		t.Errorf("not settled: %+v", out)
	}
	// Three writes: the attempts, which don't move a step clock, and the token.
	if after.Seq != before.Seq+3 || after.Clock.Now.Sub(before.Clock.Now) != after.Clock.Step {
		t.Errorf("from %+v to %+v", before, after)
	}
	first, second := owedAfter(t, f, before.Seq-2)[0].Attempt, owedAfter(t, f, before.Seq-2)[1].Attempt
	if *first.Status != "OK" || *first.StatusCode != 204 || first.Duration != 0 {
		t.Errorf("the first attempt: %+v", first)
	}
	if *second.Status != "OK" || *second.StatusCode != 200 || second.Duration != 1 || second.Response.Body != "reviewed" ||
		!slices.ContainsFunc(second.Response.Headers, isHeader("X-Worker")) ||
		slices.ContainsFunc(second.Response.Headers, isHeader("Date")) {
		t.Errorf("the second attempt: %+v %+v", second, second.Response)
	}
}

func isHeader(name string) func(hooks.Header) bool {
	return func(h hooks.Header) bool { return h.Name == name }
}

// TestDeliveriesCauseDeliveries: what a handler causes is sent by the same
// deliver, after what was owed before it. An App that always causes another is
// stopped by max. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#installation_repositories
func TestDeliveriesCauseDeliveries(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f, _ := newAppReviewer(t, app.srv.URL)
	cause := func(repos string) {
		app.call(http.MethodPut, f.srv.URL+"/__control/apps/reviewer/installations/acme", "", `{"repositories":[`+repos+`]}`, http.StatusOK, nil)
	}
	reinstall(t, f)
	app.on(func(_ http.ResponseWriter, _ *http.Request, name string, _ hookPayload) {
		if name == "installation deleted" {
			cause(`"ledger","api"`)
		}
	})
	if out := deliver(t, f, ""); len(out.Delivered) != 3 || !out.Settled {
		t.Errorf("%q, settled %v", names(out.Delivered), out.Settled)
	}
	if got, want := app.received(), []string{"installation deleted", "installation created", "installation_repositories added"}; !slices.Equal(got, want) {
		t.Errorf("the App got %q, want %q", got, want)
	}

	app.on(func(_ http.ResponseWriter, _ *http.Request, name string, _ hookPayload) {
		if name == "installation_repositories added" {
			cause(`"ledger"`)
		} else {
			cause(`"ledger","api"`)
		}
	})
	f.tell(write.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: map[string]string{"metadata": "read"}}))
	out := deliver(t, f, `{"max":5}`)
	if len(out.Delivered) != 5 || out.Settled || out.NextDue == nil || len(app.received()) != 5 {
		t.Errorf("an App that never ends: %q, settled %v, next due %v", names(out.Delivered), out.Settled, out.NextDue)
	}
	app.on(nil)
	if out := deliver(t, f, ""); len(out.Delivered) != 1 || !out.Settled {
		t.Errorf("once it ends: %q, settled %v", names(out.Delivered), out.Settled)
	}
}

// TestDeliveriesThatFail: the App answers 500, or is down, and the twin says so
// in GitHub's words and doesn't try again. A target that isn't allowed is not
// called, and not recorded as GitHub failing to reach it. Offline and believed,
// not a recording:
// https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/troubleshooting-webhooks
func TestDeliveriesThatFail(t *testing.T) {
	t.Parallel()
	t.Run("answers", func(t *testing.T) {
		t.Parallel()
		app := newHookApp(t)
		f, _ := newAppReviewer(t, app.srv.URL)
		reinstall(t, f)
		app.on(func(w http.ResponseWriter, _ *http.Request, name string, _ hookPayload) {
			if name == "installation created" {
				w.Header().Set("Location", "http://203.0.113.1/")
				w.WriteHeader(http.StatusFound)
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		})
		out := deliver(t, f, "")
		if len(out.Delivered) != 2 || !out.Settled || len(app.received()) != 2 {
			t.Fatalf("%+v", out)
		}
		if a := out.Delivered[0].Attempt; a.Status == nil || *a.Status != "invalid HTTP response" || *a.StatusCode != 500 || a.Response != nil {
			t.Errorf("a 500: %+v", a)
		}
		if d := out.Delivered[1]; d.Attempt.Status != nil || *d.Attempt.StatusCode != 302 || !strings.Contains(d.Reason, "W4") {
			t.Errorf("a redirect: %+v %s", d.Attempt, d.Reason)
		}
		if out := deliver(t, f, ""); len(out.Delivered) != 0 {
			t.Errorf("tried again: %+v", out)
		}
	})
	t.Run("refused", func(t *testing.T) {
		t.Parallel()
		app := newHookApp(t)
		app.srv.Close()
		f, _ := newAppReviewer(t, app.srv.URL)
		reinstall(t, f)
		out := deliver(t, f, "")
		if len(out.Delivered) != 2 || !out.Settled {
			t.Fatalf("%+v", out)
		}
		if a := out.Delivered[0].Attempt; a.Status == nil || *a.Status != "failed to connect to network" || *a.StatusCode != 502 {
			t.Errorf("%+v", a)
		}
	})
}

// TestABlockedDelivery: one that may not be sent never settles, until the harness lets it go.
func TestABlockedDelivery(t *testing.T) {
	t.Parallel()
	// TestOutboundAccess in internal/webhook checks that no connection is
	// tried. The address is one kept for documentation.
	f, _ := newAppReviewer(t, "http://203.0.113.1/hook")
	reinstall(t, f)
	seq := f.twin.Status().Seq
	for range 2 {
		out := deliver(t, f, "")
		if len(out.Delivered) != 0 || out.Settled || out.NextDue != nil || len(out.Blocked) != 2 || out.Seq != seq {
			t.Fatalf("%+v", out)
		}
		if d := out.Blocked[0]; d.State != "blocked" || d.Attempt != nil || !strings.Contains(d.Reason, "--webhook-allow 203.0.113.1:80") {
			t.Errorf("%+v", d)
		}
	}
	if r := f.do(http.MethodPost, "/__control/webhooks/wait", "", ""); r.status != http.StatusConflict || !strings.Contains(r.body, "DELETE /__control/webhooks lets them go") {
		t.Errorf("a wait for them: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodDelete, "/__control/webhooks?state=blocked", "", ""); r.status != http.StatusOK || r.body != `{"settled":true,"next_due":null,"deliveries":[]}` {
		t.Errorf("let go: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodPost, "/__control/webhooks/wait", "", ""); r.status != http.StatusOK || strings.Count(r.body, "webhook target not allowed") != 2 {
		t.Errorf("a wait after that: %d %s", r.status, r.body)
	}
}

// TestAHungDelivery: the harness gives up on a deliver whose App doesn't answer.
// The delivery is owed again with nothing recorded, and the next deliver sends
// it.
func TestAHungDelivery(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f, _ := newAppReviewer(t, app.srv.URL)
	start := f.twin.Status().Seq
	reinstall(t, f)
	seq := f.twin.Status().Seq

	ended := make(chan struct{})
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(ended)
		f.srv.Config.Handler.ServeHTTP(w, r)
	}))
	defer front.Close()
	harness, err := new(net.Dialer).DialContext(t.Context(), "tcp", front.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	app.on(func(_ http.ResponseWriter, r *http.Request, _ string, _ hookPayload) {
		if err := harness.Close(); err != nil {
			t.Error(err)
		}
		<-r.Context().Done() // the twin hung up
	})
	if _, err := io.WriteString(harness, "POST "+deliverPath+" HTTP/1.1\r\nHost: twin\r\nContent-Length: 2\r\n\r\n{}"); err != nil {
		t.Fatal(err)
	}
	<-ended
	if got := names(ofEvents(owedAfter(t, f, start), installationEvents())); !slices.Equal(got, []string{"reviewer installation deleted owed", "reviewer installation created owed"}) || f.twin.Status().Seq != seq {
		t.Errorf("after: %q, and the last event is %d, was %d", got, f.twin.Status().Seq, seq)
	}
	app.on(nil)
	app.received()
	if out := deliver(t, f, ""); len(out.Delivered) != 2 || !out.Settled || len(app.received()) != 2 {
		t.Errorf("asked again: %+v", out)
	}
}

// TestDeliverRefusals: what deliver can't do or doesn't understand, and an
// attempt from anyone but the sender.
func TestDeliverRefusals(t *testing.T) {
	t.Parallel()
	f, _ := newAppReviewer(t, "http://203.0.113.1/")
	reinstall(t, f)
	log := f.written()
	for _, body := range []string{`{"max":0}`, `{"max":-1}`, `{"from_sequence":0}`, `{"most":1}`, `{} {}`, `[`} {
		if r := f.do(http.MethodPost, deliverPath, "", body); r.status != http.StatusBadRequest || strings.Contains(r.body, "%!") {
			t.Errorf("%s: %d %s", body, r.status, r.body)
		}
	}
	owed := owedAfter(t, f, 0)
	f.refusal(write.By("twin", hooks.DeliveryAttempted{Delivery: owed[len(owed)-1].ID}))
	if now := f.written(); now != log {
		t.Error("a refusal is written")
	}
	if r := newManual(t).do(http.MethodPost, deliverPath, "", ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "webhooks are off") {
		t.Errorf("without a renderer: %d %s", r.status, r.body)
	}
	tw, err := twintest.New(twin.Config{Clock: clock.NewWall(), Rand: rng.New(1), Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://127.0.0.1"))})
	if err != nil {
		t.Fatal(err)
	}
	defer tw.Close() //nolint:errcheck // nothing was written
	if _, err := tw.Outbox().Deliver(t.Context(), 0); !errors.Is(err, outbox.ErrDeliversItself) || statusFor(err) != http.StatusConflict {
		t.Errorf("on a wall clock: %v", err)
	}
}
