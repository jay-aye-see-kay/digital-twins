package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const ledgerEvents = "/repos/" + world.RepoLedger + "/events"

// feedItem is one event of a feed.
type feedItem struct {
	ID    string
	Type  string
	Actor struct {
		Login        string
		DisplayLogin string `json:"display_login"`
	}
	Repo      struct{ Name, URL string }
	Org       struct{ Login string }
	Payload   map[string]any
	Public    bool
	CreatedAt time.Time `json:"created_at"`
}

// name is an item as "type action", with the ref of one about a ref.
func (i feedItem) name() string {
	parts := []string{i.Type}
	for _, k := range []string{"action", "ref_type", "ref"} {
		if v, ok := i.Payload[k]; ok {
			parts = append(parts, fmt.Sprint(v))
		}
	}
	return strings.Join(parts, " ")
}

func feedNames(items []feedItem) []string {
	out := make([]string, 0, len(items))
	for _, i := range items {
		out = append(out, i.name())
	}
	return out
}

func readFeed(t *testing.T, f *fixture, path, token string) []feedItem {
	t.Helper()
	var out []feedItem
	readerDecode(t, f.do(http.MethodGet, path, token, ""), http.StatusOK, &out)
	return out
}

func wantFeed(t *testing.T, what string, items []feedItem, want ...string) {
	t.Helper()
	if got := feedNames(items); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// feedPoller polls a feed as GitHub asks: with the last ETag, and by the ID of
// the newest event it knows.
type feedPoller struct {
	f           *fixture
	path, token string
	etag        string
	last        int64
}

// poll is what is new, newest first, or changed false for a 304.
func (p *feedPoller) poll() (items []feedItem, changed bool) {
	t := p.f.t
	t.Helper()
	r := p.f.doWith(http.MethodGet, p.path, "", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+p.token)
		if p.etag != "" {
			r.Header.Set("If-None-Match", p.etag)
		}
	})
	if got := r.header.Get("X-Poll-Interval"); got != "60" {
		t.Errorf("X-Poll-Interval %q, want 60", got)
	}
	if r.status == http.StatusNotModified {
		return nil, false
	}
	var all []feedItem
	readerDecode(t, r, http.StatusOK, &all)
	p.etag = r.header.Get("ETag")
	known, before := p.last, int64(0)
	for i, item := range all {
		id, err := strconv.ParseInt(item.ID, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && id >= before {
			t.Errorf("event %d after %d: want newest first", id, before)
		}
		before = id
		p.last = max(p.last, id)
		if id > known {
			items = append(items, item)
		}
	}
	return items, true
}

