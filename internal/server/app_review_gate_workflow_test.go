package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppReviewGate is a whole consumer (docs/app-writers.md#a-review-gate): an
// automated review gate on alice's acme/shop#1, from its first read to the
// merge. Read the steps in order; each starts from the world the last one left.
//
// The owner protects main through GitHub's own API: the check `gate` from the
// App gate, one approval that a push dismisses, and every conversation
// resolved. From then on that rule holds the merge for a person with write and
// for an App alike. Only an admin could get past it, and none tries.
//
// Two Apps play it, because of what each may do:
//
//   - gate (contents:read, pull_requests:write, checks:write) reports: a check
//     run on the head, one marker comment, and a comment on the diff. Its
//     approval doesn't count, and it can't resolve a thread.
//   - mender has contents:write too, so its approval counts and it can resolve
//     the thread it started. It decides, and it merges.
//
// What is a problem and when to approve are this consumer's own policy (nitIn,
// blockerIn, unsettled). What holds the merge is main's rule.
//
// Everything goes over HTTP: the REST API, GraphQL, and a real git push. The
// control plane, /_twin, only lets two hours pass. Offline and believed: no
// recording has an installation token writing any of this, or a rule that asks
// for a check or for resolved conversations.
func TestAppReviewGate(t *testing.T) { //nolint:tparallel // its subtests are steps, in order
	t.Parallel()
	gittest.Require(t)
	f, _ := newMarkerWriters(t, WithGitDir(t.TempDir()))
	g := &reviewGate{}
	for _, step := range []struct {
		name string
		run  func()
	}{
		{"reads-the-pull-request", g.readsThePull},
		{"starts-a-check", g.startsACheck},
		{"posts-one-marker", g.postsOneMarker},
		{"reviews-with-a-comment", g.reviewsWithAComment},
		{"approves-and-completes-the-check", g.approvesAndCompletes},
		{"sees-a-push", g.seesAPush},
		{"blocks-the-new-head", g.blocksTheNewHead},
		{"sees-a-new-base", g.seesANewBase},
		{"resolves-and-approves", g.resolvesAndApproves},
		{"reads-the-same-to-everyone", g.readsTheSame},
	} {
		ok := t.Run(step.name, func(t *testing.T) {
			g.t, g.f = t, &fixture{t: t, twin: f.twin, srv: f.srv}
			g.apps = issuerOn(t, g.f)
			step.run()
		})
		if !ok {
			return // the rest start from what this step should have left
		}
	}
}

// reviewGate is the consumer, and what it remembers between steps.
type reviewGate struct {
	t    *testing.T
	f    *fixture
	apps apptest.Issuer

	stale       string       // gate's token of the first run
	first, head string       // the pull request's first head, and its head now
	firstRun    gateRun      // the check run on the first head
	run         gateRun      // the check run on the head now
	marker      marked       // gate's one comment
	nit         commentID    // gate's comment on the diff
	blocker     commentID    // mender's, which starts the thread it wants settled
	conv        []threadRead // the threads before the base changes
}

// The consumer's policy: a bare 10 is worth a comment, and a TODO has to be
// settled before the merge.
func nitIn(diff string) int     { return addedLine(diff, "price.go", ">= 10") }
func blockerIn(diff string) int { return addedLine(diff, "price.go", "TODO") }

// unsettled says whether a thread mender started is unresolved, which is all
// this consumer waits for. main's rule waits for more: every thread, whoever
// started it.
func unsettled(threads []threadRead) bool {
	return slices.ContainsFunc(threads, func(th threadRead) bool {
		return th.Comments[0].Login == world.Mender && !th.Resolved
	})
}

// 1. Exchange the App's JWT for a token, and read a person's pull request. It
// could be merged, until the owner protects main.
func (g *reviewGate) readsThePull() {
	g.stale = g.token(world.Gate)
	g.head = readShopPull(g.f, g.stale) // its two files too
	g.first = g.head
	g.wantPull(pullView{Base: "main", Head: g.head, Files: 2, Merge: "CLEAN"})
	if diff := g.diff(); nitIn(diff) != 5 || blockerIn(diff) != 0 {
		g.t.Errorf("the diff should have a bare 10 on line 5, and no TODO: %s", diff)
	}
	wantGateRule(g.t, g.f, protectsMain(g.t, g.f))
	g.wantPull(pullView{Base: "main", Head: g.head, Files: 2, Merge: "BLOCKED"})
}

// 2. Report a check run in progress on the head.
func (g *reviewGate) startsACheck() {
	g.startRun()
	g.wantRuns(g.head, g.run)
}

// 3. Keep one marker comment: find it by author and body, or post it.
func (g *reviewGate) postsOneMarker() {
	if _, found := findMarker(readEverywhere(g.t, g.f, g.token(world.Gate))); found {
		g.t.Fatal("there is a marker before the first run")
	}
	g.marks("reviewing")
	g.marks("one comment") // the same comment, edited
}

// 4. Review, with a comment on the line. It decides nothing.
func (g *reviewGate) reviewsWithAComment() {
	line := nitIn(g.diff())
	review, _ := accepted(g.t, g.f, world.Gate, g.token(world.Gate), func(token string) (reviewed, answer) {
		return restReviews{restNext}.inline(g.t, g.f, token, justComment, "One suggestion.", inlineAt{Line: line, Body: "Name this number"})
	})
	if review.State != stateCommented || review.Commit != g.head {
		g.t.Errorf("the review: %+v", review)
	}
	g.nit = g.threads()[1].Comments[0].id()
	wantStanding(g.t, g.f, "REVIEW_REQUIRED", []string{"gate COMMENTED"}, nil)
	g.wantMergeRefused("At least 1 approving review is required")
}

// 5. Give a verdict, and complete the check. gate's approval is accepted, as
// main requires approvals, but only one with contents:write counts: mender's.
// Two threads are open, dana's question from before and gate's own comment on
// the diff, and an App can resolve neither: gate hasn't the grant, and mender
// started neither. Alice does. Each thing main asks for holds the merge until
// it is there, and nothing else does.
func (g *reviewGate) approvesAndCompletes() {
	g.approves(world.Gate)
	wantStanding(g.t, g.f, "REVIEW_REQUIRED", []string{"gate APPROVED"}, []string{"gate APPROVED"})
	g.wantMergeRefused("At least 1 approving review is required")

	g.approves(world.Mender)
	both := []string{"gate APPROVED", "mender APPROVED"}
	wantStanding(g.t, g.f, stateApproved, both, both)
	threads := g.threads()
	for _, open := range []commentID{threads[0].Comments[0].id(), g.nit} {
		g.wantMergeRefused(heldByThread)
		resolves(g.t, g.f, world.Token(world.Alice), open)
	}
	g.wantMergeRefused(`Required status check "gate" is in progress.`)

	g.completes("success")
	g.wantPull(pullView{Base: "main", Head: g.head, Files: 2, Merge: "CLEAN"})
	g.firstRun = g.run
}

// 6. Two hours later alice pushes, with git. The tokens have expired, so the
// Apps make new ones, and read what became of their work.
func (g *reviewGate) seesAPush() {
	if r := g.f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"2h"}`); r.status != http.StatusOK {
		g.t.Fatalf("the clock: %d %s", r.status, r.body)
	}
	pushed := g.alicePushes()
	if r := g.f.do(http.MethodGet, shopPull, g.stale, ""); r.status != http.StatusUnauthorized {
		g.t.Errorf("a token two hours old: %d %s", r.status, r.body)
	}

	g.head = pushed
	g.wantPull(pullView{Base: "main", Head: g.head, Files: 2, Merge: "BLOCKED"})
	// The check stays with the commit it was about. The new head has none.
	g.wantRuns(g.first, g.firstRun)
	g.wantRuns(g.head)
	// The marker is where it was.
	if m, found := findMarker(readEverywhere(g.t, g.f, g.token(world.Gate))); !found || m != g.marker {
		g.t.Errorf("the marker is %+v, was %+v", m, g.marker)
	}
	// The review is still of the old commit, and its comment is outdated: the
	// line has changed. Its thread stays resolved.
	nit := g.threads()[1]
	if !nit.Outdated || !nit.Resolved || nit.Comments[0].id() != g.nit || nit.Comments[0].OriginalLine != 5 {
		g.t.Errorf("gate's thread after the push: %+v", nit)
	}
	// The push dismissed the approvals, counted or not.
	all := wantStanding(g.t, g.f, "REVIEW_REQUIRED", []string{"gate DISMISSED", "mender DISMISSED"}, nil).Reviews
	for _, r := range all {
		if r.Commit != g.first {
			g.t.Errorf("a review moved off the first head: %+v", r)
		}
	}
	g.wantMergeRefused("At least 1 approving review is required")
}

// 7. Review the new head: a new check run, the same marker, and a thread that
// mender starts, as only an App with contents:write can resolve one, and only
// its own. The thread is enough to hold the merge: mender approves, the check
// passes, and main's rule still refuses.
//
// Then gate fails its check too, so that whoever looks at the checks sees why,
// and bob dismisses the approval.
func (g *reviewGate) blocksTheNewHead() {
	g.startRun()
	diff := g.diff()
	if nitIn(diff) != 0 || blockerIn(diff) == 0 {
		g.t.Fatalf("the new diff should have a TODO, and no bare 10: %s", diff)
	}
	g.startsThread(blockerIn(diff), "Settle this first")
	approval := g.approves(world.Mender)
	g.completes("success")
	wantStanding(g.t, g.f, stateApproved, []string{"gate DISMISSED", "mender APPROVED"}, []string{"mender APPROVED"})
	for i, th := range g.threads() {
		if mine := th.Comments[0].id() == g.blocker; th.Resolved == mine {
			g.t.Errorf("only mender's thread should be open: %d is %+v", i, th)
		}
	}
	g.wantMergeRefused(heldByThread)

	g.completes("failure")
	g.marks("blocked by a thread")
	g.wantRuns(g.first, g.firstRun)
	g.wantMergeRefused(heldByThread) // still what is named first
	bob := world.Token(world.Bob)
	if _, a := (restReviews{restNext}).dismiss(g.t, g.f, bob, reviewID(g.t, g.f, bob, approval.NodeID), "Not before billing agrees"); a.refused != "" {
		g.t.Fatalf("bob dismisses mender's approval: %+v", a)
	}
	wantStanding(g.t, g.f, "REVIEW_REQUIRED", []string{"gate DISMISSED", "mender DISMISSED"}, nil)
}

// 8. Alice moves the pull request to release, and back, without a push. What
// is about the head stays; the diff, which is against the base, doesn't. It
// can be done as no approval stands: TestAppReviewGateRefusals has one that does.
func (g *reviewGate) seesANewBase() {
	g.conv = g.threads()
	g.retargets("release")
	g.wantPull(pullView{Base: "release", Head: g.head, Files: 3, Merge: "UNSTABLE"}) // no rule there, and a failed check
	if diff := g.diff(); !strings.Contains(diff, "+++ b/CHANGELOG.md") {
		g.t.Errorf("the diff against release has no CHANGELOG.md: %s", diff)
	}
	g.wantRuns(g.head, g.run)
	if now := g.threads(); !reflect.DeepEqual(now, g.conv) {
		g.t.Errorf("the threads are %+v\nwere %+v", now, g.conv)
	}

	g.retargets("main")
	g.wantPull(pullView{Base: "main", Head: g.head, Files: 2, Merge: "BLOCKED"})
	if diff := g.diff(); strings.Contains(diff, "CHANGELOG.md") {
		g.t.Errorf("the diff against main has CHANGELOG.md: %s", diff)
	}
	g.wantRuns(g.head, g.run)
}

// 9. Alice answers, and three things still hold the merge. It goes when mender
// has approved the new head and resolved its thread, and gate has passed the
// check: after each, the refusal names the next. Then the App merges: mender,
// as gate, without contents:write, may not.
func (g *reviewGate) resolvesAndApproves() {
	if _, a := (graphThreads{}).answerTo(g.t, g.f, world.Token(world.Alice), onShop(g.blocker), "Billing agreed"); a.refused != "" {
		g.t.Fatalf("alice's answer: %+v", a)
	}
	g.wantMergeRefused("At least 1 approving review is required")

	g.approves(world.Mender)
	wantStanding(g.t, g.f, stateApproved, []string{"gate DISMISSED", "mender APPROVED"}, []string{"mender APPROVED"})
	g.wantMergeRefused(heldByThread) // an answer doesn't resolve it

	g.settlesThread()
	g.wantMergeRefused(`Required status check "gate" has failed.`)

	g.completes("success") // the same run: one per head
	g.marks("passed")
	g.wantPull(pullView{Base: "main", Head: g.head, Files: 2, Merge: "CLEAN"})

	gate := g.token(world.Gate)
	for graph, api := range map[bool]commentAPI{false: restComments(restDefault), true: graphComments{}} {
		wantRefusal(g.t, g.f, api, kindNoGrant, "", func() answer { return mergeAs(g.t, g.f, gate, graph) })
	}
	g.merges()
	g.wantPull(pullView{Base: "main", Head: g.head, Files: 2, Merge: "UNKNOWN", Merged: true, By: world.Mender})
}

// 10. It all reads back the same over both REST versions and GraphQL, to a
// fresh token of each App and to a member, and after a replay. An outsider
// finds nothing.
func (g *reviewGate) readsTheSame() {
	type everything struct {
		Pull         pullView
		Conversation conversation
		Threads      []threadRead
		Standing     standing
		Runs         [][]gateRun
	}
	read := func(f *fixture, token string) everything {
		threads, _ := readThreads(g.t, f, token)
		return everything{
			readPull(g.t, f, token), readEverywhere(g.t, f, token), threads, readReviews(g.t, f, token),
			[][]gateRun{readRuns(g.t, f, token, g.first), readRuns(g.t, f, token, g.head)},
		}
	}
	want := read(g.f, g.token(world.Gate))
	if m, _ := findMarker(want.Conversation); m != g.marker || m.Body != markerTag+" passed" || want.Conversation.Count != 2 {
		g.t.Errorf("the conversation at the end: %+v", want.Conversation)
	}
	if !reflect.DeepEqual(want.Runs, [][]gateRun{{g.firstRun}, {g.run}}) {
		g.t.Errorf("the check runs at the end: %+v", want.Runs)
	}
	for who, token := range map[string]string{"mender": g.token(world.Mender), "a member": world.Token(world.Dana)} {
		if got := read(g.f, token); !reflect.DeepEqual(got, want) {
			g.t.Errorf("%s reads %+v\nwant %+v", who, got, want)
		}
	}
	paths := []string{shopProtection, shopPull, shopPull + "/files", shopPull + "/reviews", shopPull + "/comments", shopConversation, runsPath(g.first), runsPath(g.head)}
	for _, path := range paths {
		if r := g.f.do(http.MethodGet, path, world.Token(world.Erin), ""); r.status != http.StatusNotFound {
			g.t.Errorf("an outsider gets %s: %d %s", path, r.status, r.body)
		}
	}
	if r := g.f.query(world.Token(world.Erin), `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { id } } }`); !strings.Contains(r.body, `"NOT_FOUND"`) {
		g.t.Errorf("an outsider asks GraphQL: %s", r.body)
	}
	again := checkReplay(g.t, g.f, world.Token(world.Owner), paths)
	if got := read(again, world.Token(world.Dana)); !reflect.DeepEqual(got, want) {
		g.t.Errorf("the replay reads %+v\nwant %+v", got, want)
	}
}

// token is a new installation token of an App, from its JWT.
func (g *reviewGate) token(slug string) string {
	g.t.Helper()
	return g.apps.Token(slug, world.Org, apptest.Ask{}).Token
}

// diff is the pull request's, as gate reads it.
func (g *reviewGate) diff() string {
	g.t.Helper()
	r := lifecycleClient{t: g.t, srv: g.f.srv, token: g.token(world.Gate)}.do(http.MethodGet, shopPull, "", "Accept", "application/vnd.github.diff")
	if r.status != http.StatusOK {
		g.t.Fatalf("the diff: %d %s", r.status, r.body)
	}
	return r.body
}

// addedLine is the line of the new file where a diff adds the text, or 0.
func addedLine(diff, path, text string) int {
	line, here := 0, false
	for l := range strings.Lines(diff) {
		_, hunk, isHunk := strings.Cut(l, " +")
		switch {
		case strings.HasPrefix(l, "+++ "):
			here = l == "+++ b/"+path+"\n"
		case strings.HasPrefix(l, "@@ ") && isHunk:
			if _, err := fmt.Sscanf(hunk, "%d", &line); err != nil {
				return 0
			}
		case strings.HasPrefix(l, "-"):
		case here && strings.HasPrefix(l, "+") && strings.Contains(l, text):
			return line
		default:
			line++
		}
	}
	return 0
}

// threads are the pull request's, as gate reads them.
func (g *reviewGate) threads() []threadRead {
	g.t.Helper()
	threads, _ := readThreads(g.t, g.f, g.token(world.Gate))
	return threads
}

// marks edits gate's marker, or posts it, and asserts it is one comment, the
// same one as ever, after dave's.
func (g *reviewGate) marks(what string) {
	g.t.Helper()
	app := &markerApp{t: g.t, f: g.f, apps: g.apps, api: restComments(restDefault)}
	daves := readEverywhere(g.t, g.f, app.token()).Comments[0]
	m := app.run(markerTag+" "+what, func(m marked) []marked { return []marked{daves, m} })
	if g.marker.NodeID != "" && m.NodeID != g.marker.NodeID {
		g.t.Errorf("a second marker, %s, beside %s", m.NodeID, g.marker.NodeID)
	}
	g.marker = m
}

// approves submits an App's approval of the head.
func (g *reviewGate) approves(slug string) reviewed {
	g.t.Helper()
	review, _ := accepted(g.t, g.f, slug, g.token(slug), func(token string) (reviewed, answer) {
		return graphReviews{}.review(g.t, g.f, token, world.RepoShop, 1, approve, "")
	})
	if review.State != stateApproved || review.Commit != g.head {
		g.t.Errorf("%s's approval of %s: %+v", slug, g.head, review)
	}
	return review
}

// startsThread has mender comment on a line of the diff, which it remembers as
// the thread to settle.
func (g *reviewGate) startsThread(line int, body string) {
	g.t.Helper()
	g.blocker, _ = accepted(g.t, g.f, world.Mender, g.token(world.Mender), func(token string) (commentID, answer) {
		return graphThreads{}.alone(g.t, g.f, token, onShop(commentID{}), inlineAt{Line: line, Body: body})
	})
	if !unsettled(g.threads()) {
		g.t.Error("mender's new thread should be unresolved")
	}
}

// settlesThread has mender resolve the thread it started.
func (g *reviewGate) settlesThread() {
	g.t.Helper()
	accepted(g.t, g.f, world.Mender, g.token(world.Mender), func(token string) (threadRead, answer) {
		return graphThreads{}.settle(g.t, g.f, token, g.blocker, true)
	})
	if unsettled(g.threads()) {
		g.t.Fatal("mender's thread is still unresolved")
	}
}

// merges has mender merge.
func (g *reviewGate) merges() {
	g.t.Helper()
	accepted(g.t, g.f, world.Mender, g.token(world.Mender), func(token string) (struct{}, answer) {
		return struct{}{}, mergeAs(g.t, g.f, token, false)
	})
}

// gateRun is a check run as the consumer compares it.
type gateRun struct {
	ID                 int64
	SHA, Name, App     string
	Status, Conclusion string
}

func runsPath(sha string) string {
	return "/repos/" + world.RepoShop + "/commits/" + sha + "/check-runs"
}

// startRun starts gate's check run on the head.
func (g *reviewGate) startRun() {
	g.t.Helper()
	run := shopCheck(g.f, g.token(world.Gate), g.head, "gate")
	g.run = gateRun{ID: run.ID, SHA: g.head, Name: "gate", App: world.Gate, Status: "in_progress"}
}

// completes updates the head's check run.
func (g *reviewGate) completes(conclusion string) {
	g.t.Helper()
	body := fmt.Sprintf(`{"status":"completed","conclusion":%q}`, conclusion)
	r := g.f.do(http.MethodPatch, fmt.Sprintf("/repos/%s/check-runs/%d", world.RepoShop, g.run.ID), g.token(world.Gate), body)
	if a := restAnswer(g.t, r, http.StatusOK); a.refused != "" {
		g.t.Fatalf("completing the check: %+v", a)
	}
	g.run.Status, g.run.Conclusion = "completed", conclusion
	g.wantRuns(g.head, g.run)
}

func (g *reviewGate) wantRuns(sha string, want ...gateRun) {
	g.t.Helper()
	if got := readRuns(g.t, g.f, g.token(world.Gate), sha); !slices.Equal(got, want) {
		g.t.Errorf("the check runs on %s: %+v, want %+v", sha, got, want)
	}
}

// readRuns are a commit's check runs, which both REST versions and GraphQL
// must read alike. GraphQL's are read by suite: statusCheckRollup would need
// statuses:read, which gate hasn't.
func readRuns(t *testing.T, f *fixture, token, sha string) []gateRun {
	t.Helper()
	var data struct {
		Repository struct {
			Object struct {
				CheckSuites struct {
					Nodes []struct {
						App       struct{ Slug string }
						CheckRuns struct {
							Nodes []struct {
								DatabaseID               int64
								Name, Status, Conclusion string
							}
						}
					}
				}
			}
		}
	}
	syncQueryAs(t, f, token, fmt.Sprintf(`{ repository(owner: "acme", name: "shop") { object(oid: %q) { ... on Commit { checkSuites(first: 10) { nodes {
		app { slug } checkRuns(first: 10) { nodes { databaseId name status conclusion } } } } } } } }`, sha), nil, &data)
	graph := []gateRun{}
	for _, suite := range data.Repository.Object.CheckSuites.Nodes {
		for _, r := range suite.CheckRuns.Nodes {
			graph = append(graph, gateRun{r.DatabaseID, sha, r.Name, suite.App.Slug, strings.ToLower(r.Status), strings.ToLower(r.Conclusion)})
		}
	}
	for _, version := range []string{restDefault, restNext} {
		var out struct {
			Runs []workflowCheckRun `json:"check_runs"`
		}
		readerDecode(t, restComments(version).send(t, f, token, http.MethodGet, runsPath(sha)+"?filter=all", ""), http.StatusOK, &out)
		rest := make([]gateRun, 0, len(out.Runs))
		for _, r := range out.Runs {
			rest = append(rest, gateRun{r.ID, r.HeadSHA, r.Name, r.App.Slug, r.Status, r.Conclusion})
		}
		if !slices.Equal(rest, graph) {
			t.Errorf("REST %s reads the check runs %+v\nGraphQL reads %+v", version, rest, graph)
		}
	}
	return graph
}

// pullView is the pull request itself.
type pullView struct {
	Base, Head string
	Files      int
	Merge      string // mergeStateStatus
	Merged     bool
	By         string // who merged it, a bot without [bot]
}

// readPull is acme/shop#1, which both REST versions and GraphQL must read alike.
func readPull(t *testing.T, f *fixture, token string) pullView {
	t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				BaseRefName, HeadRefOid, MergeStateStatus string
				ChangedFiles                              int
				Merged                                    bool
				MergedBy                                  struct{ Login string }
			}
		}
	}
	syncQueryAs(t, f, token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { baseRefName headRefOid mergeStateStatus changedFiles merged mergedBy { login } } } }`, nil, &data)
	pr := data.Repository.PullRequest
	graph := pullView{pr.BaseRefName, pr.HeadRefOid, pr.ChangedFiles, pr.MergeStateStatus, pr.Merged, pr.MergedBy.Login}
	for _, version := range []string{restDefault, restNext} {
		var p struct {
			Base     struct{ Ref string }
			Head     struct{ SHA string }
			Files    int    `json:"changed_files"`
			Merge    string `json:"mergeable_state"`
			Merged   bool
			MergedBy struct{ Login string } `json:"merged_by"`
		}
		readerDecode(t, restComments(version).send(t, f, token, http.MethodGet, shopPull, ""), http.StatusOK, &p)
		if rest := (pullView{p.Base.Ref, p.Head.SHA, p.Files, strings.ToUpper(p.Merge), p.Merged, strings.TrimSuffix(p.MergedBy.Login, "[bot]")}); rest != graph {
			t.Errorf("REST %s reads %+v\nGraphQL reads %+v", version, rest, graph)
		}
	}
	return graph
}

