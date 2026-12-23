// Package app is a pull request reviewer: a GitHub App driven by its webhook
// alone. It is an example to copy, and is run by the command one folder up,
// whose comment says how.
//
// What it does for each pull request, in the order of review (review.go):
//
//   - It keeps one check run going on the head, and one comment of its own.
//   - A line that adds a TODO starts a thread, and fails the check.
//   - Once every thread it started is settled, by a fix or by a person who
//     resolves it, it approves and passes the check.
//   - Asked with "/merge" by someone who can write, it merges, if GitHub lets it.
//
// What to keep when you replace the rule (findings) with a model:
//
//   - A payload is the past. It says that something happened, and to which pull
//     request. How things are now, the head first, is asked of the API.
//   - GitHub may send late, out of order and never. So each run does what is
//     left to do, whatever it was told, and CatchUp looks for what it wasn't.
//   - Everything it knows is on GitHub. It can lose its memory at any point.
package app

import (
	"context"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxPayload = 25_000_000 // GitHub sends none larger
	maxQueue   = 1000
)

// Settings are what the App has to be told.
type Settings struct {
	API    string          // https://api.github.com, or a twin's address
	Issuer string          // whose JWTs it signs: the App's client ID, or its ID
	Key    *rsa.PrivateKey // the App's, to sign them with
	Secret string          // its webhook's

	// Background has it answer a delivery at once and work on it afterwards.
	// GitHub hangs up after 10 seconds, which a model takes easily. Without it
	// the answer says whether the work succeeded, which suits a test that wants
	// the same order every time.
	Background bool

	Client *http.Client     // nil for one with a timeout
	Now    func() time.Time // the time, for the JWTs: GitHub's, or the twin's
	Log    *slog.Logger
}

// App is the reviewer. It is the handler of its webhook's URL.
type App struct {
	Settings

	id  int64  // the App's
	bot string // its login, as the author of what it writes: <slug>[bot]

	queue chan delivery // what Work is to do, in the background

	working sync.Mutex      // one thing at a time, so that no two make the same comment
	done    map[string]bool // the deliveries it has finished with, by GUID
	tokens  map[int64]token // by installation
}

// delivery is one call of the webhook.
type delivery struct {
	guid  string
	event string
	payload
}

