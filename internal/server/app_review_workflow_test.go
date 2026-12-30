package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// An App's reviews (card 155, docs/app-writers.md#reviews), over the public
// server. Offline and believed: no recording has an installation token
// writing a review.

const (
	approve        = "APPROVE"
	requestChanges = "REQUEST_CHANGES"
	justComment    = "COMMENT"
	// pending is no event: the review isn't submitted.
	pending = ""

	stateApproved  = "APPROVED"
	stateChanges   = "CHANGES_REQUESTED"
	stateCommented = "COMMENTED"
	statePending   = "PENDING"
	stateDismissed = "DISMISSED"
)

// reviewed is a review as a consumer compares it, with GraphQL's login.
// Submitted is zero for a pending one.
type reviewed struct {
	NodeID, State, Body, Kind, Login, Commit string
	Submitted                                time.Time
}

// reviewAPI is how a consumer writes reviews: one of the two APIs. A review is
// named by its IDs, as a comment is.
type reviewAPI interface {
	commentAPI
	review(t *testing.T, f *fixture, token, repo string, number int, event, body string) (reviewed, answer)
	submit(t *testing.T, f *fixture, token string, r commentID, event, body string) (reviewed, answer)
	edit(t *testing.T, f *fixture, token string, r commentID, body string) (reviewed, answer)
	dismiss(t *testing.T, f *fixture, token string, r commentID, message string) (reviewed, answer)
	discard(t *testing.T, f *fixture, token string, r commentID) (reviewed, answer)
	// inline is review of acme/shop#1 with comments on its diff.
	inline(t *testing.T, f *fixture, token, event, body string, at ...inlineAt) (reviewed, answer)
}

func reviewAPIs() map[string]reviewAPI {
	return map[string]reviewAPI{"REST " + restDefault: restReviews{restDefault}, "REST " + restNext: restReviews{restNext}, "GraphQL": graphReviews{}}
}

// eachReviewAPI runs a test on a world of its own per API.
func eachReviewAPI(t *testing.T, test func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI)) {
	t.Helper()
	for name, api := range reviewAPIs() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			test(t, f, apps, api)
		})
	}
}

type restReviews struct{ restComments }

type restReview struct {
	NodeID    string `json:"node_id"`
	State     string
	Body      string
	User      struct{ Login, Type string }
	Commit    string    `json:"commit_id"`
	Submitted time.Time `json:"submitted_at"`
}

func (r restReview) reviewed() reviewed {
	return reviewed{r.NodeID, r.State, r.Body, r.User.Type, strings.TrimSuffix(r.User.Login, "[bot]"), r.Commit, r.Submitted}
}

func (v restReviews) write(t *testing.T, f *fixture, token, method, path string, body map[string]string) (reviewed, answer) {
	t.Helper()
	sent := ""
	if body != nil {
		for k, val := range body {
			if val == "" && k != "message" {
				delete(body, k) // not sent
			}
		}
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		sent = string(b)
	}
	r := v.send(t, f, token, method, path, sent)
	if a := restAnswer(t, r, http.StatusOK); a.refused != "" {
		return reviewed{}, a
	}
	if strings.Contains(r.body, "performed_via_github_app") {
		t.Errorf("a review names its App: %s", r.body)
	}
	var out restReview
	readerDecode(t, r, http.StatusOK, &out)
	return out.reviewed(), answer{}
}

func (v restReviews) review(t *testing.T, f *fixture, token, repo string, number int, event, body string) (reviewed, answer) {
	t.Helper()
	return v.write(t, f, token, http.MethodPost, fmt.Sprintf("/repos/%s/pulls/%d/reviews", repo, number), map[string]string{"event": event, "body": body})
}

func (v restReviews) submit(t *testing.T, f *fixture, token string, r commentID, event, body string) (reviewed, answer) {
	t.Helper()
	return v.write(t, f, token, http.MethodPost, fmt.Sprintf("%s/reviews/%d/events", shopPull, r.id), map[string]string{"event": event, "body": body})
}

func (v restReviews) edit(t *testing.T, f *fixture, token string, r commentID, body string) (reviewed, answer) {
	t.Helper()
	return v.write(t, f, token, http.MethodPut, fmt.Sprintf("%s/reviews/%d", shopPull, r.id), map[string]string{"body": body})
}

func (v restReviews) dismiss(t *testing.T, f *fixture, token string, r commentID, message string) (reviewed, answer) {
	t.Helper()
	return v.write(t, f, token, http.MethodPut, fmt.Sprintf("%s/reviews/%d/dismissals", shopPull, r.id), map[string]string{"message": message})
}

func (v restReviews) discard(t *testing.T, f *fixture, token string, r commentID) (reviewed, answer) {
	t.Helper()
	return v.write(t, f, token, http.MethodDelete, fmt.Sprintf("%s/reviews/%d", shopPull, r.id), nil)
}

func (v restReviews) inline(t *testing.T, f *fixture, token, event, body string, at ...inlineAt) (reviewed, answer) {
	t.Helper()
	comments := make([]string, len(at))
	for i, a := range at {
		comments[i] = "{" + a.rest() + "}"
	}
	sent := fmt.Sprintf(`"body":%q,"comments":[%s]`, body, strings.Join(comments, ","))
	if event != pending {
		sent += fmt.Sprintf(`,"event":%q`, event)
	}
	r := v.send(t, f, token, http.MethodPost, shopPull+"/reviews", "{"+sent+"}")
	if a := restAnswer(t, r, http.StatusOK); a.refused != "" {
		return reviewed{}, a
	}
	var out restReview
	readerDecode(t, r, http.StatusOK, &out)
	return out.reviewed(), answer{}
}

// graphReviews asks for no commit if it is told that the token reads no contents,
// without which GraphQL refuses a Commit where REST has its SHA (card 328).
type graphReviews struct {
	graphComments
	noContents bool
}

