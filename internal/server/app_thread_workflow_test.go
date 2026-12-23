package server

import (
	"cmp"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// An App's inline comments and threads (card 157,
// docs/app-writers.md#inline-comments-and-threads), over the public server.
// Offline and believed: no recording has an installation token writing one.

// inlineAt is a place in a diff and what is said there: price.go, on the
// RIGHT, "x", unless it says.
type inlineAt struct {
	Path, Body, Side string
	Start, Line      int
}

func (a inlineAt) filled() inlineAt {
	a.Path, a.Body, a.Side = cmp.Or(a.Path, "price.go"), cmp.Or(a.Body, "x"), cmp.Or(a.Side, "RIGHT")
	return a
}

// rest and graph are it as the fields of a REST body and a GraphQL input.
func (a inlineAt) rest() string {
	a = a.filled()
	out := fmt.Sprintf(`"path":%q,"body":%q,"side":%q,"line":%d`, a.Path, a.Body, a.Side, a.Line)
	if a.Start != 0 {
		out += fmt.Sprintf(`,"start_line":%d,"start_side":%q`, a.Start, a.Side)
	}
	return out
}

func (a inlineAt) graph() string {
	a = a.filled()
	out := fmt.Sprintf(`path: %q, body: %q, side: %s, line: %d`, a.Path, a.Body, a.Side, a.Line)
	if a.Start != 0 {
		out += fmt.Sprintf(`, startLine: %d, startSide: %s`, a.Start, a.Side)
	}
	return out
}

// inlineOn is a review comment, or with no ID the pull request to put one on.
type inlineOn struct {
	repo   string
	number int
	commentID
	// reply says the comment is itself a reply.
	reply bool
}

func onShop(id commentID) inlineOn { return inlineOn{repo: world.RepoShop, number: 1, commentID: id} }

// threadAPI is how a consumer writes inline comments: one of the two APIs.
type threadAPI interface {
	reviewAPI
	// alone is a comment published at once, on its own.
	alone(t *testing.T, f *fixture, token string, on inlineOn, at inlineAt) (commentID, answer)
	answerTo(t *testing.T, f *fixture, token string, on inlineOn, body string) (commentID, answer)
	rewrite(t *testing.T, f *fixture, token string, on inlineOn, body string) (commentID, answer)
	erase(t *testing.T, f *fixture, token string, on inlineOn) answer
}

func threadAPIs() map[string]threadAPI {
	return map[string]threadAPI{
		"REST " + restDefault: restThreads{restReviews{restDefault}}, "REST " + restNext: restThreads{restReviews{restNext}}, "GraphQL": graphThreads{},
	}
}

func eachThreadAPI(t *testing.T, test func(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI)) {
	t.Helper()
	for name, api := range threadAPIs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			test(t, f, apps, api)
		})
	}
}

type restThreads struct{ restReviews }

// wrote sends a write of a comment and is its IDs. A new one's Location is the
// comment, as it was answered.
func (v restThreads) wrote(t *testing.T, f *fixture, token, method, path, body string, want int) (commentID, answer) {
	t.Helper()
	r := v.send(t, f, token, method, path, body)
	if a := restAnswer(t, r, want); a.refused != "" {
		return commentID{}, a
	}
	var out struct {
		ID     int64
		NodeID string `json:"node_id"`
	}
	readerDecode(t, r, want, &out)
	if want == http.StatusCreated {
		at, here := strings.CutPrefix(r.header.Get("Location"), f.srv.URL)
		if got := v.send(t, f, token, http.MethodGet, at, ""); !here || got.status != http.StatusOK || got.body != r.body {
			t.Errorf("GET Location %s: %d %s\nwas created as %s", at, got.status, got.body, r.body)
		}
	}
	return commentID{out.NodeID, out.ID}, answer{}
}

func (v restThreads) alone(t *testing.T, f *fixture, token string, on inlineOn, at inlineAt) (commentID, answer) {
	t.Helper()
	return v.wrote(t, f, token, http.MethodPost, fmt.Sprintf("/repos/%s/pulls/%d/comments", on.repo, on.number),
		fmt.Sprintf(`{"commit_id":%q,%s}`, pullHead(t, f, on.repo, on.number), at.rest()), http.StatusCreated)
}

// answerTo replies by the replies endpoint, or in the later version by the
// other way to: in_reply_to.
func (v restThreads) answerTo(t *testing.T, f *fixture, token string, on inlineOn, body string) (commentID, answer) {
	t.Helper()
	path := fmt.Sprintf("/repos/%s/pulls/%d/comments", on.repo, on.number)
	if v.restComments == restDefault {
		return v.wrote(t, f, token, http.MethodPost, fmt.Sprintf("%s/%d/replies", path, on.id), fmt.Sprintf(`{"body":%q}`, body), http.StatusCreated)
	}
	return v.wrote(t, f, token, http.MethodPost, path,
		fmt.Sprintf(`{"body":%q,"in_reply_to":%d,"path":"price.go","commit_id":%q}`, body, on.id, pullHead(t, f, on.repo, on.number)), http.StatusCreated)
}

func (v restThreads) rewrite(t *testing.T, f *fixture, token string, on inlineOn, body string) (commentID, answer) {
	t.Helper()
	return v.wrote(t, f, token, http.MethodPatch, fmt.Sprintf("/repos/%s/pulls/comments/%d", on.repo, on.id), fmt.Sprintf(`{"body":%q}`, body), http.StatusOK)
}

func (v restThreads) erase(t *testing.T, f *fixture, token string, on inlineOn) answer {
	t.Helper()
	return restAnswer(t, v.send(t, f, token, http.MethodDelete, fmt.Sprintf("/repos/%s/pulls/comments/%d", on.repo, on.id), ""), http.StatusNoContent)
}

type graphThreads struct{ graphReviews }

type graphIDs struct {
	ID         string
	DatabaseID int64
}

// alone is a COMMENT review of one thread: no mutation publishes a comment on
// its own.
func (g graphThreads) alone(t *testing.T, f *fixture, token string, on inlineOn, at inlineAt) (commentID, answer) {
	t.Helper()
	var out struct {
		PullRequestReview struct{ Comments struct{ Nodes []graphIDs } }
	}
	a := g.send(t, f, token, "addPullRequestReview", fmt.Sprintf(`pullRequestId: %q, event: COMMENT, threads: [{%s}]`, issueNode(t, f, on.repo, on.number), at.graph()),
		`pullRequestReview { comments(first: 5) { nodes { id databaseId } } }`, &out)
	if a.refused != "" {
		return commentID{}, a
	}
	nodes := out.PullRequestReview.Comments.Nodes
	if len(nodes) != 1 {
		t.Fatalf("the review's comments: %+v", nodes)
	}
	return commentID{nodes[0].ID, nodes[0].DatabaseID}, answer{}
}

// answerTo replies in the comment's thread, or to a reply by the deprecated
// mutation, the only one that can name it.
func (g graphThreads) answerTo(t *testing.T, f *fixture, token string, on inlineOn, body string) (commentID, answer) {
	t.Helper()
	field, input := "addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewThreadId: %q, body: %q`, threadNode(t, on.commentID), body)
	if on.reply {
		field, input = "addPullRequestReviewComment", fmt.Sprintf(`inReplyTo: %q, body: %q`, on.node, body)
	}
	return g.comment(t, f, token, field, input)
}

