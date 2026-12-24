package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/examples/reviewer/app"
	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// breakEnv has TestReviewerApp run an App that lacks one of its checks
// (TestReviewerAppNeedsItsChecks).
const breakEnv = "TWIN_TEST_BREAK_REVIEWER"

const (
	noSignature = "signature"
	noGUID      = "guid"
	noHead      = "head"
)

// TestReviewerApp is examples/reviewer, a whole App, on acme/ledger: it is told
// of what happens by its webhook alone, and holds a merge, lets it go, survives
// what deliveries and its own absence do to it, and merges. The test only plays
// the people, with git and GitHub's API, and has the twin deliver. Read the steps
// in order: each starts from what the last one left.
//
// The control plane is used to deliver, to script what goes wrong, to pass a
// minute, and to press a button, which GitHub has no API for.
//
// Offline and believed: no recording has a delivery, or an installation token
// writing any of this.
func TestReviewerApp(t *testing.T) { //nolint:tparallel // its subtests are steps, in order
	t.Parallel()
	gittest.Require(t)
	host := newReviewerHost(t)
	first := playReviewer(t, host, os.Getenv(breakEnv))
	if t.Failed() || first == "" {
		return
	}
	t.Run("the-same-again", func(t *testing.T) {
		if again := playReviewer(t, host, ""); again != first {
			t.Errorf("run again, the log is\n%s\nwas\n%s", again, first)
		}
	})
}

// TestReviewerAppNeedsItsChecks plays the scenario with an App that lacks one of
// the checks that a reviewer App is most often written without, and expects the
// step that is about it to fail, and none before. The App isn't changed: what
// comes between it and the twin undoes the check (reviewerHost, staleHeads).
// Each is a run of its own of this test binary, as its failures are real ones.
func TestReviewerAppNeedsItsChecks(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	for broken, step := range map[string]string{
		noSignature: "refuses-a-forgery",
		noGUID:      "takes-a-duplicate-once",
		noHead:      "ignores-an-old-head",
	} {
		t.Run(broken, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestReviewerApp$", "-test.v") //nolint:gosec // G204: this very binary
			cmd.Env = append(os.Environ(), breakEnv+"="+broken)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("an App without its %s check passes:\n%s", broken, out)
			}
			var failed []string
			for line := range strings.Lines(string(out)) {
				if name, ok := strings.CutPrefix(strings.TrimSpace(line), "--- FAIL: TestReviewerApp/"); ok {
					failed = append(failed, strings.Fields(name)[0])
				}
			}
			if !slices.Equal(failed, []string{step}) {
				t.Errorf("without its %s check, %q fail, want %s:\n%s", broken, failed, step, out)
			}
		})
	}
}

// playReviewer plays the scenario once and is the log it leaves, or nothing if a
// step failed.
func playReviewer(t *testing.T, host *reviewerHost, broken string) string {
	t.Helper()
	s := newReviewerStory(t, host, broken)
	f := s.f
	for _, step := range []struct {
		name string
		run  func()
	}{
		{"finds-what-is-open", s.starts},
		{"opens-and-is-blocked", s.opens},
		{"a-fix-unblocks", s.fixes},
		{"runs-again", s.runsAgain},
		{"a-person-settles-a-thread", s.settles},
		{"ignores-an-old-head", s.oldHead},
		{"takes-a-duplicate-once", s.duplicate},
		{"takes-a-pair-reversed", s.reversed},
		{"refuses-a-forgery", s.forged},
		{"was-down-for-a-push", s.down},
		{"nobody-gets-past", s.bypasses},
		{"merges", s.merges},
		{"reads-the-same-everywhere", s.readsTheSame},
		{"replays-silently", s.replays},
	} {
		ok := t.Run(step.name, func(t *testing.T) {
			s.t, s.f = t, &fixture{t: t, twin: s.f.twin, srv: s.f.srv}
			step.run()
		})
		if !ok {
			return "" // the rest start from what this step should have left
		}
	}
	return f.do(http.MethodGet, "/_twin/events", "", "").body
}

// reviewerHost is where the App runs: one address, at which it is up or down,
// and which writes down what is delivered there.
type reviewerHost struct {
	at    string
	srv   *httptest.Server
	heard []heardDelivery
}

type heardDelivery struct {
	name, guid string
	body       hookPayload
	raw        []byte
}

func newReviewerHost(t *testing.T) *reviewerHost {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "[::1]:0") // as newDownApp
	if err != nil {
		l, err = new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	h := &reviewerHost{at: l.Addr().String()}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.down)
	return h
}

func (h *reviewerHost) url() string { return "http://" + h.at + "/webhook" }

func (h *reviewerHost) down() {
	if h.srv != nil {
		h.srv.Close()
		h.srv = nil
	}
}

// up serves the App, or one that lacks the broken check: its signature check is
// undone by signing whatever comes, and its memory by a new GUID each time.
func (h *reviewerHost) up(t *testing.T, reviewer http.Handler, broken string) {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", h.at)
	if err != nil {
		t.Fatal(err)
	}
	h.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		d := heardDelivery{guid: r.Header.Get("X-Github-Delivery"), raw: raw}
		if err != nil || json.Unmarshal(raw, &d.body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		d.name = strings.TrimSpace(r.Header.Get("X-Github-Event") + " " + d.body.Action)
		h.heard = append(h.heard, d) // one is in flight at a time
		switch broken {
		case noSignature:
			r.Header.Set("X-Hub-Signature-256", signedWith(world.ReviewerHookSecret, raw))
		case noGUID:
			r.Header.Set("X-Github-Delivery", fmt.Sprintf("%s-%d", d.guid, len(h.heard)))
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		reviewer.ServeHTTP(w, r)
	}))
	if err := h.srv.Listener.Close(); err != nil {
		t.Fatal(err)
	}
	h.srv.Listener = l
	h.srv.Start()
}

