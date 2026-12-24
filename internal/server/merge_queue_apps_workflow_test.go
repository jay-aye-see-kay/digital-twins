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
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppsRunAMergeQueue is acme/api's merge queue run by two Apps that know of each
// other only what GitHub tells them. "builder" is the CI: it tests each head and each
// group with git, and reports a check run. "shipper" is a merge bot: it queues whatever
// is ready, mends what the queue throws out, and queues it again. Five pull requests
// go in at once: one lands at the first go, one breaks on the first's change, one
// conflicts with it, one's CI dies without a word, and one waits behind them. In the
// end all five are in, by two landings. Something that deploys main, told of pushes by
// a repository's webhook, and something that polls the events feed, see one push for
// each. Read the steps in order: each starts from what the last one left.
//
// Each App takes its deliveries and answers, and works afterwards, as GitHub's docs
// advise. The control plane installs them, delivers, and passes the hour that the
// queue waits for a check; the rest is REST, GraphQL and a real git.
//
// Sources: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-a-merge-queue
// and https://docs.github.com/en/webhooks/webhook-events-and-payloads#merge_group.
// Offline and believed: nothing about a merge queue is captured (docs/merge-queue.md).
func TestAppsRunAMergeQueue(t *testing.T) { //nolint:tparallel // its subtests are steps, in order
	t.Parallel()
	gittest.Require(t)
	s := newQueueStory(t)
	f := s.f
	for _, step := range []struct {
		name string
		run  func()
	}{
		{"queues-what-is-ready", s.queuesFive},
		{"lands-the-first", s.landsFirst},
		{"mends-and-queues-again", s.mends},
		{"gives-up-on-a-dead-check", s.timesOut},
		{"lands-the-rest-at-once", s.landsRest},
		{"deploys-once-a-landing", s.deployed},
		{"replays", s.replays},
	} {
		ok := t.Run(step.name, func(t *testing.T) {
			s.t, s.f = t, &fixture{t: t, twin: f.twin, srv: f.srv}
			for _, a := range []*queueApp{s.ci, s.bot, s.deployer} {
				a.host.t = t
			}
			step.run()
		})
		if !ok {
			return // the rest start from what this step should have left
		}
	}
}

const (
	builderCI  = "queue-builder"
	shipperBot = "queue-shipper"
)

// queueApp is what takes deliveries: an App, or the owner of a repository's webhook.
type queueApp struct {
	host  *hookApp
	slug  string // an App's
	token string // an App's
	dir   string // its clone
	inbox []queueNews
}

type queueNews struct {
	name string
	hookPayload
}

// takes is what the App was told since it last asked.
func (a *queueApp) takes() []queueNews {
	news := a.inbox
	a.inbox = nil
	return news
}

// queueStory is the scenario: the Apps beside the twin, and what the bot remembers.
type queueStory struct {
	queueHooks
	ci, bot, deployer *queueApp

	numbers map[string]int // the pull requests, by branch
	first   string         // main before anything lands

	jobs []queueJob // the groups the CI is to test, as they were asked for
	dead int        // the pull request whose group the CI starts on and never finishes

	watched []int             // the bot's: every pull request opened and not landed
	broken  map[int]string    // why one it hasn't mended was thrown out
	left    map[string]string // why each last left the queue, by branch
}

type queueJob struct {
	number   int
	sha, ref string
}

// queueBranches are the five, in the order they are opened.
func queueBranches() []string { return []string{"rename", "embed", "news", "stall", "last"} }

func newQueueStory(t *testing.T) *queueStory {
	t.Helper()
	s := &queueStory{
		pullHooks: newPullHooks(t, world.ReviewerHookURL, WithGitDir(t.TempDir())),
		numbers:   map[string]int{}, broken: map[int]string{}, left: map[string]string{},
	}
	host := func(slug string) *queueApp {
		a := &queueApp{host: newHookApp(t), slug: slug, dir: t.TempDir()}
		a.host.on(func(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
			a.inbox = append(a.inbox, queueNews{name, p}) // one is in flight at a time
		})
		return a
	}
	s.ci, s.bot, s.deployer = host(builderCI), host(shipperBot), host("")
	s.ci.token = s.register(builderCI, `{"checks":"write","contents":"read","merge_queues":"read","metadata":"read","pull_requests":"read"}`,
		`["merge_group","pull_request"]`, s.ci.host.srv.URL)
	s.bot.token = s.register(shipperBot, `{"checks":"read","contents":"write","metadata":"read","pull_requests":"write","statuses":"read"}`,
		`["check_run","pull_request","pull_request_review"]`, s.bot.host.srv.URL)
	s.token = s.ci.token
	s.rest(world.Owner, http.MethodPost, queueAPI+"/hooks", fmt.Sprintf(`{"config":{"url":%q,"content_type":"json","secret":%q},"events":["push"]}`, s.deployer.host.srv.URL, world.ReviewerHookSecret))
	id := s.rest(world.Owner, http.MethodGet, "/apps/"+builderCI, "")["id"]
	s.rest(world.Owner, http.MethodPost, queueAPI+"/rulesets", queueRules("SQUASH", fmt.Sprintf(
		`{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":[{"context":"test","integration_id":%.0f}]}},`, id)))
	return s
}