// TestPollEvents is the contract: a poller of a private repository's events hears
// nothing while nothing happens, and then of a branch, a push to it, the pull
// request opened from it and a comment, in order. Offline and believed, not a
// recording: https://docs.github.com/en/rest/activity/events
func TestPollEvents(t *testing.T) {
	t.Parallel()
	h := newPushHooks(t, "http://127.0.0.1:1/webhook")
	poller := &feedPoller{f: h.f, path: ledgerEvents, token: world.Token(world.Bob)}
	if _, changed := poller.poll(); !changed || poller.etag == "" {
		t.Fatalf("the first poll: changed %v, ETag %q", changed, poller.etag)
	}
	if items, changed := poller.poll(); changed {
		t.Errorf("a poll with nothing new: %q, want a 304", feedNames(items))
	}

	h.git("checkout", "--quiet", "-b", "tidy")
	h.commit("alice@example.com", "one.txt")
	first := h.git("rev-parse", "HEAD")
	h.git("push", "--quiet", "origin", "tidy")
	h.commit("alice@example.com", "two.txt")
	second := h.git("rev-parse", "HEAD")
	h.git("push", "--quiet", "origin", "tidy")
	pull := h.rest(world.Alice, http.MethodPost, "/repos/"+world.RepoLedger+"/pulls", `{"title":"Tidy","head":"tidy","base":"main"}`)
	h.rest(world.Bob, http.MethodPost, fmt.Sprintf("/repos/%s/issues/%v/comments", world.RepoLedger, pull["number"]), `{"body":"Looks right <to> me"}`)

	items, changed := poller.poll()
	if !changed {
		t.Fatal("a 304 after four events")
	}
	wantFeed(t, "what happened", items, "IssueCommentEvent created", "PullRequestEvent opened", "PushEvent refs/heads/tidy", "CreateEvent branch tidy")
	if t.Failed() {
		return
	}
	if got := items[2].Payload; got["before"] != first || got["head"] != second {
		t.Errorf("the push: %v, want %s to %s", got, first, second)
	}
	comment, opened := items[0], items[1]
	if body := asObject(comment.Payload["comment"])["body"]; body != "Looks right <to> me" || comment.Actor.Login != world.Bob || comment.Actor.DisplayLogin != world.Bob {
		t.Errorf("the comment: %v by %+v", body, comment.Actor)
	}
	pr := asObject(opened.Payload["pull_request"])
	if opened.Payload["number"] != pull["number"] || pr["id"] != pull["id"] || asObject(pr["head"])["sha"] != second {
		t.Errorf("the pull request: %v", opened.Payload)
	}
	if want := h.f.srv.URL + "/repos/" + world.RepoLedger; opened.Repo.URL != want || pr["url"] != pull["url"] || opened.Public || opened.Org.Login != world.Org {
		t.Errorf("the event: %+v, want its repository at %s", opened, want)
	}
	// A frozen payload: the comment is as it was said.
	h.rest(world.Bob, http.MethodPatch, strings.TrimPrefix(fmt.Sprint(asObject(comment.Payload["comment"])["url"]), h.f.srv.URL), `{"body":"Or not"}`)
	if items, changed := poller.poll(); changed {
		t.Errorf("after an edit: %q, want a 304", feedNames(items))
	}

	for who, token := range map[string]string{"a non-member": world.Token(world.Erin), "nobody": ""} {
		if r := h.f.do(http.MethodGet, ledgerEvents, token, ""); r.status != http.StatusNotFound {
			t.Errorf("%s: %d %s, want a 404", who, r.status, r.body)
		}
	}
	if r := h.f.do(http.MethodGet, ledgerEvents, h.token, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "E7") {
		t.Errorf("an App: %d %s, want a 501 naming E7", r.status, r.body)
	}
}

