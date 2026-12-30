package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const reviewerBot = world.Reviewer + "[bot]"

// saidEvents are the four events about what is said. These tests check every
// delivery of theirs and leave another family's, which the same causes may come
// to make, to that family's tests.
func saidEvents() map[string]bool {
	return eventSet("issue_comment", "pull_request_review", "pull_request_review_comment", "pull_request_review_thread")
}

// sayings are the deliveries about what is said, each as "sender: event
// action", or for a withheld one "event action withheld: reason".
func sayings(t *testing.T, ds []deliveryJSON) []string {
	t.Helper()
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		name := strings.TrimSpace(d.Event + " " + d.Action)
		if d.State == "withheld" {
			out = append(out, name+" withheld: "+d.Reason)
			continue
		}
		out = append(out, fmt.Sprintf("%v: %s", asObject(decodeBody(t, d)["sender"])["login"], name))
	}
	return out
}

// queryAs runs a GraphQL request and is its data.
func (h *pullHooks) queryAs(token, query string) map[string]any {
	h.t.Helper()
	r := h.f.query(token, query)
	var out map[string]any
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || r.status != http.StatusOK || out["errors"] != nil {
		h.t.Fatalf("%s: %d %s", query, r.status, r.body)
	}
	return asObject(out["data"])
}

// threads are the pull request's review threads: their node IDs, by the
// database ID of their first comment.
func (h *pullHooks) threads(number int) map[int64]string {
	h.t.Helper()
	data := h.queryAs(h.token, fmt.Sprintf(`{ repository(owner: "acme", name: "ledger") { pullRequest(number: %d) { reviewThreads(first: 50) { nodes { id comments(first: 1) { nodes { databaseId } } } } } } }`, number))
	raw, err := json.Marshal(asObject(asObject(asObject(data["repository"])["pullRequest"])["reviewThreads"])["nodes"])
	if err != nil {
		h.t.Fatal(err)
	}
	var nodes []struct {
		ID       string `json:"id"`
		Comments struct {
			Nodes []struct {
				DatabaseID int64 `json:"databaseId"`
			} `json:"nodes"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(raw, &nodes); err != nil {
		h.t.Fatal(err)
	}
	out := map[int64]string{}
	for _, n := range nodes {
		out[n.Comments.Nodes[0].DatabaseID] = n.ID
	}
	return out
}

// TestAppAnswersAReview: bob asks for changes on alice's pull request, with two
// inline comments. The App answers inside its handler: each of his comments
// with a reply, and his review with a comment on the conversation. It hears of
// its own, as its bot, after what was already owed, and leaves them be. Then
// bob resolves a thread. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request_review
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request_review_comment
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request_review_thread
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#issue_comment
func TestAppAnswersAReview(t *testing.T) {
	t.Parallel()
	for _, api := range []string{"REST", "GraphQL"} {
		t.Run(api, func(t *testing.T) {
			t.Parallel()
			answersAReview(t, api == "REST")
		})
	}
}

// answerer is the App: its handler, over one API or the other.
type answerer struct {
	app      *hookApp
	origin   string
	token    string
	overREST bool
	resolved []string // the threads it was told of, and how many comments each had
}

func (a *answerer) post(path, body string) {
	a.app.call(http.MethodPost, a.origin+ledgerAPI+path, a.token, body, http.StatusCreated, nil)
}

func (a *answerer) query(query string, data any) {
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		a.app.t.Error(err)
	}
	out := struct {
		Data   any   `json:"data"`
		Errors []any `json:"errors"`
	}{Data: data}
	a.app.call(http.MethodPost, a.origin+"/graphql", a.token, string(body), http.StatusOK, &out)
	if len(out.Errors) > 0 {
		a.app.t.Errorf("%s: %v", query, out.Errors)
	}
}

// threadOf is the node ID of the thread a comment starts, which a comment's
// payload doesn't have.
func (a *answerer) threadOf(p hookPayload) string {
	var data struct {
		Node struct {
			ReviewThreads struct {
				Nodes []struct {
					ID       string `json:"id"`
					Comments struct {
						Nodes []struct {
							DatabaseID int64 `json:"databaseId"`
						} `json:"nodes"`
					} `json:"comments"`
				} `json:"nodes"`
			} `json:"reviewThreads"`
		} `json:"node"`
	}
	a.query(fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { reviewThreads(first: 50) { nodes { id comments(first: 1) { nodes { databaseId } } } } } } }`, p.PullRequest.NodeID), &data)
	for _, th := range data.Node.ReviewThreads.Nodes {
		if th.Comments.Nodes[0].DatabaseID == p.Comment.ID {
			return th.ID
		}
	}
	a.app.t.Errorf("no thread starts with comment %d", p.Comment.ID)
	return ""
}

