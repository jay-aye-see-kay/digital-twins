package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// An App's marker comment on a pull request (card 154,
// docs/app-writers.md#marker-comments), over the public server. Offline and
// believed: no recording has an installation token writing a comment.

const (
	restDefault = "2022-11-28"
	restNext    = "2026-03-10"
	markerTag   = "<!-- gate:marker -->"
	noGrant     = "Resource not accessible by integration"
)

// newMarkerWriters is newAppWriters at a time when both REST versions exist:
// GitHub refuses 2026-03-10 before its date, and so does the twin.
func newMarkerWriters(t *testing.T, opts ...Option) (*fixture, apptest.Issuer) {
	t.Helper()
	return appWritersAt(t, time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), opts...)
}

// marked is a comment as a consumer compares it, with GraphQL's login: a
// bot's without [bot].
type marked struct {
	NodeID, Body, Kind, Login string
	Created, Updated          time.Time
}

// conversation is a pull request's comments, with its own count of them and
// its own updatedAt.
type conversation struct {
	Comments []marked
	Count    int
	Updated  time.Time
}

// answer is a write's outcome over either API: "" when it was accepted, else
// REST's status or GraphQL's error type, and the message.
type answer struct{ refused, message string }

// commentAPI is how a consumer writes comments: one of the two APIs. A comment
// is named by its node ID and database ID, and an issue as repository and
// number.
type commentAPI interface {
	create(t *testing.T, f *fixture, token, repo string, number int, body string) (marked, answer)
	update(t *testing.T, f *fixture, token, repo string, c commentID, body string) (marked, answer)
	remove(t *testing.T, f *fixture, token, repo string, c commentID) answer
	// refusal is how the API words a refusal of the kind.
	refusal(kind string) answer
}

type commentID struct {
	node string
	id   int64
}

func commentAPIs() map[string]commentAPI {
	return map[string]commentAPI{"REST " + restDefault: restComments(restDefault), "REST " + restNext: restComments(restNext), "GraphQL": graphComments{}}
}

// The kinds of refusal (docs/app-writers.md#refusals).
const (
	kindNoGrant     = "no-grant"
	kindHidden      = "not found"
	kindUnsupported = "unsupported"
	kindNoPerson    = "a person without the role"
)

// restComments is the REST API at a version.
type restComments string

func (v restComments) send(t *testing.T, f *fixture, token, method, path, body string) reply {
	t.Helper()
	return lifecycleClient{t: t, srv: f.srv, token: token}.do(method, path, body, "X-GitHub-Api-Version", string(v))
}

func (restComments) refusal(kind string) answer {
	return map[string]answer{
		kindNoGrant: {"403", noGrant}, kindHidden: {"404", "Not Found"},
		kindUnsupported: {"501", "not implemented: "}, kindNoPerson: {"403", "Must have admin rights to Repository."},
	}[kind]
}

func restAnswer(t *testing.T, r reply, want int) answer {
	t.Helper()
	if r.status == want {
		return answer{}
	}
	var e struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(r.body), &e); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
	return answer{strconv.Itoa(r.status), e.Message}
}

type restComment struct {
	URL     string
	NodeID  string `json:"node_id"`
	Body    string
	User    struct{ Login, Type string }
	Created time.Time `json:"created_at"`
	Updated time.Time `json:"updated_at"`
	Via     *struct{ Slug string }
}

// marked is the comment, once its App is checked against its author: a bot's
// comment names its App, and a person's none.
func (c restComment) marked(t *testing.T) marked {
	t.Helper()
	login, bot := strings.CutSuffix(c.User.Login, "[bot]")
	if bot != (c.Via != nil) || (bot && c.Via.Slug != login) {
		t.Errorf("%s's comment is performed via %+v", c.User.Login, c.Via)
	}
	return marked{c.NodeID, c.Body, c.User.Type, login, c.Created, c.Updated}
}

// decodeComment reads a REST comment, or a list of them, into out.
func decodeComment(t *testing.T, body string, out any) {
	t.Helper()
	if err := json.Unmarshal([]byte(strings.ReplaceAll(body, `"performed_via_github_app"`, `"via"`)), out); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
}