func (h *queueHooks) as(token string) lifecycleClient {
	return lifecycleClient{t: h.t, srv: h.f.srv, token: token}
}

// git runs git in a clone. The dates are fixed, so that the commits are.
func (s *queueStory) git(dir string, args ...string) string {
	s.t.Helper()
	const at = "2026-12-01T02:00:00Z"
	return runGitEnv(s.t, dir, []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Someone", "GIT_AUTHOR_EMAIL=someone@example.com", "GIT_AUTHOR_DATE=" + at,
		"GIT_COMMITTER_NAME=Someone", "GIT_COMMITTER_EMAIL=someone@example.com", "GIT_COMMITTER_DATE=" + at,
	}, args...)
}

func (s *queueStory) clone(dir, token string) {
	s.t.Helper()
	s.git(dir, "clone", "--quiet", strings.Replace(s.f.srv.URL, "://", "://x-access-token:"+token+"@", 1)+"/acme/api.git", ".")
}

// commits writes a file and commits it.
func (s *queueStory) commits(dir, file, text string) {
	s.t.Helper()
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
	s.git(dir, "add", file)
	s.git(dir, "commit", "--quiet", "--message", "Write "+file)
}

// runs has the twin deliver and the bot work, and the CI too if it is up, until
// nothing more comes of it.
func (s *queueStory) runs(ci bool) {
	s.t.Helper()
	for range 20 {
		out := deliver(s.t, s.f, "")
		if !out.Settled {
			s.t.Fatalf("not settled: next due %v, blocked %+v", out.NextDue, out.Blocked)
		}
		if len(out.Delivered) == 0 {
			return
		}
		s.ciHears()
		if ci {
			s.ciTests()
		}
		s.botWorks()
	}
	s.t.Fatal("the Apps never stop")
}

// ciHears tests the heads it is told of, and lists the groups it is to test. One that
// is destroyed is off the list: its branch is gone.
func (s *queueStory) ciHears() {
	s.t.Helper()
	for _, n := range s.ci.takes() {
		group := n.MergeGroup
		switch n.name {
		case "pull_request opened", "pull_request synchronize":
			s.tests(n.PullRequest.Head.SHA, fmt.Sprintf("refs/pull/%d/head", n.PullRequest.Number), false)
		case "merge_group checks_requested":
			var number int
			if _, err := fmt.Sscanf(group.HeadRef, "refs/heads/gh-readonly-queue/main/pr-%d-", &number); err != nil {
				s.t.Fatal(err)
			}
			s.jobs = append(s.jobs, queueJob{number, group.HeadSHA, group.HeadRef})
		case "merge_group destroyed":
			s.jobs = slices.DeleteFunc(s.jobs, func(j queueJob) bool { return j.sha == group.HeadSHA })
		}
	}
}

// ciTests tests the groups on its list, the last asked for first.
func (s *queueStory) ciTests() {
	s.t.Helper()
	jobs := s.jobs
	s.jobs = nil
	for _, j := range slices.Backward(jobs) {
		s.tests(j.sha, j.ref, j.number == s.dead)
	}
}