func signedWith(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// staleHeads has the App see each pull request with the head its last delivery
// had, as one that goes by the payload does.
type staleHeads struct{ host *reviewerHost }

func (s staleHeads) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || r.Method != http.MethodGet || len(s.host.heard) == 0 || r.Header.Get("Accept") == "application/vnd.github.diff" {
		return res, err //nolint:wrapcheck // passed on as it is
	}
	told := s.host.heard[len(s.host.heard)-1].body.PullRequest
	if told.Number == 0 || !strings.HasSuffix(r.URL.Path, fmt.Sprintf("/pulls/%d", told.Number)) {
		return res, nil
	}
	var pull map[string]any
	err = json.NewDecoder(res.Body).Decode(&pull)
	if err := res.Body.Close(); err != nil {
		return nil, fmt.Errorf("the pull request: %w", err)
	}
	if err != nil {
		return nil, fmt.Errorf("the pull request: %w", err)
	}
	asObject(pull["head"])["sha"] = told.Head.SHA
	body, err := json.Marshal(pull)
	if err != nil {
		return nil, fmt.Errorf("the pull request: %w", err)
	}
	res.Body = io.NopCloser(bytes.NewReader(body))
	return res, nil
}

// reviewerStory is the scenario: the world, the App beside it, and alice's clone.
type reviewerStory struct {
	t      *testing.T
	f      *fixture
	host   *reviewerHost
	app    *app.App // the one running, or the last
	broken string
	client *http.Client // the App's, nil for its own
	dir    string
	number int      // alice's pull request
	heads  []string // each head it has had
	news   int      // how many of host.heard are read
}

const (
	storyPull = ledgerAPI + "/pulls/1" // the story's, open before the App starts

	roundTODO   = "// Fee is 1%. TODO: agree how to round it."
	financeTODO = "// Fee is 1%, rounded down. TODO: ask finance."
	settledLine = "// Fee is 1%, rounded down."
)

func newReviewerStory(t *testing.T, host *reviewerHost, broken string) *reviewerStory {
	t.Helper()
	w, err := world.AppReviewer(host.url())
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	host.heard = nil
	s := &reviewerStory{t: t, host: host, broken: broken, dir: t.TempDir()}
	s.f = serveEvents(t, seed, time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), WithGitDir(t.TempDir()))
	t.Cleanup(host.down) // before the twin it calls
	return s
}

// as sends a request as a person, and is GitHub's answer.
func (s *reviewerStory) as(login, method, path, body string) reply {
	s.t.Helper()
	return s.f.do(method, path, world.Token(login), body)
}

// does is as, for what has to succeed.
func (s *reviewerStory) does(login, method, path, body string) map[string]any {
	s.t.Helper()
	h := pullHooks{t: s.t, f: s.f}
	return h.rest(login, method, path, body)
}

func (s *reviewerStory) pull() string { return fmt.Sprintf("%s/pulls/%d", ledgerAPI, s.number) }

func (s *reviewerStory) says(login, words string) {
	s.t.Helper()
	s.does(login, http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", ledgerAPI, s.number), fmt.Sprintf(`{"body":%q}`, words))
}

// startApp is a new App, which knows nothing of the one before, and catches up.
func (s *reviewerStory) startApp() {
	s.t.Helper()
	settings := app.Settings{
		API: s.f.srv.URL, Issuer: world.WriterClientID(world.Reviewer), Key: appkey.For(world.Reviewer), Secret: world.ReviewerHookSecret,
		Now:    func() time.Time { return s.f.twin.ReadClock().Now },
		Client: s.client,
		Log:    slog.New(slog.DiscardHandler),
	}
	if s.broken == noHead {
		settings.Client = &http.Client{Transport: staleHeads{s.host}}
	}
	ctx := s.t.Context()
	reviewer, err := app.New(ctx, settings)
	if err != nil {
		s.t.Fatal(err)
	}
	s.app = reviewer
	s.host.up(s.t, reviewer, s.broken)
	if err := reviewer.PointWebhook(ctx, s.host.url()); err != nil {
		s.t.Fatal(err)
	}
	if err := reviewer.CatchUp(ctx); err != nil {
		s.t.Fatal(err)
	}
}

// git runs git in alice's clone. The dates are fixed, so that the commits are.
func (s *reviewerStory) git(args ...string) string {
	s.t.Helper()
	return runGitEnv(s.t, s.dir, s.gitEnv(), args...)
}

func (s *reviewerStory) gitEnv() []string {
	const at = "2026-12-01T02:00:00Z"
	return []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_AUTHOR_DATE=" + at,
		"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com", "GIT_COMMITTER_DATE=" + at,
	}
}

func (s *reviewerStory) remote(login string) string {
	return strings.Replace(s.f.srv.URL, "://", "://x-access-token:"+world.Token(login)+"@", 1) + "/" + world.RepoLedger + ".git"
}

// pushes has alice commit fees.go, documented as it says, and push it. The new
// head is the last of heads.
func (s *reviewerStory) pushes(comment, function string) string {
	s.t.Helper()
	source := "package ledger\n\n" + comment + "\nfunc " + function + "(cents int) int { return cents / 100 }\n"
	if err := os.WriteFile(filepath.Join(s.dir, "fees.go"), []byte(source), 0o600); err != nil {
		s.t.Fatal(err)
	}
	s.git("add", "fees.go")
	s.git("commit", "--quiet", "--message", function+": "+comment)
	s.git("push", "--quiet", "origin", "fees")
	s.heads = append(s.heads, s.git("rev-parse", "HEAD"))
	return s.head()
}

func (s *reviewerStory) head() string { return s.heads[len(s.heads)-1] }

// delivers sends what is owed, and what that causes, and checks that the App
// took each. What can't be delivered is one thing alone: whether a push that
// dismisses an approval says so isn't known (W5). The App doesn't need it: it
// looks for its own approval of a head before it makes one.
func (s *reviewerStory) delivers() deliverJSON {
	s.t.Helper()
	out := deliver(s.t, s.f, "")
	for _, d := range out.Delivered {
		if d.Attempt == nil || d.Attempt.StatusCode == nil || *d.Attempt.StatusCode != http.StatusOK {
			s.t.Errorf("the App answers %s %s %+v", d.Event, d.Action, d.Attempt)
		}
	}
	for _, d := range out.Withheld {
		if d.Event != "pull_request_review" || d.Action != "dismissed" || !strings.Contains(d.Reason, "W5") {
			s.t.Errorf("withheld: %s %s: %s", d.Event, d.Action, d.Reason)
		}
	}
	return out
}