func (g *reviewGate) wantPull(want pullView) {
	g.t.Helper()
	if got := readPull(g.t, g.f, g.token(world.Gate)); got != want {
		g.t.Errorf("the pull request is %+v, want %+v", got, want)
	}
}

// wantMergeRefused asserts main's rule holds the merge, and why: of bob, who
// has write, and of mender alike.
func (g *reviewGate) wantMergeRefused(why string) {
	g.t.Helper()
	wantShopState(g.t, g.f, "BLOCKED")
	for who, token := range map[string]string{"bob": world.Token(world.Bob), "mender": g.token(world.Mender)} {
		for api, code := range map[bool]string{false: "405", true: "UNPROCESSABLE"} {
			var a answer
			twintest.WantNothingAppended(g.t, g.f.twin, func() { a = mergeAs(g.t, g.f, token, api) })
			if a.refused != code || !strings.Contains(a.message, why) {
				g.t.Errorf("%s merges: %+v, want %s %q", who, a, code, why)
			}
		}
	}
}

// gateRule is the protection the gate needs, as an admin sends it: one
// approval, dismissed by a push; the check `gate`, from that App alone; and
// every conversation resolved. The App is named, as it has never run the check
// here: GitHub would otherwise take one from any source.
func gateRule(app int64) string {
	return fmt.Sprintf(`{
		"required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true},
		"required_status_checks": {"strict": false, "checks": [{"context": "gate", "app_id": %d}]},
		"required_conversation_resolution": true,
		"enforce_admins": false,
		"restrictions": null
	}`, app)
}