// newFeeds is the base world long after its last event, on a step clock.
func newFeeds(t *testing.T) *fixture {
	t.Helper()
	return serveEventsAs(t, "", world.BaseJSONL(), time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
}

// star has the user star a repository afresh: one event of the feed, as taking
// the star back, first, is none.
func star(t *testing.T, f *fixture, user, repo string) {
	t.Helper()
	for _, typ := range []string{"repo_unstarred", "repo_starred"} {
		tell(t, f, fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":%q}}`, user, typ, repo))
	}
}

func openIssue(t *testing.T, f *fixture, user, repo string) (number any) {
	t.Helper()
	var is struct{ Number int }
	readerDecode(t, f.do(http.MethodPost, "/repos/"+repo+"/issues", world.Token(user), `{"title":"Look"}`), http.StatusCreated, &is)
	return is.Number
}

// TestEventsFeeds: which feed has what, by who asks.
func TestEventsFeeds(t *testing.T) { //nolint:funlen // one world, step by step
	t.Parallel()
	f := newFeeds(t)
	star(t, f, world.Alice, world.RepoAPI)
	star(t, f, world.Alice, world.RepoDotfiles)
	number := openIssue(t, f, world.Alice, world.RepoOps)
	const issue, starred = "IssuesEvent opened", "WatchEvent started"
	alice := "/users/" + world.Alice + "/events"
	for _, tc := range []struct {
		path, viewer string
		want         []string
	}{
		{"/events", world.Alice, []string{starred, starred}},
		{"/events", "", []string{starred, starred}},
		{"/orgs/acme/events", world.Alice, []string{starred}},
		{"/repos/" + world.RepoAPI + "/events", "", []string{starred}},
		{"/repos/" + world.RepoOps + "/events", world.Tom, []string{issue}},
		{alice, world.Alice, []string{issue, starred, starred}},
		{alice, world.Bob, []string{starred, starred}},
		{alice, "", []string{starred, starred}},
		{alice + "/public", world.Alice, []string{starred, starred}},
		{"/users/bob/events", world.Bob, nil},
	} {
		token := ""
		if tc.viewer != "" {
			token = world.Token(tc.viewer)
		}
		wantFeed(t, tc.path+" for "+tc.viewer, readFeed(t, f, tc.path, token), tc.want...)
	}
	for _, tc := range []struct {
		path   string
		status int
		says   string
	}{
		{"/users/nobody-here/events", http.StatusNotFound, "Not Found"},
		{"/orgs/nobody-here/events", http.StatusNotFound, "Not Found"},
		{"/users/acme/events", http.StatusNotImplemented, "E11"},
		{"/users/acme-reader%5Bbot%5D/events", http.StatusNotImplemented, "E11"},
		{alice + "?page=11", http.StatusNotImplemented, "E9"},
		{alice + "?per_page=100&page=4", http.StatusNotImplemented, "E9"},
		{"/users/alice/received_events", http.StatusNotImplemented, "not implemented"},
	} {
		if r := f.do(http.MethodGet, tc.path, world.Token(world.Alice), ""); r.status != tc.status || !strings.Contains(r.body, tc.says) {
			t.Errorf("%s: %d %s, want %d saying %s", tc.path, r.status, r.body, tc.status, tc.says)
		}
	}

	// A feed follows access as it is now, and a user's own leaves out what they
	// can no longer read.
	tell(t, f, `{"actor":"frank","type":"repo_visibility_changed","payload":{"repo":"frank/dotfiles","visibility":"private"}}`)
	wantFeed(t, "everyone's, once frank/dotfiles is private", readFeed(t, f, "/events", ""), starred)
	wantFeed(t, "everyone's, as frank reads it, who may still read his repository", readFeed(t, f, "/events", world.Token(world.Frank)), starred)
	wantFeed(t, "alice's own then", readFeed(t, f, alice, world.Token(world.Alice)), issue, starred)
	wantFeed(t, "frank's repository's", readFeed(t, f, "/repos/frank/dotfiles/events", world.Token(world.Frank)), starred)
	// A repository made public: its feed goes back to when it was private.
	tell(t, f, `{"actor":"owen","type":"repo_visibility_changed","payload":{"repo":"acme/ops","visibility":"public"}}`)
	ops := "/repos/" + world.RepoOps + "/events"
	wantFeed(t, "the owner's", readFeed(t, f, ops, world.Token(world.Owner)), "PublicEvent", issue)
	if r := f.do(http.MethodGet, ops, "", ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "E6") {
		t.Errorf("anyone's: %d %s, want a 501 naming E6", r.status, r.body)
	}
	wantFeed(t, "everyone's then", readFeed(t, f, "/events", ""), "PublicEvent", starred)

	// Closed and reopened, and what the feed leaves out: an edit, a label.
	at := fmt.Sprintf("/repos/%s/issues/%v", world.RepoOps, number)
	for _, body := range []string{`{"title":"Look here"}`, `{"state":"closed"}`, `{"state":"open"}`} {
		readerDecode(t, f.do(http.MethodPatch, at, world.Token(world.Owner), body), http.StatusOK, &struct{}{})
	}
	wantFeed(t, "the owner's own", readFeed(t, f, "/users/owen/events", world.Token(world.Owner)), "IssuesEvent reopened", "IssuesEvent closed", "PublicEvent")

	// A flagged account's events are nobody's.
	tell(t, f, `{"actor":"twin","type":"user_flagged","payload":{"login":"alice"}}`)
	wantFeed(t, "everyone's, without alice's", readFeed(t, f, "/events", ""), "IssuesEvent reopened", "IssuesEvent closed", "PublicEvent")
	if r := f.do(http.MethodGet, alice, "", ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "E12") {
		t.Errorf("a flagged user's: %d %s, want a 501 naming E12", r.status, r.body)
	}
}

// TestEventsFeedLimits: the pages, the 300 events and 30 days, and the latency.
func TestEventsFeedLimits(t *testing.T) {
	t.Parallel()
	f := newFeeds(t)
	const rounds = 160
	lines := make([]string, 0, 4*rounds)
	for range rounds {
		for _, typ := range []string{"repo_unstarred", "repo_starred", "repo_unstarred", "repo_starred"} {
			lines = append(lines, fmt.Sprintf(`{"actor":"erin","type":%q,"payload":{"repo":"frank/dotfiles"}}`, typ))
		}
	}
	tell(t, f, strings.Join(lines, "\n"))
	for path, want := range map[string]int{
		"/events": 15, "/events?per_page=40": 40, "/events?per_page=abc": 15,
		"/users/erin/events": 30, "/users/erin/events?per_page=500": 100, "/users/erin/events?per_page=40&page=8": 20, "/users/erin/events?page=10": 30,
	} {
		if got := len(readFeed(t, f, path, "")); got != want {
			t.Errorf("%s: %d events, want %d", path, got, want)
		}
	}
	for _, path := range []string{"/events", "/repos/frank/dotfiles/events", "/users/erin/events", "/users/erin/events/public"} {
		seen := map[string]bool{}
		for next := path + "?per_page=100"; next != ""; {
			r := f.do(http.MethodGet, next, "", "")
			var items []feedItem
			readerDecode(t, r, http.StatusOK, &items)
			for _, i := range items {
				seen[i.ID] = true
			}
			next = ""
			for l := range strings.SplitSeq(r.header.Get("Link"), ", ") {
				if url, ok := strings.CutSuffix(l, `>; rel="next"`); ok {
					next = strings.TrimPrefix(url, "<"+f.srv.URL)
				}
			}
		}
		if len(seen) != 300 {
			t.Errorf("%s, page by page: %d events, want 300", path, len(seen))
		}
	}

	advance := func(seconds int) {
		t.Helper()
		if r := f.do(http.MethodPost, "/_twin/clock", "", fmt.Sprintf(`{"advance":"%ds"}`, seconds)); r.status != http.StatusOK {
			t.Fatalf("clock: %d %s", r.status, r.body)
		}
	}
	const day = 24 * 60 * 60
	advance(30*day + 1000)
	wantFeed(t, "after 30 days", readFeed(t, f, "/events", ""))
	readerDecode(t, f.do(http.MethodPost, "/_twin/consistency", "", `{"events_delay":21600}`), http.StatusOK, &struct{}{})
	star(t, f, world.Alice, world.RepoAPI)
	readerDecode(t, f.do(http.MethodPost, "/_twin/consistency", "", `{"events_delay":0}`), http.StatusOK, &struct{}{})
	advance(21600 - 2) // and a second for the delay's reset
	wantFeed(t, "just under 6 hours later", readFeed(t, f, "/events", ""))
	advance(1)
	wantFeed(t, "6 hours later", readFeed(t, f, "/events", ""), "WatchEvent started")
}

// TestEventsFeedOfALoadedLog: a saved log loaded later has the events of its
// last 30 days, as they were, and none from before (the feed doesn't render
// those: feed.New).
func TestEventsFeedOfALoadedLog(t *testing.T) {
	t.Parallel()
	f := newFeeds(t)
	star(t, f, world.Erin, "frank/dotfiles")
	tell(t, f, `{"actor":"frank","type":"commits_pushed","payload":{"repo":"frank/dotfiles","branch":"main","commits":[{"message":"Alias","files":[{"path":"aliases","content":"alias g=git\n"}]}]}}`)
	readerDecode(t, f.do(http.MethodPost, "/repos/acme/api/issues/1/comments", world.Token(world.Bob), `{"body":"Looks right"}`), http.StatusCreated, &struct{}{})
	happened := []string{"IssueCommentEvent created", "PushEvent refs/heads/main", "WatchEvent started"}
	was := f.do(http.MethodGet, "/events", "", "")
	wantFeed(t, "as it happened", readFeed(t, f, "/events", ""), happened...)
	saved := []byte(f.do(http.MethodGet, "/_twin/events", "", "").body)

	loaded := serveEventsAs(t, "", saved, time.Date(2026, 12, 28, 23, 0, 0, 0, time.UTC))
	wantFeed(t, "loaded just under 30 days later", readFeed(t, loaded, "/events", ""), happened...)
	within := strings.ReplaceAll(loaded.do(http.MethodGet, "/events", "", "").body, loaded.srv.URL, f.srv.URL)
	if within != was.body {
		t.Errorf("loaded, the feed is\n%s\nand was\n%s", within, was.body)
	}
	wantFeed(t, "loaded after 30 days", readFeed(t, serveEventsAs(t, "", saved, time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)), "/events", ""))
}

// feedOmitted are the fields of the feed's schemas that the twin leaves out.
const feedOmitted = `
?actor.display_login not in the description's examples of an organisation, nor known for a bot (E8)
?event.org a user's repository has none
issues-event.assignee of the actions the feed doesn't have (E1)
issues-event.assignees of the actions the feed doesn't have (E1)
issues-event.label of the actions the feed doesn't have (E1)
issues-event.labels of the actions the feed doesn't have (E1)
pull-request-event.assignee of the actions the feed doesn't have (E1)
pull-request-event.assignees of the actions the feed doesn't have (E1)
pull-request-event.label of the actions the feed doesn't have (E1)
pull-request-event.labels of the actions the feed doesn't have (E1)
?issue.* as GET of the issue leaves it out
?issue-comment.* as GET of the comment leaves it out
simple-user.name not sent for an account inside another object, as over REST
simple-user.email not sent for an account inside another object, as over REST
simple-user.starred_at only in a list of stargazers
nullable-simple-user.name not sent for an account inside another object, as over REST
nullable-simple-user.email not sent for an account inside another object, as over REST
nullable-simple-user.starred_at only in a list of stargazers
nullable-integration.installations_count REST's comments don't have it
?nullable-integration.permissions.* only the permissions the App asks for
`

// TestEventsFeedLeavesOut: a merge, a branch renamed, an annotated tag and a
// repository made are in no feed, by name (docs/events-feed.md#open-questions),
// and every event there is fits both versions' descriptions.
func TestEventsFeedLeavesOut(t *testing.T) {
	t.Parallel()
	h := newPushHooks(t, "http://127.0.0.1:1/webhook")
	poller := &feedPoller{f: h.f, path: ledgerEvents + "?per_page=100", token: world.Token(world.Owner)}
	poller.poll()
	repo := "/repos/" + world.RepoLedger
	var said struct{ ID int64 }
	readerDecode(t, h.f.do(http.MethodPost, repo+"/issues/1/comments", h.token, `{"body":"Reviewed"}`), http.StatusCreated, &said)
	items, _ := poller.poll()
	wantFeed(t, "an App's comment", items, "IssueCommentEvent created")
	if len(items) == 1 && (items[0].Actor.Login != "reviewer[bot]" || items[0].Actor.DisplayLogin != "") {
		t.Errorf("an App's comment is by %+v, want its bot and no display_login (E8)", items[0].Actor)
	}
	h.rest(world.Alice, http.MethodPut, repo+"/pulls/1/merge", `{}`)
	items, _ = poller.poll()
	wantFeed(t, "a merge", items, "PushEvent refs/heads/main")
	h.rest(world.Owner, http.MethodPost, repo+"/branches/skip-voided/rename", `{"new_name":"voided"}`)
	h.git("tag", "light")
	h.git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "tag", "-a", "-m", "One", "v1")
	h.git("push", "--quiet", "origin", "light")
	h.git("push", "--quiet", "origin", "v1")
	h.git("push", "--quiet", "origin", ":light")
	h.rest(world.Owner, http.MethodPost, "/orgs/acme/repos", `{"name":"fresh","auto_init":true}`)
	items, _ = poller.poll()
	wantFeed(t, "refs", items, "DeleteEvent tag light", "CreateEvent tag v1", "CreateEvent tag light")
	issue := h.rest(world.Bob, http.MethodPost, repo+"/issues", `{"title":"Entries","assignees":["alice"]}`)
	h.rest(world.Alice, http.MethodPost, fmt.Sprintf("%s/issues/%v/comments", repo, issue["number"]), `{"body":"Mine"}`)
	h.git("checkout", "--quiet", "-b", "later")
	h.commit("alice@example.com", "later.txt")
	h.git("push", "--quiet", "origin", "later")
	h.rest(world.Alice, http.MethodPost, repo+"/pulls", `{"title":"Later","head":"later","base":"main"}`)
	tell(t, h.f, `{"actor":"bob","type":"repo_starred","payload":{"repo":"acme/ledger"}}`)
	wantFeed(t, "a repository made", readFeed(t, h.f, "/repos/acme/fresh/events", world.Token(world.Owner)))

	checkFeedSchemas(t, poller)
}