// settled is delivers, with nothing left to come.
func (s *reviewerStory) settled() {
	s.t.Helper()
	if out := s.delivers(); !out.Settled {
		s.t.Errorf("not settled: next due %v, blocked %+v", out.NextDue, out.Blocked)
	}
}

// storyEvents are the events the story follows: what the App acts on, and the
// push and create of the same causes. It is subscribed to every event its
// permissions allow (docs/base-world.md#app-reviewer), so each family built
// tells it more, which is that family's tests' to check, not the story's.
func storyEvents() []string {
	return []string{
		"check_run", "check_suite", "create", "issue_comment", "pull_request", "pull_request_review",
		"pull_request_review_comment", "pull_request_review_thread", "push",
	}
}

// told are the deliveries of the story's events since it was last asked, but for
// those of what the App did itself, which it is told of too.
func (s *reviewerStory) told() []string {
	var out []string
	for _, d := range s.host.heard[s.news:] {
		event, _, _ := strings.Cut(d.name, " ")
		if d.body.Sender.Login != reviewerBot && slices.Contains(storyEvents(), event) {
			out = append(out, d.name)
		}
	}
	s.news = len(s.host.heard)
	return out
}

func (s *reviewerStory) wantTold(want ...string) {
	s.t.Helper()
	if got := s.told(); !slices.Equal(got, want) {
		s.t.Errorf("the App was told %q, want %q", got, want)
	}
}

// scene is a pull request as everyone sees it.
type scene struct {
	Merge string // mergeable_state
	// Runs are the App's check runs on the head, oldest first, by conclusion.
	Runs    []string
	Says    string   // its one comment
	Threads []string // the threads it started, oldest first
	// Verdicts are its reviews that aren't mere comments, oldest first, each
	// with the head it is of, by its place in heads.
	Verdicts []string
}

// runs are the App's check runs on a commit, oldest first.
func (s *reviewerStory) runs(sha string) []string {
	s.t.Helper()
	list, _ := s.does(world.Bob, http.MethodGet, ledgerAPI+"/commits/"+sha+"/check-runs?filter=all", "")["check_runs"].([]any)
	out := []string{}
	for _, run := range slices.Backward(list) {
		o := asObject(run)
		out = append(out, fmt.Sprint(o["conclusion"]))
		if o["name"] != app.CheckName || asObject(o["app"])["slug"] != world.Reviewer {
			s.t.Errorf("another's check run: %v", o)
		}
	}
	return out
}

func (s *reviewerStory) scene() scene {
	s.t.Helper()
	conversation := s.everything(s.f, "2022-11-28")
	got := scene{Merge: conversation.Merge, Runs: s.runs(s.head())}
	for _, said := range conversation.Comments {
		if text, ok := strings.CutPrefix(said, reviewerBot+": <!-- example-reviewer -->\n"); ok {
			if got.Says != "" {
				s.t.Errorf("a second comment of the App's: %q", text)
			}
			got.Says = text
		}
	}
	for _, r := range conversation.Reviews {
		if r.Author == reviewerBot && r.State != "COMMENTED" {
			got.Verdicts = append(got.Verdicts, fmt.Sprintf("%s %d", r.State, slices.Index(s.heads, r.Commit)))
		}
	}
	for _, th := range s.threads(s.f) {
		got.Threads = append(got.Threads, map[bool]string{true: "resolved", false: "open"}[th.Resolved])
	}
	return got
}

func (s *reviewerStory) wantScene(want scene) {
	s.t.Helper()
	want.Says = strings.ReplaceAll(want.Says, "HEAD", s.head()[:7])
	if got := s.scene(); !reflect.DeepEqual(got, want) {
		s.t.Errorf("the pull request is\n%+v\nwant\n%+v", got, want)
	}
}

// wantHeld has someone who may merge try to, and be refused in GitHub's words.
func (s *reviewerStory) wantHeld(login, why string) {
	s.t.Helper()
	r := s.as(login, http.MethodPut, s.pull()+"/merge", `{}`)
	var said struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(r.body), &said); err != nil || r.status != http.StatusMethodNotAllowed || !strings.Contains(said.Message, why) {
		s.t.Errorf("%s merges: %d %s, want 405 %q", login, r.status, r.body, why)
	}
}

// 0. The owner protects main: this App's check, one approval that a push
// dismisses, conversations resolved, admins included. The App starts, and finds
// the pull request that was open before anyone could tell it.
func (s *reviewerStory) starts() {
	id := s.does(world.Owner, http.MethodGet, "/apps/"+world.Reviewer, "")["id"]
	s.does(world.Owner, http.MethodPut, ledgerAPI+"/branches/main/protection", fmt.Sprintf(`{
		"required_status_checks": {"strict": false, "checks": [{"context": %q, "app_id": %v}]},
		"required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true},
		"required_conversation_resolution": true, "enforce_admins": true, "restrictions": null}`, app.CheckName, id))
	if state := s.does(world.Bob, http.MethodGet, storyPull, "")["mergeable_state"]; state != "blocked" {
		s.t.Errorf("before the App starts, the open pull request is %v", state)
	}
	s.startApp()
	s.settled()
	s.wantTold()
	if state := s.does(world.Bob, http.MethodGet, storyPull, "")["mergeable_state"]; state != "clean" {
		s.t.Errorf("reviewed, it is %v", state)
	}
}