// protectsMain has owen, who owns acme, protect main. It returns gate's ID.
func protectsMain(t *testing.T, f *fixture) int64 {
	t.Helper()
	var app struct{ ID int64 }
	readerDecode(t, f.do(http.MethodGet, "/apps/"+world.Gate, world.Token(world.Owner), ""), http.StatusOK, &app)
	if r := f.do(http.MethodPut, shopProtection, world.Token(world.Owner), gateRule(app.ID)); r.status != http.StatusOK {
		t.Fatalf("protecting main: %d %s", r.status, r.body)
	}
	return app.ID
}

// ruleView is main's rule, as both APIs show it.
type ruleView struct {
	Approvals     int
	Stale, Strict bool
	Conversations bool
	Checks        []requiredBy
}

type requiredBy struct {
	Context string
	App     int64
}

// wantGateRule asserts owen reads back the rule protectsMain set, over both
// REST versions and GraphQL.
func wantGateRule(t *testing.T, f *fixture, app int64) {
	t.Helper()
	want := ruleView{Approvals: 1, Stale: true, Conversations: true, Checks: []requiredBy{{"gate", app}}}
	for api, got := range map[string]ruleView{
		"REST " + restDefault: restRule(t, f, restDefault), "REST " + restNext: restRule(t, f, restNext), "GraphQL": graphRule(t, f),
	} {
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s reads the rule %+v, want %+v", api, got, want)
		}
	}
}