// tests is the CI's check on a commit: every file that embeds/ names has to be there.
func (s *queueStory) tests(sha, ref string, dies bool) {
	s.t.Helper()
	c, dir := s.as(s.ci.token), s.ci.dir
	run := c.object(c.do(http.MethodPost, queueAPI+"/check-runs", fmt.Sprintf(`{"name":"test","head_sha":%q,"status":"in_progress"}`, sha)), http.StatusCreated)
	if dies {
		return
	}
	s.git(dir, "fetch", "--quiet", "origin", ref)
	if got := s.git(dir, "rev-parse", "FETCH_HEAD"); got != sha {
		s.t.Errorf("%s is at %s, and the webhook said %s", ref, got, sha)
	}
	s.git(dir, "checkout", "--quiet", "FETCH_HEAD")
	conclusion := "success"
	tree, err := os.OpenRoot(dir)
	if err != nil {
		s.t.Fatal(err)
	}
	defer tree.Close() //nolint:errcheck // only read
	names, err := filepath.Glob(filepath.Join(dir, "embeds", "*"))
	if err != nil {
		s.t.Fatal(err)
	}
	for _, name := range names {
		file, err := os.ReadFile(name) //nolint:gosec // G304: the test's own clone
		if err != nil {
			s.t.Fatal(err)
		}
		if _, err := tree.Stat(strings.TrimSpace(string(file))); err != nil {
			conclusion = "failure"
		}
	}
	c.object(c.do(http.MethodPatch, fmt.Sprintf("%s/check-runs/%.0f", queueAPI, run["id"]), fmt.Sprintf(`{"conclusion":%q}`, conclusion)), http.StatusOK)
}

// botWorks reads all it was told before it does anything, and then looks at each pull
// request it watches as that is now.
func (s *queueStory) botWorks() {
	s.t.Helper()
	timedOut := []int{}
	for _, n := range s.bot.takes() {
		number := n.PullRequest.Number
		switch n.name {
		case "pull_request opened":
			s.watched = append(s.watched, number)
		case "pull_request dequeued":
			s.left[s.branch(number)] = n.Reason
			switch n.Reason {
			case "MERGE":
				s.watched = slices.DeleteFunc(s.watched, func(w int) bool { return w == number })
			case "CI_TIMEOUT":
				timedOut = append(timedOut, number)
			default:
				s.broken[number] = n.Reason
			}
		}
	}
	for _, number := range timedOut { // nothing is wrong with it: over REST, which has the queue decide
		c := s.as(s.bot.token)
		c.object(c.do(http.MethodPut, fmt.Sprintf("%s/pulls/%d/merge-async", queueAPI, number), ""), http.StatusAccepted)
	}
	for _, number := range s.watched {
		if _, thrownOut := s.broken[number]; !thrownOut {
			s.queuesIfReady(number)
		}
	}
}

// queuesIfReady queues a pull request at the head it reads, if nothing holds it.
func (s *queueStory) queuesIfReady(number int) {
	s.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ID, HeadRefOid, MergeStateStatus    string
				IsInMergeQueue, IsMergeQueueEnabled bool
			}
		}
	}
	c := s.as(s.bot.token)
	c.graphql(fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { id headRefOid mergeStateStatus isInMergeQueue isMergeQueueEnabled } } }`, number), &data)
	p := data.Repository.PullRequest
	if !p.IsMergeQueueEnabled || p.IsInMergeQueue || p.MergeStateStatus != "CLEAN" {
		return
	}
	if _, errs := c.graphqlVars(`mutation($id: ID!, $head: GitObjectID!) { enqueuePullRequest(input: {pullRequestId: $id, expectedHeadOid: $head}) { mergeQueueEntry { position } } }`,
		map[string]any{"id": p.ID, "head": p.HeadRefOid}); len(errs) > 0 {
		s.t.Errorf("#%d is queued: %v", number, errs)
	}
}

func (s *queueStory) branch(number int) string {
	for branch, n := range s.numbers {
		if n == number {
			return branch
		}
	}
	return ""
}

// line is the queue as GraphQL has it: each entry's branch and state.
func (s *queueStory) line() []string {
	s.t.Helper()
	var data struct {
		Repository struct {
			MergeQueue struct {
				Entries struct {
					Nodes []struct {
						Position    int
						State       string
						PullRequest struct{ Number int }
						HeadCommit  *struct{ Oid string }
					}
				}
			}
		}
	}
	s.as(s.bot.token).graphql(`{ repository(owner: "acme", name: "api") { mergeQueue { entries(first: 9) { nodes { position state pullRequest { number } headCommit { oid } } } } } }`, &data)
	entries, groups := data.Repository.MergeQueue.Entries.Nodes, s.groups()
	out := make([]string, 0, len(entries))
	for i, e := range entries {
		out = append(out, s.branch(e.PullRequest.Number)+" "+e.State)
		commit := ""
		if e.HeadCommit != nil {
			commit = e.HeadCommit.Oid
		}
		if e.Position != i+1 || groups[e.PullRequest.Number] != commit {
			s.t.Errorf("entry %d: %+v at %q, and its branch at %q", i+1, e, commit, groups[e.PullRequest.Number])
		}
	}
	return out
}

func (s *queueStory) wantLine(want ...string) {
	s.t.Helper()
	if got := s.line(); !slices.Equal(got, want) {
		s.t.Errorf("the queue is %q, want %q", got, want)
	}
}

// wantLeft checks why each pull request last left the queue, as the webhook told the
// bot, and as the timeline does.
func (s *queueStory) wantLeft(want map[string]string) {
	s.t.Helper()
	words := map[string]string{"merged": "MERGE", "failed_checks": "CI_FAILURE", "checks_timed_out": "CI_TIMEOUT", "merge_conflict": "MERGE_CONFLICT"}
	for _, branch := range queueBranches() {
		var data struct {
			Repository struct {
				PullRequest struct {
					TimelineItems struct {
						Nodes []struct{ Reason string }
					}
				}
			}
		}
		s.as(s.bot.token).graphql(fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { timelineItems(last: 1, itemTypes: REMOVED_FROM_MERGE_QUEUE_EVENT) { nodes { ... on RemovedFromMergeQueueEvent { reason } } } } } }`, s.numbers[branch]), &data)
		timeline := ""
		for _, n := range data.Repository.PullRequest.TimelineItems.Nodes {
			timeline = words[n.Reason]
		}
		if s.left[branch] != want[branch] || timeline != want[branch] {
			s.t.Errorf("%s left the queue for %q by the webhook and %q by the timeline, want %q", branch, s.left[branch], timeline, want[branch])
		}
	}
}