func (a *answerer) handle(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
	if p.Sender.Type == "Bot" {
		return // its own: an App that answered these would never end
	}
	switch name {
	case "pull_request_review submitted":
		if a.overREST {
			a.post(fmt.Sprintf("/issues/%d/comments", p.PullRequest.Number), `{"body":"On it."}`)
			return
		}
		a.query(fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "On it."}) { clientMutationId } }`, p.PullRequest.NodeID), nil)
	case "pull_request_review_comment created":
		if a.overREST {
			a.post(fmt.Sprintf("/pulls/%d/comments/%d/replies", p.PullRequest.Number, p.Comment.ID), `{"body":"Fixed."}`)
			return
		}
		a.query(fmt.Sprintf(`mutation { addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: %q, body: "Fixed."}) { clientMutationId } }`, a.threadOf(p)), nil)
	case "pull_request_review_thread resolved":
		a.resolved = append(a.resolved, fmt.Sprintf("%s of %d", p.Thread.NodeID, len(p.Thread.Comments)))
	}
}

func answersAReview(t *testing.T, overREST bool) {
	t.Helper()
	app := newHookApp(t)
	h := newPullHooks(t, app.srv.URL)
	bob := world.Token(world.Bob)
	answers := &answerer{app: app, origin: h.f.srv.URL, token: h.token, overREST: overREST}
	app.on(answers.handle)

	seq := h.f.twin.Status().Seq
	if overREST {
		h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls/1/reviews", `{"event":"REQUEST_CHANGES","body":"Two things.","comments":[{"path":"balance.go","line":7,"body":"Why zero?"},{"path":"balance.go","line":8,"body":"Say why."}]}`)
	} else {
		h.queryAs(bob, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, event: REQUEST_CHANGES, body: "Two things.", threads: [{path: "balance.go", line: 7, body: "Why zero?"}, {path: "balance.go", line: 8, body: "Say why."}]}) { clientMutationId } }`,
			h.pull(world.RepoLedger, world.LedgerPull)["node_id"]))
	}
	if out := deliver(t, h.f, ""); !out.Settled || len(out.Withheld) > 0 {
		t.Errorf("settled %v, withheld %+v", out.Settled, out.Withheld)
	}
	want := []string{
		"bob: pull_request_review submitted", "bob: pull_request_review_comment created", "bob: pull_request_review_comment created",
		reviewerBot + ": issue_comment created",
		reviewerBot + ": pull_request_review submitted", reviewerBot + ": pull_request_review_comment created",
		reviewerBot + ": pull_request_review submitted", reviewerBot + ": pull_request_review_comment created",
	}
	if got := sayings(t, ofEvents(owedAfter(t, h.f, seq), saidEvents())); !slices.Equal(got, want) {
		t.Errorf("deliveries %q\nwant %q", got, want)
	}
	sent := make([]string, 0, len(want))
	for _, w := range want {
		_, name, _ := strings.Cut(w, ": ")
		sent = append(sent, name)
	}
	if got := app.received(); !slices.Equal(got, sent) {
		t.Errorf("the App got %q\nwant %q", got, sent)
	}

	threads := h.threads(world.LedgerPull)
	first := threads[slices.Min(slices.Collect(maps.Keys(threads)))]
	h.queryAs(bob, fmt.Sprintf(`mutation { resolveReviewThread(input: {threadId: %q}) { clientMutationId } }`, first))
	if out := deliver(t, h.f, ""); !out.Settled {
		t.Error("not settled")
	}
	if got := app.received(); !slices.Equal(got, []string{"pull_request_review_thread resolved"}) || !slices.Equal(answers.resolved, []string{first + " of 2"}) {
		t.Errorf("the App got %q, of %q; want %s of 2", got, answers.resolved, first)
	}
}