// restRule is main's rule over a REST version, whose one switch that is on
// must be the conversations'.
func restRule(t *testing.T, f *fixture, version string) ruleView {
	t.Helper()
	r := restComments(version).send(t, f, world.Token(world.Owner), http.MethodGet, shopProtection, "")
	var rule struct {
		Reviews struct {
			Approvals int  `json:"required_approving_review_count"`
			Stale     bool `json:"dismiss_stale_reviews"`
		} `json:"required_pull_request_reviews"`
		Checks struct {
			Strict bool
			Checks []struct {
				Context string
				App     int64 `json:"app_id"`
			}
		} `json:"required_status_checks"`
	}
	readerDecode(t, r, http.StatusOK, &rule)
	got := ruleView{Approvals: rule.Reviews.Approvals, Stale: rule.Reviews.Stale, Strict: rule.Checks.Strict}
	for _, c := range rule.Checks.Checks {
		got.Checks = append(got.Checks, requiredBy{c.Context, c.App})
	}
	var parts map[string]any
	readerDecode(t, r, http.StatusOK, &parts)
	var on []string
	for name, part := range parts {
		if asObject(part)["enabled"] == true {
			on = append(on, name)
		}
	}
	if !slices.Equal(on, []string{"required_conversation_resolution"}) || parts["restrictions"] != nil {
		t.Errorf("REST %s has %q on, want resolved conversations alone: %s", version, on, r.body)
	}
	got.Conversations = asObject(parts["required_conversation_resolution"])["enabled"] == true
	return got
}