func (v restComments) create(t *testing.T, f *fixture, token, repo string, number int, body string) (marked, answer) {
	t.Helper()
	r := v.send(t, f, token, http.MethodPost, fmt.Sprintf("/repos/%s/issues/%d/comments", repo, number), fmt.Sprintf(`{"body":%q}`, body))
	if a := restAnswer(t, r, http.StatusCreated); a.refused != "" {
		return marked{}, a
	}
	var c restComment
	decodeComment(t, r.body, &c)
	// Location is the comment itself.
	at := r.header.Get("Location")
	path, here := strings.CutPrefix(at, f.srv.URL)
	if at != c.URL || !here {
		t.Fatalf("Location %q, the comment is %q", at, c.URL)
	}
	if got := v.send(t, f, token, http.MethodGet, path, ""); got.status != http.StatusOK || got.body != r.body {
		t.Errorf("GET Location: %d %s\nwas created as %s", got.status, got.body, r.body)
	}
	return c.marked(t), answer{}
}

func (v restComments) update(t *testing.T, f *fixture, token, repo string, c commentID, body string) (marked, answer) {
	t.Helper()
	r := v.send(t, f, token, http.MethodPatch, fmt.Sprintf("/repos/%s/issues/comments/%d", repo, c.id), fmt.Sprintf(`{"body":%q}`, body))
	if a := restAnswer(t, r, http.StatusOK); a.refused != "" {
		return marked{}, a
	}
	var out restComment
	decodeComment(t, r.body, &out)
	return out.marked(t), answer{}
}

func (v restComments) remove(t *testing.T, f *fixture, token, repo string, c commentID) answer {
	t.Helper()
	return restAnswer(t, v.send(t, f, token, http.MethodDelete, fmt.Sprintf("/repos/%s/issues/comments/%d", repo, c.id), ""), http.StatusNoContent)
}

func (v restComments) read(t *testing.T, f *fixture, token string) conversation {
	t.Helper()
	var list []restComment
	r := v.send(t, f, token, http.MethodGet, shopConversation, "")
	if r.status != http.StatusOK {
		t.Fatalf("the conversation: %d %s", r.status, r.body)
	}
	decodeComment(t, r.body, &list)
	var pull struct {
		Comments int
		Updated  time.Time `json:"updated_at"`
	}
	readerDecode(t, v.send(t, f, token, http.MethodGet, shopPull, ""), http.StatusOK, &pull)
	out := conversation{Count: pull.Comments, Updated: pull.Updated}
	for _, c := range list {
		out.Comments = append(out.Comments, c.marked(t))
	}
	return out
}

// graphComments is the GraphQL API.
type graphComments struct{}

const graphComment = `{ id body createdAt updatedAt author { __typename login } }`

type graphCommentNode struct {
	ID, Body             string
	CreatedAt, UpdatedAt time.Time
	Author               struct {
		Kind  string `json:"__typename"`
		Login string
	}
}

func (c graphCommentNode) marked() marked {
	return marked{c.ID, c.Body, c.Author.Kind, c.Author.Login, c.CreatedAt, c.UpdatedAt}
}

func (graphComments) refusal(kind string) answer {
	return map[string]answer{
		kindNoGrant: {"FORBIDDEN", noGrant}, kindHidden: {"NOT_FOUND", "Could not resolve to a node with the global id of "},
		kindUnsupported: {"NOT_IMPLEMENTED", "not implemented: "}, kindNoPerson: {"FORBIDDEN", ""},
	}[kind]
}