// saidWorld is what the App reads over REST of what a delivery is about.
type saidWorld map[string]any

// read is the installation's GET, or what it was when the world was kept.
func (h *pullHooks) read(kept saidWorld, path string) any {
	h.t.Helper()
	if kept != nil {
		v, ok := kept[path]
		if !ok {
			h.t.Fatalf("%s wasn't kept", path)
		}
		return v
	}
	var out any
	readerDecode(h.t, h.f.do(http.MethodGet, ledgerAPI+path, h.token, ""), http.StatusOK, &out)
	return out
}

// listed is a pull request as REST's list has it.
func (h *pullHooks) listed(kept saidWorld, number any) any {
	h.t.Helper()
	list, _ := h.read(kept, allPulls).([]any)
	for _, p := range list {
		if asObject(p)["number"] == number {
			return p
		}
	}
	h.t.Fatalf("no pull request %v", number)
	return nil
}

const allPulls = "/pulls?state=all"

func idOf(o map[string]any) string {
	id, _ := o["id"].(float64)
	return fmt.Sprintf("%.0f", id)
}

// sameSaid checks that a payload's objects are REST's, now or as kept.
func (h *pullHooks) sameSaid(d deliveryJSON, kept saidWorld) {
	h.t.Helper()
	body := decodeBody(h.t, d)
	same := func(what string, got, want any) {
		h.t.Helper()
		g, w := asObject(got), asObject(want)
		all := maps.Clone(g)
		maps.Copy(all, w)
		for _, k := range slices.Sorted(maps.Keys(all)) {
			_, gotten := g[k]
			if _, wanted := w[k]; gotten != wanted || !reflect.DeepEqual(g[k], w[k]) {
				h.t.Errorf("%s %s: %s.%s is %v (there: %v), and REST's %v (%v)", d.Event, d.Action, what, k, g[k], gotten, w[k], wanted)
			}
		}
	}
	number := asObject(body["pull_request"])["number"]
	if d.Event == "issue_comment" {
		issue, comment := asObject(body["issue"]), asObject(body["comment"])
		same("issue", issue, h.read(kept, fmt.Sprintf("/issues/%v", issue["number"])))
		same("comment", comment, h.read(kept, "/issues/comments/"+idOf(comment)))
	} else {
		same("pull_request", body["pull_request"], h.listed(kept, number))
	}
	switch d.Event {
	case "pull_request_review":
		review := asObject(body["review"])
		want := maps.Clone(asObject(h.read(kept, fmt.Sprintf("/pulls/%v/reviews/%s", number, idOf(review)))))
		want["state"] = strings.ToLower(fmt.Sprint(want["state"]))
		if want["body"] == "" {
			want["body"] = nil
		}
		want["updated_at"] = asObject(h.queryAs(h.token, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReview { updatedAt } } }`, review["node_id"]))["node"])["updatedAt"]
		same("review", review, want)
	case "pull_request_review_comment":
		comment := asObject(body["comment"])
		same("comment", comment, h.read(kept, "/pulls/comments/"+idOf(comment)))
	case "pull_request_review_thread":
		comments, _ := asObject(body["thread"])["comments"].([]any)
		for _, c := range comments {
			same("comment", c, h.read(kept, "/pulls/comments/"+idOf(asObject(c))))
		}
	}
}

// said runs a step and is what it owes of the four events about what is said,
// each payload's objects checked against REST: as they are after the step, or for one that deletes the comment at
// gone, as they were before it.
func (h *pullHooks) said(step func(), gone string, issue int) []deliveryJSON {
	h.t.Helper()
	var kept saidWorld
	if gone != "" {
		kept = saidWorld{}
		for _, path := range []string{gone, fmt.Sprintf("/issues/%d", issue), allPulls} {
			kept[path] = h.read(nil, path)
		}
	}
	seq := h.f.twin.Status().Seq
	step()
	got := ofEvents(owedAfter(h.t, h.f, seq), saidEvents())
	for _, d := range got {
		if d.State == "owed" {
			h.sameSaid(d, kept)
		}
	}
	return got
}

// TestConversationWebhooks: what is said on a pull request and an issue, over
// both APIs, as the App is told of it, each review, comment, issue and pull
// request what its token reads over REST at that moment. Offline and believed,
// not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request_review
func TestConversationWebhooks(t *testing.T) { //nolint:funlen // one conversation, step by step
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/milestones", `{"title":"Close"}`)
	h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/issues/1", `{"assignees":["bob"],"labels":["bug"],"milestone":1}`)
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls/1/requested_reviewers", `{"reviewers":["owen"]}`)
	var id, node string // of what the last REST write made
	write := func(login, method, path, body string) func() {
		return func() {
			made := h.rest(login, method, ledgerAPI+strings.NewReplacer("{id}", id).Replace(path), body)
			if made["id"] != nil {
				id, node = idOf(made), fmt.Sprint(made["node_id"])
			}
		}
	}
	graph := func(login, mutation string) func() {
		return func() {
			h.queryAs(world.Token(login), "mutation { "+strings.ReplaceAll(mutation, "{node}", node)+" { clientMutationId } }")
		}
	}
	var review, comment, reply, thread string
	var all []deliveryJSON
	for _, step := range []struct {
		name string
		do   func()
		want []string
		gone func() string // the path of the comment it deletes
	}{
		{"a review started, with two comments", func() {
			write(world.Bob, http.MethodPost, "/pulls/1/reviews", `{"body":"First look.","comments":[{"path":"balance.go","line":7,"body":"Why zero?"},{"path":"balance.go","start_line":7,"line":9,"body":"Test this."}]}`)()
			review = node
		}, nil, nil},
		{"and submitted", write(world.Bob, http.MethodPost, "/pulls/1/reviews/{id}/events", `{"event":"REQUEST_CHANGES"}`),
			[]string{"bob: pull_request_review submitted", "bob: pull_request_review_comment created", "bob: pull_request_review_comment created"}, nil},
		{"its body changed", func() {
			graph(world.Bob, fmt.Sprintf(`updatePullRequestReview(input: {pullRequestReviewId: %q, body: "Second look."})`, review))()
		}, []string{"bob: pull_request_review edited"}, nil},
		{"dismissed", write(world.Alice, http.MethodPut, "/pulls/1/reviews/{id}/dismissals", `{"message":"Answered."}`), []string{"alice: pull_request_review dismissed"}, nil},
		{"approved without a word", graph(world.Bob, fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, event: APPROVE})`, h.pull(world.RepoLedger, 1)["node_id"])), []string{"bob: pull_request_review submitted"}, nil},
		{"a comment alone", func() {
			write(world.Alice, http.MethodPost, "/pulls/1/comments", fmt.Sprintf(`{"path":"balance.go","line":8,"side":"RIGHT","commit_id":%q,"body":"Mine."}`, h.tip("skip-voided")))()
			comment = id
			for root, n := range h.threads(1) {
				if strconv.FormatInt(root, 10) == comment {
					thread = n
				}
			}
		}, []string{"alice: pull_request_review submitted", "alice: pull_request_review_comment created"}, nil},
		{"answered", func() {
			write(world.Bob, http.MethodPost, "/pulls/1/comments/{id}/replies", `{"body":"Yours."}`)()
			reply = id
		}, []string{"bob: pull_request_review submitted", "bob: pull_request_review_comment created"}, nil},
		{"edited", write(world.Bob, http.MethodPatch, "/pulls/comments/{id}", `{"body":"Ours."}`), []string{"bob: pull_request_review_comment edited"}, nil},
		{"resolved", func() {
			graph(world.Alice, fmt.Sprintf(`resolveReviewThread(input: {threadId: %q})`, thread))()
		}, []string{"alice: pull_request_review_thread resolved"}, nil},
		{"and not", func() {
			graph(world.Bob, fmt.Sprintf(`unresolveReviewThread(input: {threadId: %q})`, thread))()
		}, []string{"bob: pull_request_review_thread unresolved"}, nil},
		{"the answer deleted", func() { write(world.Bob, http.MethodDelete, "/pulls/comments/"+reply, "")() },
			[]string{"bob: pull_request_review_comment deleted"}, func() string { return "/pulls/comments/" + reply }},
		{"said to all", write(world.Bob, http.MethodPost, "/issues/1/comments", `{"body":"Merging soon."}`), []string{"bob: issue_comment created"}, nil},
		{"said otherwise", graph(world.Bob, `updateIssueComment(input: {id: "{node}", body: "Merging now."})`), []string{"bob: issue_comment edited"}, nil},
		{"unsaid", write(world.Bob, http.MethodDelete, "/issues/comments/{id}", ""), []string{"bob: issue_comment deleted"}, func() string { return "/issues/comments/" + id }},
	} {
		gone := ""
		if step.gone != nil {
			gone = step.gone()
		}
		got := h.said(step.do, gone, 1)
		if !slices.Equal(sayings(t, got), step.want) {
			t.Fatalf("%s: owed %q, want %q", step.name, sayings(t, got), step.want)
		}
		all = append(all, got...)
	}
	checkConversationMembers(t, all, thread)

	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues", `{"title":"An issue","body":"Both","assignees":["bob"],"labels":["bug"],"milestone":1}`) // 2
	for _, step := range []struct {
		do   func()
		want string
		gone bool
	}{
		{write(world.Alice, http.MethodPost, "/issues/2/comments", `{"body":"Seen."}`), "alice: issue_comment created", false},
		{write(world.Alice, http.MethodPatch, "/issues/comments/{id}", `{"body":"Seen twice."}`), "alice: issue_comment edited", false},
		{write(world.Alice, http.MethodDelete, "/issues/comments/{id}", ""), "alice: issue_comment deleted", true},
	} {
		gone := ""
		if step.gone {
			gone = "/issues/comments/" + id
		}
		if got := sayings(t, h.said(step.do, gone, 2)); !slices.Equal(got, []string{step.want}) {
			t.Errorf("on an issue: %q, want %q", got, step.want)
		}
	}
}

