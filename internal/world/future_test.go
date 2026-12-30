package world_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestNoReadIsLater: after every event of the base world, every story and the
// lab (which has GitHub's delays on), and in the seconds after one that GitHub
// finishes late, what both APIs read of the event's repository and
// organisation has no time after the clock's now, and nothing's updatedAt has
// gone back. The initial commit's dates are the exception, and aren't read
// (docs/consistency.md#repository-set-up); internal/projection/prproj's
// TestNoStoredTimeIsLater looks at every time the projection holds.
func TestNoReadIsLater(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		tell  func() (*story.World, error)
		token func(owner string) string
	}{
		"stories": {world.TellAll, func(owner string) string {
			if owner == world.Org {
				return world.Token(world.Owner)
			}
			return world.Token(owner)
		}},
		"lab": {lab.Tell, func(string) string { return lab.Token(lab.Admin) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, err := c.tell()
			if err != nil {
				t.Fatal(err)
			}
			events, err := w.Events()
			if err != nil {
				t.Fatal(err)
			}
			lines, err := w.JSONL()
			if err != nil {
				t.Fatal(err)
			}
			r := newLaterReads(t, events[0].At, c.token)
			for i, line := range bytes.Split(bytes.TrimSpace(lines), []byte("\n")) {
				until := events[i].At.Add(5 * time.Second)
				if i+1 < len(events) && events[i+1].At.Before(until) {
					until = events[i+1].At
				}
				r.tell(events[i], line, until)
			}
			if r.times < 10_000 {
				t.Errorf("only %d times read", r.times)
			}
		})
	}
}

// saidSeq is the sequence number that a line of a seed begins with, which the twin gives again.
var saidSeq = regexp.MustCompile(`^{"seq":\d+,`)

// finishedLate is whether something of the event is dated after it.
func finishedLate(p eventlog.Payload) bool {
	switch p.(type) {
	case orgdomain.RepoCreated, orgdomain.RepoGenerated, orgdomain.OrgCreated, prdomain.BranchMove:
		return true
	}
	return false
}

// laterReads reads a twin as its events are told.
type laterReads struct {
	t       *testing.T
	tw      *twintest.Twin
	api     http.Handler
	now     time.Time
	token   func(owner string) string
	updated map[string]string // by node ID, the last updatedAt read
	times   int
}

func newLaterReads(t *testing.T, start time.Time, token func(string) string) *laterReads {
	t.Helper()
	clk, err := clock.NewManual(start)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), RateLimits: ratelimit.Raised(1_000_000)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	h, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	return &laterReads{t: t, tw: tw, api: h, now: start, token: token, updated: map[string]string{}}
}

// tell appends an event, given as its line of a seed, and looks at it then, and each second until
// the time given if it is one that GitHub finishes late.
func (r *laterReads) tell(ev eventlog.Event, line []byte, until time.Time) {
	r.t.Helper()
	r.moveTo(ev.At)
	if _, _, err := r.tw.Append(bytes.NewReader(saidSeq.ReplaceAll(line, []byte("{")))); err != nil {
		r.t.Fatalf("event %d: %v", ev.Seq, err)
	}
	r.look(ev)
	if !finishedLate(ev.Payload) {
		return
	}
	for next := ev.At.Add(time.Second); !next.After(until); next = next.Add(time.Second) {
		r.moveTo(next)
		r.look(ev)
	}
}

func (r *laterReads) moveTo(at time.Time) {
	r.t.Helper()
	if _, err := r.tw.SetClock(at); err != nil {
		r.t.Fatal(err)
	}
	r.now = at
}

// laterQuery is what GraphQL shows of a repository that has a time:
// the last few of each connection.
const laterQuery = `query($owner: String!, $name: String!, $n: Int!, $labels: Int!) { repository(owner: $owner, name: $name) {
	id createdAt updatedAt pushedAt
	labels(first: $labels) { nodes { id createdAt updatedAt } }
	milestones(first: $n) { nodes { id createdAt updatedAt } }
	issues(last: $n) { nodes { id createdAt updatedAt comments(last: $n) { nodes { id createdAt updatedAt } } } }
	pullRequests(last: $n) { nodes { id createdAt updatedAt closedAt mergedAt
		comments(last: $n) { nodes { id createdAt updatedAt } }
		reviews(last: $n) { nodes { id createdAt updatedAt submittedAt comments(last: $n) { nodes { id createdAt updatedAt } } } }
		timelineItems(last: $n) { nodes { ... on ReviewDismissedEvent { id createdAt } ... on LabeledEvent { id createdAt } ... on HeadRefForcePushedEvent { id createdAt } } }
	} }
} }`