// send runs a mutation and decodes its payload into out.
func (graphComments) send(t *testing.T, f *fixture, token, field, input, selection string, out any) answer {
	t.Helper()
	r := f.query(token, fmt.Sprintf(`mutation { %s(input: {%s}) { %s } }`, field, input, selection))
	var res struct {
		Data   map[string]json.RawMessage
		Errors []struct{ Type, Message string }
	}
	readerDecode(t, r, http.StatusOK, &res)
	if len(res.Errors) > 0 {
		if got := string(res.Data[field]); len(res.Errors) != 1 || got != "null" {
			t.Errorf("%s: want one error beside a null payload: %s", field, r.body)
		}
		return answer{res.Errors[0].Type, res.Errors[0].Message}
	}
	if err := json.Unmarshal(res.Data[field], out); err != nil {
		t.Fatalf("%s: %v: %s", field, err, r.body)
	}
	return answer{}
}

func (g graphComments) create(t *testing.T, f *fixture, token, repo string, number int, body string) (marked, answer) {
	t.Helper()
	var out struct {
		CommentEdge struct{ Node graphCommentNode }
	}
	a := g.send(t, f, token, "addComment", fmt.Sprintf(`subjectId: %q, body: %q`, issueNode(t, f, repo, number), body),
		`commentEdge { node `+graphComment+` }`, &out)
	return out.CommentEdge.Node.marked(), a
}

func (g graphComments) update(t *testing.T, f *fixture, token, _ string, c commentID, body string) (marked, answer) {
	t.Helper()
	var out struct{ IssueComment graphCommentNode }
	a := g.send(t, f, token, "updateIssueComment", fmt.Sprintf(`id: %q, body: %q`, c.node, body), `issueComment `+graphComment, &out)
	return out.IssueComment.marked(), a
}

func (g graphComments) remove(t *testing.T, f *fixture, token, _ string, c commentID) answer {
	t.Helper()
	var out struct{ ClientMutationID string }
	a := g.send(t, f, token, "deleteIssueComment", fmt.Sprintf(`id: %q, clientMutationId: "gone"`, c.node), `clientMutationId`, &out)
	if a.refused == "" && out.ClientMutationID != "gone" {
		t.Errorf("deleteIssueComment's payload: %+v", out)
	}
	return a
}