// checkConversationMembers checks what a REST read doesn't say of a payload: a
// review's state and body, an edit's old text and a thread's members.
func checkConversationMembers(t *testing.T, all []deliveryJSON, thread string) {
	t.Helper()
	var reviews []string
	var changes []any
	for _, d := range all {
		body := decodeBody(t, d)
		if d.Event == "pull_request_review" {
			review := asObject(body["review"])
			reviews = append(reviews, fmt.Sprintf("%s: %v, %v", d.Action, review["state"], review["body"]))
		}
		if c, ok := body["changes"]; ok != (d.Action == "edited") {
			t.Errorf("%s %s: changes %v", d.Event, d.Action, c)
		} else if ok {
			changes = append(changes, asObject(asObject(c)["body"])["from"])
		}
		if d.Event == "pull_request_review_thread" {
			th := asObject(body["thread"])
			comments, _ := th["comments"].([]any)
			said := make([]any, 0, len(comments))
			for _, c := range comments {
				said = append(said, asObject(c)["body"])
			}
			if th["node_id"] != thread || !slices.Equal(said, []any{"Mine.", "Ours."}) {
				t.Errorf("%s: thread %v, comments %v", d.Action, th["node_id"], said)
			}
		}
	}
	if want := []string{
		"submitted: changes_requested, First look.", "edited: changes_requested, Second look.", "dismissed: dismissed, Second look.",
		"submitted: approved, <nil>", "submitted: commented, <nil>", "submitted: commented, <nil>",
	}; !slices.Equal(reviews, want) {
		t.Errorf("reviews %q, want %q", reviews, want)
	}
	if want := []any{"First look.", "Yours.", "Merging soon."}; !slices.Equal(changes, want) {
		t.Errorf("changed from %q, want %q", changes, want)
	}
}