// graphRule is main's rule over GraphQL.
func graphRule(t *testing.T, f *fixture) ruleView {
	t.Helper()
	var data struct {
		Repository struct {
			Ref struct {
				BranchProtectionRule struct {
					RequiredApprovingReviewCount                      int
					DismissesStaleReviews, RequiresStrictStatusChecks bool
					RequiresConversationResolution                    bool
					RequiredStatusChecks                              []struct {
						Context string
						App     struct{ DatabaseID int64 }
					}
				}
			}
		}
	}
	syncQueryAs(t, f, world.Token(world.Owner), `{ repository(owner: "acme", name: "shop") { ref(qualifiedName: "main") { branchProtectionRule {
		requiredApprovingReviewCount dismissesStaleReviews requiresStrictStatusChecks requiresConversationResolution requiredStatusChecks { context app { databaseId } } } } } }`, nil, &data)
	rule := data.Repository.Ref.BranchProtectionRule
	got := ruleView{Approvals: rule.RequiredApprovingReviewCount, Stale: rule.DismissesStaleReviews, Strict: rule.RequiresStrictStatusChecks, Conversations: rule.RequiresConversationResolution}
	for _, c := range rule.RequiredStatusChecks {
		got.Checks = append(got.Checks, requiredBy{c.Context, c.App.DatabaseID})
	}
	return got
}