// 1. Alice pushes five branches and opens a pull request of each. The CI passes every
// head, as each is fine alone. Bob approves, and the bot queues them in turn. The CI's
// machines for groups are down for now.
func (s *queueStory) queuesFive() {
	s.first = s.main()
	s.clone(s.ci.dir, s.ci.token)
	s.clone(s.bot.dir, s.bot.token)
	dir := s.t.TempDir()
	s.clone(dir, world.Token(world.Alice))
	if err := os.Mkdir(filepath.Join(dir, "embeds"), 0o700); err != nil {
		s.t.Fatal(err)
	}
	for _, branch := range queueBranches() {
		s.git(dir, "switch", "--quiet", "--create", branch, "origin/main")
		switch branch {
		case "rename":
			s.git(dir, "mv", "handlers.go", "users.go")
			s.commits(dir, "NEWS", "handlers.go is now users.go\n")
		case "embed":
			if err := os.MkdirAll(filepath.Join(dir, "embeds"), 0o700); err != nil {
				s.t.Fatal(err)
			}
			s.commits(dir, "embeds/report", "handlers.go\n")
		case "news":
			s.commits(dir, "NEWS", "There is news\n")
		default:
			s.commits(dir, branch+".txt", branch+"\n")
		}
		s.git(dir, "push", "--quiet", "origin", branch)
		p := s.rest(world.Alice, http.MethodPost, queueAPI+"/pulls", fmt.Sprintf(`{"title":"Add %[1]s","base":"main","head":%[1]q}`, branch))
		n, _ := p["number"].(float64)
		s.numbers[branch] = int(n)
	}
	s.runs(false)
	s.wantLine() // nobody has approved them
	for _, branch := range queueBranches() {
		s.rest(world.Bob, http.MethodPost, fmt.Sprintf("%s/pulls/%d/reviews", queueAPI, s.numbers[branch]), `{"event":"APPROVE"}`)
	}
	s.runs(false)
	s.wantLine("rename AWAITING_CHECKS", "embed AWAITING_CHECKS", "news UNMERGEABLE", "stall AWAITING_CHECKS", "last AWAITING_CHECKS")
	s.wantLeft(nil)
}

// 2. The CI is back, but for a machine that dies with stall's group. The first pull
// request lands. The second, on top of it, embeds a file that is gone, and the third
// conflicts, so both are thrown out, and the two behind are built again.
func (s *queueStory) landsFirst() {
	s.dead = s.numbers["stall"]
	s.ciTests()
	s.wantLine("stall AWAITING_CHECKS", "last AWAITING_CHECKS")
	out := deliver(s.t, s.f, "")
	if !out.Settled {
		s.t.Errorf("not settled: %+v", out)
	}
	s.ciHears()
	if len(s.jobs) != 2 {
		s.t.Errorf("the CI is to test %+v, want the two groups built again", s.jobs)
	}
	if s.pull("acme/api", s.numbers["rename"])["merge_commit_sha"] != s.main() {
		s.t.Error("main isn't at the first one's commit")
	}
}

