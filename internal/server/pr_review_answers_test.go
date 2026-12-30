package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The ways to submit a review, side by side (climb): REST's pulls/create-review and
// GraphQL's addPullRequestReview for a new one, REST's pulls/submit-review and GraphQL's
// submitPullRequestReview for one pending. A refused one appends nothing. Which answers are captured and which believed:
// docs/rest-pull-requests.md#writes and docs/graphql-pull-requests.md#reviews.

func reviewCreateWays() []updateWay {
	return []updateWay{
		{name: "pulls/create-review", send: func(c lifecycleClient, number int, body string) string {
			return c.restWrite(http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/%d/reviews", number), body)
		}},
		mutated("addPullRequestReview", "pullRequestId"),
	}
}

// reviewSubmitWays name the review, or for the last way the pull request alone. What the
// first two send starts with whose review it is, the last that person has on the pull
// request, or nobody's for one that isn't there.
func reviewSubmitWays() []updateWay {
	byPull := mutated("submitPullRequestReview", "pullRequestId")
	byPull.name = "by pullRequestId"
	return []updateWay{
		{name: "pulls/submit-review", send: func(c lifecycleClient, number int, ask string) string {
			whose, body, _ := strings.Cut(ask, "! ")
			id, _ := lastReview(c, number, whose)
			return c.restWrite(http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/%d/reviews/%d/events", number, id), body)
		}},
		{name: "submitPullRequestReview", send: func(c lifecycleClient, number int, ask string) string {
			whose, input, _ := strings.Cut(ask, "! ")
			_, node := lastReview(c, number, whose)
			return strings.ReplaceAll(c.mutate("submitPullRequestReview", fmt.Sprintf("pullRequestReviewId: %q, %s", node, input)), node, "REVIEW")
		}},
		byPull,
	}
}

// lastReview is the last review login has on a pull request, pending or not, as they see it.
func lastReview(c lifecycleClient, number int, login string) (id int64, node string) {
	c.t.Helper()
	if login == "nobody" {
		return 1, "PRR_none"
	}
	c.token = tokenOf(login)
	var got struct {
		Repository struct {
			PullRequest struct {
				Reviews struct {
					Nodes []struct {
						ID         string
						DatabaseID int64
						Author     struct{ Login string }
					}
				}
			}
		}
	}
	c.graphql(fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { reviews(last: 100) { nodes { id databaseId author { login } } } } } }`, number), &got)
	for _, r := range slices.Backward(got.Repository.PullRequest.Reviews.Nodes) {
		if r.Author.Login == strings.TrimSuffix(login, "[bot]") {
			return r.DatabaseID, r.ID
		}
	}
	c.t.Fatalf("%s has no review of #%d", login, number)
	return 0, ""
}

// The commits of acme/api#7 once reviewSeed has pushed a second.
const (
	reviewFirst   = "1415e10fb690ccb7217c2abc67af12eda7ef434c"
	reviewHead    = "ba7e34911023451b1b592039a746736ab88a6468"
	strangeCommit = "0123456789abcdef0123456789abcdef01234567"
)

// reviewSeed is an archived acme/api whose #7, alice's, is locked and asks the team
// engineering to review: alice and bob are in it, and mia in one under it. bob, mia, dana,
// alice and the App each have a pending review of #7: bob's of the commit before the head,
// dana's with nothing in it and alice's with a comment alone. tom has submitted one, of that
// earlier commit too. The App may write pull requests, and only read contents.
func reviewSeed() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("tom", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 7, State: prdomain.Commented, Body: "Hm."}),
		eventlog.By("bob", prdomain.ReviewStarted{Repo: "acme/api", Number: 7, Body: "Drafted."}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "request-logging", Commits: []prdomain.PushedCommit{{Message: "Say why", Files: []prdomain.File{{Path: "why.txt", Content: "why\n"}}}}}),
		eventlog.By("owen", orgdomain.AppPermissionsChanged{App: "acme-reader", Permissions: map[string]string{"contents": "write", "members": "read", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("owen", orgdomain.AppInstallationChanged{App: "acme-reader", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read", "members": "read", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("mia", prdomain.ReviewStarted{Repo: "acme/api", Number: 7, Body: "Drafted."}),
		eventlog.By("dana", prdomain.ReviewStarted{Repo: "acme/api", Number: 7}),
		eventlog.By("alice", prdomain.ReviewStarted{Repo: "acme/api", Number: 7, Comments: []prdomain.InlineComment{{Path: "why.txt", Line: 1, Body: "Because."}}}),
		eventlog.By("acme-reader[bot]", prdomain.ReviewStarted{Repo: "acme/api", Number: 7, Body: "Drafted."}),
		eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Team: "engineering"}),
		eventlog.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: 7}),
		eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}),
	}
}

// What a rung mends or breaks. reviewAppMay lets the App write pull requests, and
// reviewAppPushes push too.
const ()

func reviewAppMay() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.AppPermissionsChanged{App: "acme-reader", Permissions: map[string]string{"contents": "write", "members": "read", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("owen", orgdomain.AppInstallationChanged{App: "acme-reader", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read", "members": "read", "metadata": "read", "pull_requests": "write"}}),
	}
}

func reviewAppPushes() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", orgdomain.AppInstallationChanged{App: "acme-reader", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "write", "members": "read", "metadata": "read", "pull_requests": "write"}})}
}

func reviewUnarchive() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"})}
}

func reviewUnlock() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("alice", prdomain.IssueUnlocked{Repo: "acme/api", Number: 7})}
}

func reviewUnask() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 7, Team: "engineering"})}
}

func reviewBlock() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", orgdomain.UserBlocked{Blocker: "acme", User: "erin"})}
}

// reviewCreateLadder is every refusal of a new review, in the order they are checked: a
// rung asks for what the next ones are refused for too, where one ask can.
var reviewCreateLadder = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"a plain issue", nil, world.Mia, 13, []updateAsk{
		{`{"commit_id":"` + strangeCommit + `","event":"REQUEST_CHANGES","comments":[{"path":"why.txt","body":"x"}]}`, `404 Not Found`},
		{`commitOID: "` + strangeCommit + `", event: REQUEST_CHANGES, threads: [{path: "why.txt", body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview of a node that isn't a pull request`},
	}},
	{"archived", nil, world.Mia, 7, []updateAsk{
		{`{"commit_id":"` + strangeCommit + `","event":"REQUEST_CHANGES","comments":[{"path":"why.txt","body":"x"}]}`, `403 Repository was archived so is read-only.`},
		{`commitOID: "` + strangeCommit + `", event: DISMISS, comments: [{path: "why.txt", position: 0, body: "x"}], threads: [{path: "why.txt", body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview in an archived repository`},
	}},
	{"archived and locked, by an App", nil, world.AppBot, 7, []updateAsk{
		{`{"commit_id":"` + strangeCommit + `","event":"APPROVE"}`, `403 Repository was archived so is read-only.`},
		{`commitOID: "` + strangeCommit + `", event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with an App's installation token on a locked conversation`},
	}},
	{"locked, by an App", reviewUnarchive(), world.AppBot, 7, []updateAsk{
		{`{"commit_id":"` + strangeCommit + `","event":"APPROVE"}`, `501 not implemented: an App's installation token on a locked conversation`},
		{`commitOID: "` + strangeCommit + `", event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with an App's installation token on a locked conversation`},
	}},
	{"blocked by the owner", reviewBlock(), world.Erin, 7, []updateAsk{
		{`{"commit_id":"` + strangeCommit + `","event":"REQUEST_CHANGES","comments":[{"path":"why.txt","body":"x"}]}`, `501 not implemented: a write by a viewer blocked by the repository owner`},
		{`commitOID: "` + strangeCommit + `", event: DISMISS, comments: [{path: "why.txt", position: 0, body: "x"}], threads: [{path: "why.txt", body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview by a viewer blocked by the repository owner`},
	}},
	{"comments and threads", nil, world.Mia, 7, []updateAsk{
		notSent,
		{`commitOID: "` + strangeCommit + `", event: DISMISS, comments: [{path: "why.txt", position: 0, body: "x"}], threads: [{path: "why.txt", body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with both comments and threads (the order GitHub makes them in isn't known)`},
	}},
	{"a commit that isn't its", nil, world.Mia, 7, []updateAsk{
		{`{"commit_id":"` + strangeCommit + `","event":"REQUEST_CHANGES","comments":[{"path":"why.txt","body":"x"}]}`, `501 not implemented: GitHub's answer to a review of a commit that is not one of the pull request's commits`},
		{`commitOID: "` + strangeCommit + `", event: DISMISS, threads: [{body: "x"}, {path: "why.txt", body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review of a commit that is not one of the pull request's commits`},
	}},
	{"a comment nowhere, then one below 1", nil, world.Mia, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES","comments":[{"path":"why.txt","body":"x"},{"path":"why.txt","position":0,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review comment with neither line nor position`},
		{`event: DISMISS, threads: [{path: "why.txt", body: "x"}, {path: "why.txt", line: 1, startLine: 0, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review comment with neither line nor position`},
	}},
	{"a comment at a position below 1, then one nowhere", nil, world.Mia, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES","comments":[{"path":"why.txt","position":0,"body":"x"},{"path":"why.txt","body":"x"}]}`, `501 not implemented: GitHub's answer to a review comment at a position below 1`},
		{`event: DISMISS, comments: [{path: "why.txt", position: 0, body: "x"}, null]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review comment at a position below 1`},
	}},
	{"a comment nowhere, then one unread", nil, world.Mia, 7, []updateAsk{
		notSent,
		{`event: DISMISS, threads: [{path: "why.txt", body: "x"}, {body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review comment with neither line nor position`},
	}},
	{"a thread without a path, then one nowhere", nil, world.Mia, 7, []updateAsk{
		notSent,
		{`event: DISMISS, threads: [{body: "x"}, {path: "why.txt", body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with a thread without a path`},
	}},
	{"a null comment, then one below 1", nil, world.Mia, 7, []updateAsk{
		notSent,
		{`event: DISMISS, comments: [null, {path: "why.txt", position: 0, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with a null comment`},
	}},
	{"a position past the diff", nil, world.Mia, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES","comments":[{"path":"why.txt","position":9,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review comment at a position that names no line of the file's diff (a later hunk's header, a "No newline" line, past the diff, or a file not in it)`},
		{`event: DISMISS, comments: [{path: "why.txt", position: 9, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review comment at a position that names no line of the file's diff (a later hunk's header, a "No newline" line, past the diff, or a file not in it)`},
	}},
	{"dismissed", nil, world.Mia, 7, []updateAsk{
		{`{"event":"DISMISS"}`, `501 not implemented: GitHub's answer to this body (validate: invalid: event (invalid value: DISMISS))`},
		{`event: DISMISS`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with event DISMISS`},
	}},
	{"changes by an App that can't push", reviewUnlock(), world.AppBot, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES"}`, `501 not implemented: a request for changes by an App's installation token without contents:write`},
		{`event: REQUEST_CHANGES`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with a request for changes by an App's installation token without contents:write`},
	}},
	{"changes by an App that can't push, with a comment nowhere", nil, world.AppBot, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES","comments":[{"path":"why.txt","body":"x"}]}`, `501 not implemented: GitHub's answer to a review comment with neither line nor position`},
		{`event: REQUEST_CHANGES, threads: [{path: "why.txt", body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review comment with neither line nor position`},
	}},
	{"an approval by an App that can't push, which counts for nothing", nil, world.AppBot, 7, []updateAsk{
		{`{"event":"APPROVE"}`, `501 not implemented: GitHub's answer to a review by someone with a pending review on the pull request`},
		{`event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review by someone with a pending review on the pull request`},
	}},
	{"changes without a body", []eventlog.Draft{eventlog.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: 7})}, world.Mia, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES","comments":[{"path":"why.txt","line":9,"body":"x"}]}`, `501 not implemented: GitHub's answer to a request for changes without a body`},
		{`event: REQUEST_CHANGES, threads: [{path: "why.txt", line: 9, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a request for changes without a body`},
	}},
	{"in a team under the one asked", nil, world.Mia, 7, []updateAsk{
		{`{"event":"COMMENT"}`, `501 not implemented: a review while a team is asked to review, by a member of a team under it (whether it ends the team's request isn't modelled)`},
		{`event: COMMENT`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with a review while a team is asked to review, by a member of a team under it (whether it ends the team's request isn't modelled)`},
	}},
	{"pending, in a team under the one asked", nil, world.Mia, 7, []updateAsk{
		{`{}`, `501 not implemented: GitHub's answer to a review by someone with a pending review on the pull request`},
		{`body: null`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review by someone with a pending review on the pull request`},
	}},
	{"the author, in the team asked", nil, world.Alice, 7, []updateAsk{
		{`{"event":"APPROVE"}`, `501 not implemented: a review while a team is asked to review, by the pull request's author, a member of the team (whether it ends the team's request isn't modelled)`},
		{`event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview with a review while a team is asked to review, by the pull request's author, a member of the team (whether it ends the team's request isn't modelled)`},
	}},
	{"locked, without write", nil, world.Dana, 7, []updateAsk{
		{`{"event":"COMMENT"}`, `501 not implemented: GitHub's answer to a review of a locked pull request without write`},
		{`event: COMMENT`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review write the domain refuses the viewer (a locked pull request without write, or someone else's review)`},
	}},
	{"pending, locked, without write", nil, world.Dana, 7, []updateAsk{
		{`{"comments":[{"path":"why.txt","line":9,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review of a locked pull request without write`},
		{`threads: [{path: "why.txt", line: 9, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review write the domain refuses the viewer (a locked pull request without write, or someone else's review)`},
	}},
	{"one's own approved", reviewUnask(), world.Alice, 7, []updateAsk{
		{`{"event":"APPROVE","comments":[{"path":"why.txt","line":9,"body":"x"}]}`, `422 Unprocessable Entity ["Review Can not approve your own pull request"]`},
		{`event: APPROVE, threads: [{path: "why.txt", line: 9, body: "x"}]`, `UNPROCESSABLE Review Can not approve your own pull request`},
	}},
	{"changes to one's own", nil, world.Alice, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES","body":"x","comments":[{"path":"why.txt","line":9,"body":"x"}]}`, `501 not implemented: GitHub's answer to the author requesting changes on their own pull request`},
		{`event: REQUEST_CHANGES, body: "x", threads: [{path: "why.txt", line: 9, body: "x"}]`, `UNPROCESSABLE Review Can not request changes on your own pull request`},
	}},
	{"one pending", nil, world.Alice, 7, []updateAsk{
		{`{"event":"COMMENT"}`, `501 not implemented: GitHub's answer to a review by someone with a pending review on the pull request`},
		{`event: COMMENT`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review by someone with a pending review on the pull request`},
	}},
	{"one pending, and another", nil, world.Alice, 7, []updateAsk{
		{`{"comments":[{"path":"why.txt","line":9,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review by someone with a pending review on the pull request`},
		{`threads: [{path: "why.txt", line: 9, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review by someone with a pending review on the pull request`},
	}},
	{"nothing in it", nil, world.Owner, 7, []updateAsk{
		{`{"event":"COMMENT","body":""}`, `501 not implemented: GitHub's answer to a review it refuses (nothing in it, or a comment off the diff, without a body or with a bad side or range)`},
		{`event: COMMENT, body: "", threads: []`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review write the domain refuses (nothing in it, a comment off the diff, or a bad side or range)`},
	}},
	{"a comment off the diff", nil, world.Owner, 7, []updateAsk{
		{`{"event":"APPROVE","comments":[{"path":"why.txt","line":1,"body":"x"},{"path":"why.txt","line":9,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review it refuses (nothing in it, or a comment off the diff, without a body or with a bad side or range)`},
		{`event: APPROVE, threads: [{path: "why.txt", line: 1, body: "x"}, {path: "why.txt", line: 9, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review write the domain refuses (nothing in it, a comment off the diff, or a bad side or range)`},
	}},
	{"pending, with a comment off the diff", nil, world.Owner, 7, []updateAsk{
		{`{"comments":[{"path":"why.txt","line":9,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review it refuses (nothing in it, or a comment off the diff, without a body or with a bad side or range)`},
		{`threads: [{path: "why.txt", line: 9, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review write the domain refuses (nothing in it, a comment off the diff, or a bad side or range)`},
	}},
	{"a comment on a file the commit hasn't got", nil, world.Owner, 7, []updateAsk{
		{`{"event":"COMMENT","commit_id":"` + reviewFirst + `","comments":[{"path":"why.txt","line":1,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review it refuses (nothing in it, or a comment off the diff, without a body or with a bad side or range)`},
		{`event: COMMENT, commitOID: "` + reviewFirst + `", threads: [{path: "why.txt", line: 1, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review write the domain refuses (nothing in it, a comment off the diff, or a bad side or range)`},
	}},
	{"a position in a file the commit hasn't got", nil, world.Owner, 7, []updateAsk{
		{`{"event":"COMMENT","commit_id":"` + reviewFirst + `","comments":[{"path":"why.txt","position":1,"body":"x"}]}`, `501 not implemented: GitHub's answer to a review comment at a position that names no line of the file's diff (a later hunk's header, a "No newline" line, past the diff, or a file not in it)`},
		{`event: COMMENT, commitOID: "` + reviewFirst + `", comments: [{path: "why.txt", position: 1, body: "x"}]`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview: GitHub's answer to a review comment at a position that names no line of the file's diff (a later hunk's header, a "No newline" line, past the diff, or a file not in it)`},
	}},
	{"by someone the owner blocked", reviewUnlock(), world.Erin, 7, []updateAsk{
		{`{"event":"COMMENT","body":"x"}`, `501 not implemented: a write by a viewer blocked by the repository owner`},
		{`event: COMMENT, body: "x"`, `NOT_IMPLEMENTED not implemented: Mutation.addPullRequestReview by a viewer blocked by the repository owner`},
	}},
	{"by an App that can't write pull requests", []eventlog.Draft{eventlog.By("owen", orgdomain.AppInstallationChanged{App: "acme-reader", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read", "members": "read", "metadata": "read", "pull_requests": "read"}})}, world.AppBot, 7, []updateAsk{
		{`{"commit_id":"` + strangeCommit + `","event":"APPROVE"}`, `403 Resource not accessible by integration`},
		{`commitOID: "` + strangeCommit + `", event: APPROVE`, `FORBIDDEN Resource not accessible by integration`},
	}},
}

// reviewSubmitLadder is every refusal of a pending review's submission, as
// reviewCreateLadder.
var reviewSubmitLadder = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"archived, one that isn't there", nil, world.Mia, 7, []updateAsk{
		{`nobody! {"event":"REQUEST_CHANGES"}`, `403 Repository was archived so is read-only.`},
		{`nobody! event: DISMISS`, `NOT_FOUND Could not resolve to a node with the global id of 'REVIEW'`},
		{`event: DISMISS`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview in an archived repository`},
	}},
	{"archived and locked, by an App", nil, world.AppBot, 7, []updateAsk{
		{`acme-reader[bot]! {"event":"APPROVE"}`, `403 Repository was archived so is read-only.`},
		{`acme-reader[bot]! event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with an App's installation token on a locked conversation`},
		{`event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with an App's installation token on a locked conversation`},
	}},
	{"one that isn't there", reviewUnarchive(), world.AppBot, 7, []updateAsk{
		{`nobody! {"event":"APPROVE"}`, `404 Not Found`},
		{`nobody! event: APPROVE`, `NOT_FOUND Could not resolve to a node with the global id of 'REVIEW'`},
		notSent,
	}},
	{"another's pending", nil, world.AppBot, 7, []updateAsk{
		{`alice! {"event":"APPROVE"}`, `404 Not Found [{"type":"NOT_FOUND","path":["review"],"locations":[{"line":2,"column":7}],"message":"Could not resolve to a node with the global id of 'PRR_kwAdzQE2'.","normalizedPath":["data","review"]}]`},
		{`alice! event: APPROVE`, `NOT_FOUND Could not resolve to a node with the global id of 'REVIEW'.`},
		notSent,
	}},
	{"locked, by an App", nil, world.AppBot, 7, []updateAsk{
		{`acme-reader[bot]! {"event":"APPROVE"}`, `501 not implemented: an App's installation token on a locked conversation`},
		{`acme-reader[bot]! event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with an App's installation token on a locked conversation`},
		{`event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with an App's installation token on a locked conversation`},
	}},
	{"none pending", nil, world.Tom, 7, []updateAsk{
		notSent,
		notSent,
		{`event: DISMISS`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a pull request the viewer has no pending review of`},
	}},
	{"another pull request named", nil, world.Bob, 7, []updateAsk{
		notSent,
		{`bob! pullRequestId: "PR_none", event: DISMISS`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with a pullRequestId other than the review's pull request`},
		notSent,
	}},
	{"dismissed", nil, world.Bob, 7, []updateAsk{
		{`bob! {"event":"DISMISS","body":""}`, `501 not implemented: GitHub's answer to this body (validate: invalid: event (invalid value: DISMISS))`},
		{`bob! event: DISMISS, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with event DISMISS`},
		{`event: DISMISS, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with event DISMISS`},
	}},
	{"a verdict by an App that can't push", reviewUnlock(), world.AppBot, 7, []updateAsk{
		{`acme-reader[bot]! {"event":"REQUEST_CHANGES","body":""}`, `501 not implemented: a request for changes by an App's installation token without contents:write`},
		{`acme-reader[bot]! event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with a request for changes by an App's installation token without contents:write`},
		{`event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with a request for changes by an App's installation token without contents:write`},
	}},
	{"submitted, of an earlier commit", []eventlog.Draft{eventlog.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: 7})}, world.Tom, 7, []updateAsk{
		{`tom! {"event":"REQUEST_CHANGES","body":""}`, `501 not implemented: GitHub's answer to submitting a review that is already submitted`},
		{`tom! event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to submitting a review that is already submitted`},
		{`event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a pull request the viewer has no pending review of`},
	}},
	{"of an earlier commit", nil, world.Bob, 7, []updateAsk{
		{`bob! {"event":"REQUEST_CHANGES","body":""}`, `501 not implemented: submitting a pending review of an earlier commit than the head, started before a push or on an earlier commit (whether its commit_id moves to the head isn't modelled)`},
		{`bob! event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with submitting a pending review of an earlier commit than the head, started before a push or on an earlier commit (whether its commit_id moves to the head isn't modelled)`},
		{`event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with submitting a pending review of an earlier commit than the head, started before a push or on an earlier commit (whether its commit_id moves to the head isn't modelled)`},
	}},
	{"an empty body for one with a body", nil, world.Mia, 7, []updateAsk{
		{`mia! {"event":"REQUEST_CHANGES","body":""}`, `501 not implemented: an empty body for a pending review with a body (whether it clears the body isn't modelled; leave body out to keep it)`},
		{`mia! event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with an empty body for a pending review with a body (whether it clears the body isn't modelled; leave body out to keep it)`},
		{`event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with an empty body for a pending review with a body (whether it clears the body isn't modelled; leave body out to keep it)`},
	}},
	{"changes without a body, by the author in the team asked", nil, world.Alice, 7, []updateAsk{
		{`alice! {"event":"REQUEST_CHANGES"}`, `501 not implemented: GitHub's answer to a request for changes without a body`},
		{`alice! event: REQUEST_CHANGES`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a request for changes without a body`},
		{`event: REQUEST_CHANGES`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a request for changes without a body`},
	}},
	{"changes with an empty body, locked without write", nil, world.Dana, 7, []updateAsk{
		{`dana! {"event":"REQUEST_CHANGES","body":""}`, `501 not implemented: GitHub's answer to a request for changes without a body`},
		{`dana! event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a request for changes without a body`},
		{`event: REQUEST_CHANGES, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a request for changes without a body`},
	}},
	{"in a team under the one asked", nil, world.Mia, 7, []updateAsk{
		{`mia! {"event":"COMMENT"}`, `501 not implemented: a review while a team is asked to review, by a member of a team under it (whether it ends the team's request isn't modelled)`},
		{`mia! event: COMMENT`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with a review while a team is asked to review, by a member of a team under it (whether it ends the team's request isn't modelled)`},
		{`event: COMMENT`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with a review while a team is asked to review, by a member of a team under it (whether it ends the team's request isn't modelled)`},
	}},
	{"the author, in the team asked", nil, world.Alice, 7, []updateAsk{
		{`alice! {"event":"APPROVE"}`, `501 not implemented: a review while a team is asked to review, by the pull request's author, a member of the team (whether it ends the team's request isn't modelled)`},
		{`alice! event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with a review while a team is asked to review, by the pull request's author, a member of the team (whether it ends the team's request isn't modelled)`},
		{`event: APPROVE`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview with a review while a team is asked to review, by the pull request's author, a member of the team (whether it ends the team's request isn't modelled)`},
	}},
	{"locked, without write, with nothing in it", nil, world.Dana, 7, []updateAsk{
		{`dana! {"event":"COMMENT"}`, `501 not implemented: GitHub's answer to submitting a review of a locked pull request without write`},
		{`dana! event: COMMENT`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a review write the domain refuses the viewer (a locked pull request without write, or someone else's review)`},
		{`event: COMMENT`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a review write the domain refuses the viewer (a locked pull request without write, or someone else's review)`},
	}},
	{"one's own approved", reviewUnask(), world.Alice, 7, []updateAsk{
		{`alice! {"event":"APPROVE"}`, `501 not implemented: GitHub's answer to the author submitting a verdict on their own pull request`},
		{`alice! event: APPROVE`, `UNPROCESSABLE Review Can not approve your own pull request`},
		{`event: APPROVE`, `UNPROCESSABLE Review Can not approve your own pull request`},
	}},
	{"changes to one's own", nil, world.Alice, 7, []updateAsk{
		{`alice! {"event":"REQUEST_CHANGES","body":"x"}`, `501 not implemented: GitHub's answer to the author submitting a verdict on their own pull request`},
		{`alice! event: REQUEST_CHANGES, body: "x"`, `UNPROCESSABLE Review Can not request changes on your own pull request`},
		{`event: REQUEST_CHANGES, body: "x"`, `UNPROCESSABLE Review Can not request changes on your own pull request`},
	}},
	{"nothing in it", reviewUnlock(), world.Dana, 7, []updateAsk{
		{`dana! {"event":"COMMENT","body":""}`, `501 not implemented: GitHub's answer to submitting a review it refuses (a COMMENT with nothing in it)`},
		{`dana! event: COMMENT, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a review write the domain refuses (nothing in it, a comment off the diff, or a bad side or range)`},
		{`event: COMMENT, body: ""`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview: GitHub's answer to a review write the domain refuses (nothing in it, a comment off the diff, or a bad side or range)`},
	}},
	{"by someone the owner blocked", []eventlog.Draft{
		eventlog.By("erin", prdomain.ReviewStarted{Repo: "acme/api", Number: 7}),
		eventlog.By("owen", orgdomain.UserBlocked{Blocker: "acme", User: "erin"}),
	}, world.Erin, 7, []updateAsk{
		{`erin! {"event":"COMMENT","body":"x"}`, `501 not implemented: a write by a viewer blocked by the repository owner`},
		{`erin! event: COMMENT, body: "x"`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview by a viewer blocked by the repository owner`},
		{`event: COMMENT, body: "x"`, `NOT_IMPLEMENTED not implemented: Mutation.submitPullRequestReview by a viewer blocked by the repository owner`},
	}},
}

// reviewOpen mends the seed so that anyone may review #7.
func reviewOpen() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"}),
		eventlog.By("alice", prdomain.IssueUnlocked{Repo: "acme/api", Number: 7}),
	}
}

// reviewCreateChoices is every choice of what a new review makes.
var reviewCreateChoices = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"an approval alone", reviewOpen(), world.Owner, 7, []updateAsk{
		{`{"event":"APPROVE"}`, `ok
+0 review_submitted {"state":"approved"}`},
		{`event: APPROVE`, `ok
+0 review_submitted {"state":"approved"}`},
	}},
	{"an approval with an empty body and no comments", nil, world.Owner, 7, []updateAsk{
		{`{"event":"APPROVE","body":"","comments":[]}`, `ok
+0 review_submitted {"state":"approved"}`},
		{`event: APPROVE, body: "", threads: [], comments: []`, `ok
+0 review_submitted {"state":"approved"}`},
	}},
	{"changes with a body", nil, world.Owner, 7, []updateAsk{
		{`{"event":"REQUEST_CHANGES","body":"No."}`, `ok
+0 review_submitted {"state":"changes_requested","body":"No."}`},
		{`event: REQUEST_CHANGES, body: "No."`, `ok
+0 review_submitted {"state":"changes_requested","body":"No."}`},
	}},
	{"a comment", nil, world.Frank, 7, []updateAsk{
		{`{"event":"COMMENT","body":"Hm."}`, `ok
+0 review_submitted {"state":"commented","body":"Hm."}`},
		{`event: COMMENT, body: "Hm."`, `ok
+0 review_submitted {"state":"commented","body":"Hm."}`},
	}},
	{"comments alone, in order", nil, world.Owner, 7, []updateAsk{
		{`{"event":"COMMENT","comments":[{"path":"middleware.go","start_line":11,"line":13,"side":"RIGHT","start_side":"RIGHT","body":"One."},{"path":"why.txt","line":1,"body":"Two."}]}`, `ok
+0 review_submitted {"state":"commented","comments":[{"path":"middleware.go","line":13,"start_line":11,"side":"RIGHT","body":"One."},{"path":"why.txt","line":1,"body":"Two."}]}`},
		{`event: COMMENT, threads: [{path: "middleware.go", startLine: 11, line: 13, body: "One."}, {path: "why.txt", line: 1, body: "Two."}]`, `ok
+0 review_submitted {"state":"commented","comments":[{"path":"middleware.go","line":13,"start_line":11,"side":"RIGHT","body":"One."},{"path":"why.txt","line":1,"side":"RIGHT","body":"Two."}]}`},
	}},
	{"by position", nil, world.Owner, 7, []updateAsk{
		{`{"event":"COMMENT","comments":[{"path":"why.txt","position":1,"body":"One."},{"path":"middleware.go","position":14,"body":"Two."}]}`, `ok
+0 review_submitted {"state":"commented","comments":[{"path":"why.txt","line":1,"side":"RIGHT","body":"One."},{"path":"middleware.go","line":14,"side":"RIGHT","body":"Two."}]}`},
		{`event: COMMENT, comments: [{path: "why.txt", position: 1, body: "One."}, {path: "middleware.go", position: 14, body: "Two."}]`, `ok
+0 review_submitted {"state":"commented","comments":[{"path":"why.txt","line":1,"side":"RIGHT","body":"One."},{"path":"middleware.go","line":14,"side":"RIGHT","body":"Two."}]}`},
	}},
	{"everything, at the head", nil, world.Owner, 7, []updateAsk{
		{`{"commit_id":"` + reviewHead + `","event":"APPROVE","body":"Yes.","comments":[{"path":"middleware.go","start_line":11,"line":13,"side":"RIGHT","start_side":"RIGHT","body":"One."},{"path":"why.txt","line":1,"body":"Two."}]}`, `ok
+0 review_submitted {"state":"approved","body":"Yes.","comments":[{"path":"middleware.go","line":13,"start_line":11,"side":"RIGHT","body":"One."},{"path":"why.txt","line":1,"body":"Two."}]}`},
		{`commitOID: "` + reviewHead + `", event: APPROVE, body: "Yes.", threads: [{path: "middleware.go", startLine: 11, line: 13, body: "One."}, {path: "why.txt", line: 1, body: "Two."}]`, `ok
+0 review_submitted {"state":"approved","body":"Yes.","comments":[{"path":"middleware.go","line":13,"start_line":11,"side":"RIGHT","body":"One."},{"path":"why.txt","line":1,"side":"RIGHT","body":"Two."}]}`},
	}},
	{"at an earlier commit", nil, world.Owner, 7, []updateAsk{
		{`{"commit_id":"` + reviewFirst + `","event":"COMMENT","comments":[{"path":"middleware.go","position":14,"body":"One."}]}`, `ok
+0 review_submitted {"state":"commented","commit":"1415e10fb690ccb7217c2abc67af12eda7ef434c","comments":[{"path":"middleware.go","line":14,"side":"RIGHT","body":"One."}]}`},
		{`commitOID: "` + reviewFirst + `", event: COMMENT, comments: [{path: "middleware.go", position: 14, body: "One."}]`, `ok
+0 review_submitted {"state":"commented","commit":"1415e10fb690ccb7217c2abc67af12eda7ef434c","comments":[{"path":"middleware.go","line":14,"side":"RIGHT","body":"One."}]}`},
	}},
	{"pending, with nothing in it", nil, world.Owner, 7, []updateAsk{
		{`{}`, `ok
+0 review_started {}`},
		{`clientMutationId: "x"`, `ok
+0 review_started {}`},
	}},
	{"pending, with everything, at an earlier commit", nil, world.Owner, 7, []updateAsk{
		{`{"commit_id":"` + reviewFirst + `","body":"Draft.","comments":[{"path":"middleware.go","line":14,"body":"One."}]}`, `ok
+0 review_started {"body":"Draft.","commit":"1415e10fb690ccb7217c2abc67af12eda7ef434c","comments":[{"path":"middleware.go","line":14,"body":"One."}]}`},
		{`commitOID: "` + reviewFirst + `", body: "Draft.", threads: [{path: "middleware.go", line: 14, body: "One."}]`, `ok
+0 review_started {"body":"Draft.","commit":"1415e10fb690ccb7217c2abc67af12eda7ef434c","comments":[{"path":"middleware.go","line":14,"side":"RIGHT","body":"One."}]}`},
	}},
	{"one's own commented on", nil, world.Alice, 11, []updateAsk{
		{`{"event":"COMMENT","body":"Mine."}`, `ok
+0 review_submitted {"state":"commented","body":"Mine."}`},
		{`event: COMMENT, body: "Mine."`, `ok
+0 review_submitted {"state":"commented","body":"Mine."}`},
	}},
	{"pending, in a team under the one asked", []eventlog.Draft{eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 11, Team: "engineering"})}, world.Mia, 11, []updateAsk{
		{`{}`, `ok
+0 review_started {}`},
		{`body: null`, `ok
+0 review_started {}`},
	}},
	{"in the team asked", nil, world.Bob, 11, []updateAsk{
		{`{"event":"APPROVE"}`, `ok
+0 review_submitted {"state":"approved"}`},
		{`event: APPROVE`, `ok
+0 review_submitted {"state":"approved"}`},
	}},
	{"a merged one", nil, world.Dana, 1, []updateAsk{
		{`{"event":"APPROVE"}`, `ok
+0 review_submitted {"state":"approved"}`},
		{`event: APPROVE`, `ok
+0 review_submitted {"state":"approved"}`},
	}},
	{"a locked one, with write", []eventlog.Draft{eventlog.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: 11})}, world.Owner, 11, []updateAsk{
		{`{"event":"APPROVE"}`, `ok
+0 review_submitted {"state":"approved"}`},
		{`event: APPROVE`, `ok
+0 review_submitted {"state":"approved"}`},
	}},
	{"a comment by an App", nil, world.AppBot, 10, []updateAsk{
		{`{"event":"COMMENT","body":"Hm."}`, `ok
+0 review_submitted {"state":"commented","body":"Hm."}`},
		{`event: COMMENT, body: "Hm."`, `ok
+0 review_submitted {"state":"commented","body":"Hm."}`},
	}},
	{"one pending by an App", nil, world.AppBot, 10, []updateAsk{
		{`{"comments":[]}`, `ok
+0 review_started {}`},
		{`comments: []`, `ok
+0 review_started {}`},
	}},
	{"a verdict by an App that can push", reviewAppPushes(), world.AppBot, 10, []updateAsk{
		{`{"event":"APPROVE"}`, `ok
+0 review_submitted {"state":"approved"}`},
		{`event: APPROVE`, `ok
+0 review_submitted {"state":"approved"}`},
	}},
}

// reviewSubmitChoices is every choice of what a pending review's submission makes.
var reviewSubmitChoices = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"an approval, with nothing in it", reviewOpen(), world.Dana, 7, []updateAsk{
		{`dana! {"event":"APPROVE"}`, `ok
+0 review_submitted {"review":309,"state":"approved"}`},
		{`dana! event: APPROVE`, `ok
+0 review_submitted {"review":309,"state":"approved"}`},
		{`event: APPROVE`, `ok
+0 review_submitted {"review":309,"state":"approved"}`},
	}},
	{"an approval, with an empty body for none", nil, world.Dana, 7, []updateAsk{
		{`dana! {"event":"APPROVE","body":""}`, `ok
+0 review_submitted {"review":309,"state":"approved"}`},
		{`dana! event: APPROVE, body: ""`, `ok
+0 review_submitted {"review":309,"state":"approved"}`},
		{`event: APPROVE, body: ""`, `ok
+0 review_submitted {"review":309,"state":"approved"}`},
	}},
	{"changes, with a body", nil, world.Dana, 7, []updateAsk{
		{`dana! {"event":"REQUEST_CHANGES","body":"No."}`, `ok
+0 review_submitted {"review":309,"state":"changes_requested","body":"No."}`},
		{`dana! event: REQUEST_CHANGES, body: "No."`, `ok
+0 review_submitted {"review":309,"state":"changes_requested","body":"No."}`},
		{`event: REQUEST_CHANGES, body: "No."`, `ok
+0 review_submitted {"review":309,"state":"changes_requested","body":"No."}`},
	}},
	{"a comment, with comments alone", reviewUnask(), world.Alice, 7, []updateAsk{
		{`alice! {"event":"COMMENT"}`, `ok
+0 review_submitted {"review":310,"state":"commented"}`},
		{`alice! event: COMMENT`, `ok
+0 review_submitted {"review":310,"state":"commented"}`},
		{`event: COMMENT`, `ok
+0 review_submitted {"review":310,"state":"commented"}`},
	}},
	{"changes, with the body it has", nil, world.Mia, 7, []updateAsk{
		{`mia! {"event":"REQUEST_CHANGES"}`, `ok
+0 review_submitted {"review":308,"state":"changes_requested"}`},
		{`mia! event: REQUEST_CHANGES`, `ok
+0 review_submitted {"review":308,"state":"changes_requested"}`},
		{`event: REQUEST_CHANGES`, `ok
+0 review_submitted {"review":308,"state":"changes_requested"}`},
	}},
	{"a comment, with a new body", nil, world.Mia, 7, []updateAsk{
		{`mia! {"event":"COMMENT","body":"Hm."}`, `ok
+0 review_submitted {"review":308,"state":"commented","body":"Hm."}`},
		{`mia! event: COMMENT, body: "Hm."`, `ok
+0 review_submitted {"review":308,"state":"commented","body":"Hm."}`},
		{`event: COMMENT, body: "Hm."`, `ok
+0 review_submitted {"review":308,"state":"commented","body":"Hm."}`},
	}},
	{"a comment by an App", nil, world.AppBot, 7, []updateAsk{
		{`acme-reader[bot]! {"event":"COMMENT"}`, `ok
+0 review_submitted {"review":311,"state":"commented"}`},
		{`acme-reader[bot]! event: COMMENT`, `ok
+0 review_submitted {"review":311,"state":"commented"}`},
		{`event: COMMENT`, `ok
+0 review_submitted {"review":311,"state":"commented"}`},
	}},
	{"a verdict by an App that can push", reviewAppPushes(), world.AppBot, 7, []updateAsk{
		{`acme-reader[bot]! {"event":"REQUEST_CHANGES","body":"No."}`, `ok
+0 review_submitted {"review":311,"state":"changes_requested","body":"No."}`},
		{`acme-reader[bot]! event: REQUEST_CHANGES, body: "No."`, `ok
+0 review_submitted {"review":311,"state":"changes_requested","body":"No."}`},
		{`event: REQUEST_CHANGES, body: "No."`, `ok
+0 review_submitted {"review":311,"state":"changes_requested","body":"No."}`},
	}},
	{"a locked one, with write", []eventlog.Draft{eventlog.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: 7})}, world.Mia, 7, []updateAsk{
		{`mia! {"event":"APPROVE"}`, `ok
+0 review_submitted {"review":308,"state":"approved"}`},
		{`mia! event: APPROVE`, `ok
+0 review_submitted {"review":308,"state":"approved"}`},
		{`event: APPROVE`, `ok
+0 review_submitted {"review":308,"state":"approved"}`},
	}},
}

// TestReviewCreateAnswers climbs reviewCreateLadder.
func TestReviewCreateAnswers(t *testing.T) {
	t.Parallel()
	climb(t, reviewSeed(), reviewCreateWays(), reviewCreateLadder)
}

// TestReviewSubmitAnswers climbs reviewSubmitLadder.
func TestReviewSubmitAnswers(t *testing.T) {
	t.Parallel()
	climb(t, reviewSeed(), reviewSubmitWays(), reviewSubmitLadder)
}

// TestReviewCreateChoices makes each of reviewCreateChoices.
func TestReviewCreateChoices(t *testing.T) {
	t.Parallel()
	climb(t, reviewSeed(), reviewCreateWays(), reviewCreateChoices)
}

// TestReviewSubmitChoices makes each of reviewSubmitChoices.
func TestReviewSubmitChoices(t *testing.T) {
	t.Parallel()
	climb(t, reviewSeed(), reviewSubmitWays(), reviewSubmitChoices)
}