func (g graphThreads) rewrite(t *testing.T, f *fixture, token string, on inlineOn, body string) (commentID, answer) {
	t.Helper()
	var out struct{ PullRequestReviewComment graphIDs }
	a := g.send(t, f, token, "updatePullRequestReviewComment", fmt.Sprintf(`pullRequestReviewCommentId: %q, body: %q`, on.node, body), `pullRequestReviewComment { id databaseId }`, &out)
	return commentID{out.PullRequestReviewComment.ID, out.PullRequestReviewComment.DatabaseID}, a
}

func (g graphThreads) erase(t *testing.T, f *fixture, token string, on inlineOn) answer {
	t.Helper()
	var out struct{ PullRequestReviewComment graphIDs }
	return g.send(t, f, token, "deletePullRequestReviewComment", fmt.Sprintf(`id: %q`, on.node), `pullRequestReviewComment { id databaseId }`, &out)
}

// thread is addPullRequestReviewThread, and comment a mutation whose payload is
// the comment it made.
func (g graphThreads) thread(t *testing.T, f *fixture, token, input string) (threadRead, answer) {
	t.Helper()
	var out struct{ Thread graphThread }
	a := g.send(t, f, token, "addPullRequestReviewThread", input, `thread `+graphThreadFields, &out)
	return out.Thread.read(), a
}

func (g graphThreads) comment(t *testing.T, f *fixture, token, field, input string) (commentID, answer) {
	t.Helper()
	var out struct{ Comment graphIDs }
	a := g.send(t, f, token, field, input, `comment { id databaseId }`, &out)
	return commentID{out.Comment.ID, out.Comment.DatabaseID}, a
}

// settle resolves or unresolves the thread a comment started. GraphQL alone
// can.
func (g graphThreads) settle(t *testing.T, f *fixture, token string, root commentID, resolve bool) (threadRead, answer) {
	t.Helper()
	field := "unresolveReviewThread"
	if resolve {
		field = "resolveReviewThread"
	}
	var out struct{ Thread graphThread }
	a := g.send(t, f, token, field, fmt.Sprintf(`threadId: %q`, threadNode(t, root)), `thread `+graphThreadFields, &out)
	if a.refused != "" {
		return threadRead{}, a
	}
	return out.Thread.read(), a
}

// threadNode is the node ID of the thread a comment started, whose database ID
// is the comment's.
func threadNode(t *testing.T, root commentID) string {
	t.Helper()
	_, repo, n, err := ids.ParseRepoNode(root.node)
	if err != nil {
		t.Fatal(err)
	}
	return ids.NodeInRepo(ids.ReviewThread, repo, n)
}

// pullHead is a pull request's head, read by the owner.
func pullHead(t *testing.T, f *fixture, repo string, number int) string {
	t.Helper()
	var pull struct{ Head struct{ SHA string } }
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("/repos/%s/pulls/%d", repo, number), world.Token(world.Owner), ""), http.StatusOK, &pull)
	return pull.Head.SHA
}

// inlineRead is a review comment as a consumer compares it, with GraphQL's
// login; what is null is zero.
type inlineRead struct {
	ID, Review, ReplyTo                         int64
	NodeID, Body, Kind, Login, Path             string
	Line, StartLine, OriginalLine, OriginalFrom int
	Side, StartSide                             string
	Created, Updated                            time.Time
}

func (c inlineRead) id() commentID { return commentID{c.NodeID, c.ID} }

// threadRead is a thread, whose resolver is "" while it isn't resolved.
type threadRead struct {
	ID                            string
	Resolved, Collapsed, Outdated bool
	ResolvedBy                    string
	Comments                      []inlineRead
	pending                       bool
}

const graphThreadFields = `{ id isResolved isCollapsed isOutdated diffSide startDiffSide resolvedBy { login }
	comments(first: 50) { nodes { id databaseId body path line startLine originalLine originalStartLine state createdAt updatedAt
		author { __typename login } replyTo { databaseId } pullRequestReview { databaseId } } } }`

type graphThread struct {
	ID                                  string
	IsResolved, IsCollapsed, IsOutdated bool
	DiffSide, StartDiffSide             string
	ResolvedBy                          struct{ Login string }
	Comments                            struct {
		Nodes []struct {
			graphIDs
			Body, Path, State                                string
			Line, StartLine, OriginalLine, OriginalStartLine int
			CreatedAt, UpdatedAt                             time.Time
			Author                                           struct {
				Kind  string `json:"__typename"`
				Login string
			}
			ReplyTo, PullRequestReview graphIDs
		}
	}
}

func (g graphThread) read() threadRead {
	out := threadRead{ID: g.ID, Resolved: g.IsResolved, Collapsed: g.IsCollapsed, Outdated: g.IsOutdated, ResolvedBy: g.ResolvedBy.Login}
	for _, c := range g.Comments.Nodes {
		out.pending = out.pending || c.State == statePending
		out.Comments = append(out.Comments, inlineRead{
			c.DatabaseID, c.PullRequestReview.DatabaseID, c.ReplyTo.DatabaseID, c.ID, c.Body, c.Author.Kind, c.Author.Login, c.Path,
			c.Line, c.StartLine, c.OriginalLine, c.OriginalStartLine, g.DiffSide, g.StartDiffSide, c.CreatedAt, c.UpdatedAt,
		})
	}
	return out
}