// payload is what the App reads of one. Most of the state in a payload is left
// out on purpose: it is asked of the API.
type payload struct {
	Action       string `json:"action"`
	Sender       user   `json:"sender"`
	Installation struct {
		ID int64 `json:"id"`
	} `json:"installation"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	PullRequest struct {
		Number int `json:"number"`
	} `json:"pull_request"`
	Changes struct {
		Base *struct{} `json:"base"` // there, if the base was changed
	} `json:"changes"`
	Thread struct {
		Comments []comment `json:"comments"`
	} `json:"thread"`
	CheckRun   onCommit `json:"check_run"`
	CheckSuite onCommit `json:"check_suite"`
	Issue      struct {
		Number      int       `json:"number"`
		PullRequest *struct{} `json:"pull_request"` // there, if it is one
	} `json:"issue"`
	Comment comment `json:"comment"`
}

type user struct {
	Login string `json:"login"`
}

type comment struct {
	ID   int64  `json:"id"`
	User user   `json:"user"`
	Body string `json:"body"`
}

type onCommit struct {
	HeadSHA string `json:"head_sha"`
}

// New is an App that has asked GitHub who it is.
func New(ctx context.Context, s Settings) (*App, error) {
	if s.Client == nil {
		s.Client = &http.Client{Timeout: 30 * time.Second}
	}
	s.API = strings.TrimSuffix(s.API, "/")
	a := &App{Settings: s, queue: make(chan delivery, maxQueue), done: map[string]bool{}, tokens: map[int64]token{}}
	var me struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
	}
	c, err := a.asApp()
	if err != nil {
		return nil, err
	}
	if err := c.call(ctx, http.MethodGet, "/app", nil, &me); err != nil {
		return nil, err
	}
	a.id, a.bot = me.ID, me.Slug+"[bot]"
	return a, nil
}

// PointWebhook has GitHub send the App's deliveries to the URL, if it doesn't
// yet. A failed delivery can only be asked for again at the URL it was sent to.
func (a *App) PointWebhook(ctx context.Context, url string) error {
	c, err := a.asApp()
	if err != nil {
		return err
	}
	var now struct {
		URL string `json:"url"`
	}
	if err := c.call(ctx, http.MethodGet, "/app/hook/config", nil, &now); err != nil || now.URL == url {
		return err
	}
	return c.call(ctx, http.MethodPatch, "/app/hook/config", map[string]any{"url": url}, nil)
}

// ServeHTTP takes a delivery. Nothing in it is believed before its signature is
// checked: anyone can call this URL.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPayload))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if !signed(a.Secret, body, r.Header.Get("X-Hub-Signature-256")) {
		a.Log.Warn("a delivery that GitHub didn't sign")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	d := delivery{guid: r.Header.Get("X-Github-Delivery"), event: r.Header.Get("X-Github-Event")}
	if err := json.Unmarshal(body, &d.payload); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if a.Background {
		select {
		case a.queue <- d:
			w.WriteHeader(http.StatusAccepted)
		default: // GitHub lists it as failed, and CatchUp asks for it again
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return
	}
	// GitHub hanging up is no reason to stop halfway.
	if err := a.handle(context.WithoutCancel(r.Context()), d); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
	}
}

// signed says whether the body was signed with the webhook's secret.
func signed(secret string, body []byte, signature string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal([]byte("sha256="+hex.EncodeToString(mac.Sum(nil))), []byte(signature))
}

// Work does what is queued in the background, until Close and the queue's end.
func (a *App) Work(ctx context.Context) {
	for d := range a.queue {
		// Its answer is long sent, so a failure is only logged (handle does).
		// The check stays unfinished, which holds the merge, and CatchUp comes by.
		_ = a.handle(ctx, d)
	}
}

// Close ends Work. Nothing may be delivered any more.
func (a *App) Close() { close(a.queue) }

// handle does what a delivery asks for, once. A delivery sent again has the
// GUID it had, so one is remembered when it is finished with, and not before:
// one that failed must work the second time. (An App of several processes keeps
// these in its database. GitHub sends nothing again after three days.)
func (a *App) handle(ctx context.Context, d delivery) error {
	a.working.Lock()
	defer a.working.Unlock()
	log := a.Log.With("event", strings.TrimSpace(d.event+" "+d.Action), "delivery", d.guid)
	if a.done[d.guid] {
		log.Info("seen already")
		return nil
	}
	if err := a.act(ctx, d); err != nil {
		log.Error("failed", "error", err)
		return err
	}
	a.done[d.guid] = true
	return nil
}

// act is the list of what the App reacts to. A push to a pull request comes as
// push, pull_request synchronize and check_suite requested: one is enough.
func (a *App) act(ctx context.Context, d delivery) error {
	if d.Sender.Login == a.bot {
		return nil // it is told of its own doings too, and would never stop
	}
	r := repo{app: a, installation: d.Installation.ID, name: d.Repository.FullName}
	switch d.event + " " + d.Action {
	case "pull_request opened", "pull_request reopened", "pull_request ready_for_review", "pull_request synchronize":
		return r.review(ctx, d.PullRequest.Number, false)
	case "pull_request edited":
		if d.Changes.Base != nil { // the same head, and another diff
			return r.review(ctx, d.PullRequest.Number, true)
		}
	case "pull_request_review_thread resolved", "pull_request_review_thread unresolved":
		if len(d.Thread.Comments) > 0 && d.Thread.Comments[0].User.Login == a.bot {
			return r.review(ctx, d.PullRequest.Number, true)
		}
	case "check_run rerequested", "check_run requested_action": // only ever of its own runs
		return r.rerun(ctx, d.CheckRun.HeadSHA)
	case "check_suite rerequested":
		return r.rerun(ctx, d.CheckSuite.HeadSHA)
	case "issue_comment created":
		if d.Issue.PullRequest != nil && strings.TrimSpace(d.Comment.Body) == "/merge" {
			return r.merge(ctx, d.Issue.Number, d.Sender.Login)
		}
	}
	return nil
}

// maxTries is how often a delivery is sent before CatchUp gives up on it.
const maxTries = 5

// CatchUp finds what the App wasn't told of, or couldn't take: it was down, it
// failed, or GitHub lost it. Run it once the App can be reached, as what it asks
// for again comes over the webhook, and then now and then.
func (a *App) CatchUp(ctx context.Context) error {
	a.working.Lock()
	defer a.working.Unlock()
	return errors.Join(a.redeliver(ctx), a.sweep(ctx))
}

// redeliver asks GitHub to send again each delivery that never succeeded, which
// it doesn't do by itself. After its own example:
// https://docs.github.com/en/webhooks/using-webhooks/automatically-redelivering-failed-deliveries-for-a-github-app-webhook
func (a *App) redeliver(ctx context.Context) error {
	c, err := a.asApp()
	if err != nil {
		return err
	}
	type attempt struct {
		ID     int64  `json:"id"`
		GUID   string `json:"guid"`
		Status string `json:"status"`
	}
	attempts, err := list[attempt](ctx, c, "/app/hook/deliveries?per_page=100", "")
	if err != nil {
		return err
	}
	tries, succeeded := map[string]int{}, map[string]bool{}
	for _, t := range attempts {
		tries[t.GUID]++
		succeeded[t.GUID] = succeeded[t.GUID] || t.Status == "OK"
	}
	var failed error
	for _, t := range slices.Backward(attempts) { // the newest is first
		if succeeded[t.GUID] || tries[t.GUID] >= maxTries {
			continue
		}
		succeeded[t.GUID] = true // asked for, once
		a.Log.Info("asking for it again", "delivery", t.GUID)
		failed = errors.Join(failed, c.call(ctx, http.MethodPost, fmt.Sprintf("/app/hook/deliveries/%d/attempts", t.ID), nil, nil))
	}
	return failed
}

// sweep reviews every open pull request whose head has no finished check: a
// delivery that never came leaves no other trace.
func (a *App) sweep(ctx context.Context) error {
	c, err := a.asApp()
	if err != nil {
		return err
	}
	installations, err := list[struct {
		ID int64 `json:"id"`
	}](ctx, c, "/app/installations?per_page=100", "")
	if err != nil {
		return err
	}
	var failed error
	for _, in := range installations {
		c, err := a.asInstallation(ctx, in.ID)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		repos, err := list[struct {
			FullName string `json:"full_name"`
		}](ctx, c, "/installation/repositories?per_page=100", "repositories")
		failed = errors.Join(failed, err)
		for _, found := range repos {
			r := repo{app: a, installation: in.ID, name: found.FullName}
			pulls, err := r.open(ctx)
			failed = errors.Join(failed, err)
			for _, p := range pulls {
				failed = errors.Join(failed, r.review(ctx, p.Number, false))
			}
		}
	}
	return failed
}