func (graphComments) read(t *testing.T, f *fixture, token string) conversation {
	t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				UpdatedAt time.Time
				Comments  struct {
					TotalCount int
					Nodes      []graphCommentNode
				}
			}
		}
	}
	syncQueryAs(t, f, token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { updatedAt comments(first: 50) { totalCount nodes `+graphComment+` } } } }`, nil, &data)
	pr := data.Repository.PullRequest
	out := conversation{Count: pr.Comments.TotalCount, Updated: pr.UpdatedAt}
	for _, c := range pr.Comments.Nodes {
		out.Comments = append(out.Comments, c.marked())
	}
	return out
}

// issueNode is an issue's or a pull request's node ID, read by its
// organisation's owner: whether the writer can see it is the write's to say.
func issueNode(t *testing.T, f *fixture, repo string, number int) string {
	t.Helper()
	owner, name, _ := strings.Cut(repo, "/")
	reader := world.Owner
	if owner == world.OtherOrg {
		reader = world.Frank
	}
	var data struct {
		Repository struct{ IssueOrPullRequest struct{ ID string } }
	}
	syncQueryAs(t, f, world.Token(reader), fmt.Sprintf(`{ repository(owner: %q, name: %q) { issueOrPullRequest(number: %d) { ... on Issue { id } ... on PullRequest { id } } } }`, owner, name, number), nil, &data)
	return data.Repository.IssueOrPullRequest.ID
}

// commentsOf are an issue's comments' IDs by body, read by its owner.
func commentsOf(t *testing.T, f *fixture, repo string, number int) map[string]commentID {
	t.Helper()
	var list []struct {
		ID     int64
		NodeID string `json:"node_id"`
		Body   string
	}
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("/repos/%s/issues/%d/comments", repo, number), world.Token(world.Owner), ""), http.StatusOK, &list)
	out := map[string]commentID{}
	for _, c := range list {
		out[c.Body] = commentID{c.NodeID, c.ID}
	}
	return out
}

// readEverywhere is acme/shop#1's conversation, which both REST versions and
// GraphQL must read alike.
func readEverywhere(t *testing.T, f *fixture, token string) conversation {
	t.Helper()
	graph := graphComments{}.read(t, f, token)
	for _, version := range []string{restDefault, restNext} {
		if rest := restComments(version).read(t, f, token); !reflect.DeepEqual(rest, graph) {
			t.Errorf("REST %s reads %+v\nGraphQL reads %+v", version, rest, graph)
		}
	}
	return graph
}

// findMarker is a consumer's: GitHub has no way to ask for one comment by its
// author and body.
func findMarker(c conversation) (marked, bool) {
	i := slices.IndexFunc(c.Comments, func(m marked) bool {
		return m.Kind == "Bot" && m.Login == world.Gate && strings.HasPrefix(m.Body, markerTag)
	})
	if i < 0 {
		return marked{}, false
	}
	return c.Comments[i], true
}

// lastEvent is the event a write just appended, which must be by the bot.
func lastEvent(t *testing.T, f *fixture, write func()) eventlog.Event {
	t.Helper()
	evs := twintest.Appended(t, f.twin, write)
	if len(evs) != 1 || evs[0].Actor != "gate[bot]" {
		t.Fatalf("appended %+v, want one event by gate[bot]", evs)
	}
	return evs[0]
}

// markerApp is a consumer: an App that keeps one marker comment, writing over
// one API with a new token for each run.
type markerApp struct {
	t      *testing.T
	f      *fixture
	apps   apptest.Issuer
	api    commentAPI
	tokens []string
}

func (m *markerApp) token() string {
	m.t.Helper()
	m.tokens = append(m.tokens, m.apps.Token(world.Gate, world.Org, apptest.Ask{}).Token)
	return m.tokens[len(m.tokens)-1]
}

// run is one run of the App: it reads the conversation, then edits the marker
// it finds there or posts one. want is every comment there should then be,
// given the marker.
func (m *markerApp) run(body string, want func(marker marked) []marked) marked {
	t, f := m.t, m.f
	t.Helper()
	token := m.token()
	was := readEverywhere(t, f, token)
	old, found := findMarker(was)
	var wrote marked
	var a answer
	ev := lastEvent(t, f, func() {
		if found {
			wrote, a = m.api.update(t, f, token, world.RepoShop, commentsOf(t, f, world.RepoShop, 1)[old.Body], body)
		} else {
			wrote, a = m.api.create(t, f, token, world.RepoShop, 1, body)
		}
	})
	if a.refused != "" {
		t.Fatalf("the marker was refused: %+v", a)
	}
	created := ev.At
	if found {
		created = old.Created
		if wrote.NodeID != old.NodeID || !ev.At.After(old.Updated) {
			t.Errorf("edited %+v at %s into %+v", old, ev.At, wrote)
		}
	}
	if w := (marked{wrote.NodeID, body, "Bot", world.Gate, created, ev.At}); wrote != w || wrote.NodeID == "" {
		t.Errorf("the write answered %+v, want %+v", wrote, w)
	}
	if !ev.At.After(was.Updated) {
		t.Errorf("written at %s, when the pull request was updated at %s", ev.At, was.Updated)
	}
	wantConversation(t, f, token, want(wrote), ev.At)
	return wrote
}

// remove deletes the marker, which is then gone from both APIs by ID too.
func (m *markerApp) remove(marker marked, left ...marked) {
	t, f := m.t, m.f
	t.Helper()
	token, id := m.token(), commentsOf(t, f, world.RepoShop, 1)[marker.Body]
	ev := lastEvent(t, f, func() {
		if a := m.api.remove(t, f, token, world.RepoShop, id); a.refused != "" {
			t.Fatalf("the delete was refused: %+v", a)
		}
	})
	wantConversation(t, f, token, left, ev.At)
	if r := f.do(http.MethodGet, fmt.Sprintf("/repos/acme/shop/issues/comments/%d", id.id), token, ""); r.status != http.StatusNotFound {
		t.Errorf("the deleted comment: %d %s", r.status, r.body)
	}
	if r := f.query(token, fmt.Sprintf(`{ node(id: %q) { id } }`, id.node)); !strings.Contains(r.body, `"NOT_FOUND"`) {
		t.Errorf("the deleted comment's node: %s", r.body)
	}
}

// wantConversation asserts acme/shop#1 has exactly the comments, in order, and
// was updated at the time.
func wantConversation(t *testing.T, f *fixture, token string, comments []marked, updated time.Time) {
	t.Helper()
	want := conversation{Comments: comments, Count: len(comments), Updated: updated}
	if got := readEverywhere(t, f, token); !reflect.DeepEqual(got, want) {
		t.Errorf("the conversation is %+v\nwant %+v", got, want)
	}
}

// TestAppMarkerLifecycle: each run of an App, with a token of its own, finds
// its marker comment by author and body or posts it, and edits it in place;
// then it removes it. What it writes over one API both read back, and a
// person's comments stay as they were. The log replays when every token that
// wrote is revoked.
func TestAppMarkerLifecycle(t *testing.T) {
	t.Parallel()
	for name, api := range commentAPIs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			app := &markerApp{t: t, f: f, apps: apps, api: api}
			before := readEverywhere(t, f, app.token())
			if _, found := findMarker(before); found || len(before.Comments) != 1 || before.Comments[0].Login != world.Dave {
				t.Fatalf("the story's conversation: %+v", before)
			}
			human := before.Comments[0]
			afterHuman := func(m marked) []marked { return []marked{human, m} }
			first := app.run(markerTag+" running", afterHuman)
			app.run(markerTag+" one problem", afterHuman)
			// A person answers: the marker keeps its place, by ID.
			if r := f.do(http.MethodPost, shopConversation, world.Token(world.Bob), `{"body":"On it."}`); r.status != http.StatusCreated {
				t.Fatalf("bob's comment: %d %s", r.status, r.body)
			}
			replies := readEverywhere(t, f, app.token()).Comments
			bob := replies[len(replies)-1]
			last := app.run(markerTag+" passed", func(m marked) []marked { return []marked{human, m, bob} })
			if last.NodeID != first.NodeID {
				t.Errorf("the marker was %s and is %s", first.NodeID, last.NodeID)
			}
			app.remove(last, human, bob)
			if again := app.run(markerTag+" again", func(m marked) []marked { return []marked{human, bob, m} }); again.NodeID == last.NodeID {
				t.Errorf("a new marker has the deleted one's ID %s", again.NodeID)
			}
			checkMarkerReplay(t, f, app.tokens)
		})
	}
}

// checkMarkerReplay revokes the tokens that wrote, and replays the log.
func checkMarkerReplay(t *testing.T, f *fixture, tokens []string) {
	t.Helper()
	for _, tok := range tokens {
		if r := f.do(http.MethodDelete, "/installation/token", tok, ""); r.status != http.StatusNoContent {
			t.Fatalf("revoke: %d %s", r.status, r.body)
		}
	}
	for line := range strings.Lines(f.do(http.MethodGet, "/_twin/events", "", "").body) {
		if strings.Contains(line, `"type":"issue_comment_`) && strings.Contains(line, "ghs_") {
			t.Errorf("a comment's event holds a token: %s", line)
		}
	}
	owner := world.Token(world.Owner)
	was := readEverywhere(t, f, owner)
	again := checkReplay(t, f, owner, []string{shopConversation, shopPull, "/repos/acme/shop/issues/1/timeline"})
	if got := readEverywhere(t, again, owner); !reflect.DeepEqual(got, was) {
		t.Errorf("the replay reads %+v\nwant %+v", got, was)
	}
}