// readThreads is acme/shop#1's threads, whose published comments both REST
// versions must read as GraphQL does, and its updatedAt.
func readThreads(t *testing.T, f *fixture, token string) ([]threadRead, time.Time) {
	t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				UpdatedAt     time.Time
				ReviewThreads struct{ Nodes []graphThread }
			}
		}
	}
	syncQueryAs(t, f, token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { updatedAt reviewThreads(first: 50) { nodes `+graphThreadFields+` } } } }`, nil, &data)
	threads := make([]threadRead, 0, len(data.Repository.PullRequest.ReviewThreads.Nodes))
	published := []inlineRead{}
	for _, g := range data.Repository.PullRequest.ReviewThreads.Nodes {
		th := g.read()
		threads = append(threads, th)
		if !th.pending {
			published = append(published, th.Comments...)
		}
	}
	slices.SortFunc(published, func(a, b inlineRead) int { return cmp.Compare(a.ID, b.ID) })
	for _, version := range []string{restDefault, restNext} {
		r := restComments(version).send(t, f, token, http.MethodGet, shopPull+"/comments?per_page=100", "")
		if rest := restInline(t, r); !reflect.DeepEqual(rest, published) {
			t.Errorf("REST %s reads %+v\nGraphQL reads %+v", version, rest, published)
		}
	}
	return threads, data.Repository.PullRequest.UpdatedAt
}

// restInline are a REST list of review comments.
func restInline(t *testing.T, r reply) []inlineRead {
	t.Helper()
	if strings.Contains(r.body, "performed_via_github_app") {
		t.Errorf("a review comment names its App: %s", r.body)
	}
	var list []struct {
		ID           int64
		NodeID       string `json:"node_id"`
		Review       int64  `json:"pull_request_review_id"`
		ReplyTo      int64  `json:"in_reply_to_id"`
		Body, Path   string
		User         struct{ Login, Type string }
		Line         int
		StartLine    int `json:"start_line"`
		OriginalLine int `json:"original_line"`
		OriginalFrom int `json:"original_start_line"`
		Side         string
		StartSide    string    `json:"start_side"`
		Created      time.Time `json:"created_at"`
		Updated      time.Time `json:"updated_at"`
	}
	readerDecode(t, r, http.StatusOK, &list)
	out := make([]inlineRead, 0, len(list))
	for _, c := range list {
		out = append(out, inlineRead{
			c.ID, c.Review, c.ReplyTo, c.NodeID, c.Body, c.User.Type, strings.TrimSuffix(c.User.Login, "[bot]"), c.Path,
			c.Line, c.StartLine, c.OriginalLine, c.OriginalFrom, c.Side, c.StartSide, c.Created, c.Updated,
		})
	}
	return out
}

// threadBook is what acme/shop#1's threads should read as, kept as they are
// written.
type threadBook struct {
	t       *testing.T
	f       *fixture
	apps    apptest.Issuer
	api     threadAPI
	threads []threadRead
	updated time.Time
	tokens  []string
}

func newThreadBook(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI) *threadBook {
	t.Helper()
	b := &threadBook{t: t, f: f, apps: apps, api: api}
	b.threads, b.updated = readThreads(t, f, world.Token(world.Owner))
	return b
}

// token is a new token of an App.
func (b *threadBook) token(slug string) string {
	b.t.Helper()
	b.tokens = append(b.tokens, b.apps.Token(slug, world.Org, apptest.Ask{}).Token)
	return b.tokens[len(b.tokens)-1]
}

// wrote is a write by an App with a new token, and when.
func (b *threadBook) wrote(slug string, write func(token string) (commentID, answer)) (commentID, time.Time) {
	b.t.Helper()
	return accepted(b.t, b.f, slug, b.token(slug), write)
}

// newComment is a comment by the login, in a review that must have it.
func (b *threadBook) newComment(id commentID, at inlineAt, kind, login string, when time.Time) inlineRead {
	b.t.Helper()
	at = at.filled()
	c := inlineRead{ID: id.id, NodeID: id.node, Body: at.Body, Kind: kind, Login: login, Path: at.Path, Line: at.Line, StartLine: at.Start,
		OriginalLine: at.Line, OriginalFrom: at.Start, Side: at.Side, Created: when, Updated: when}
	if at.Start != 0 {
		c.StartSide = at.Side
	}
	return c
}

// starts adds a thread of one comment to the book.
func (b *threadBook) starts(c inlineRead) {
	b.t.Helper()
	b.threads = append(b.threads, threadRead{ID: threadNode(b.t, c.id()), Comments: []inlineRead{c}})
	b.updated = c.Created
}

// answered adds a reply to a thread of the book, placed as its first comment.
func (b *threadBook) answered(thread int, id commentID, body, kind, login string, when time.Time) {
	c := b.threads[thread].Comments[0]
	c.ID, c.NodeID, c.Review, c.ReplyTo, c.Body, c.Kind, c.Login, c.Created, c.Updated = id.id, id.node, 0, c.ID, body, kind, login, when, when
	b.threads[thread].Comments = append(b.threads[thread].Comments, c)
	b.updated = when
}

// check asserts the threads read as the book has them, and that the pull
// request was updated at the time. Each new
// comment's review, which the book takes as read, must be one by its author.
func (b *threadBook) check() {
	t, f := b.t, b.f
	t.Helper()
	owner := world.Token(world.Owner)
	got, updated := readThreads(t, f, owner)
	reviews := map[int64]string{}
	for _, r := range readReviews(t, f, owner).Reviews {
		reviews[reviewID(t, f, owner, r.NodeID).id] = r.Login + " " + r.State
	}
	for i := range min(len(got), len(b.threads)) {
		for j := range min(len(got[i].Comments), len(b.threads[i].Comments)) {
			c, want := got[i].Comments[j], &b.threads[i].Comments[j]
			if want.Review == 0 {
				want.Review = c.Review
			}
			if reviews[c.Review] != c.Login+" "+stateCommented {
				t.Errorf("comment %q by %s is in review %d, %q", c.Body, c.Login, c.Review, reviews[c.Review])
			}
		}
	}
	if !reflect.DeepEqual(got, b.threads) || !updated.Equal(b.updated) {
		t.Errorf("the threads are %+v\nwant %+v\nupdated at %s, want %s", got, b.threads, updated, b.updated)
	}
}

// TestAppThreadLifecycle: an App comments on a line, reviews with a range and
// a removed side, answers a person's thread and another App's, edits, and
// deletes; a person answers it. Each comment is in a review of its author's,
// where it was put, on both APIs and for every reader. Nobody's review request
// ends. The log replays once the tokens are revoked.
func TestAppThreadLifecycle(t *testing.T) {
	t.Parallel()
	eachThreadAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI) { //nolint:thelper // the test itself, run per API
		b := newThreadBook(t, f, apps, api)
		first := b.commentsAlone()
		b.reviewsWithComments()
		human := b.answers(first)
		b.edits(first)
		b.deletes(human)
		b.wantReaders(first)
		b.replays()
	})
}

// commentsAlone: with contents:read alone, gate comments on a line.
func (b *threadBook) commentsAlone() commentID {
	t, f, api := b.t, b.f, b.api
	t.Helper()
	at := inlineAt{Line: 5, Body: "Say why ten"}
	first, when := b.wrote(world.Gate, func(token string) (commentID, answer) { return api.alone(t, f, token, onShop(commentID{}), at) })
	b.starts(b.newComment(first, at, "Bot", world.Gate, when))
	b.check()
	return first
}

// reviewsWithComments: critic reviews a range and the old side.
func (b *threadBook) reviewsWithComments() {
	t, f, api := b.t, b.f, b.api
	t.Helper()
	ranged, left := inlineAt{Start: 5, Line: 7, Body: "This branch"}, inlineAt{Line: 4, Side: "LEFT", Body: "Was fine"}
	rv, when := accepted(t, f, world.Critic, b.token(world.Critic), func(token string) (reviewed, answer) {
		return api.inline(t, f, token, justComment, "Two things", ranged, left)
	})
	if rv.State != stateCommented || rv.Login != world.Critic || rv.Submitted != when {
		t.Errorf("the review with comments: %+v", rv)
	}
	threads, _ := readThreads(t, f, world.Token(world.Owner))
	if len(threads) != 4 || threads[2].Comments[0].Review != threads[3].Comments[0].Review {
		t.Fatalf("the threads of one review: %+v", threads)
	}
	for i, at := range []inlineAt{ranged, left} {
		c := threads[2+i].Comments[0]
		b.starts(b.newComment(c.id(), at, "Bot", world.Critic, when))
	}
	b.check()
}

// answers: gate answers a person, mender another App, and alice gate, whose
// first comment is given. It returns gate's.
func (b *threadBook) answers(first commentID) commentID {
	t, f, api := b.t, b.f, b.api
	t.Helper()
	danas := b.threads[0].Comments[0]
	human, when := b.wrote(world.Gate, func(token string) (commentID, answer) {
		return api.answerTo(t, f, token, onShop(danas.id()), "It does")
	})
	b.answered(0, human, "It does", "Bot", world.Gate, when)
	other := b.threads[2].Comments[0]
	bots, when := b.wrote(world.Mender, func(token string) (commentID, answer) {
		return api.answerTo(t, f, token, onShop(other.id()), "Agreed")
	})
	b.answered(2, bots, "Agreed", "Bot", world.Mender, when)
	evs := twintest.Appended(t, f.twin, func() {
		id, a := api.answerTo(t, f, world.Token(world.Alice), onShop(first), "The till says so")
		if a.refused != "" {
			t.Fatalf("alice answers the App: %+v", a)
		}
		b.answered(1, id, "The till says so", "User", world.Alice, time.Time{})
	})
	last := &b.threads[1].Comments[1]
	last.Created, last.Updated, b.updated = evs[0].At, evs[0].At, evs[0].At
	b.check()
	return human
}

// edits: gate edits its own comment.
func (b *threadBook) edits(first commentID) {
	t, f, api := b.t, b.f, b.api
	t.Helper()
	// An edit moves the comment's own time, and not the pull request's. A
	// token with nothing but what it takes will do.
	narrow := b.apps.Token(world.Gate, world.Org, apptest.Ask{Repositories: []string{"shop"}, Permissions: map[string]string{"pull_requests": "write"}}).Token
	b.tokens = append(b.tokens, narrow)
	same, when := accepted(t, f, world.Gate, narrow, func(token string) (commentID, answer) {
		return api.rewrite(t, f, token, onShop(first), "Say why ten, please")
	})
	if same != first {
		t.Errorf("edited %+v, answered %+v", first, same)
	}
	b.threads[1].Comments[0].Body, b.threads[1].Comments[0].Updated = "Say why ten, please", when
	b.check()
}

// deletes: gate deletes its reply, which human is, and critic a thread.
func (b *threadBook) deletes(human commentID) {
	t, f, api := b.t, b.f, b.api
	t.Helper()
	// Its reply goes, and the review that held nothing else.
	before := len(readReviews(t, f, world.Token(world.Owner)).Reviews)
	_, when := accepted(t, f, world.Gate, b.token(world.Gate), func(token string) (commentID, answer) { return human, api.erase(t, f, token, onShop(human)) })
	b.threads[0].Comments, b.updated = b.threads[0].Comments[:1], when
	b.check()
	now := readReviews(t, f, world.Token(world.Owner))
	if len(now.Reviews) != before-1 || !slices.Equal(now.Asked, []string{world.Bob}) || now.Decision != "" {
		t.Errorf("after the delete, %d reviews were %d; asked %v; %q", len(now.Reviews), before, now.Asked, now.Decision)
	}
	// So does a thread that loses its only comment, but its review had a
	// body and another comment, and stays.
	third := b.threads[3].Comments[0]
	_, when = accepted(t, f, world.Critic, b.token(world.Critic), func(token string) (commentID, answer) {
		return human, api.erase(t, f, token, onShop(third.id()))
	})
	b.threads, b.updated = b.threads[:3], when
	b.check()
	if got := len(readReviews(t, f, world.Token(world.Owner)).Reviews); got != len(now.Reviews) {
		t.Errorf("a review with a body went with one of its comments: %d reviews, were %d", got, len(now.Reviews))
	}
}

// wantReaders: everyone who can read the pull request reads the threads as the
// book has them, its author, a member, an outside collaborator and an App that
// reads alike, and erin, who can't, finds none of it.
func (b *threadBook) wantReaders(id commentID) {
	b.t.Helper()
	for name, token := range map[string]string{
		"its author": world.Token(world.Alice), "a member": world.Token(world.Dana), "an outside collaborator": world.Token(world.Dave), "another App": b.token(world.Watcher),
	} {
		if got, _ := readThreads(b.t, b.f, token); !reflect.DeepEqual(got, b.threads) {
			b.t.Errorf("%s reads %+v\nwant %+v", name, got, b.threads)
		}
	}
	erin := world.Token(world.Erin)
	if r := b.f.do(http.MethodGet, shopPull+"/comments", erin, ""); r.status != http.StatusNotFound {
		b.t.Errorf("an outsider lists the comments: %d %s", r.status, r.body)
	}
	for _, node := range []string{id.node, threadNode(b.t, id)} {
		if r := b.f.query(erin, fmt.Sprintf(`{ node(id: %q) { id } }`, node)); !strings.Contains(r.body, `"NOT_FOUND"`) {
			b.t.Errorf("an outsider gets %s: %s", node, r.body)
		}
	}
}

// replays revokes the tokens that wrote and replays the log, which must read
// the same.
func (b *threadBook) replays() {
	b.t.Helper()
	again := checkReviewReplay(b.t, b.f, b.tokens)
	if got, _ := readThreads(b.t, again, world.Token(world.Owner)); !reflect.DeepEqual(got, b.threads) {
		b.t.Errorf("the replay reads %+v\nwant %+v", got, b.threads)
	}
}

// drafts starts mender's pending review of two threads, which only it reads.
func (b *threadBook) drafts() commentID {
	t, f, api, owner := b.t, b.f, b.api, world.Token(world.Owner)
	t.Helper()
	r, _ := accepted(t, f, world.Mender, b.token(world.Mender), func(token string) (reviewed, answer) {
		return api.inline(t, f, token, pending, "Mind this", inlineAt{Line: 5, Body: "one"}, inlineAt{Line: 8, Body: "two"})
	})
	if r.State != statePending {
		t.Fatalf("started %+v", r)
	}
	mine, _ := readThreads(t, f, b.token(world.Mender))
	if len(mine) != 3 || !mine[1].pending || !mine[2].pending || mine[2].Comments[0].Login != world.Mender {
		t.Errorf("a fresh token reads %+v", mine)
	}
	for _, other := range []string{owner, world.Token(world.Alice), world.Token(world.Bob), b.token(world.Critic)} {
		if theirs, _ := readThreads(t, f, other); !reflect.DeepEqual(theirs, b.threads) {
			t.Errorf("another reads the draft: %+v", theirs)
		}
	}
	id := reviewID(t, f, b.token(world.Mender), r.NodeID)
	var held []struct{ Body string }
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/reviews/%d/comments", shopPull, id.id), b.token(world.Mender), ""), http.StatusOK, &held)
	if len(held) != 2 || held[0].Body != "one" {
		t.Errorf("REST's comments of the draft: %+v", held)
	}
	// Its comments are as hidden as it is, to be answered or changed.
	one := onShop(mine[1].Comments[0].id())
	wantHiddenComment(t, f, api, b.token(world.Critic), one)
	wantHiddenComment(t, f, api, owner, one)
	return id
}

// TestAppDraftThreads: threads in a pending review are its App's alone until
// it is submitted, when they are everyone's with its verdict; discarded, they
// go with it.
func TestAppDraftThreads(t *testing.T) {
	t.Parallel()
	for name, api := range map[string]threadAPI{"REST": threadAPIs()["REST "+restNext], "GraphQL": graphThreads{}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			b := newThreadBook(t, f, apps, api)
			owner := world.Token(world.Owner)
			gone := b.drafts()
			accepted(t, f, world.Mender, b.token(world.Mender), func(token string) (reviewed, answer) { return api.discard(t, f, token, gone) })
			for _, reader := range []string{owner, b.token(world.Mender)} {
				if left, _ := readThreads(t, f, reader); !reflect.DeepEqual(left, b.threads) {
					t.Errorf("after discarding it: %+v", left)
				}
			}

			id := b.drafts()
			got, when := accepted(t, f, world.Mender, b.token(world.Mender), func(token string) (reviewed, answer) {
				return api.submit(t, f, token, id, requestChanges, "")
			})
			if got.State != stateChanges || got.Submitted != when {
				t.Errorf("submitted %+v", got)
			}
			wantStanding(t, f, stateChanges, []string{"mender CHANGES_REQUESTED"}, []string{"mender CHANGES_REQUESTED"})
			all, _ := readThreads(t, f, owner)
			if len(all) != 3 || all[1].pending || all[1].Comments[0].Review != id.id || all[2].Comments[0].Body != "two" || all[2].Comments[0].Line != 8 {
				t.Errorf("submitted, the owner reads %+v", all)
			}
			// A verdict may bring its threads with it.
			accepted(t, f, world.Mender, b.token(world.Mender), func(token string) (reviewed, answer) {
				return api.inline(t, f, token, approve, "", inlineAt{Line: 7, Body: "three"})
			})
			wantStanding(t, f, stateApproved, []string{"mender APPROVED"}, []string{"mender APPROVED"})
			if b.threads, _ = readThreads(t, f, owner); len(b.threads) != 4 || b.threads[3].Comments[0].Body != "three" {
				t.Errorf("approved with a thread, the owner reads %+v", b.threads)
			}
			b.replays()
		})
	}
}

// wantHiddenComment asserts a token can neither answer a comment nor change it,
// and is told only that there is none.
func wantHiddenComment(t *testing.T, f *fixture, api threadAPI, token string, on inlineOn) {
	t.Helper()
	wantRefusal(t, f, api, kindHidden, "", func() answer { _, a := api.answerTo(t, f, token, on, "x"); return a })
	wantRefusal(t, f, api, kindHidden, "", func() answer { _, a := api.rewrite(t, f, token, on, "x"); return a })
	wantRefusal(t, f, api, kindHidden, "", func() answer { return api.erase(t, f, token, on) })
}

// TestAppThreadMutations: GraphQL's own ways into a pending review, which REST
// hasn't: a thread starts one or joins it, whichever token asks, and so do a
// reply and the deprecated comment at a position. Another actor's pending
// review can't be named, nor told from one that isn't there.
func TestAppThreadMutations(t *testing.T) {
	t.Parallel()
	f, apps := newMarkerWriters(t)
	g := graphThreads{}
	b := newThreadBook(t, f, apps, g)
	pull := issueNode(t, f, world.RepoShop, 1)
	danas := b.threads[0]
	thread := func(token, input string) (threadRead, answer) { return g.thread(t, f, token, input) }
	comment := func(token, field, input string) (commentID, answer) { return g.comment(t, f, token, field, input) }
	first, _ := accepted(t, f, world.Gate, b.token(world.Gate), func(token string) (threadRead, answer) {
		return thread(token, fmt.Sprintf(`pullRequestId: %q, path: "price.go", line: 5, body: "one"`, pull))
	})
	if !first.pending || first.Resolved || first.Comments[0].Login != world.Gate || first.Comments[0].Line != 5 {
		t.Errorf("a first thread: %+v", first)
	}
	own := readReviews(t, f, b.token(world.Gate)).Reviews
	id := reviewID(t, f, b.token(world.Gate), own[len(own)-1].NodeID)
	named := fmt.Sprintf(`pullRequestReviewId: %q`, id.node)
	joins := map[string]string{
		"by the pull request": fmt.Sprintf(`pullRequestId: %q, path: "price.go", startLine: 5, line: 7, body: "two"`, pull),
		"by the review":       named + `, path: "price_test.go", line: 3, body: "three"`,
	}
	for name, input := range joins {
		if th, _ := accepted(t, f, world.Gate, b.token(world.Gate), func(token string) (threadRead, answer) { return thread(token, input) }); th.Comments[0].Review != id.id {
			t.Errorf("%s: %+v, want it in review %d", name, th, id.id)
		}
	}
	accepted(t, f, world.Gate, b.token(world.Gate), func(token string) (commentID, answer) {
		return comment(token, "addPullRequestReviewThreadReply", fmt.Sprintf(`pullRequestReviewThreadId: %q, body: "four"`, danas.ID))
	})
	accepted(t, f, world.Gate, b.token(world.Gate), func(token string) (commentID, answer) {
		return comment(token, "addPullRequestReviewComment", named+`, path: "price.go", position: 7, body: "five"`)
	})
	accepted(t, f, world.Gate, b.token(world.Gate), func(token string) (commentID, answer) {
		return comment(token, "addPullRequestReviewComment", fmt.Sprintf(`inReplyTo: %q, body: "six"`, danas.Comments[0].NodeID))
	})
	if seen, _ := readThreads(t, f, world.Token(world.Owner)); !reflect.DeepEqual(seen, b.threads) {
		t.Errorf("before it is submitted, the owner reads %+v", seen)
	}

	b.wantHiddenDraft(id, danas.ID)
	// An App that may resolve threads learns nothing of a pending one either.
	mender, critic := b.token(world.Mender), b.token(world.Critic)
	wantRefusal(t, f, g, kindHidden, "", func() answer { _, a := g.settle(t, f, mender, first.Comments[0].id(), true); return a })
	// Whether a comment at a position starts a review isn't known, for anyone.
	wantRefusal(t, f, g, kindUnsupported, "without a pending review", func() answer {
		_, a := comment(critic, "addPullRequestReviewComment", fmt.Sprintf(`pullRequestId: %q, path: "price.go", position: 4, body: "x"`, pull))
		return a
	})

	accepted(t, f, world.Gate, b.token(world.Gate), func(token string) (reviewed, answer) { return g.submit(t, f, token, id, justComment, "") })
	b.wantAllIn(id.id, "one", "two", "three", "four", "five", "six")
	b.replays()
}

// wantAllIn asserts the comments with the bodies are published in a review.
func (b *threadBook) wantAllIn(review int64, bodies ...string) {
	b.t.Helper()
	b.threads, _ = readThreads(b.t, b.f, world.Token(world.Owner))
	in := map[string]int64{}
	for _, th := range b.threads {
		for _, c := range th.Comments {
			in[c.Body] = c.Review
		}
	}
	for _, body := range bodies {
		if in[body] != review {
			b.t.Errorf("submitted, %q is in review %d, want %d", body, in[body], review)
		}
	}
}

// wantHiddenDraft: naming another actor's pending review to add to it is told
// as naming one that isn't there.
func (b *threadBook) wantHiddenDraft(id commentID, thread string) {
	b.t.Helper()
	g := graphThreads{}
	for _, other := range []string{b.token(world.Critic), world.Token(world.Owner)} {
		for _, input := range []string{fmt.Sprintf(`pullRequestReviewId: %q`, id.node), fmt.Sprintf(`pullRequestReviewId: %q`, missingReview(b.t, id))} {
			node := strings.TrimSuffix(strings.TrimPrefix(input, `pullRequestReviewId: "`), `"`)
			for _, c := range []struct{ field, input string }{
				{"addPullRequestReviewThread", `, path: "price.go", line: 5, body: "x"`},
				{"addPullRequestReviewThreadReply", fmt.Sprintf(`, pullRequestReviewThreadId: %q, body: "x"`, thread)},
				{"addPullRequestReviewComment", `, path: "price.go", position: 4, body: "x"`},
			} {
				wantRefusal(b.t, b.f, g, kindHidden, "'"+node+"'", func() answer {
					var out any
					return g.send(b.t, b.f, other, c.field, input+c.input, `clientMutationId`, &out)
				})
			}
		}
	}
}

// missingReview is the node ID of no review, in the same repository.
func missingReview(t *testing.T, id commentID) string {
	t.Helper()
	_, repo, _, err := ids.ParseRepoNode(id.node)
	if err != nil {
		t.Fatal(err)
	}
	return ids.NodeInRepo(ids.PullRequestReview, repo, 1)
}

// settles resolves or reopens the App's thread, the book's second, by the
// login. rest is what REST lists before and after.
func (b *threadBook) settles(root commentID, rest, token, by string, resolve bool) {
	t, f := b.t, b.f
	t.Helper()
	want := b.threads[1]
	want.Resolved, want.Collapsed, want.ResolvedBy = resolve, resolve, ""
	if resolve {
		want.ResolvedBy = by
	}
	b.threads[1] = want
	var got threadRead
	var a answer
	evs := twintest.Appended(t, f.twin, func() { got, a = graphThreads{}.settle(t, f, token, root, resolve) })
	if a.refused != "" || len(evs) != 1 || evs[0].Actor != by || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s, resolve %t: %+v, %+v by %+v\nwant %+v", by, resolve, a, got, evs, want)
	}
	b.check()
	if now := f.do(http.MethodGet, shopPull+"/comments", world.Token(world.Owner), "").body; now != rest {
		t.Errorf("REST shows the resolution: %s\nwas %s", now, rest)
	}
}

// refusesToSettle: who may not resolve or reopen a thread, mender's being
// resolved.
func (b *threadBook) refusesToSettle(menders, gates, danas commentID) {
	b.t.Helper()
	ask := func(slug string, ask apptest.Ask) string { return b.apps.Token(slug, world.Org, ask).Token }
	mender := ask(world.Mender, apptest.Ask{})
	perms := func(contents, pulls string) apptest.Ask {
		return apptest.Ask{Permissions: map[string]string{"contents": contents, "pull_requests": pulls}}
	}
	for _, c := range []struct {
		name, token string
		on          commentID
		kind, words string
	}{
		{"a person's thread", mender, danas, kindUnsupported, "a thread another actor started"},
		{"another App's, which it answered", mender, gates, kindUnsupported, "a thread another actor started"},
		{"its own, with contents:read", ask(world.Gate, apptest.Ask{}), gates, kindNoGrant, ""},
		{"its own, contents narrowed to read", ask(world.Mender, perms("read", "write")), menders, kindNoGrant, ""},
		{"its own, contents narrowed away", ask(world.Mender, apptest.Ask{Permissions: map[string]string{"pull_requests": "write"}}), menders, kindNoGrant, ""},
		{"its own, pull_requests narrowed to read", ask(world.Mender, perms("write", "read")), menders, kindNoGrant, ""},
		{"private, narrowed away", ask(world.Mender, apptest.Ask{Repositories: []string{"api"}}), menders, kindHidden, ""},
		{"an App that reads", ask(world.Watcher, apptest.Ask{}), menders, kindNoGrant, ""},
		{"an outsider", world.Token(world.Erin), menders, kindHidden, ""},
		{"a person who reads", world.Token(world.Dana), menders, kindNoPerson, "does not have the correct permissions"},
	} {
		for _, resolve := range []bool{true, false} {
			if resolve && c.kind == kindNoPerson {
				continue // it is resolved already, which is answered first
			}
			b.t.Run(fmt.Sprintf("%s, resolve %t", c.name, resolve), func(t *testing.T) {
				wantRefusal(t, b.f, graphThreads{}, c.kind, c.words, func() answer { _, a := graphThreads{}.settle(t, b.f, c.token, c.on, resolve); return a })
			})
		}
	}
}

// TestAppThreadResolution: an App that can push resolves a thread it started,
// with any token, and reopens it. Nobody else's, though it may answer there. A
// person does either by the rules for anyone's thread. REST shows none of it,
// and the pull request isn't updated.
func TestAppThreadResolution(t *testing.T) {
	t.Parallel()
	f, apps := newMarkerWriters(t)
	g := graphThreads{}
	b := newThreadBook(t, f, apps, g)
	owner := world.Token(world.Owner)
	alone := func(slug string) commentID {
		id, _ := b.wrote(slug, func(token string) (commentID, answer) {
			return g.alone(t, f, token, onShop(commentID{}), inlineAt{Line: 5, Body: "by " + slug})
		})
		return id
	}
	menders, gates := alone(world.Mender), alone(world.Gate)
	// Its own reply in another's thread doesn't make the thread its own.
	b.wrote(world.Mender, func(token string) (commentID, answer) { return g.answerTo(t, f, token, onShop(gates), "And here") })
	b.threads, b.updated = readThreads(t, f, owner)
	rest := f.do(http.MethodGet, shopPull+"/comments", owner, "").body
	danas := b.threads[0].Comments[0].id()

	b.settles(menders, rest, b.token(world.Mender), "mender[bot]", true)
	b.settles(menders, rest, b.token(world.Mender), "mender[bot]", false)
	b.settles(menders, rest, b.token(world.Mender), "mender[bot]", true)

	mender := b.token(world.Mender)
	b.refusesToSettle(menders, gates, danas)
	wantRefusal(t, f, g, kindUnsupported, "already resolved", func() answer { _, a := g.settle(t, f, mender, menders, true); return a })

	// People: write reopens what the App resolved, the pull request's author
	// resolves the App's thread, and the App reopens it.
	b.settles(menders, rest, world.Token(world.Bob), world.Bob, false)
	b.settles(menders, rest, world.Token(world.Alice), world.Alice, true)
	b.settles(menders, rest, b.token(world.Mender), "mender[bot]", false)
	b.settles(menders, rest, b.token(world.Mender), "mender[bot]", true)
	// Neither an edit nor an answer reopens it.
	b.wrote(world.Mender, func(token string) (commentID, answer) { return g.rewrite(t, f, token, onShop(menders), "edited") })
	b.wrote(world.Gate, func(token string) (commentID, answer) { return g.answerTo(t, f, token, onShop(menders), "Thanks") })
	b.threads, _ = readThreads(t, f, owner)
	if th := b.threads[1]; !th.Resolved || th.ResolvedBy != "mender[bot]" || len(th.Comments) != 2 || th.Comments[0].Body != "edited" {
		t.Errorf("edited and answered: %+v", th)
	}
	b.wantReaders(menders)
	b.replays()

	tell(t, f, `{"actor":"owen","type":"issue_locked","payload":{"repo":"acme/shop","number":1}}`)
	mender = b.token(world.Mender)
	wantRefusal(t, f, g, kindUnsupported, "locked conversation", func() answer { _, a := g.settle(t, f, mender, menders, false); return a })
}

// changeLine edits the line the App commented on.
const changeLine = `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/shop","branch":"bulk-discount","commits":[{"message":"Discount a dozen","files":[{"path":"price.go","content":"package shop\n\n// Price is what a basket of n items costs, in cents.\nfunc Price(n, each int) int {\n\tif n >= 12 {\n\t\treturn n * each * 9 / 10\n\t}\n\treturn n * each\n}\n"}]}]}}`