// look reads what the event is about and checks every time in it.
func (r *laterReads) look(ev eventlog.Event) {
	r.t.Helper()
	raw, err := json.Marshal(ev.Payload)
	if err != nil {
		r.t.Fatal(err)
	}
	var of struct {
		Repo   string `json:"repo"`
		Owner  string `json:"owner"`
		Name   string `json:"name"`
		Login  string `json:"login"`
		Org    string `json:"org"`
		Number int    `json:"number"`
	}
	if err := json.Unmarshal(raw, &of); err != nil {
		return // a payload whose fields of these names are something else
	}
	if strings.HasPrefix(string(ev.Type()), "repo_") && of.Owner != "" {
		of.Repo = of.Owner + "/" + of.Name
	}
	if ev.Type() == orgdomain.TypeOrgCreated {
		of.Org = of.Login
	}
	if of.Org != "" {
		r.get(ev, of.Org, "/orgs/"+of.Org)
		r.get(ev, of.Org, "/orgs/"+of.Org+"/issue-types")
	}
	owner, name, ok := strings.Cut(of.Repo, "/")
	if !ok {
		return
	}
	repo := "/repos/" + of.Repo
	paths := []string{repo}
	if finishedLate(ev.Payload) {
		paths = append(paths, repo+"/issues?state=all&sort=updated&per_page=10", repo+"/issues/events?per_page=10", "/orgs/"+owner+"/repos?sort=pushed&per_page=5")
	}
	if of.Number != 0 {
		pull := fmt.Sprintf("%s/pulls/%d", repo, of.Number)
		paths = append(paths, pull, pull+"/reviews", pull+"/comments", fmt.Sprintf("%s/issues/%d/timeline", repo, of.Number))
	}
	for _, p := range paths {
		r.get(ev, owner, p)
	}
	n, labels := 2, 1
	if finishedLate(ev.Payload) {
		n, labels = 5, 20
	}
	body, err := json.Marshal(map[string]any{"query": laterQuery, "variables": map[string]any{"owner": owner, "name": name, "n": n, "labels": labels}})
	if err != nil {
		r.t.Fatal(err)
	}
	r.ask(ev, httptest.NewRequestWithContext(r.t.Context(), http.MethodPost, "/graphql", bytes.NewReader(body)), owner)
}

func (r *laterReads) get(ev eventlog.Event, owner, path string) {
	r.t.Helper()
	r.ask(ev, httptest.NewRequestWithContext(r.t.Context(), http.MethodGet, path, nil), owner)
}

// ask sends a request as the owner's token and checks an answer of 200. Any
// other is a world without the token or the repository yet, or any more.
func (r *laterReads) ask(ev eventlog.Event, req *http.Request, owner string) {
	r.t.Helper()
	req.Header.Set("Authorization", "Bearer "+r.token(owner))
	rec := httptest.NewRecorder()
	r.api.ServeHTTP(rec, req)
	if rec.Code >= http.StatusInternalServerError {
		r.t.Fatalf("event %d (%s): %s %s: %d %s", ev.Seq, ev.Type(), req.Method, req.URL, rec.Code, rec.Body)
	}
	if rec.Code != http.StatusOK {
		return
	}
	var body any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		r.t.Fatal(err)
	}
	r.check(fmt.Sprintf("event %d (%s) at %s: %s %s", ev.Seq, ev.Type(), ts(r.now), req.Method, req.URL), "", body)
}

var aTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`)

// check looks at every time in a part of an answer.
func (r *laterReads) check(where, path string, v any) {
	r.t.Helper()
	switch v := v.(type) {
	case []any:
		for i, x := range v {
			r.check(where, fmt.Sprintf("%s[%d]", path, i), x)
		}
	case map[string]any:
		for k, x := range v {
			// A due date is to come, and a commit's dates are its author's.
			if !slices.Contains([]string{"due_on", "author", "committer"}, k) || path == "" {
				r.check(where, path+"."+k, x)
			}
		}
		id, _ := v["node_id"].(string)
		at, _ := v["updated_at"].(string)
		if id == "" {
			id, _ = v["id"].(string)
			at, _ = v["updatedAt"].(string)
		}
		if id == "" || at == "" {
			return
		}
		if was := r.updated[id]; at < was {
			r.t.Errorf("%s: %s %s went back from %s to %s", where, path, id, was, at)
		}
		r.updated[id] = at
	case string:
		if !aTime.MatchString(v) {
			return
		}
		r.times++
		if v > ts(r.now) {
			r.t.Errorf("%s: %s is %s", where, path, v)
		}
	}
}