// forToken is an API as a token of what is asked for uses it.
func forToken(api reviewAPI, ask apptest.Ask) reviewAPI {
	if _, graph := api.(graphReviews); graph && ask.Permissions != nil && ask.Permissions["contents"] == "" {
		return graphReviews{noContents: true}
	}
	return api
}

const (
	graphReview         = `{ id state body submittedAt commit { oid } author { __typename login } }`
	graphReviewNoCommit = `{ id state body submittedAt author { __typename login } }`
)

type graphReviewNode struct {
	ID, State, Body string
	SubmittedAt     time.Time
	Commit          struct{ Oid string }
	Author          struct {
		Kind  string `json:"__typename"`
		Login string
	}
}

func (r graphReviewNode) reviewed() reviewed {
	return reviewed{r.ID, r.State, r.Body, r.Author.Kind, r.Author.Login, r.Commit.Oid, r.SubmittedAt}
}

func (g graphReviews) write(t *testing.T, f *fixture, token, field, input string) (reviewed, answer) {
	t.Helper()
	var out struct{ PullRequestReview graphReviewNode }
	wanted := graphReview
	if g.noContents {
		wanted = graphReviewNoCommit
	}
	a := g.send(t, f, token, field, input, `pullRequestReview `+wanted, &out)
	return out.PullRequestReview.reviewed(), a
}

// optional is a review's event and body, each only if there is one.
func optional(event, body string) string {
	out := ""
	if event != "" {
		out += ", event: " + event
	}
	if body != "" {
		out += fmt.Sprintf(", body: %q", body)
	}
	return out
}

func (g graphReviews) review(t *testing.T, f *fixture, token, repo string, number int, event, body string) (reviewed, answer) {
	t.Helper()
	return g.write(t, f, token, "addPullRequestReview", fmt.Sprintf(`pullRequestId: %q`, issueNode(t, f, repo, number))+optional(event, body))
}