// tell appends events by the control plane.
func tell(t *testing.T, f *fixture, jsonl string) {
	t.Helper()
	if r := f.do(http.MethodPost, "/_twin/events", "", jsonl); r.status != http.StatusOK && r.status != http.StatusCreated {
		t.Fatalf("append: %d %s", r.status, r.body)
	}
}

// filerApp is an App that comments with issues:write alone, on acme/shop.
const filerApp = `{"actor":"owen","type":"app_registered","payload":{"slug":"filer","name":"Filer","owner":"acme","url":"https://acme.test/filer","permissions":{"issues":"write","metadata":"read"}}}
{"actor":"owen","type":"app_installed","payload":{"app":"filer","org":"acme","repository_selection":"selected","repositories":["shop"],"permissions":{"issues":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"filer-token","login":"filer[bot]"}}`

// posted tells a comment by the actor, and is its ID.
func posted(t *testing.T, f *fixture, actor, repo string, number int, body string) commentID {
	t.Helper()
	tell(t, f, fmt.Sprintf(`{"actor":%q,"type":"issue_comment_posted","payload":{"repo":%q,"number":%d,"body":%q}}`, actor, repo, number, body))
	return commentsOf(t, f, repo, number)[body]
}

// wantRefusal asserts a write was refused, of the kind and with words in its
// message, and appended nothing.
func wantRefusal(t *testing.T, f *fixture, api commentAPI, kind, words string, write func() answer) {
	t.Helper()
	var got answer
	twintest.WantNothingAppended(t, f.twin, func() { got = write() })
	want := api.refusal(kind)
	if got.refused != want.refused || !strings.HasPrefix(got.message, want.message) || !strings.Contains(got.message, words) {
		t.Errorf("answered %+v, want %+v with %q", got, want, words)
	}
}