// TestLongThreadWebhook: a thread's payload has all of its comments, however
// many pages a read of them takes. Not a recording.
func TestLongThreadWebhook(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls/1/reviews", `{"event":"COMMENT","comments":[{"path":"balance.go","line":7,"body":"Why?"}]}`)
	const replies = 101
	for root, node := range h.threads(1) {
		answers := strings.TrimSuffix(strings.Repeat(fmt.Sprintf(`{"reply_to":%d,"body":"Because."},`, root), replies), ",")
		h.f.tell(`{"actor":"bob","type":"review_submitted","payload":{"repo":"acme/ledger","number":1,"state":"commented","comments":[`+answers+`]}}`)
		seq := h.f.twin.Status().Seq
		h.mutate(fmt.Sprintf(`resolveReviewThread(input: {threadId: %q})`, node))
		var p hookPayload
		resolved := ofEvents(owedAfter(t, h.f, seq), eventSet("pull_request_review_thread"))
		if len(resolved) != 1 {
			t.Fatalf("a thread resolved: told %q", names(resolved))
		}
		if err := json.Unmarshal([]byte(resolved[0].Body), &p); err != nil {
			t.Fatal(err)
		}
		if n := len(p.Thread.Comments); n != replies+1 {
			t.Errorf("%d comments, want %d", n, replies+1)
		}
	}
}