// retargets has alice change the base.
func (g *reviewGate) retargets(base string) {
	g.t.Helper()
	if r := g.f.do(http.MethodPatch, shopPull, world.Token(world.Alice), fmt.Sprintf(`{"base":%q}`, base)); r.status != http.StatusOK {
		g.t.Fatalf("the base %s: %d %s", base, r.status, r.body)
	}
}

// alicePushes clones the branch, names the bare 10, leaves a TODO, and pushes
// it with git. It returns the commit.
func (g *reviewGate) alicePushes() string {
	g.t.Helper()
	const price = `package shop

// bulk is how many items earn the discount.
const bulk = 10

// Price is what a basket of n items costs, in cents.
func Price(n, each int) int {
	if n >= bulk { // TODO: ask billing
		return n * each * 9 / 10
	}
	return n * each
}
`
	dir := g.t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	git := func(args ...string) string { g.t.Helper(); return runGitEnv(g.t, dir, env, args...) }
	remote := strings.Replace(g.f.srv.URL, "://", "://x-access-token:"+world.Token(world.Alice)+"@", 1) + "/acme/shop.git"
	git("clone", "--quiet", "--branch", "bulk-discount", remote, ".")
	if at := git("rev-parse", "HEAD"); at != g.first {
		g.t.Fatalf("cloned %s, the head is %s", at, g.first)
	}
	if err := os.WriteFile(filepath.Join(dir, "price.go"), []byte(price), 0o600); err != nil {
		g.t.Fatal(err)
	}
	git("commit", "--quiet", "--all", "--message", "Name the number")
	git("push", "--quiet", "origin", "bulk-discount")
	return git("rev-parse", "HEAD")
}