// TestAppThreadOutdated: a push that changes the line leaves an App's thread
// outdated where it was made, and it can still be answered, by the App and by
// a person, and resolved. Another line's thread stays current. A place that
// isn't in the diff is refused.
func TestAppThreadOutdated(t *testing.T) {
	t.Parallel()
	for name, api := range map[string]threadAPI{"REST": threadAPIs()["REST "+restDefault], "GraphQL": graphThreads{}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			b := newThreadBook(t, f, apps, api)
			for place, at := range map[string]inlineAt{
				"past the file": {Line: 90}, "outside the hunk": {Line: 1}, "a file not in the diff": {Path: "VERSION", Line: 1}, "the wrong side of a new file": {Path: "price_test.go", Side: "LEFT", Line: 1},
			} {
				mender := b.token(world.Mender)
				t.Run(place, func(t *testing.T) {
					wantRefusal(t, f, api, kindUnsupported, "off the diff", func() answer { _, a := api.alone(t, f, mender, onShop(commentID{}), at); return a })
					wantRefusal(t, f, api, kindUnsupported, "off the diff", func() answer {
						// A good place doesn't save the review.
						_, a := api.inline(t, f, mender, justComment, "x", inlineAt{Line: 5}, at)
						return a
					})
				})
			}
			root, _ := b.wrote(world.Mender, func(token string) (commentID, answer) {
				return api.alone(t, f, token, onShop(commentID{}), inlineAt{Line: 5})
			})
			tell(t, f, changeLine)
			outdated := func(resolved bool, bodies ...string) {
				t.Helper()
				threads, _ := readThreads(t, f, world.Token(world.Owner))
				if len(threads) != 2 || threads[0].Outdated || threads[0].Comments[0].Line != 6 {
					t.Fatalf("the threads after a push: %+v", threads)
				}
				got := make([]string, 0, len(threads[1].Comments))
				for _, c := range threads[1].Comments {
					got = append(got, c.Body)
					if c.Line != 0 || c.OriginalLine != 5 {
						t.Errorf("%q is at line %d, first %d", c.Body, c.Line, c.OriginalLine)
					}
				}
				if !threads[1].Outdated || threads[1].Resolved != resolved || !slices.Equal(got, bodies) {
					t.Errorf("the outdated thread: %+v, want %q", threads[1], bodies)
				}
			}
			outdated(false, "x")
			b.wrote(world.Mender, func(token string) (commentID, answer) { return api.answerTo(t, f, token, onShop(root), "Fixed?") })
			if _, a := api.answerTo(t, f, world.Token(world.Bob), onShop(root), "Fixed"); a.refused != "" {
				t.Errorf("bob's answer: %+v", a)
			}
			outdated(false, "x", "Fixed?", "Fixed")
			accepted(t, f, world.Mender, b.token(world.Mender), func(token string) (threadRead, answer) { return graphThreads{}.settle(t, f, token, root, true) })
			outdated(true, "x", "Fixed?", "Fixed")
		})
	}
}