// 1. Alice opens a pull request with a TODO in it. The App starts a thread and
// fails its check, and nobody can merge: not bob, and not the App when he asks.
func (s *reviewerStory) opens() {
	s.git("clone", "--quiet", s.remote(world.Alice), ".")
	s.git("switch", "--quiet", "--create", "fees")
	s.pushes(roundTODO, "Fee")
	s.number = int(s.does(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Charge a fee","head":"fees","base":"main"}`)["number"].(float64)) //nolint:forcetypeassert,revive // the test's own server
	s.settled()
	s.wantTold("push", "check_suite requested", "create", "pull_request opened")
	blocked := scene{Merge: "blocked", Runs: []string{"failure"}, Says: "1 to settle in HEAD.", Threads: []string{"open"}}
	s.wantScene(blocked)
	s.wantHeld(world.Bob, "At least 1 approving review is required")

	s.says(world.Bob, "/merge")
	s.settled()
	s.wantTold("issue_comment created")
	blocked.Says = "Not merged, as bob asked: At least 1 approving review is required by reviewers with write access."
	s.wantScene(blocked)
}

// 2. She pushes a fix. The App checks the new head, resolves its thread and
// approves, and its comment says so.
func (s *reviewerStory) fixes() {
	s.pushes(settledLine, "Fee")
	s.wantHeld(world.Bob, "At least 1 approving review is required")
	s.settled()
	s.wantTold("push", "pull_request synchronize", "check_suite requested")
	s.wantScene(scene{Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Threads: []string{"resolved"}, Verdicts: []string{"APPROVED 1"}})
	if got := s.runs(s.heads[0]); !slices.Equal(got, []string{"failure"}) {
		s.t.Errorf("the old head's runs: %q", got)
	}
}

// 3. Bob runs the check again, then presses the button it offers, then runs the
// suite again. Each is a new run on the same head, and never a second approval.
func (s *reviewerStory) runsAgain() {
	latest := func() any {
		list, _ := s.does(world.Bob, http.MethodGet, ledgerAPI+"/commits/"+s.head()+"/check-runs", "")["check_runs"].([]any)
		if len(list) != 1 {
			s.t.Fatalf("%d latest runs", len(list))
		}
		return list[0]
	}
	want := scene{Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Threads: []string{"resolved"}, Verdicts: []string{"APPROVED 1"}}
	for _, ask := range []struct {
		told string
		do   func()
	}{
		{"check_run rerequested", func() {
			s.does(world.Bob, http.MethodPost, fmt.Sprintf("%s/check-runs/%.0f/rerequest", ledgerAPI, asObject(latest())["id"]), "")
		}},
		{"check_run requested_action", func() {
			tell(s.t, s.f, fmt.Sprintf(`{"actor":"bob","type":"check_run_action_requested","payload":{"repo":"acme/ledger","run":%.0f,"identifier":"again"}}`, asObject(latest())["id"]))
		}},
		{"check_suite rerequested", func() {
			s.does(world.Bob, http.MethodPost, fmt.Sprintf("%s/check-suites/%.0f/rerequest", ledgerAPI, asObject(asObject(latest())["check_suite"])["id"]), "")
		}},
	} {
		ask.do()
		s.settled()
		s.wantTold(ask.told)
		want.Runs = append(want.Runs, "success")
		s.wantScene(want)
	}
}

// 3b. A new TODO blocks again. This time alice doesn't change the code: she
// answers, and resolves the App's thread herself, which settles it.
func (s *reviewerStory) settles() {
	s.pushes(financeTODO, "Fee")
	s.settled()
	s.wantTold("push", "pull_request synchronize", "check_suite requested")
	s.wantScene(scene{Merge: "blocked", Runs: []string{"failure"}, Says: "1 to settle in HEAD.", Threads: []string{"resolved", "open"}, Verdicts: []string{"DISMISSED 1"}})
	s.wantHeld(world.Owner, "At least 1 approving review is required")

	th := s.threads(s.f)[1]
	s.does(world.Alice, http.MethodPost, fmt.Sprintf("%s/comments/%d/replies", s.pull(), th.First), `{"body":"They agreed."}`)
	h := pullHooks{t: s.t, f: s.f}
	h.mutate(fmt.Sprintf(`resolveReviewThread(input: {threadId: %q})`, th.ID))
	s.settled()
	s.wantTold("pull_request_review submitted", "pull_request_review_comment created", "pull_request_review_thread resolved")
	s.wantScene(scene{Merge: "clean", Runs: []string{"failure", "success"}, Says: "Nothing to settle in HEAD.", Threads: []string{"resolved", "resolved"}, Verdicts: []string{"DISMISSED 1", "APPROVED 2"}})
}

// 4a. GitHub is a minute late to say that alice pushed, and by then she has
// pushed again. The App hears of the old head last, and does nothing about it.
func (s *reviewerStory) oldHead() {
	s.f.script(`{"webhook":{"event":"pull_request","action":"synchronize"},"times":1,"effect":"delay","seconds":60}`)
	old := s.pushes(settledLine, "FeeOf")
	if out := s.delivers(); out.Settled {
		s.t.Error("the late one isn't awaited")
	}
	s.pushes(settledLine, "FeeFor")
	s.delivers()
	s.wantTold("push", "check_suite requested", "push", "pull_request synchronize", "check_suite requested")
	want := scene{Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Threads: []string{"resolved", "resolved"}, Verdicts: []string{"DISMISSED 1", "DISMISSED 2", "APPROVED 4"}}
	s.wantScene(want)

	readerDecode(s.t, s.f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"1m"}`), http.StatusOK, &struct{}{})
	s.settled()
	if late := s.host.heard[len(s.host.heard)-1]; late.body.PullRequest.Head.SHA != old && s.broken == "" {
		s.t.Errorf("the last delivery is %s of %s, want of %s", late.name, late.body.PullRequest.Head.SHA, old)
	}
	s.wantTold("pull_request synchronize")
	s.wantScene(want)
	if got := s.runs(old); len(got) != 0 {
		s.t.Errorf("runs on the old head: %q", got)
	}
}

// 4b. A push and a request to run the check again are each delivered twice. The
// App acts on each once.
func (s *reviewerStory) duplicate() {
	s.f.script(`{"webhook":{"event":"pull_request","action":"synchronize"},"times":1,"effect":"duplicate"}`)
	s.pushes(settledLine, "Fee1")
	s.settled()
	s.wantTold("push", "pull_request synchronize", "pull_request synchronize", "check_suite requested")
	want := scene{Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Threads: []string{"resolved", "resolved"}, Verdicts: []string{"DISMISSED 1", "DISMISSED 2", "DISMISSED 4", "APPROVED 5"}}
	s.wantScene(want)

	s.f.script(`{"webhook":{"event":"check_run","action":"rerequested"},"times":1,"effect":"duplicate"}`)
	list, _ := s.does(world.Bob, http.MethodGet, ledgerAPI+"/commits/"+s.head()+"/check-runs", "")["check_runs"].([]any)
	s.does(world.Bob, http.MethodPost, fmt.Sprintf("%s/check-runs/%.0f/rerequest", ledgerAPI, asObject(list[0])["id"]), "")
	s.settled()
	if a, b := s.host.heard[s.news], s.host.heard[len(s.host.heard)-1]; a.guid == b.guid {
		s.t.Error("the App's own run isn't told of")
	}
	s.wantTold("check_run rerequested", "check_run rerequested")
	want.Runs = append(want.Runs, "success")
	s.wantScene(want)
}

// 4c. Two pushes are told of in the wrong order. The second brings back the TODO
// of the start. Hearing of it first, the App reopens the thread that it had
// resolved, rather than start another, and has nothing to say of the first.
func (s *reviewerStory) reversed() {
	s.f.script(`{"webhook":{"event":"pull_request","action":"synchronize"},"times":1,"effect":"reorder"}`)
	first := s.pushes(settledLine, "Fee2")
	second := s.pushes(roundTODO, "Fee2")
	from := len(s.host.heard)
	s.settled()
	var order []string
	for _, d := range s.host.heard[from:] {
		if d.name == "pull_request synchronize" {
			order = append(order, d.body.PullRequest.Head.SHA)
		}
	}
	if !slices.Equal(order, []string{second, first}) {
		s.t.Errorf("told of %q, want %s, then %s", order, second, first)
	}
	s.told()
	s.wantScene(s.blockedAgain())
	if got := s.runs(first); len(got) != 0 {
		s.t.Errorf("runs on the first: %q", got)
	}
}

// blockedAgain is how reversed leaves the pull request.
func (s *reviewerStory) blockedAgain() scene {
	return scene{
		Merge: "blocked", Runs: []string{"failure"}, Says: "1 to settle in HEAD.", Threads: []string{"open", "resolved"},
		Verdicts: []string{"DISMISSED 1", "DISMISSED 2", "DISMISSED 4", "DISMISSED 5"},
	}
}

// 4d. Someone who knows the App's URL, and not its secret, asks it to run the
// check again: what GitHub sent it before, under a new GUID.
func (s *reviewerStory) forged() {
	i := slices.IndexFunc(s.host.heard, func(d heardDelivery) bool { return d.name == "check_run rerequested" })
	sent := s.host.heard[i]
	body := bytes.ReplaceAll(sent.raw, []byte(sent.body.CheckRun.HeadSHA), []byte(s.head()))
	req, err := http.NewRequestWithContext(s.t.Context(), http.MethodPost, s.host.url(), bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("X-Github-Event", "check_run")
	req.Header.Set("X-Github-Delivery", "00000000-0000-1000-8000-000000000000")
	req.Header.Set("X-Hub-Signature-256", signedWith("a guess", body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer closeBody(s.t, res)
	if res.StatusCode != http.StatusUnauthorized {
		s.t.Errorf("the App answers a forgery %d", res.StatusCode)
	}
	s.settled()
	s.told()
	s.wantScene(s.blockedAgain())
}

// 5. The App is down. Alice pushes the fix, and bob asks for the check on the
// other pull request to run again. Nothing checks the new head, so it can't be
// merged: that is what a required check is for. The App comes back, knowing
// nothing. It finds the new head by looking, and what bob asked for in GitHub's
// list of failed deliveries.
func (s *reviewerStory) down() {
	s.host.down()
	s.pushes(settledLine, "Fee")
	other := asObject(s.does(world.Bob, http.MethodGet, storyPull, "")["head"])["sha"].(string) //nolint:forcetypeassert // the test's own server
	list, _ := s.does(world.Bob, http.MethodGet, ledgerAPI+"/commits/"+other+"/check-runs", "")["check_runs"].([]any)
	s.does(world.Bob, http.MethodPost, fmt.Sprintf("%s/check-runs/%.0f/rerequest", ledgerAPI, asObject(list[0])["id"]), "")
	missed := deliver(s.t, s.f, "")
	if want := []string{"reviewer push attempted", "reviewer pull_request synchronize attempted", "reviewer check_suite requested attempted", "reviewer check_run rerequested attempted"}; !missed.Settled || !slices.Equal(names(missed.Delivered), want) {
		s.t.Errorf("missed %q, want %q", names(missed.Delivered), want)
	}
	for _, d := range missed.Delivered {
		if *d.Attempt.Status != "failed to connect to network" {
			s.t.Errorf("%s: %+v", d.Event, d.Attempt)
		}
	}
	if got := s.runs(s.head()); len(got) != 0 {
		s.t.Errorf("runs while it is down: %q", got)
	}
	s.wantTold()
	s.wantHeld(world.Bob, "At least 1 approving review is required")

	s.startApp()
	fixed := s.blockedAgain()
	fixed.Merge, fixed.Runs, fixed.Says, fixed.Threads = "clean", []string{"success"}, "Nothing to settle in HEAD.", []string{"resolved", "resolved"}
	fixed.Verdicts = append(fixed.Verdicts, "APPROVED 8")
	s.wantScene(fixed)
	if got := s.runs(other); !slices.Equal(got, []string{"success"}) {
		s.t.Errorf("the other's runs, before what was missed comes: %q", got)
	}
	s.settled()
	s.wantTold("push", "pull_request synchronize", "check_suite requested", "check_run rerequested")
	s.wantScene(fixed)
	if got := s.runs(other); !slices.Equal(got, []string{"success", "success"}) {
		s.t.Errorf("the other's runs, after: %q", got)
	}
}

// 6. Alice pushes once more, and before the App has looked bob approves, so that
// the check alone is missing. The owner, an admin, tries to merge without it, and
// both he and alice push to main. All are refused.
func (s *reviewerStory) bypasses() {
	s.pushes(settledLine, "Commission")
	s.does(world.Bob, http.MethodPost, s.pull()+"/reviews", `{"event":"APPROVE"}`)
	for _, who := range []string{world.Owner, world.Bob} {
		s.wantHeld(who, `Required status check "`+app.CheckName+`" is expected.`)
	}
	s.git("switch", "--quiet", "main")
	s.git("commit", "--quiet", "--allow-empty", "--message", "Straight to main")
	for _, who := range []string{world.Owner, world.Alice} {
		if got := refusedPush(s.t, s.dir, s.gitEnv(), s.remote(who), "main"); got != ghPush {
			s.t.Errorf("%s's push says\n%s", who, got)
		}
	}
	s.settled()
	s.wantTold("push", "pull_request synchronize", "check_suite requested", "pull_request_review submitted")
	s.wantScene(s.ready())
}

// ready is the pull request as it is merged.
func (s *reviewerStory) ready() scene {
	return scene{
		Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Threads: []string{"resolved", "resolved"},
		Verdicts: []string{"DISMISSED 1", "DISMISSED 2", "DISMISSED 4", "DISMISSED 5", "DISMISSED 8", "APPROVED 9"},
	}
}

// 7. Dana, who can only read, asks for the merge, and the App ignores her. Bob
// asks, and it merges. It hears of its own merge: closed, with merged, and the
// push to main.
func (s *reviewerStory) merges() {
	s.says(world.Dana, "/merge")
	s.settled()
	s.wantTold("issue_comment created")
	s.wantScene(s.ready())

	s.says(world.Bob, "/merge")
	from := len(s.host.heard)
	s.settled()
	s.wantTold("issue_comment created")
	mine := s.host.heard[from+1:]
	own := make([]string, 0, len(mine))
	for _, d := range mine {
		own = append(own, d.name)
		var p struct {
			Ref         string `json:"ref"`
			After       string `json:"after"`
			PullRequest struct {
				Merged bool   `json:"merged"`
				SHA    string `json:"merge_commit_sha"`
			} `json:"pull_request"`
		}
		if err := json.Unmarshal(d.raw, &p); err != nil {
			s.t.Fatal(err)
		}
		tip := fmt.Sprint(asObject(s.does(world.Bob, http.MethodGet, ledgerAPI+"/git/ref/heads/main", "")["object"])["sha"])
		switch {
		case d.body.Sender.Login != reviewerBot:
			s.t.Errorf("%s is %s's", d.name, d.body.Sender.Login)
		case d.name == "push" && (p.Ref != "refs/heads/main" || p.After != tip):
			s.t.Errorf("the push is of %s to %s, want main to %s", p.Ref, p.After, tip)
		case d.name == "pull_request closed" && (!p.PullRequest.Merged || p.PullRequest.SHA != tip):
			s.t.Errorf("closed with %+v, want merged as %s", p.PullRequest, tip)
		}
	}
	if want := []string{"push", "pull_request closed", "check_suite requested", "issue_comment edited"}; !slices.Equal(own, want) {
		s.t.Errorf("the App hears of its own %q, want %q", own, want)
	}
	merged := s.ready()
	merged.Merge, merged.Says = "unknown", "Merged HEAD, as bob asked."
	s.wantScene(merged)
}

// ledgerThread is a review thread as GraphQL has it.
type ledgerThread struct {
	ID       string
	First    int64 // its first comment
	Resolved bool
	Comments []string // each with its author
}

func (s *reviewerStory) threads(f *fixture) []ledgerThread {
	s.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					Nodes []struct {
						ID         string
						IsResolved bool
						Comments   struct {
							Nodes []struct {
								DatabaseID int64
								Body       string
								Author     struct {
									Typename string `json:"__typename"`
									Login    string
								}
							}
						}
					}
				}
			}
		}
	}
	syncQueryAs(s.t, f, world.Token(world.Bob), fmt.Sprintf(`{ repository(owner: "acme", name: "ledger") { pullRequest(number: %d) { reviewThreads(first: 50) { nodes {
		id isResolved comments(first: 50) { nodes { databaseId body author { __typename login } } } } } } } }`, s.number), nil, &data)
	nodes := data.Repository.PullRequest.ReviewThreads.Nodes
	out := make([]ledgerThread, 0, len(nodes))
	for _, n := range nodes {
		th := ledgerThread{ID: n.ID, First: n.Comments.Nodes[0].DatabaseID, Resolved: n.IsResolved}
		for _, c := range n.Comments.Nodes {
			th.Comments = append(th.Comments, asREST(c.Author.Typename, c.Author.Login)+": "+c.Body)
		}
		out = append(out, th)
	}
	return out
}

// asREST is a GraphQL author's login as REST writes it.
func asREST(typename, login string) string {
	if typename == "Bot" {
		return login + "[bot]"
	}
	return login
}

// ledgerView is what both APIs show of the pull request.
type ledgerView struct {
	Base, Head, State, Merge string
	Merged                   bool
	By                       string
	Comments                 []string // the conversation's, each with its author
	Reviews                  []ledgerReview
	Runs                     map[string][]string // by head
}

type ledgerReview struct{ Author, State, Commit string }

// everything reads the pull request over a REST version.
func (s *reviewerStory) everything(f *fixture, version string) ledgerView {
	s.t.Helper()
	get := func(path string, out any) {
		s.t.Helper()
		readerDecode(s.t, restComments(version).send(s.t, f, world.Token(world.Bob), http.MethodGet, path, ""), http.StatusOK, out)
	}
	type login struct{ Login string }
	var pull struct {
		State    string
		Base     struct{ Ref string }
		Head     struct{ SHA string }
		Merge    string `json:"mergeable_state"`
		Merged   bool
		MergedBy login `json:"merged_by"`
	}
	get(s.pull(), &pull)
	out := ledgerView{Base: pull.Base.Ref, Head: pull.Head.SHA, State: pull.State, Merge: pull.Merge, Merged: pull.Merged, By: pull.MergedBy.Login, Runs: map[string][]string{}}
	var comments []struct {
		Body string
		User login
	}
	get(fmt.Sprintf("%s/issues/%d/comments", ledgerAPI, s.number), &comments)
	for _, c := range comments {
		out.Comments = append(out.Comments, c.User.Login+": "+c.Body)
	}
	var reviews []struct {
		State  string
		User   login
		Commit string `json:"commit_id"`
	}
	get(s.pull()+"/reviews?per_page=100", &reviews)
	for _, r := range reviews {
		out.Reviews = append(out.Reviews, ledgerReview{r.User.Login, r.State, r.Commit})
	}
	for _, sha := range s.heads {
		var runs struct {
			Runs []struct{ Name, Conclusion string } `json:"check_runs"`
		}
		get(ledgerAPI+"/commits/"+sha+"/check-runs?filter=all", &runs)
		for _, r := range runs.Runs {
			out.Runs[sha] = append(out.Runs[sha], r.Name+" "+r.Conclusion)
		}
	}
	return out
}

// graphEverything is everything over GraphQL.
func (s *reviewerStory) graphEverything(f *fixture) ledgerView {
	s.t.Helper()
	type actor struct {
		Typename string `json:"__typename"`
		Login    string
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				BaseRefName, HeadRefOid, State, MergeStateStatus string
				Merged                                           bool
				MergedBy                                         actor
				Comments                                         struct {
					Nodes []struct {
						Body   string
						Author actor
					}
				}
				Reviews struct {
					Nodes []struct {
						State  string
						Author actor
						Commit struct{ Oid string }
					}
				}
			}
		}
	}
	syncQueryAs(s.t, f, world.Token(world.Bob), fmt.Sprintf(`{ repository(owner: "acme", name: "ledger") { pullRequest(number: %d) {
		baseRefName headRefOid state mergeStateStatus merged mergedBy { __typename login }
		comments(first: 50) { nodes { body author { __typename login } } }
		reviews(first: 50) { nodes { state author { __typename login } commit { oid } } } } } }`, s.number), nil, &data)
	pull := data.Repository.PullRequest
	out := ledgerView{
		Base: pull.BaseRefName, Head: pull.HeadRefOid, State: map[string]string{"OPEN": "open", "MERGED": "closed"}[pull.State],
		Merge: strings.ToLower(pull.MergeStateStatus), Merged: pull.Merged, By: asREST(pull.MergedBy.Typename, pull.MergedBy.Login), Runs: map[string][]string{},
	}
	for _, c := range pull.Comments.Nodes {
		out.Comments = append(out.Comments, asREST(c.Author.Typename, c.Author.Login)+": "+c.Body)
	}
	for _, r := range pull.Reviews.Nodes {
		out.Reviews = append(out.Reviews, ledgerReview{asREST(r.Author.Typename, r.Author.Login), r.State, r.Commit.Oid})
	}
	for _, sha := range s.heads {
		if runs := s.graphRuns(f, sha); len(runs) > 0 {
			out.Runs[sha] = runs
		}
	}
	return out
}

// graphRuns are a commit's check runs over GraphQL, which has them by suite.
func (s *reviewerStory) graphRuns(f *fixture, sha string) []string {
	s.t.Helper()
	var commit struct {
		Repository struct {
			Object struct {
				CheckSuites struct {
					Nodes []struct {
						CheckRuns struct {
							Nodes []struct{ Name, Conclusion string }
						}
					}
				}
			}
		}
	}
	syncQueryAs(s.t, f, world.Token(world.Bob), fmt.Sprintf(`{ repository(owner: "acme", name: "ledger") { object(oid: %q) { ... on Commit { checkSuites(first: 10) { nodes {
		checkRuns(first: 50, filterBy: {checkType: ALL}) { nodes { name conclusion } } } } } } } }`, sha), nil, &commit)
	var out []string
	for _, suite := range commit.Repository.Object.CheckSuites.Nodes {
		for _, r := range suite.CheckRuns.Nodes {
			out = append(out, r.Name+" "+strings.ToLower(r.Conclusion))
		}
	}
	return out
}

// 8. What is left reads the same over both REST versions and GraphQL.
func (s *reviewerStory) readsTheSame() {
	want := s.everything(s.f, "2022-11-28")
	if !want.Merged || want.By != reviewerBot || want.State != "closed" || want.Head != s.head() || len(want.Runs) != 8 {
		s.t.Errorf("the end: %+v", want)
	}
	for api, got := range map[string]ledgerView{"REST 2026-03-10": s.everything(s.f, "2026-03-10"), "GraphQL": s.graphEverything(s.f)} {
		if !reflect.DeepEqual(got, want) {
			s.t.Errorf("%s reads\n%+v\nREST 2022-11-28 reads\n%+v", api, got, want)
		}
	}
}

// 9. The saved log has the same world, the same deliveries and the same faults,
// and calls nobody.
func (s *reviewerStory) replays() {
	s.host.down()
	from := len(s.host.heard)
	s.host.up(s.t, http.NotFoundHandler(), "")
	defer s.host.down()
	checkFaultReplay(s.t, s.f, &hookApp{t: s.t})
	again := serveEventsAs(s.t, s.f.srv.URL, []byte(s.f.do(http.MethodGet, "/_twin/events", "", "").body), s.f.twin.ReadClock().Now)
	if was, is := s.everything(s.f, "2022-11-28"), s.everything(again, "2022-11-28"); !reflect.DeepEqual(was, is) {
		s.t.Errorf("replayed, it is\n%+v\nwas\n%+v", is, was)
	}
	if was, is := s.threads(s.f), s.threads(again); !reflect.DeepEqual(was, is) {
		s.t.Errorf("replayed, the threads are\n%+v\nwere\n%+v", is, was)
	}
	if got := s.host.heard[from:]; len(got) != 0 {
		s.t.Errorf("the replay calls the App: %d", len(got))
	}
}

// TestReviewerFinishesWhatFailed: GitHub fails the App halfway through a review,
// so it answers 500. The merge stays held by the check it left unfinished. The
// next time it looks around, it finishes that run, rather than start another, and
// asks for the delivery again, which now succeeds and has nothing left to do.
// Offline and believed, not a recording.
func TestReviewerFinishesWhatFailed(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	s := newReviewerStory(t, newReviewerHost(t), "")
	s.starts()
	s.f.script(`{"method":"PATCH","path":"/repos/acme/ledger/check-runs/*","times":1,"effect":"bad_gateway"}`)
	s.git("clone", "--quiet", s.remote(world.Alice), ".")
	s.git("switch", "--quiet", "--create", "fees")
	s.pushes(settledLine, "Fee")
	s.number = int(s.does(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Charge a fee","head":"fees","base":"main"}`)["number"].(float64)) //nolint:forcetypeassert,revive // the test's own server
	var failed []string
	for _, d := range deliver(t, s.f, "").Delivered {
		if *d.Attempt.StatusCode != http.StatusOK {
			failed = append(failed, fmt.Sprintf("%s %s %d", d.Event, d.Action, *d.Attempt.StatusCode))
		}
	}
	if want := []string{"pull_request opened 500"}; !slices.Equal(failed, want) {
		t.Errorf("failed: %q, want %q", failed, want)
	}
	s.wantHeld(world.Bob, `Required status check "`+app.CheckName+`" is in progress.`)

	if err := s.app.CatchUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.told()
	s.settled()
	s.wantTold("pull_request opened")
	s.wantScene(scene{Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Verdicts: []string{"APPROVED 0"}})
}