// 3. The bot is told why each left. It brings main into both, by git, mends them, and
// queues them again once the CI has passed their new heads and bob has looked again.
func (s *queueStory) mends() {
	s.botWorks()
	s.wantLeft(map[string]string{"rename": "MERGE", "embed": "CI_FAILURE", "news": "MERGE_CONFLICT"})
	if s.broken[s.numbers["embed"]] != "CI_FAILURE" || s.broken[s.numbers["news"]] != "MERGE_CONFLICT" || len(s.broken) != 2 {
		s.t.Fatalf("the bot is to mend %v", s.broken)
	}
	for branch, want := range map[string]string{"embed": "clean", "news": "dirty"} { // so that alone doesn't tell the bot
		if got := s.pull("acme/api", s.numbers[branch])["mergeable_state"]; got != want {
			s.t.Errorf("thrown out, %s is %v, want %s", branch, got, want)
		}
	}
	dir := s.bot.dir
	s.git(dir, "fetch", "--quiet", "origin")
	for _, fix := range []struct{ branch, file, text string }{
		{"embed", "embeds/report", "users.go\n"},
		{"news", "NEWS", "handlers.go is now users.go\nThere is news\n"},
	} {
		s.git(dir, "switch", "--quiet", fix.branch)
		s.git(dir, "merge", "--quiet", "--strategy-option", "theirs", "--message", "Merge main", "origin/main")
		s.commits(dir, fix.file, fix.text)
		s.git(dir, "push", "--quiet", "origin", fix.branch)
		delete(s.broken, s.numbers[fix.branch])
	}
	s.runs(true)
	s.wantLine("stall AWAITING_CHECKS", "last MERGEABLE") // the pushes dismissed bob's approvals
	for _, branch := range []string{"embed", "news"} {
		s.rest(world.Bob, http.MethodPost, fmt.Sprintf("%s/pulls/%d/reviews", queueAPI, s.numbers[branch]), `{"event":"APPROVE"}`)
	}
	s.runs(true)
	s.wantLine("stall AWAITING_CHECKS", "last MERGEABLE", "embed MERGEABLE", "news MERGEABLE")
}

// 4. Three have passed and wait behind the one whose check never ends. When its hour is
// over it is thrown out, and the bot, which finds nothing wrong with it, queues it
// again, behind them. The three are built again without it.
func (s *queueStory) timesOut() {
	was := s.main()
	advance := func(d string) {
		s.t.Helper()
		s.f.do(http.MethodPost, "/_twin/clock", "", `{"advance":"`+d+`"}`)
	}
	advance("50m")
	s.runs(false)
	if len(s.line()) != 4 {
		s.t.Errorf("before its hour is over the queue is %q", s.line())
	}
	advance("11m")
	for _, a := range []*queueApp{s.ci, s.bot} { // an installation's token lasts an hour
		a.token = issuerOn(s.t, s.f).Token(a.slug, world.Org, apptest.Ask{}).Token
		s.git(a.dir, "remote", "set-url", "origin", strings.Replace(s.f.srv.URL, "://", "://x-access-token:"+a.token+"@", 1)+"/acme/api.git")
	}
	s.token = s.ci.token
	s.runs(false)
	s.wantLine("last AWAITING_CHECKS", "embed AWAITING_CHECKS", "news AWAITING_CHECKS", "stall AWAITING_CHECKS")
	s.wantLeft(map[string]string{"rename": "MERGE", "embed": "CI_FAILURE", "news": "MERGE_CONFLICT", "stall": "CI_TIMEOUT"})
	if s.main() != was {
		s.t.Error("main moved")
	}
}