// TestAppMarkerOwnership: any token of the App that posted a comment may edit
// and delete it, whichever permission lets it comment. Another App, one that
// can push included, may not, nor may the App change a person's: whether
// GitHub lets an App moderate is unknown, so that is refused by name.
func TestAppMarkerOwnership(t *testing.T) {
	t.Parallel()
	for name, api := range commentAPIs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			tell(t, f, filerApp)
			narrow := apptest.Ask{Repositories: []string{"shop"}, Permissions: map[string]string{"pull_requests": "write"}}
			for _, c := range []struct{ name, app, token string }{
				{"a fresh token", world.Gate, apps.Token(world.Gate, world.Org, apptest.Ask{}).Token},
				{"a narrowed token", world.Gate, apps.Token(world.Gate, world.Org, narrow).Token},
				{"issues:write alone", "filer", "filer-token"},
			} {
				first := c.token
				if c.app == world.Gate {
					first = apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
				}
				m, a := api.create(t, f, first, world.RepoShop, 1, "by "+c.name)
				if a.refused != "" || m.Login != c.app {
					t.Fatalf("%s: posted %+v, %+v", c.name, m, a)
				}
				id := commentsOf(t, f, world.RepoShop, 1)[m.Body]
				if edited, a := api.update(t, f, c.token, world.RepoShop, id, "edited"); a.refused != "" || edited.NodeID != m.NodeID || edited.Login != c.app {
					t.Errorf("%s edits it: %+v, %+v", c.name, edited, a)
				}
				if a := api.remove(t, f, c.token, world.RepoShop, id); a.refused != "" {
					t.Errorf("%s deletes it: %+v", c.name, a)
				}
			}

			marker := posted(t, f, "gate[bot]", world.RepoShop, 1, "gate's")
			daves := commentsOf(t, f, world.RepoShop, 1)["Billing will want to know about this."]
			gate := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
			critic, mender := apps.Token(world.Critic, world.Org, apptest.Ask{}).Token, apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
			for _, c := range []struct {
				name, token string
				on          commentID
			}{
				{"another App", critic, marker},
				{"another App that can push", mender, marker},
				{"another App, with issues", "filer-token", marker},
				{"a person's", gate, daves},
				{"a person's, by an App that can push", mender, daves},
			} {
				t.Run(c.name, func(t *testing.T) {
					refusedEdits(t, f, api, c.token, world.RepoShop, c.on, kindUnsupported, "another actor's comment")
				})
			}
		})
	}
}