// TestReviewerLooksAgainAtANewBase: a pull request passes against main, which has
// a TODO already. Moved to a release branch that hasn't, the same head adds it,
// and the App blocks it. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestReviewerLooksAgainAtANewBase(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	s := newReviewerStory(t, newReviewerHost(t), "")
	s.startApp()
	s.git("clone", "--quiet", s.remote(world.Alice), ".")
	s.git("push", "--quiet", "origin", "main:release")
	s.git("switch", "--quiet", "--create", "fees")
	s.pushes(roundTODO, "Fee")
	s.git("push", "--quiet", "origin", "fees:main")
	s.pushes(settledLine, "Commission")
	s.pushes(roundTODO, "Fee")                                                                                                                           // as main has it
	s.number = int(s.does(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Charge a fee","head":"fees","base":"main"}`)["number"].(float64)) //nolint:forcetypeassert,revive // the test's own server
	s.settled()
	passed := scene{Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Verdicts: []string{"APPROVED 2"}}
	s.wantScene(passed)

	s.does(world.Alice, http.MethodPatch, s.pull(), `{"title":"Charge a small fee"}`)
	s.settled()
	s.wantScene(passed)
	s.does(world.Alice, http.MethodPatch, s.pull(), `{"base":"release"}`)
	s.settled()
	s.wantScene(scene{Merge: "unstable", Runs: []string{"success", "failure"}, Says: "1 to settle in HEAD.", Threads: []string{"open"}, Verdicts: passed.Verdicts})
}

// TestReviewerPointsItsWebhook: the App's webhook has another URL, as after a
// tunnel is opened anew. The App changes it as it starts, and hears from then on.
// Whether GitHub sends a ping then isn't known (W9).
func TestReviewerPointsItsWebhook(t *testing.T) {
	t.Parallel()
	s := newReviewerStory(t, newReviewerHost(t), "")
	tell(t, s.f, `{"actor":"reviewer[bot]","type":"app_webhook_configured","payload":{"app":"reviewer","url":"http://127.0.0.1:9/old"}}`)
	s.number = world.LedgerPull
	s.startApp()
	s.says(world.Bob, "Hello")
	out := deliver(t, s.f, "")
	for _, d := range out.Withheld {
		if d.Event != "ping" || !strings.Contains(d.Reason, "W9") {
			t.Errorf("withheld: %s %s: %s", d.Event, d.Action, d.Reason)
		}
	}
	if len(out.Withheld) != 2 { // the change away, and the one back
		t.Errorf("%d withheld", len(out.Withheld))
	}
	s.wantTold("issue_comment created")
}

// beforeDiff does something once, just before the App reads a diff.
type beforeDiff struct{ do func() }

func (b *beforeDiff) RoundTrip(r *http.Request) (*http.Response, error) {
	if b.do != nil && r.Header.Get("Accept") == "application/vnd.github.diff" {
		do := b.do
		b.do = nil
		do()
	}
	return http.DefaultTransport.RoundTrip(r) //nolint:wrapcheck // passed on as it is
}

// TestReviewerHeadMoves: a fix is pushed between the App's look at the head and
// its reading of the diff, which is therefore of another commit. It gives the old
// head no verdict on what it didn't read, or going back to that commit would get
// past the check, and reviews the new one when it is told of it.
func TestReviewerHeadMoves(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	s := newReviewerStory(t, newReviewerHost(t), "")
	push := &beforeDiff{}
	s.client = &http.Client{Transport: push}
	s.starts()
	s.git("clone", "--quiet", s.remote(world.Alice), ".")
	s.git("switch", "--quiet", "--create", "fees")
	s.pushes(roundTODO, "Fee")
	s.number = int(s.does(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Charge a fee","head":"fees","base":"main"}`)["number"].(float64)) //nolint:forcetypeassert,revive // the test's own server
	push.do = func() { s.pushes(settledLine, "Fee") }
	s.settled()
	if push.do != nil {
		t.Fatal("the App read no diff")
	}
	s.wantScene(scene{Merge: "clean", Runs: []string{"success"}, Says: "Nothing to settle in HEAD.", Verdicts: []string{"APPROVED 1"}})
	if got := s.runs(s.heads[0]); !slices.Equal(got, []string{"<nil>"}) {
		t.Errorf("the old head's runs: %q, want one unfinished", got)
	}
}