// TestAppThreadRefusals: what an App may not do with inline comments appends
// nothing, whichever write it tries.
func TestAppThreadRefusals(t *testing.T) {
	t.Parallel()
	eachThreadAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI) { //nolint:thelper // the test itself, run per API
		ask := func(slug string, ask apptest.Ask) string { return apps.Token(slug, world.Org, ask).Token }
		mender := ask(world.Mender, apptest.Ask{})
		only := func(repo string) apptest.Ask { return apptest.Ask{Repositories: []string{repo}} }
		pulls := func(level string) apptest.Ask {
			return apptest.Ask{Permissions: map[string]string{"pull_requests": level, "contents": "write"}}
		}
		shop := inlineTold(t, f, "mender[bot]", world.RepoShop, 1, `"path":"price.go","line":5`)
		api3 := inlineTold(t, f, "mender[bot]", world.RepoAPI, 3, `"path":"config.go","line":17`)
		site := inlineTold(t, f, world.Alice, world.RepoSite, 1, `"path":"index.md","line":1`)
		vault := inlineTold(t, f, world.Owner, world.RepoVault, 1, `"path":"rotation.md","line":1`)
		for _, c := range []struct {
			name, token string
			on          inlineOn
			kind        string
		}{
			{"an App that reads", ask(world.Watcher, apptest.Ask{}), shop, kindNoGrant},
			{"narrowed to read", ask(world.Mender, pulls("read")), shop, kindNoGrant},
			{"narrowed to contents", ask(world.Mender, apptest.Ask{Permissions: map[string]string{"contents": "write"}}), shop, kindNoGrant},
			{"public, narrowed away", ask(world.Mender, only("shop")), api3, kindNoGrant},
			{"public, not selected", mender, site, kindNoGrant},
			{"private, narrowed away", ask(world.Mender, only("api")), shop, kindHidden},
			{"private, not selected", mender, vault, kindHidden},
			{"private, the other organisation's installation", apps.Token(world.Gate, world.OtherOrg, apptest.Ask{}).Token, shop, kindHidden},
		} {
			t.Run(c.name, func(t *testing.T) {
				wantRefusal(t, f, api, c.kind, "", func() answer { _, a := api.alone(t, f, c.token, c.on, inlineAt{Line: 5}); return a })
				wantRefusal(t, f, api, c.kind, "", func() answer { _, a := api.answerTo(t, f, c.token, c.on, "x"); return a })
				refusedChanges(t, f, api, c.token, c.on, c.kind, "")
			})
		}

		danas, _ := readThreads(t, f, mender)
		critics := inlineTold(t, f, "critic[bot]", world.RepoShop, 1, `"path":"price.go","line":8`)
		refusedChanges(t, f, api, mender, onShop(danas[0].Comments[0].id()), kindUnsupported, "another actor's comment")
		refusedChanges(t, f, api, mender, critics, kindUnsupported, "another actor's comment")

		answered := inlineTold(t, f, world.Bob, world.RepoShop, 1, fmt.Sprintf(`"reply_to":%d`, shop.id))
		answered.reply = true
		wantRefusal(t, f, api, kindUnsupported, "a reply to a reply", func() answer { _, a := api.answerTo(t, f, mender, answered, "x"); return a })
		wantRefusal(t, f, api, kindUnsupported, "first comment while it has replies", func() answer { return api.erase(t, f, mender, shop) })
		for _, body := range []string{"", " "} {
			wantRefusal(t, f, api, kindUnsupported, "", func() answer { _, a := api.rewrite(t, f, mender, shop, body); return a })
		}
		wantRefusal(t, f, api, kindUnsupported, "", func() answer { _, a := api.answerTo(t, f, mender, shop, ""); return a })
		last := inlineTold(t, f, "mender[bot]", world.RepoShop, 1, `"path":"price.go","line":8`)
		if a := api.erase(t, f, mender, last); a.refused != "" {
			t.Fatalf("deleting its own: %+v", a)
		}
		wantHiddenComment(t, f, api, mender, last)

		tell(t, f, askTeam)
		// A member of the team, but not an App (TestReviewsWhileATeamIsAsked).
		bob := world.Token(world.Bob)
		wantRefusal(t, f, api, kindUnsupported, "while a team is asked", func() answer { _, a := api.alone(t, f, bob, onShop(commentID{}), inlineAt{Line: 5}); return a })
		wantRefusal(t, f, api, kindUnsupported, "while a team is asked", func() answer { _, a := api.answerTo(t, f, bob, shop, "x"); return a })
		tell(t, f, `{"actor":"owen","type":"issue_locked","payload":{"repo":"acme/shop","number":1}}`)
		wantRefusal(t, f, api, kindUnsupported, "locked conversation", func() answer { _, a := api.alone(t, f, mender, onShop(commentID{}), inlineAt{Line: 5}); return a })
		wantRefusal(t, f, api, kindUnsupported, "locked conversation", func() answer { _, a := api.answerTo(t, f, mender, shop, "x"); return a })
		refusedChanges(t, f, api, mender, shop, kindUnsupported, "locked conversation")
	})
}