func (g graphReviews) submit(t *testing.T, f *fixture, token string, r commentID, event, body string) (reviewed, answer) {
	t.Helper()
	return g.write(t, f, token, "submitPullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q`, r.node)+optional(event, body))
}

func (g graphReviews) edit(t *testing.T, f *fixture, token string, r commentID, body string) (reviewed, answer) {
	t.Helper()
	return g.write(t, f, token, "updatePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, body: %q`, r.node, body))
}

func (g graphReviews) dismiss(t *testing.T, f *fixture, token string, r commentID, message string) (reviewed, answer) {
	t.Helper()
	return g.write(t, f, token, "dismissPullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q, message: %q`, r.node, message))
}

func (g graphReviews) discard(t *testing.T, f *fixture, token string, r commentID) (reviewed, answer) {
	t.Helper()
	// Not its commit, which GraphQL looks up when the review is gone, whoever
	// asks (tasks/backlog/deleted-review-payload.md).
	var out struct{ PullRequestReview graphReviewNode }
	a := g.send(t, f, token, "deletePullRequestReview", fmt.Sprintf(`pullRequestReviewId: %q`, r.node), `pullRequestReview `+graphReviewNoCommit, &out)
	return out.PullRequestReview.reviewed(), a
}

func (g graphReviews) inline(t *testing.T, f *fixture, token, event, body string, at ...inlineAt) (reviewed, answer) {
	t.Helper()
	pull := issueNode(t, f, world.RepoShop, 1)
	threads := make([]string, len(at))
	for i, a := range at {
		threads[i] = "{" + a.graph() + "}"
	}
	r, a := g.write(t, f, token, "addPullRequestReview", fmt.Sprintf(`pullRequestId: %q, threads: [%s]`, pull, strings.Join(threads, ", "))+optional(event, body))
	if a.refused == "" || !slices.Equal(at, []inlineAt{{Line: 5}}) {
		return r, a
	}
	// The deprecated comments are the same input by another name, line 5 the
	// fourth position.
	twintest.WantNothingAppended(t, f.twin, func() {
		if _, old := g.write(t, f, token, "addPullRequestReview", fmt.Sprintf(`pullRequestId: %q, comments: [{path: "price.go", position: 4, body: "x"}]`, pull)+optional(event, body)); old != a {
			t.Errorf("with comments: %+v, with threads: %+v", old, a)
		}
	})
	return r, a
}

// standing is what acme/shop#1's reviews come to, as a consumer reads them.
type standing struct {
	Reviews []reviewed
	// Latest and Opinions are GraphQL's latestReviews and
	// latestOpinionatedReviews, as "login STATE", sorted.
	Latest, Opinions []string
	Decision, Merge  string
	Asked            []string
}

// readReviews is acme/shop#1's standing, whose reviews both REST versions and
// GraphQL must read alike, each also by its own ID.
func readReviews(t *testing.T, f *fixture, token string) standing {
	t.Helper()
	type nodes struct{ Nodes []graphReviewNode }
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewDecision                                   *string
				MergeStateStatus                                 string
				Reviews, LatestReviews, LatestOpinionatedReviews nodes
				ReviewRequests                                   struct {
					Nodes []struct{ RequestedReviewer struct{ Login string } }
				}
			}
		}
	}
	syncQueryAs(t, f, token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { reviewDecision mergeStateStatus
		reviews(first: 50) { nodes `+graphReview+` } latestReviews(first: 50) { nodes `+graphReview+` } latestOpinionatedReviews(first: 50) { nodes `+graphReview+` }
		reviewRequests(first: 50) { nodes { requestedReviewer { ... on User { login } } } } } } }`, nil, &data)
	pr := data.Repository.PullRequest
	out := standing{Merge: pr.MergeStateStatus}
	if pr.ReviewDecision != nil {
		out.Decision = *pr.ReviewDecision
	}
	for _, r := range pr.Reviews.Nodes {
		out.Reviews = append(out.Reviews, r.reviewed())
	}
	out.Latest, out.Opinions = briefly(pr.LatestReviews.Nodes), briefly(pr.LatestOpinionatedReviews.Nodes)
	for _, q := range pr.ReviewRequests.Nodes {
		out.Asked = append(out.Asked, q.RequestedReviewer.Login)
	}
	for _, version := range []string{restDefault, restNext} {
		rest, asked := restStanding(t, f, token, version)
		if !reflect.DeepEqual(rest, out.Reviews) {
			t.Errorf("REST %s reads %+v\nGraphQL reads %+v", version, rest, out.Reviews)
		}
		if !slices.Equal(asked, out.Asked) {
			t.Errorf("REST %s asks %v, GraphQL %v", version, asked, out.Asked)
		}
	}
	return out
}

// briefly is reviews as "login STATE", sorted.
func briefly(of []graphReviewNode) []string {
	all := make([]string, len(of))
	for i, r := range of {
		all[i] = r.Author.Login + " " + r.State
	}
	slices.Sort(all)
	return all
}

// restStanding is acme/shop#1's reviews, each also read by its own ID, and
// who is asked, over a REST version.
func restStanding(t *testing.T, f *fixture, token, version string) (reviews []reviewed, asked []string) {
	t.Helper()
	get := func(path string, into any) {
		readerDecode(t, restComments(version).send(t, f, token, http.MethodGet, path, ""), http.StatusOK, into)
	}
	var list []struct {
		restReview
		ID int64
	}
	get(shopPull+"/reviews", &list)
	for _, r := range list {
		reviews = append(reviews, r.reviewed())
		var one restReview
		get(fmt.Sprintf("%s/reviews/%d", shopPull, r.ID), &one)
		if one != r.restReview {
			t.Errorf("REST %s: review %d alone is %+v, listed %+v", version, r.ID, one, r.restReview)
		}
	}
	var requested struct{ Users []struct{ Login string } }
	get(shopPull+"/requested_reviewers", &requested)
	for _, u := range requested.Users {
		asked = append(asked, u.Login)
	}
	return reviews, asked
}

// reviewID is a review's IDs, looked up as a viewer who sees it.
func reviewID(t *testing.T, f *fixture, token, node string) commentID {
	t.Helper()
	var list []struct {
		ID     int64
		NodeID string `json:"node_id"`
	}
	readerDecode(t, f.do(http.MethodGet, shopPull+"/reviews", token, ""), http.StatusOK, &list)
	for _, r := range list {
		if r.NodeID == node {
			return commentID{node, r.ID}
		}
	}
	t.Fatalf("no review %q in %+v", node, list)
	return commentID{}
}

// accepted runs a write with a token, which must append one event, by the App's
// bot through its installation. The token is made before the write is watched.
func accepted[T any](t *testing.T, f *fixture, slug, token string, write func(token string) (T, answer)) (T, time.Time) {
	t.Helper()
	var r T
	var a answer
	evs := twintest.Appended(t, f.twin, func() { r, a = write(token) })
	if a.refused != "" || len(evs) != 1 || evs[0].Actor != slug+"[bot]" || evs[0].Installation == 0 {
		t.Fatalf("answered %+v, and appended %+v: want one event by %s[bot]", a, evs, slug)
	}
	return r, evs[0].At
}

// told tells a review of acme/shop#1 by the actor, and is its IDs as they see
// it (who must be a person, or an App whose token is given).
func told(t *testing.T, f *fixture, actor, token string, review eventlog.Payload) commentID {
	t.Helper()
	f.tell(eventlog.By(actor, review))
	all := readReviews(t, f, token).Reviews
	return reviewID(t, f, token, all[len(all)-1].NodeID)
}

// shopHead is acme/shop#1's head.
func shopHead(t *testing.T, f *fixture) string {
	t.Helper()
	var pull struct{ Head struct{ SHA string } }
	readerDecode(t, f.do(http.MethodGet, shopPull, world.Token(world.Owner), ""), http.StatusOK, &pull)
	return pull.Head.SHA
}

const (

	// Words of the refusals App reviews have of their own.
	needsContents = "without contents:write on both the token and its installation"
	notLet        = "GitHub's answer to dismissing a review without being one of those the rule lets"
	noApproval    = "an approval by an App's installation token without contents:write"
	noObjection   = "a request for changes by an App's installation token without contents:write"
	narrowedToken = "whose contents permission is narrowed below its installation's"
)

// pushShop has alice push a file to acme/shop#1.
func pushShop(file string) []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/shop", Branch: "bulk-discount", Commits: []prdomain.PushedCommit{{Message: "Round down", Files: []prdomain.File{{Path: file + ".go", Content: "package shop\n"}}}}})}
}

func askTeam() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/shop", Permission: orgdomain.Read}),
		eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/shop", Number: 1, Team: "engineering"}),
	}
}

// reviewRule gives a branch of acme/shop, which has no rule, one of reviews.
func reviewRule(branch string, approvals int, stale bool) []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: branch, Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: approvals, DismissStale: stale}}})}
}

// dismissals are acme/shop#1's dismissals over REST, as "actor: message",
// and over GraphQL's timeline.
func dismissals(t *testing.T, f *fixture) (rest, graph []string) {
	t.Helper()
	var events []struct {
		Event     string
		Actor     struct{ Login string }
		Dismissed struct {
			State   string
			Message string `json:"dismissal_message"`
		} `json:"dismissed_review"`
	}
	owner := world.Token(world.Owner)
	readerDecode(t, f.do(http.MethodGet, "/repos/acme/shop/issues/1/events?per_page=100", owner, ""), http.StatusOK, &events)
	for _, ev := range events {
		if ev.Event == "review_dismissed" {
			rest = append(rest, strings.TrimSuffix(ev.Actor.Login, "[bot]")+" "+strings.ToUpper(ev.Dismissed.State)+": "+ev.Dismissed.Message)
		}
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				TimelineItems struct {
					Nodes []struct {
						Actor               struct{ Login string }
						PreviousReviewState string
						DismissalMessage    *string
					}
				}
			}
		}
	}
	syncQueryAs(t, f, owner, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { timelineItems(first: 50, itemTypes: [REVIEW_DISMISSED_EVENT]) { nodes { ... on ReviewDismissedEvent { actor { login } previousReviewState dismissalMessage } } } } } }`, nil, &data)
	for _, n := range data.Repository.PullRequest.TimelineItems.Nodes {
		message := ""
		if n.DismissalMessage != nil {
			message = *n.DismissalMessage
		}
		graph = append(graph, n.Actor.Login+" "+n.PreviousReviewState+": "+message)
	}
	return rest, graph
}