// TestConversationWebhookAudience: issue_comment takes Issues, on a pull
// request too, and the review events take Pull requests: an App without can't
// subscribe, by name. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#issue_comment
func TestConversationWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	register := func(slug, permission, events string) reply {
		return h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: map[string]string{"metadata": "read", permission: "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: RAW(events)}))
	}
	for event, permission := range map[string]string{
		"issue_comment": "pull_requests", "pull_request_review": "issues", "pull_request_review_comment": "issues", "pull_request_review_thread": "issues",
	} {
		if r := register("unable", permission, `["`+event+`"]`); r.status < http.StatusBadRequest || !strings.Contains(r.body, event) {
			t.Errorf("%s with %s alone: %d %s", event, permission, r.status, r.body)
		}
	}
	for slug, permission := range map[string]string{"commented": "issues", "reviewed": "pull_requests"} {
		events := `["issue_comment"]`
		if slug == "reviewed" {
			events = `["pull_request_review","pull_request_review_comment"]`
		}
		if r := register(slug, permission, events); r.status >= http.StatusBadRequest {
			t.Fatalf("%s: %s", slug, r.body)
		}
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: map[string]string{"metadata": "read", permission: "read"}}))
	}
	seq := h.f.twin.Status().Seq
	h.rest(world.Bob, http.MethodPost, ledgerAPI+"/issues/1/comments", `{"body":"Heard?"}`)
	h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls/1/reviews", `{"event":"COMMENT","body":"And this?"}`)
	got := names(ofEvents(owedAfter(t, h.f, seq), saidEvents()))
	slices.Sort(got)
	if want := []string{
		"commented issue_comment created owed", "reviewed pull_request_review submitted owed",
		"reviewer issue_comment created owed", "reviewer pull_request_review submitted owed",
	}; !slices.Equal(got, want) {
		t.Errorf("told: %q, want %q", got, want)
	}
}