// TestDeleteUnderHiddenReply: a thread's first comment whose only reply is in
// bob's pending review, which nobody else sees, is refused to a person and an
// App in the very words a visible reply gets: not as a missing permission, and
// not saying what is hidden. One who may not delete it is told that, as ever.
func TestDeleteUnderHiddenReply(t *testing.T) {
	t.Parallel()
	eachThreadAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI) { //nolint:thelper // the test itself, run per API
		danas := inlineTold(t, f, world.Dana, world.RepoShop, 1, `"path":"price.go","line":5`)
		menders := inlineTold(t, f, "mender[bot]", world.RepoShop, 1, `"path":"price.go","line":8`)
		tell(t, f, fmt.Sprintf(`{"actor":"bob","type":"review_started","payload":{"repo":"acme/shop","number":1,"comments":[{"reply_to":%d,"body":"Not sent"},{"reply_to":%d,"body":"Not sent"}]}}`, danas.id, menders.id))
		deletions := []struct {
			name, token string
			on          inlineOn
		}{
			{"its author", world.Token(world.Dana), danas},
			{"an owner", world.Token(world.Owner), danas},
			{"an owner, of an App's", world.Token(world.Owner), menders},
			{"the App", apps.Token(world.Mender, world.Org, apptest.Ask{}).Token, menders},
		}
		refused := func() []answer {
			var out []answer
			for _, d := range deletions {
				wantRefusal(t, f, api, kindUnsupported, "first comment while it has replies", func() answer {
					a := api.erase(t, f, d.token, d.on)
					out = append(out, a)
					return a
				})
			}
			return out
		}
		if seen := f.do(http.MethodGet, shopPull+"/comments?per_page=100", world.Token(world.Owner), ""); strings.Contains(seen.body, "Not sent") {
			t.Fatalf("owen sees bob's pending replies: %s", seen.body)
		}
		hidden := refused()
		wantRefusal(t, f, api, kindNoPerson, "", func() answer { return api.erase(t, f, world.Token(world.Dana), menders) })
		for _, on := range []inlineOn{danas, menders} {
			inlineTold(t, f, world.Alice, world.RepoShop, 1, fmt.Sprintf(`"reply_to":%d`, on.id))
		}
		if visible := refused(); !slices.Equal(visible, hidden) {
			t.Errorf("with replies everyone sees: %+v\nwith hidden ones: %+v", visible, hidden)
		}
	})
}