func wantDismissals(t *testing.T, f *fixture, want ...string) {
	t.Helper()
	if rest, graph := dismissals(t, f); !slices.Equal(rest, want) || !slices.Equal(graph, want) {
		t.Errorf("the dismissals: REST %q, GraphQL %q, want %q", rest, graph, want)
	}
}

// wantStanding asserts what acme/shop#1's reviews come to. The story's own
// review is dana's comment, and bob is still asked: no App's review is his.
func wantStanding(t *testing.T, f *fixture, decision string, latest, opinions []string) standing {
	t.Helper()
	got := readReviews(t, f, world.Token(world.Owner))
	latest = append([]string{"dana COMMENTED"}, latest...)
	slices.Sort(latest)
	slices.Sort(opinions)
	if got.Decision != decision || !slices.Equal(got.Latest, latest) || !slices.Equal(got.Opinions, opinions) || !slices.Equal(got.Asked, []string{world.Bob}) {
		t.Errorf("%q, latest %q, opinions %q, asked %q\nwant %q, %q, %q and bob", got.Decision, got.Latest, got.Opinions, got.Asked, decision, latest, opinions)
	}
	return got
}

// TestAppReviewSubmission: two Apps review at once, again and again, with a
// new token each time. Every review keeps its state, author, commit and time
// on both APIs; the latest verdict of the App that can push decides, a comment
// changes nothing, and nobody's review request ends.
func TestAppReviewSubmission(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		head := shopHead(t, f)
		tokens := make([]string, 0, 7)
		want := readReviews(t, f, world.Token(world.Owner)).Reviews
		for _, c := range []struct {
			app, event, body, state, decision string
			latest, opinions                  []string
		}{
			{world.Gate, justComment, "one", stateCommented, "", []string{"gate COMMENTED"}, nil},
			{world.Mender, approve, "", stateApproved, stateApproved, []string{"gate COMMENTED", "mender APPROVED"}, []string{"mender APPROVED"}},
			{world.Mender, justComment, "two", stateCommented, stateApproved, []string{"gate COMMENTED", "mender COMMENTED"}, []string{"mender APPROVED"}},
			{world.Gate, justComment, "three", stateCommented, stateApproved, []string{"gate COMMENTED", "mender COMMENTED"}, []string{"mender APPROVED"}},
			{world.Mender, requestChanges, "four", stateChanges, stateChanges, []string{"gate COMMENTED", "mender CHANGES_REQUESTED"}, []string{"mender CHANGES_REQUESTED"}},
			{world.Critic, justComment, "five", stateCommented, stateChanges, []string{"critic COMMENTED", "gate COMMENTED", "mender CHANGES_REQUESTED"}, []string{"mender CHANGES_REQUESTED"}},
			{world.Mender, approve, "six", stateApproved, stateApproved, []string{"critic COMMENTED", "gate COMMENTED", "mender APPROVED"}, []string{"mender APPROVED"}},
		} {
			token := apps.Token(c.app, world.Org, apptest.Ask{}).Token
			tokens = append(tokens, token)
			got, at := accepted(t, f, c.app, token, func(token string) (reviewed, answer) {
				return api.review(t, f, token, world.RepoShop, 1, c.event, c.body)
			})
			if w := (reviewed{got.NodeID, c.state, c.body, "Bot", c.app, head, at}); got != w {
				t.Errorf("answered %+v, want %+v", got, w)
			}
			want = append(want, got)
			if now := wantStanding(t, f, c.decision, c.latest, c.opinions); !reflect.DeepEqual(now.Reviews, want) || now.Merge != "CLEAN" {
				t.Errorf("read back %+v, %s\nwant %+v, CLEAN", now.Reviews, now.Merge, want)
			}
		}
		if rest, graph := timelineReviews(t, f); !reflect.DeepEqual(rest, want) || !reflect.DeepEqual(graph, want) {
			t.Errorf("the timeline's reviews: REST %+v\nGraphQL %+v\nwant %+v", rest, graph, want)
		}
		checkReviewTokens(t, f, tokens)
	})
}