// TestAppReviewGateRefusals is what the gate can't do, each asked for over
// every API that has it. Nothing is appended. Most are the twin's own "not
// implemented", as what GitHub does isn't known (docs/app-writers.md#refusals);
// the rest are GitHub's refusals of a grant the App hasn't. main has the
// gate's rule, with bob let dismiss reviews, and gate and mender have both
// approved.
func TestAppReviewGateRefusals(t *testing.T) { //nolint:tparallel // its subtests share a world, and each checks nothing was appended
	t.Parallel()
	w := newRefusalWorld(t)
	for _, c := range slices.Concat(w.pullRefusals(), w.reviewRefusals(), w.ownershipRefusals(), w.ruleRefusals(t)) {
		t.Run(c.name, func(t *testing.T) {
			for _, try := range c.tries {
				wantRefusal(t, w.f, try.api, c.kind, c.words, func() answer { return try.write(t) })
			}
		})
	}
	// A read, not a write: the rollup holds commit statuses too, which gate
	// can't read. It reads its check runs instead (readRuns).
	t.Run("the-rollup-without-statuses", func(t *testing.T) {
		r := w.f.query(w.gate, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { statusCheckRollup { state } } } }`)
		if !strings.Contains(r.body, `"statusCheckRollup":null`) || !strings.Contains(r.body, "with only one of checks:read and statuses:read") {
			t.Errorf("gate reads the rollup: %s", r.body)
		}
	})
}

// refusalWorld is acme/shop#1 with gate's thread and check run on it, and an
// approval by each of gate and mender.
type refusalWorld struct {
	f                    *fixture
	rest                 restThreads
	graph                graphThreads
	gate, mender, critic string // tokens
	pull                 string // its node ID
	repo                 int64  // acme/shop's ID
	thread               commentID
	run                  int64
	gates, menders       commentID // the approvals
}

func newRefusalWorld(t *testing.T) *refusalWorld {
	t.Helper()
	f, apps := newMarkerWriters(t)
	token := func(slug string) string { return apps.Token(slug, world.Org, apptest.Ask{}).Token }
	w := &refusalWorld{
		f: f, rest: restThreads{restReviews{restNext}}, pull: issueNode(t, f, world.RepoShop, 1),
		gate: token(world.Gate), mender: token(world.Mender), critic: token(world.Critic),
	}
	_, repo, _, err := ids.ParseRepoNode(w.pull)
	if err != nil {
		t.Fatal(err)
	}
	w.repo = repo
	protectsMain(t, f)
	w.thread, _ = accepted(t, f, world.Gate, w.gate, func(token string) (commentID, answer) {
		return w.rest.alone(t, f, token, onShop(commentID{}), inlineAt{Line: 5})
	})
	approves := func(slug, token string) commentID {
		review, _ := accepted(t, f, slug, token, func(token string) (reviewed, answer) {
			return w.rest.review(t, f, token, world.RepoShop, 1, approve, "")
		})
		return reviewID(t, f, token, review.NodeID)
	}
	// bob alone, beside an admin, dismisses reviews.
	if r := f.do(http.MethodPatch, shopProtection+"/required_pull_request_reviews", world.Token(world.Owner), `{"dismissal_restrictions":{"users":["bob"]}}`); r.status != http.StatusOK {
		t.Fatalf("restricting dismissals: %d %s", r.status, r.body)
	}
	w.gates, w.menders = approves(world.Gate, w.gate), approves(world.Mender, w.mender)
	w.run = shopCheck(f, w.gate, shopHead(t, f), "gate").ID
	return w
}

// refusedCase is a write refused alike by each API that has it.
type refusedCase struct {
	name, kind, words string
	tries             []refusedTry
}

type refusedTry struct {
	api   commentAPI
	write func(t *testing.T) answer
}

// overREST and overGraphQL are a write as a token sends it to one API.
func (w *refusalWorld) overREST(token, method, path, body string) refusedTry {
	return refusedTry{w.rest, func(t *testing.T) answer {
		t.Helper()
		return restAnswer(t, w.rest.send(t, w.f, token, method, path, body), http.StatusOK)
	}}
}

func (w *refusalWorld) overGraphQL(token, field, input string) refusedTry {
	return refusedTry{w.graph, func(t *testing.T) answer {
		t.Helper()
		var out struct{}
		return w.graph.send(t, w.f, token, field, input, "clientMutationId", &out)
	}}
}

// overBoth is a review write through each API.
func (w *refusalWorld) overBoth(write func(t *testing.T, api reviewAPI) answer) []refusedTry {
	try := func(api reviewAPI) refusedTry {
		return refusedTry{api, func(t *testing.T) answer { t.Helper(); return write(t, api) }}
	}
	return []refusedTry{try(w.rest), try(w.graph)}
}

// pullRefusals: the pull request itself. The first is a person's: alice may
// change the base, but not while an approval the rule might dismiss stands.
func (w *refusalWorld) pullRefusals() []refusedCase {
	id := fmt.Sprintf(`pullRequestId: %q`, w.pull)
	retarget := func(token string) []refusedTry {
		return []refusedTry{
			w.overREST(token, http.MethodPatch, shopPull, `{"base":"release"}`),
			w.overGraphQL(token, "updatePullRequest", id+`, baseRefName: "release"`),
		}
	}
	return []refusedCase{
		{"a-new-base-under-a-standing-approval", kindUnsupported, "stale-approval rule", retarget(world.Token(world.Alice))},
		{"a-new-base-by-an-app", kindUnsupported, "installation", retarget(w.mender)},
		{"auto-merge-by-an-app", kindUnsupported, "installation", []refusedTry{w.overGraphQL(w.mender, "enablePullRequestAutoMerge", id)}},
		{"a-merge-without-contents", kindNoGrant, "", []refusedTry{
			w.overREST(w.gate, http.MethodPut, shopPull+"/merge", `{}`),
			w.overREST(w.gate, http.MethodPut, shopPull+"/merge-async", `{}`),
			w.overREST(w.gate, http.MethodPut, shopPull+"/update-branch", `{}`),
			w.overGraphQL(w.gate, "mergePullRequest", id),
			w.overGraphQL(w.gate, "updatePullRequestBranch", id),
		}},
	}
}

// reviewRefusals: verdicts and dismissals.
func (w *refusalWorld) reviewRefusals() []refusedCase {
	dismiss := func(token string, review commentID) []refusedTry {
		return w.overBoth(func(t *testing.T, api reviewAPI) answer {
			t.Helper()
			_, a := api.dismiss(t, w.f, token, review, "Out of date")
			return a
		})
	}
	return []refusedCase{
		{"a-request-for-changes-without-contents", kindUnsupported, noObjection, w.overBoth(func(t *testing.T, api reviewAPI) answer {
			t.Helper()
			_, a := api.review(t, w.f, w.gate, world.RepoShop, 1, requestChanges, "x")
			return a
		})},
		{"a-dismissal-without-contents", kindUnsupported, needsContents, dismiss(w.gate, w.gates)},
		{"a-dismissal-the-rule-doesnt-let", kindUnsupported, notLet, dismiss(w.mender, w.menders)},
	}
}

// ownershipRefusals: resolving gate's thread, and completing its check run.
func (w *refusalWorld) ownershipRefusals() []refusedCase {
	resolve := func(token string) []refusedTry {
		return []refusedTry{{w.graph, func(t *testing.T) answer {
			t.Helper()
			_, a := w.graph.settle(t, w.f, token, w.thread, true)
			return a
		}}}
	}
	complete := fmt.Sprintf(`repositoryId: %q, checkRunId: %q, status: COMPLETED, conclusion: SUCCESS`,
		ids.Node(ids.Repository, w.repo), ids.NodeInRepo(ids.CheckRun, w.repo, w.run))
	return []refusedCase{
		{"a-resolution-without-contents", kindNoGrant, "", resolve(w.gate)},
		{"a-resolution-of-anothers-thread", kindUnsupported, "a thread another actor started", resolve(w.mender)},
		{"anothers-check-run", kindHidden, "", []refusedTry{
			w.overREST(w.critic, http.MethodPatch, fmt.Sprintf("/repos/%s/check-runs/%d", world.RepoShop, w.run), `{"status":"completed","conclusion":"success"}`),
			w.overGraphQL(w.critic, "updateCheckRun", complete),
		}},
	}
}

// ruleRefusals: main's rule, which takes administration to read or change. No
// App here holds it, so none can lift what holds its merge, over either API.
func (w *refusalWorld) ruleRefusals(t *testing.T) []refusedCase {
	t.Helper()
	const reviews = shopProtection + "/required_pull_request_reviews"
	var main struct {
		Data struct {
			Repository struct {
				Ref struct{ BranchProtectionRule struct{ ID string } }
			}
		}
	}
	readerDecode(t, w.f.query(world.Token(world.Owner), `{ repository(owner: "acme", name: "shop") { ref(qualifiedName: "main") { branchProtectionRule { id } } } }`), http.StatusOK, &main)
	rule := fmt.Sprintf(`branchProtectionRuleId: %q`, main.Data.Repository.Ref.BranchProtectionRule.ID)
	read := refusedTry{w.graph, func(t *testing.T) answer {
		t.Helper()
		var res struct {
			Errors []struct{ Type, Message string }
		}
		readerDecode(t, w.f.query(w.mender, `{ repository(owner: "acme", name: "shop") { ref(qualifiedName: "main") { branchProtectionRule { pattern } } } }`), http.StatusOK, &res)
		if len(res.Errors) != 1 {
			t.Fatalf("mender reads the rule: %+v", res)
		}
		return answer{res.Errors[0].Type, res.Errors[0].Message}
	}}
	return []refusedCase{
		{"the-rule-without-administration", kindNoGrant, "", []refusedTry{
			w.overREST(w.mender, http.MethodGet, shopProtection, ""),
			w.overREST(w.mender, http.MethodPut, shopProtection, `{"required_pull_request_reviews":null,"required_status_checks":null,"enforce_admins":null,"restrictions":null}`),
			w.overREST(w.mender, http.MethodPatch, reviews, `{"required_approving_review_count":0}`),
			w.overREST(w.mender, http.MethodDelete, reviews, ""),
			w.overREST(w.mender, http.MethodDelete, shopProtection, ""),
			read,
			w.overGraphQL(w.mender, "createBranchProtectionRule", fmt.Sprintf(`repositoryId: %q, pattern: "ma?n"`, ids.Node(ids.Repository, w.repo))),
			w.overGraphQL(w.mender, "updateBranchProtectionRule", rule+`, requiresApprovingReviews: false`),
			w.overGraphQL(w.mender, "deleteBranchProtectionRule", rule),
		}},
	}
}