// refusedChanges asserts a token may neither edit nor delete a review comment.
func refusedChanges(t *testing.T, f *fixture, api threadAPI, token string, on inlineOn, kind, words string) {
	t.Helper()
	wantRefusal(t, f, api, kind, words, func() answer { _, a := api.rewrite(t, f, token, on, "y"); return a })
	wantRefusal(t, f, api, kind, words, func() answer { return api.erase(t, f, token, on) })
}

// inlineTold tells a comment-only review of one inline comment, and is it.
func inlineTold(t *testing.T, f *fixture, actor, repo string, number int, at string) inlineOn {
	t.Helper()
	evs := twintest.Appended(t, f.twin, func() {
		tell(t, f, fmt.Sprintf(`{"actor":%q,"type":"review_submitted","payload":{"repo":%q,"number":%d,"state":"commented","comments":[{"body":"x",%s}]}}`, actor, repo, number, at))
	})
	_, repoID, _, err := ids.ParseRepoNode(issueNode(t, f, repo, number))
	if err != nil {
		t.Fatal(err)
	}
	id := ids.Child(evs[0].Seq, 1)
	return inlineOn{repo: repo, number: number, commentID: commentID{ids.NodeInRepo(ids.ReviewComment, repoID, id), id}}
}

// TestAppThreadModeration: people treat a bot's inline comment as anyone's:
// write deletes it, read doesn't, and an admin's edit is still refused by name.
func TestAppThreadModeration(t *testing.T) {
	t.Parallel()
	for name, api := range map[string]threadAPI{"REST": threadAPIs()["REST "+restNext], "GraphQL": graphThreads{}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := newMarkerWriters(t)
			gates := inlineTold(t, f, "gate[bot]", world.RepoShop, 1, `"path":"price.go","line":5`)
			for _, login := range []string{world.Dana, world.Dave} {
				refusedChanges(t, f, api, world.Token(login), gates, kindNoPerson, "")
			}
			refusedChanges(t, f, api, world.Token(world.Erin), gates, kindHidden, "")
			wantRefusal(t, f, api, kindNoPerson, "", func() answer { _, a := api.rewrite(t, f, world.Token(world.Bob), gates, "y"); return a })
			wantRefusal(t, f, api, kindUnsupported, "an admin editing someone else's review comment", func() answer {
				_, a := api.rewrite(t, f, world.Token(world.Owner), gates, "y")
				return a
			})
			if a := api.erase(t, f, world.Token(world.Bob), gates); a.refused != "" {
				t.Errorf("write deletes it: %+v", a)
			}
			if left, _ := readThreads(t, f, world.Token(world.Owner)); len(left) != 1 {
				t.Errorf("left: %+v", left)
			}
		})
	}
}