// refusedEdits asserts a token may neither edit nor delete a comment.
func refusedEdits(t *testing.T, f *fixture, api commentAPI, token, repo string, on commentID, kind, words string) {
	t.Helper()
	wantRefusal(t, f, api, kind, words, func() answer { _, a := api.update(t, f, token, repo, on, "y"); return a })
	wantRefusal(t, f, api, kind, words, func() answer { return api.remove(t, f, token, repo, on) })
}

// TestAppMarkerRefusals: what an App may not do to a conversation appends
// nothing, whether it posts, edits or deletes, its own comment included.
func TestAppMarkerRefusals(t *testing.T) {
	t.Parallel()
	for name, api := range commentAPIs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			tell(t, f, filerApp)
			ask := func(slug string, ask apptest.Ask) string { return apps.Token(slug, world.Org, ask).Token }
			gate := ask(world.Gate, apptest.Ask{})
			shop := posted(t, f, "gate[bot]", world.RepoShop, 1, "on shop")
			for _, c := range []struct {
				name, token, repo string
				number            int
				on                commentID
				kind, words       string
			}{
				{"an App that reads", ask(world.Watcher, apptest.Ask{}), world.RepoShop, 1, shop, kindNoGrant, ""},
				{"narrowed to read", ask(world.Gate, apptest.Ask{Permissions: map[string]string{"pull_requests": "read"}}), world.RepoShop, 1, shop, kindNoGrant, ""},
				{"narrowed to checks", ask(world.Gate, apptest.Ask{Permissions: map[string]string{"checks": "write"}}), world.RepoShop, 1, shop, kindNoGrant, ""},
				{"public, narrowed away", ask(world.Gate, apptest.Ask{Repositories: []string{"shop"}}), world.RepoAPI, 1, posted(t, f, "gate[bot]", world.RepoAPI, 1, "on api"), kindNoGrant, ""},
				{"public, not selected", gate, world.RepoSite, 1, posted(t, f, world.Alice, world.RepoSite, 1, "on site"), kindNoGrant, ""},
				{"private, narrowed away", ask(world.Gate, apptest.Ask{Repositories: []string{"api"}}), world.RepoShop, 1, shop, kindHidden, ""},
				{"private, not selected", gate, world.RepoVault, 1, posted(t, f, world.Owner, world.RepoVault, 1, "on vault"), kindHidden, ""},
				{"a plain issue, with pull_requests", gate, world.RepoShop, 2, posted(t, f, "filer[bot]", world.RepoShop, 2, "on an issue"), kindNoGrant, ""},
				{"a plain issue, with issues", "filer-token", world.RepoShop, 2, commentsOf(t, f, world.RepoShop, 2)["on an issue"], kindUnsupported, "plain issue"},
			} {
				t.Run(c.name, func(t *testing.T) {
					wantRefusal(t, f, api, c.kind, c.words, func() answer { _, a := api.create(t, f, c.token, c.repo, c.number, "x"); return a })
					refusedEdits(t, f, api, c.token, c.repo, c.on, c.kind, c.words)
				})
			}
			t.Run("a blank body", func(t *testing.T) { refusedBlank(t, f, api, gate, shop) })
			t.Run("deleted already", func(t *testing.T) {
				gone := posted(t, f, "gate[bot]", world.RepoShop, 1, "to go")
				if a := api.remove(t, f, gate, world.RepoShop, gone); a.refused != "" {
					t.Fatalf("the delete: %+v", a)
				}
				refusedEdits(t, f, api, gate, world.RepoShop, gone, kindHidden, "")
			})
			t.Run("locked", func(t *testing.T) {
				tell(t, f, `{"actor":"owen","type":"issue_locked","payload":{"repo":"acme/shop","number":1}}`)
				wantRefusal(t, f, api, kindUnsupported, "locked conversation", func() answer { _, a := api.create(t, f, gate, world.RepoShop, 1, "x"); return a })
				refusedEdits(t, f, api, gate, world.RepoShop, shop, kindUnsupported, "locked conversation")
			})
		})
	}
}