// checkFeedSchemas checks every event of the feed, of seven types, against both
// versions' descriptions.
func checkFeedSchemas(t *testing.T, poller *feedPoller) {
	t.Helper()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		data, err := os.ReadFile("../../specs/github/api.github.com." + version + ".json") //nolint:gosec // G304: a fixed path under specs/github
		if err != nil {
			t.Skipf("the pinned description isn't here (run specs/github/refresh.sh): %v", err)
		}
		v := webhooktest.FromDescription(t, data, feedOmitted)
		var items []json.RawMessage
		readerDecode(t, poller.f.doWith(http.MethodGet, poller.path, "", func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+poller.token)
			r.Header.Set("X-Github-Api-Version", version)
		}), http.StatusOK, &items)
		seen := map[string]bool{}
		for _, raw := range items {
			var i struct {
				Type    string          `json:"type"`
				Payload json.RawMessage `json:"payload"`
			}
			if err := json.Unmarshal(raw, &i); err != nil {
				t.Fatal(err)
			}
			// The description has the payload as one of sixteen, which overlap: a
			// PublicEvent's fits anything. So it is checked by itself, and the event
			// around it with that one.
			event := []byte(strings.Replace(string(raw), string(i.Payload), "{}", 1))
			schema := map[string]string{
				"PushEvent": "push-event", "CreateEvent": "create-event", "DeleteEvent": "delete-event", "WatchEvent": "watch-event",
				"IssuesEvent": "issues-event", "IssueCommentEvent": "issue-comment-event", "PullRequestEvent": "pull-request-event",
			}[i.Type]
			seen[schema] = true
			for _, p := range slices.Concat(v.Schema("event", event), v.Schema(schema, i.Payload)) {
				if strings.HasPrefix(p, "issue.pull_request.merged_at: is null") {
					continue // as REST's issues have it, captured: the schema is wrong
				}
				t.Errorf("%s, %s: %s", version, i.Type, p)
			}
		}
		if len(seen) != 7 {
			t.Errorf("%s: checked %v, want seven types", version, seen)
		}
	}
}