// 5. The machine is mended. The CI passes the last group first, so that when the front
// one has passed, all four land together.
func (s *queueStory) landsRest() {
	s.dead = 0
	last := s.groups()[s.numbers["stall"]]
	s.ciTests()
	s.runs(true)
	s.wantLine()
	s.wantLeft(map[string]string{"rename": "MERGE", "embed": "MERGE", "news": "MERGE", "stall": "MERGE", "last": "MERGE"})
	if s.main() != last || len(s.watched) != 0 || len(s.jobs) != 0 {
		s.t.Errorf("main is at %s, want %s; the bot watches %v, the CI has %v", s.main(), last, s.watched, s.jobs)
	}
	for _, branch := range queueBranches() {
		p := s.pull("acme/api", s.numbers[branch])
		if p["merged"] != true || asObject(p["merged_by"])["login"] != shipperBot+"[bot]" {
			s.t.Errorf("%s: merged %v by %v", branch, p["merged"], p["merged_by"])
		}
	}
	dir := s.t.TempDir()
	s.clone(dir, s.ci.token)
	want := []string{} // one commit's own words, or else the title
	for _, squash := range [][2]string{{"rename", "Write NEWS"}, {"last", "Write last.txt"}, {"embed", "Add embed"}, {"news", "Add news"}, {"stall", "Write stall.txt"}} {
		want = append(want, fmt.Sprintf("%s (#%d)", squash[1], s.numbers[squash[0]]))
	}
	if got := strings.Split(s.git(dir, "log", "--reverse", "--format=%s", s.first+"..origin/main"), "\n"); !slices.Equal(got, want) {
		s.t.Errorf("main has %q, want %q", got, want)
	}
	if got, want := s.git(dir, "show", "HEAD:NEWS"), "handlers.go is now users.go\nThere is news"; got != want || s.git(dir, "show", "HEAD:embeds/report") != "users.go" {
		s.t.Errorf("NEWS is %q, want %q", got, want)
	}
}

// 6. What deploys main has been told of each push. Two were of main, one for each
// landing, each from where the last one ended, and the second has four commits. The
// events feed has the same two.
func (s *queueStory) deployed() {
	at := s.first
	var commits []int
	for _, n := range s.deployer.takes() {
		if n.Ref != "refs/heads/main" {
			continue
		}
		if n.Before != at || n.Sender.Login != "github-merge-queue[bot]" {
			s.t.Errorf("main is pushed from %s by %s, and was at %s", n.Before, n.Sender.Login, at)
		}
		at = n.After
		commits = append(commits, len(n.Commits))
	}
	if at != s.main() || !slices.Equal(commits, []int{1, 4}) {
		s.t.Errorf("pushes of main with %v commits, to %s, want 1 and 4, to %s", commits, at, s.main())
	}
	at = s.main()
	c := s.as(world.Token(world.Carol))
	for _, e := range c.list(c.do(http.MethodGet, queueAPI+"/events?per_page=100", "")) {
		if p := asObject(e["payload"]); e["type"] == "PushEvent" && p["ref"] == "refs/heads/main" && at != s.first {
			if p["head"] != at || asObject(e["actor"])["login"] != "github-merge-queue[bot]" {
				s.t.Errorf("the feed has a push of main to %v by %v, want it to %s", p["head"], asObject(e["actor"])["login"], at)
			}
			at = fmt.Sprint(p["before"])
		}
	}
	if at != s.first {
		s.t.Errorf("the feed's pushes of main go back to %s, want %s", at, s.first)
	}
}

// 7. The saved log loads as the same pull requests and deliveries, and calls nobody.
func (s *queueStory) replays() {
	for _, a := range []*queueApp{s.ci, s.bot, s.deployer} {
		a.host.on(func(_ http.ResponseWriter, _ *http.Request, name string, _ hookPayload) {
			s.t.Errorf("a replay sent %s", name)
		})
	}
	was, saved := owedAfter(s.t, s.f, 0), s.f.do(http.MethodGet, "/_twin/events", "", "").body
	for i := range was {
		if was[i].State == "withheld" {
			was[i].State = "past" // as whatever was never sent
		}
	}
	if landings := strings.Count(saved, `"type":"merge_group_merged"`); landings != 2 {
		s.t.Errorf("%d landings, want two", landings)
	}
	again := serveEventsAs(s.t, s.f.srv.URL, []byte(saved), s.f.twin.ReadClock().Now)
	if is := owedAfter(s.t, again, 0); !reflect.DeepEqual(is, was) {
		s.t.Errorf("replayed, %q\nwas %q", names(is), names(was))
	}
	if out := deliver(s.t, again, ""); len(out.Delivered) != 0 || !out.Settled {
		s.t.Errorf("the replay delivers %q, settled %v", names(out.Delivered), out.Settled)
	}
	path, token := queueAPI+"/pulls?state=all", world.Token(world.Alice)
	if was, is := s.f.do(http.MethodGet, path, token, "").body, strings.ReplaceAll(again.do(http.MethodGet, path, token, "").body, again.srv.URL, s.f.srv.URL); is != was {
		s.t.Errorf("replayed, the pull requests are\n%s\nwere\n%s", is, was)
	}
}