// refusedBlank: a blank body is refused as a person's is (recorded for people,
// but for GraphQL's edit, which the twin refuses by name).
func refusedBlank(t *testing.T, f *fixture, api commentAPI, token string, own commentID) {
	t.Helper()
	create, update := answer{"422", "Validation Failed"}, answer{"422", "Validation Failed"}
	if _, graph := api.(graphComments); graph {
		create, update = answer{"UNPROCESSABLE", "Body cannot be blank"}, answer{"NOT_IMPLEMENTED", "not implemented: Mutation.updateIssueComment with a blank body"}
	}
	for _, by := range []struct {
		token string
		on    commentID
	}{{token, own}, {world.Token(world.Bob), posted(t, f, world.Bob, world.RepoShop, 1, "bob's")}} {
		twintest.WantNothingAppended(t, f.twin, func() {
			if _, a := api.create(t, f, by.token, world.RepoShop, 1, ""); a != create {
				t.Errorf("posting it: %+v, want %+v", a, create)
			}
			if _, a := api.update(t, f, by.token, world.RepoShop, by.on, ""); a != update {
				t.Errorf("editing it: %+v, want %+v", a, update)
			}
		})
	}
}

// TestAppMarkerModeration: people moderate a bot's comment by the rules for
// anyone's: an admin edits it, write deletes it, and read does neither. It
// stays the bot's, and the bot's to edit, when an admin has edited it.
func TestAppMarkerModeration(t *testing.T) {
	t.Parallel()
	for name, api := range commentAPIs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			marker := posted(t, f, "gate[bot]", world.RepoShop, 1, "gate's")
			owner, bob := world.Token(world.Owner), world.Token(world.Bob)
			for _, login := range []string{world.Dana, world.Dave} {
				refusedEdits(t, f, api, world.Token(login), world.RepoShop, marker, kindNoPerson, "")
			}
			wantRefusal(t, f, api, kindNoPerson, "", func() answer { _, a := api.update(t, f, bob, world.RepoShop, marker, "y"); return a })

			for _, by := range []struct{ name, token string }{{"an admin", owner}, {"the App, after", apps.Token(world.Gate, world.Org, apptest.Ask{}).Token}} {
				if m, a := api.update(t, f, by.token, world.RepoShop, marker, "edited by "+by.name); a.refused != "" || m.Login != world.Gate || m.Body != "edited by "+by.name {
					t.Errorf("%s: %+v, %+v", by.name, m, a)
				}
			}
			if a := api.remove(t, f, bob, world.RepoShop, marker); a.refused != "" {
				t.Errorf("write deletes it: %+v", a)
			}
			if now := readEverywhere(t, f, owner); now.Count != 1 || now.Comments[0].Login != world.Dave {
				t.Errorf("left: %+v", now)
			}
		})
	}
}

// TestAppMarkerSubject: addComment's payload has the pull request as it reads
// with the comment. An App with issues:write alone may post, but may not read
// the pull request: its comment is made, and subject is FORBIDDEN beside it.
func TestAppMarkerSubject(t *testing.T) {
	t.Parallel()
	f, apps := newMarkerWriters(t)
	tell(t, f, filerApp)
	query := fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "x"}) { commentEdge { node { body } } subject { ... on PullRequest { number comments { totalCount } } } } }`,
		issueNode(t, f, world.RepoShop, 1))
	for _, c := range []struct{ token, subject, errors string }{
		{apps.Token(world.Gate, world.Org, apptest.Ask{}).Token, `{"number":1,"comments":{"totalCount":2}}`, ""},
		{"filer-token", "null", `"type":"FORBIDDEN","path":["addComment","subject"]`},
	} {
		var r reply
		evs := twintest.Appended(t, f.twin, func() { r = f.query(c.token, query) })
		if want := `{"addComment":{"commentEdge":{"node":{"body":"x"}},"subject":` + c.subject + `}}`; len(evs) != 1 || !strings.Contains(r.body, want) ||
			!strings.Contains(r.body, c.errors) || strings.Contains(r.body, `"errors"`) != (c.errors != "") {
			t.Errorf("appended %d events and answered %s\nwant %s with error %q", len(evs), r.body, want, c.errors)
		}
	}
}