// timelineReviews are the reviews in acme/shop#1's timeline, on both APIs.
func timelineReviews(t *testing.T, f *fixture) (rest, graph []reviewed) {
	t.Helper()
	owner := world.Token(world.Owner)
	var items []struct {
		restReview
		Event string
	}
	readerDecode(t, f.do(http.MethodGet, "/repos/acme/shop/issues/1/timeline?per_page=100", owner, ""), http.StatusOK, &items)
	for _, it := range items {
		if it.Event == "reviewed" {
			it.State = strings.ToUpper(it.State) // the timeline's are in lower case
			rest = append(rest, it.reviewed())
		}
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				TimelineItems struct{ Nodes []graphReviewNode }
			}
		}
	}
	syncQueryAs(t, f, owner, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { timelineItems(first: 50, itemTypes: [PULL_REQUEST_REVIEW]) { nodes { ... on PullRequestReview `+graphReview+` } } } } }`, nil, &data)
	for _, n := range data.Repository.PullRequest.TimelineItems.Nodes {
		graph = append(graph, n.reviewed())
	}
	return rest, graph
}

// checkReviewTokens revokes the tokens that wrote, which no write says.
func checkReviewTokens(t *testing.T, f *fixture, tokens []string) {
	t.Helper()
	for _, tok := range tokens {
		if r := f.do(http.MethodDelete, "/installation/token", tok, ""); r.status != http.StatusNoContent {
			t.Fatalf("revoke: %d %s", r.status, r.body)
		}
	}
	for _, ev := range f.wrote("review_") {
		if said := fmt.Sprintf("%+v", ev); strings.Contains(said, "ghs_") {
			t.Errorf("a review's write holds a token: %s", said)
		}
	}
}

// wantHidden asserts nobody but its App reads a pending review: not the other
// Apps given, nor any person.
func wantHidden(t *testing.T, f *fixture, id commentID, others map[string]string) {
	t.Helper()
	for name, login := range map[string]string{
		"the pull request's author": world.Alice, "who is asked": world.Bob, "the owner": world.Owner, "a reader": world.Dana,
	} {
		others[name] = world.Token(login)
	}
	for name, other := range others {
		if got := readReviews(t, f, other).Reviews; len(got) != 1 {
			t.Errorf("%s reads %+v", name, got)
		}
	}
	others["an outsider"] = world.Token(world.Erin)
	for name, other := range others {
		if r := f.do(http.MethodGet, fmt.Sprintf("%s/reviews/%d", shopPull, id.id), other, ""); r.status != http.StatusNotFound {
			t.Errorf("%s gets the pending review: %d %s", name, r.status, r.body)
		}
		if r := f.query(other, fmt.Sprintf(`{ node(id: %q) { id } }`, id.node)); !strings.Contains(r.body, `"NOT_FOUND"`) {
			t.Errorf("%s gets the pending review's node: %s", name, r.body)
		}
	}
}

// startDraft starts mender's pending review of acme/shop#1 with one token, and
// finds it with another.
func startDraft(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) (reviewed, commentID) {
	t.Helper()
	token := func() string { return apps.Token(world.Mender, world.Org, apptest.Ask{}).Token }
	r, _ := accepted(t, f, world.Mender, token(), func(token string) (reviewed, answer) {
		return api.review(t, f, token, world.RepoShop, 1, pending, "a draft")
	})
	if w := (reviewed{NodeID: r.NodeID, State: statePending, Body: "a draft", Kind: "Bot", Login: world.Mender, Commit: shopHead(t, f)}); r != w {
		t.Errorf("started %+v, want %+v", r, w)
	}
	return r, reviewID(t, f, token(), r.NodeID)
}

// TestAppPendingReview: a pending review is its App's, whichever token made
// it, and nobody else's to see, submit or discard. Submitted, it is the same
// review, with its ID and commit.
func TestAppPendingReview(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		token := func(slug string) string { return apps.Token(slug, world.Org, apptest.Ask{}).Token }
		mender := token(world.Mender)
		head := shopHead(t, f)
		first, id := startDraft(t, f, apps, api)
		if got := readReviews(t, f, token(world.Mender)).Reviews; len(got) != 2 || got[1] != first {
			t.Errorf("a fresh token reads %+v, want %+v last", got, first)
		}
		wantHidden(t, f, id, map[string]string{"another App": token(world.Critic), "another App, reading": token(world.Watcher)})
		for _, other := range []string{token(world.Critic), world.Token(world.Owner)} {
			wantRefusal(t, f, api, kindHidden, "", func() answer { _, a := api.submit(t, f, other, id, justComment, "x"); return a })
			wantRefusal(t, f, api, kindHidden, "", func() answer { _, a := api.edit(t, f, other, id, "x"); return a })
			wantRefusal(t, f, api, kindHidden, "", func() answer { _, a := api.discard(t, f, other, id); return a })
		}
		wantRefusal(t, f, api, kindUnsupported, "with a pending review", func() answer {
			_, a := api.review(t, f, mender, world.RepoShop, 1, pending, "x")
			return a
		})
		wantRefusal(t, f, api, kindUnsupported, "pending review's body", func() answer { _, a := api.edit(t, f, mender, id, "x"); return a })

		// Submitted by a third token: the same review, now everyone's.
		got, at := accepted(t, f, world.Mender, token(world.Mender), func(token string) (reviewed, answer) {
			return api.submit(t, f, token, id, requestChanges, "")
		})
		if w := (reviewed{first.NodeID, stateChanges, "a draft", "Bot", world.Mender, head, at}); got != w {
			t.Errorf("submitted %+v, want %+v", got, w)
		}
		all := wantStanding(t, f, stateChanges, []string{"mender CHANGES_REQUESTED"}, []string{"mender CHANGES_REQUESTED"}).Reviews
		if all[len(all)-1] != got {
			t.Errorf("read back %+v, want %+v", all, got)
		}
		wantRefusal(t, f, api, kindUnsupported, "already submitted", func() answer {
			_, a := api.submit(t, f, mender, id, approve, "x")
			return a
		})
		wantRefusal(t, f, api, kindUnsupported, "deleting a submitted review", func() answer { _, a := api.discard(t, f, mender, id); return a })
	})
}

// TestAppPendingReviewDiscarded: discarded, a pending review is gone for its
// App too. A push after it started leaves it on the old commit, when it can be
// discarded and not submitted, as a person's.
func TestAppPendingReviewDiscarded(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		mender := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
		head, before := shopHead(t, f), readReviews(t, f, mender)
		second, id := startDraft(t, f, apps, api)
		f.tell(pushShop("round")...)
		wantRefusal(t, f, api, kindUnsupported, "an earlier commit than the head", func() answer {
			_, a := api.submit(t, f, mender, id, justComment, "x")
			return a
		})
		was, _ := accepted(t, f, world.Mender, mender, func(token string) (reviewed, answer) { return api.discard(t, f, token, id) })
		if _, graph := api.(graphReviews); graph {
			was.Commit = head // not in its answer
		}
		if was != second || second.Commit != head {
			t.Errorf("discarded %+v, want it as it was, %+v on %s", was, second, head)
		}
		if got := readReviews(t, f, mender); !reflect.DeepEqual(got, before) {
			t.Errorf("after discarding it, its App reads %+v, want %+v", got, before)
		}
		third, _ := startDraft(t, f, apps, api)
		if third.NodeID == second.NodeID || third.Commit == head {
			t.Errorf("started again: %+v after %+v", third, second)
		}
	})
}

// TestAppReviewEdit: an App edits its own submitted review with any token, and
// another actor's never: that is refused by name, whatever the App may do.
func TestAppReviewEdit(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		token := func(slug string) string { return apps.Token(slug, world.Org, apptest.Ask{}).Token }
		was, _ := accepted(t, f, world.Gate, token(world.Gate), func(token string) (reviewed, answer) {
			return api.review(t, f, token, world.RepoShop, 1, justComment, "one")
		})
		id := reviewID(t, f, token(world.Gate), was.NodeID)
		got, _ := accepted(t, f, world.Gate, token(world.Gate), func(token string) (reviewed, answer) { return api.edit(t, f, token, id, "two") })
		was.Body = "two"
		if all := readReviews(t, f, world.Token(world.Bob)).Reviews; got != was || all[len(all)-1] != was {
			t.Errorf("edited %+v, read back %+v, want %+v", got, all, was)
		}
		danas := reviewID(t, f, token(world.Gate), readReviews(t, f, token(world.Gate)).Reviews[0].NodeID)
		for _, c := range []struct {
			token string
			on    commentID
			body  string
			words string
		}{
			{token(world.Critic), id, "x", "someone else's review"},
			{token(world.Mender), id, "x", "someone else's review"},
			{token(world.Mender), danas, "x", "someone else's review"},
			{world.Token(world.Owner), id, "x", "someone else's review"}, // a person's answer, as before
		} {
			wantRefusal(t, f, api, kindUnsupported, c.words, func() answer { _, a := api.edit(t, f, c.token, c.on, c.body); return a })
		}
	})
}

// TestAppReviewDismissal: an App that can push dismisses its own verdict and
// others', with a reason, and the event has its bot as the actor. No push and
// no rule is involved: TestAppReviewStale has those.
func TestAppReviewDismissal(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		token := func(slug string) string { return apps.Token(slug, world.Org, apptest.Ask{}).Token }
		mender, gate := token(world.Mender), token(world.Gate)
		was, _ := accepted(t, f, world.Mender, token(world.Mender), func(token string) (reviewed, answer) {
			return api.review(t, f, token, world.RepoShop, 1, requestChanges, "no")
		})
		own := reviewID(t, f, token(world.Mender), was.NodeID)
		wantRefusal(t, f, api, kindUnsupported, "blank message", func() answer { _, a := api.dismiss(t, f, mender, own, " "); return a })
		wantRefusal(t, f, api, kindUnsupported, needsContents, func() answer { _, a := api.dismiss(t, f, gate, own, "x"); return a })
		got, _ := accepted(t, f, world.Mender, token(world.Mender), func(token string) (reviewed, answer) { return api.dismiss(t, f, token, own, "Fixed") })
		was.State = stateDismissed
		if got != was {
			t.Errorf("dismissed %+v, want %+v", got, was)
		}
		all := wantStanding(t, f, "", []string{"mender DISMISSED"}, nil).Reviews
		if all[len(all)-1] != was {
			t.Errorf("read back %+v, want %+v", all, was)
		}
		wantDismissals(t, f, "mender CHANGES_REQUESTED: Fixed")
		wantRefusal(t, f, api, kindUnsupported, "already dismissed", func() answer { _, a := api.dismiss(t, f, mender, own, "x"); return a })
		danas := reviewID(t, f, token(world.Mender), all[0].NodeID)
		wantRefusal(t, f, api, kindUnsupported, "comment-only", func() answer { _, a := api.dismiss(t, f, mender, danas, "x"); return a })

		owens := told(t, f, world.Owner, world.Token(world.Owner), prdomain.ReviewSubmitted{Repo: world.RepoShop, Number: 1, State: prdomain.Approved})
		if got, _ := accepted(t, f, world.Mender, token(world.Mender), func(token string) (reviewed, answer) { return api.dismiss(t, f, token, owens, "Too soon") }); got.Login != world.Owner || got.State != stateDismissed {
			t.Errorf("a person's, dismissed: %+v", got)
		}
		wantStanding(t, f, "", []string{"mender DISMISSED", "owen DISMISSED"}, nil)
		wantDismissals(t, f, "mender CHANGES_REQUESTED: Fixed", "mender APPROVED: Too soon")
		checkReviewTokens(t, f, nil)
	})
}

// TestAppReviewDismissedByPeople: a person dismisses a bot's verdict by the
// rule for anyone's: write may, read may not.
func TestAppReviewDismissedByPeople(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		mender := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
		was, _ := accepted(t, f, world.Mender, mender, func(token string) (reviewed, answer) {
			return api.review(t, f, token, world.RepoShop, 1, approve, "")
		})
		id := reviewID(t, f, mender, was.NodeID)
		wantRefusal(t, f, api, kindUnsupported, "dismissing a review without write", func() answer { _, a := api.dismiss(t, f, world.Token(world.Dana), id, "x"); return a })
		if got, a := api.dismiss(t, f, world.Token(world.Bob), id, "Not yet"); a.refused != "" || got.State != stateDismissed || got.Login != world.Mender {
			t.Errorf("bob dismisses it: %+v, %+v", got, a)
		}
		wantStanding(t, f, "", []string{"mender DISMISSED"}, nil)
		wantDismissals(t, f, "bob APPROVED: Not yet")
	})
}

// TestAppReviewStale: a push leaves an App's approval standing on its old
// commit, unless a rule that came since dismisses stale ones. That dismissal
// is the push's, not the App's: its actor pushed, and gave no reason.
func TestAppReviewStale(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		mender := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
		was, _ := accepted(t, f, world.Mender, mender, func(token string) (reviewed, answer) {
			return api.review(t, f, token, world.RepoShop, 1, approve, "")
		})
		f.tell(pushShop("round")...)
		all := wantStanding(t, f, stateApproved, []string{"mender APPROVED"}, []string{"mender APPROVED"}).Reviews
		if all[len(all)-1] != was || was.Commit == shopHead(t, f) {
			t.Errorf("after a push: %+v, want %+v", all, was)
		}
		wantDismissals(t, f)
		f.tell(reviewRule("main", 0, true)...)
		f.tell(pushShop("again")...)
		wantStanding(t, f, "", []string{"mender DISMISSED"}, nil)
		wantDismissals(t, f, "alice APPROVED: ")
	})
}

// steward is an App the repository's role calls an admin, without
// contents:write, and stewardApp its registration and installation.
const steward = "steward"

func stewardApp() []eventlog.Draft {
	const grants = `"permissions":{"metadata":"read","contents":"read","administration":"write","pull_requests":"write"}`
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "steward", Name: "Steward", Owner: "acme", ClientID: world.WriterClientID(steward), URL: "https://acme.test/steward", PublicKey: appkey.PublicPEM(appkey.For(steward)), Permissions: map[string]string{"administration": "write", "contents": "read", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "steward", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "contents": "read", "metadata": "read", "pull_requests": "write"}}),
	}
}

// TestAppVerdictRefusals: a verdict whose effect isn't known is refused by
// name, sent at once or for a pending review, and so is a dismissal where who
// may isn't known; a comment by the same token isn't. Threads in the review
// change none of it. The API is what asks the token: its installation could.
func TestAppVerdictRefusals(t *testing.T) {
	t.Parallel()
	narrowed := apptest.Ask{Permissions: map[string]string{"pull_requests": "write", "contents": "read"}}
	away := apptest.Ask{Permissions: map[string]string{"pull_requests": "write"}}
	one, none := []eventlog.Draft{eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: false}}})}, []eventlog.Draft{eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{DismissStale: true}}})}
	bobs := []eventlog.Draft{eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, Dismissers: &prdomain.ActorList{Users: []string{"bob"}}}}})}
	for _, c := range []struct {
		name, app string
		ask       apptest.Ask
		then      []eventlog.Draft // told first
		// How each is refused; "" if it isn't.
		approval, objection, dismissal string
	}{
		{"contents:read", world.Gate, apptest.Ask{}, nil, noApproval, noObjection, needsContents},
		{"contents:read, approvals required", world.Gate, apptest.Ask{}, one, "", noObjection, needsContents},
		{"contents:read, a rule that needs none", world.Gate, apptest.Ask{}, none, noApproval, noObjection, needsContents},
		{"contents narrowed to read", world.Mender, narrowed, nil, narrowedToken, narrowedToken, needsContents},
		{"contents narrowed to read, approvals required", world.Mender, narrowed, one, narrowedToken, narrowedToken, needsContents},
		{"contents narrowed away", world.Mender, away, nil, narrowedToken, narrowedToken, needsContents},
		{"contents:read narrowed away, approvals required", world.Gate, away, one, narrowedToken, narrowedToken, needsContents},
		{"contents:read with administration:write", steward, apptest.Ask{}, stewardApp(), noApproval, noObjection, needsContents},
		{"… approvals required", steward, apptest.Ask{}, append(stewardApp(), one...), noApproval, noObjection, needsContents},
		{"contents:write, approvals required", world.Mender, apptest.Ask{}, one, "", "", ""},
		{"contents:write, a rule that needs none", world.Mender, apptest.Ask{}, none, "", "", ""},
		{"contents:write, a rule that lets bob dismiss", world.Mender, apptest.Ask{}, bobs, "", "", notLet},
		{"contents:read, the same", world.Gate, apptest.Ask{}, bobs, "", noObjection, needsContents},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
				owens := told(t, f, world.Owner, world.Token(world.Owner), prdomain.ReviewSubmitted{Repo: world.RepoShop, Number: 1, State: prdomain.Approved})
				if c.then != nil {
					f.tell(c.then...)
				}
				token, api := apps.Token(c.app, world.Org, c.ask).Token, forToken(api, c.ask)
				refused := func(words string, write func() (reviewed, answer)) {
					t.Helper()
					if words == "" {
						return // TestAppVerdictCounts and TestAppDismissalUnderARule have what is accepted
					}
					wantRefusal(t, f, api, kindUnsupported, words, func() answer { _, a := write(); return a })
				}
				verdicts := map[string]string{approve: c.approval, requestChanges: c.objection}
				for event, words := range verdicts {
					refused(words, func() (reviewed, answer) { return api.review(t, f, token, world.RepoShop, 1, event, "x") })
					refused(words, func() (reviewed, answer) { return api.inline(t, f, token, event, "x", inlineAt{Line: 5}) })
				}
				refused(c.dismissal, func() (reviewed, answer) { return api.dismiss(t, f, token, owens, "x") })
				draft, _ := accepted(t, f, c.app, token, func(token string) (reviewed, answer) {
					return api.inline(t, f, token, pending, "x", inlineAt{Line: 5})
				})
				id := reviewID(t, f, token, draft.NodeID)
				for event, words := range verdicts {
					refused(words, func() (reviewed, answer) { return api.submit(t, f, token, id, event, "x") })
				}
				before := readReviews(t, f, world.Token(world.Owner)).Decision
				if got, _ := accepted(t, f, c.app, token, func(token string) (reviewed, answer) { return api.submit(t, f, token, id, justComment, "x") }); got.State != stateCommented {
					t.Errorf("a comment: %+v", got)
				}
				if after := readReviews(t, f, world.Token(world.Owner)).Decision; after != before {
					t.Errorf("the comment turned %q into %q", before, after)
				}
			})
		})
	}
}

// TestAppDismissalUnderARule: an App with contents:write dismisses an approval
// where the rule doesn't say who may, or names it; the approval stops counting.
func TestAppDismissalUnderARule(t *testing.T) {
	t.Parallel()
	for name, dismissers := range map[string]*prdomain.ActorList{
		"nobody named": nil,
		"named":        {Apps: []string{"mender"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
				f.tell(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, Dismissers: dismissers}}}))
				owen := world.Token(world.Owner)
				owens := told(t, f, world.Owner, owen, prdomain.ReviewSubmitted{Repo: world.RepoShop, Number: 1, State: prdomain.Approved})
				if got := readReviews(t, f, owen).Decision; got != stateApproved {
					t.Fatalf("approved by owen: %q", got)
				}
				got, _ := accepted(t, f, world.Mender, apps.Token(world.Mender, world.Org, apptest.Ask{}).Token,
					func(token string) (reviewed, answer) { return api.dismiss(t, f, token, owens, "Out of date") })
				if got.State != stateDismissed || readReviews(t, f, owen).Decision != "REVIEW_REQUIRED" {
					t.Errorf("mender dismisses it: %+v", got)
				}
			})
		})
	}
}

// TestAppReviewRefusals: the cases that refuse an App every review alike.
func TestAppReviewRefusals(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		ask := func(slug string, ask apptest.Ask) string { return apps.Token(slug, world.Org, ask).Token }
		mender, gate := ask(world.Mender, apptest.Ask{}), ask(world.Gate, apptest.Ask{})
		review := func(token, repo string, number int, event string) func() answer {
			return func() answer { _, a := api.review(t, f, token, repo, number, event, "x"); return a }
		}
		for _, c := range []struct {
			name, token, repo, kind string
		}{
			{"a reader", ask(world.Watcher, apptest.Ask{}), world.RepoShop, kindNoGrant},
			{"public, narrowed away", ask(world.Mender, apptest.Ask{Repositories: []string{"shop"}}), world.RepoAPI, kindNoGrant},
			{"public, not selected", mender, world.RepoSite, kindNoGrant},
			{"private, not selected", mender, world.RepoVault, kindHidden},
		} {
			for _, event := range []string{justComment, approve, pending} {
				t.Run(c.name+" "+event, func(t *testing.T) { wantRefusal(t, f, api, c.kind, "", review(c.token, c.repo, 1, event)) })
			}
		}

		// The App's own pull request: a person's refusal, whatever its contents.
		f.tell(eventlog.By("mender[bot]", prdomain.PROpened{Repo: "acme/shop", Title: "Release", Base: "main", Head: "release"}))
		const own = 3
		narrowed := ask(world.Mender, apptest.Ask{Permissions: map[string]string{"pull_requests": "write"}})
		twintest.WantNothingAppended(t, f.twin, func() {
			for _, token := range []string{mender, narrowed} {
				a := review(token, world.RepoShop, own, approve)()
				if want := (answer{"422", "Unprocessable Entity"}); a != want && a != (answer{"UNPROCESSABLE", "Review Can not approve your own pull request"}) {
					t.Errorf("approving its own pull request: %+v", a)
				}
				if a := review(token, world.RepoShop, own, requestChanges)(); a.refused != "501" && a.refused != "UNPROCESSABLE" {
					t.Errorf("requesting changes on its own pull request: %+v", a)
				}
			}
		})
		if _, a := api.review(t, f, mender, world.RepoShop, own, justComment, "x"); a.refused != "" {
			t.Errorf("commenting on its own pull request: %+v", a)
		}

		draft, _ := accepted(t, f, world.Mender, mender, func(token string) (reviewed, answer) {
			return api.review(t, f, token, world.RepoShop, 1, pending, "x")
		})
		id := reviewID(t, f, mender, draft.NodeID)

		f.tell(eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/shop", Number: 1}))
		wantRefusal(t, f, api, kindUnsupported, "locked conversation", review(gate, world.RepoShop, 1, justComment))
		wantRefusal(t, f, api, kindUnsupported, "locked conversation", func() answer { _, a := api.discard(t, f, mender, id); return a })
	})
}

// TestAppReviewPeople: the App cases don't refuse a person: a verdict and a
// dismissal under a review rule, by a member with write, and an approval with
// a thread by one with read.
func TestAppReviewPeople(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, _ apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		f.tell(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: false}}}))
		bob := world.Token(world.Bob)
		got, a := api.review(t, f, bob, world.RepoShop, 1, approve, "")
		if a.refused != "" || readReviews(t, f, bob).Decision != stateApproved {
			t.Errorf("bob's approval: %+v, %+v", got, a)
		}
		if got, a := api.dismiss(t, f, bob, reviewID(t, f, bob, got.NodeID), "Too soon"); a.refused != "" || got.State != stateDismissed {
			t.Errorf("bob dismisses it: %+v, %+v", got, a)
		}
		if _, a := api.inline(t, f, world.Token(world.Dana), pending, "x", inlineAt{Line: 5}); a.refused != "" {
			t.Errorf("dana's draft with a thread: %+v", a)
		}
	})
}