// TestConversationWebhooksWithheld: what no document settles is owed by name,
// and what GitHub announces to nobody isn't owed at all. Not a recording.
func TestConversationWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	var id string
	rest := func(login, method, path, body string) func() {
		return func() {
			if made := h.rest(login, method, ledgerAPI+strings.ReplaceAll(path, "{id}", id), body); made["id"] != nil {
				id = idOf(made)
			}
		}
	}
	h.f.tell(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10}))
	h.f.tell(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/ledger", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}}}))
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues", `{"title":"An issue"}`) // 2
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"a review started and thrown away", func() {
			rest(world.Bob, http.MethodPost, "/pulls/1/reviews", `{"comments":[{"path":"balance.go","line":7,"body":"Hm."}]}`)()
			rest(world.Bob, http.MethodDelete, "/pulls/1/reviews/{id}", "")()
		}, nil},
		{"approved without a word", rest(world.Bob, http.MethodPost, "/pulls/1/reviews", `{"event":"APPROVE"}`), []string{"bob: pull_request_review submitted"}},
		{"its first body", rest(world.Bob, http.MethodPut, "/pulls/1/reviews/{id}", `{"body":"Now"}`), []string{"pull_request_review edited W21"}},
		{"the same body", rest(world.Bob, http.MethodPut, "/pulls/1/reviews/{id}", `{"body":"Now"}`), []string{"pull_request_review edited W31"}},
		{"a push that makes it stale", func() { h.put(world.Alice, "skip-voided", "more.go") }, []string{"pull_request_review dismissed W5"}},
		{"and one with nothing to dismiss", func() { h.put(world.Alice, "skip-voided", "less.go") }, nil},
		{"approved again", rest(world.Bob, http.MethodPost, "/pulls/1/reviews", `{"event":"APPROVE"}`), []string{"bob: pull_request_review submitted"}},
		{"another merged into it", func() {
			h.branch("stacked", "skip-voided")
			h.put(world.Alice, "stacked", "stacked.go")
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Stacked","head":"stacked","base":"skip-voided"}`) // 3
			h.rest(world.Alice, http.MethodPut, ledgerAPI+"/pulls/3/merge", "")
		}, []string{"pull_request_review dismissed W5"}},
		{"a comment", rest(world.Alice, http.MethodPost, "/issues/2/comments", `{"body":"Read me"}`), []string{"alice: issue_comment created"}},
		{"the same again", rest(world.Alice, http.MethodPatch, "/issues/comments/{id}", `{"body":"Read me"}`), []string{"issue_comment edited W31"}},
		{"pinned", rest(world.Alice, http.MethodPut, "/issues/comments/{id}/pin", ""), []string{"issue_comment pinned not built"}},
		{"unpinned", rest(world.Alice, http.MethodDelete, "/issues/comments/{id}/pin", ""), []string{"issue_comment unpinned not built"}},
		{"a reaction", rest(world.Bob, http.MethodPost, "/issues/2/reactions", `{"content":"+1"}`), nil},
	} {
		got := sayings(t, h.said(step.do, "", 0))
		ok := len(got) == len(step.want)
		for i := 0; ok && i < len(got); i++ {
			name, reason, withheld := strings.Cut(got[i], " withheld: ")
			ok = got[i] == step.want[i] || withheld && strings.HasPrefix(step.want[i], name+" ") && strings.Contains(reason, strings.TrimPrefix(step.want[i], name+" "))
		}
		if !ok {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
}
