package agreement

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The updatedAt bump rules (card 013), observed the way a consumer sees them:
// each case appends one event through the control plane on the base world
// and reads, over REST and GraphQL, every updatedAt the test watches. The
// subjects the case names must read the event's time on every API that serves
// them, and every other watched timestamp must not move. The expectations
// are written from docs/domain-pull-requests.md "updatedAt" and docs/domain.md,
// not from the bump tables, so the tables are checked against the doc.

// bumpCase is one event and what it must bump.
type bumpCase struct {
	name string
	typ  eventlog.Type
	// setup is JSONL appended before the clock moves (empty for none).
	setup []eventlog.Draft
	// event returns the JSONL of the event under test; it may read the twin
	// to find IDs. watch adds subjects to the watch list first.
	event func(b *bumpRun) string
	// wait has the clock bring the event instead of sending it, or, after the
	// event, what it takes a while to do.
	wait  time.Duration
	watch []string
	// want are the subjects whose updatedAt must become the event's time.
	want func(b *bumpRun) []string
}

// bumpRun is the state of a run: the env, the clock's now, and the subjects
// watched. A subject is "acme/api#3", "issue acme/api#17" (a plain issue), "org acme", "repo acme/api", "team
// acme/engineering" or "user alice"; a watched pull request brings its children (labels,
// milestone, comments, reviews) as subjects of their own.
type bumpRun struct {
	t     *testing.T
	en    *env
	cl    *client
	owner world.Viewer
	now   time.Time
	watch []string
	// ids found while running, for later cases.
	ids map[string]int64
}

// emptyRuleset is a ruleset without rules.
const emptyRuleset = `{"name":"trunk","enforcement":"active","include":["~DEFAULT_BRANCH"],"rules":{}}`

// lastSeq is the sequence of the last event, as JSON.
func (b *bumpRun) lastSeq() string {
	b.t.Helper()
	var last struct {
		Seq json.Number `json:"seq"`
	}
	if err := json.Unmarshal([]byte(b.en.control(http.MethodGet, "/__control/status", "").raw), &last); err != nil {
		b.t.Fatal(err)
	}
	return last.Seq.String()
}

func fixed(s string) func(*bumpRun) string         { return func(*bumpRun) string { return s } }
func subjects(s ...string) func(*bumpRun) []string { return func(*bumpRun) []string { return s } }

// TestBumpRulesThroughTheAPIs runs every case in order on one world: later
// cases build on earlier ones (a label is renamed after it is put on a pull
// request), as a story does.
func TestBumpRulesThroughTheAPIs(t *testing.T) {
	t.Parallel()
	en := newEnvFor(t, t, func(*twin.Config) {})
	b := &bumpRun{
		t: t, en: en, cl: en.client(t, "", 100), owner: viewerNamed("owen"), now: epoch(),
		watch: []string{"acme/api#3", "acme/api#11", "org acme", "repo acme/api", "user alice"},
		ids:   map[string]int64{},
	}
	cases := bumpCases()
	covered := map[eventlog.Type]bool{}
	for _, c := range cases {
		covered[c.typ] = true
		b.run(c)
		if t.Failed() {
			return // later cases build on this one
		}
	}
	rules := prproj.BumpRules()
	maps.Copy(rules, orgproj.BumpRules())
	for _, typ := range slices.Sorted(maps.Keys(rules)) {
		if !covered[typ] {
			t.Errorf("no case observes the bump rule for %s through the APIs", typ)
		}
	}
}

func (b *bumpRun) run(c bumpCase) {
	t := b.t
	t.Helper()
	if c.setup != nil {
		b.en.appendEvents(c.setup...)
	}
	b.en.advance(time.Hour)
	b.now = b.now.Add(time.Hour)
	b.watch = append(b.watch, c.watch...)
	event := ""
	if c.event != nil {
		event = c.event(b)
	}
	before := b.snapshot()
	if event != "" {
		b.en.appendEvents(event)
	}
	if c.wait != 0 {
		b.en.advance(c.wait)
		b.now = b.now.Add(c.wait)
	}
	after := b.snapshot()

	now := b.now.Format(time.RFC3339)
	want := c.want(b)
	for _, s := range want {
		apis := 0
		for k, v := range after {
			if subjectOf(k) != s {
				continue
			}
			apis++
			if v != now {
				t.Errorf("%s (%s): %s reads %s, want the event's time %s", c.name, c.typ, k, v, now)
			}
		}
		if apis == 0 {
			t.Errorf("%s (%s): no API serves %s, which should have been bumped", c.name, c.typ, s)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(before)) {
		if slices.Contains(want, subjectOf(k)) {
			continue
		}
		if v, ok := after[k]; ok && v != before[k] {
			t.Errorf("%s (%s): %s moved from %s to %s; it should not be bumped", c.name, c.typ, k, before[k], v)
		}
	}
}

// subjectOf is the subject of a snapshot key "subject (API)".
func subjectOf(k string) string { s, _, _ := strings.Cut(k, " ("); return s }

// snapshot reads every watched updatedAt over both APIs, as "subject (API)"
// to the timestamp.
func (b *bumpRun) snapshot() map[string]string {
	b.t.Helper()
	out := map[string]string{}
	for _, s := range b.watch {
		kind, name, ok := strings.Cut(s, " ")
		switch {
		case !ok:
			b.readPull(out, s)
		case kind == "org":
			out[s+" (REST)"] = str(obj(b.cl.get(b.owner, "/orgs/"+name).body)["updated_at"])
			out[s+" (GraphQL)"] = str(obj(b.gql(fmt.Sprintf(`{ organization(login: %q) { updatedAt } }`, name))["organization"])["updatedAt"])
		case kind == "user":
			out[s+" (REST)"] = str(obj(b.cl.get(b.owner, "/users/"+name).body)["updated_at"])
			out[s+" (GraphQL)"] = str(obj(b.gql(fmt.Sprintf(`{ user(login: %q) { updatedAt } }`, name))["user"])["updatedAt"])
		case kind == "repo":
			r := b.cl.get(b.owner, "/repos/"+name)
			if r.status == http.StatusNotFound {
				continue // not created yet
			}
			out[s+" (REST)"] = str(obj(r.body)["updated_at"])
			out[s+" (GraphQL)"] = str(obj(b.gql(fmt.Sprintf(`{ %s { updatedAt } }`, gqlRepoRoot(name)))["repository"])["updatedAt"])
		case kind == "suite":
			r := b.cl.get(b.owner, checkSuitePath(name))
			if r.status != http.StatusOK {
				b.t.Fatalf("%s: GET returned %d: %s", s, r.status, trim(r.raw))
			}
			out[s+" (REST)"] = str(obj(r.body)["updated_at"])
		case kind == "team":
			b.readTeam(out, s, name)
		case kind == "issue":
			repo, number, _ := strings.Cut(name, "#")
			r := b.cl.get(b.owner, "/repos/"+repo+"/issues/"+number)
			if r.status == http.StatusNotFound {
				continue // not opened yet
			}
			out[s+" (REST)"] = str(obj(r.body)["updated_at"])
		default:
			b.t.Fatalf("unknown subject %q", s)
		}
	}
	for k, v := range out {
		if v == "" {
			b.t.Fatalf("%s: no updatedAt read", k)
		}
	}
	return out
}

// readPull reads a pull request's updatedAt and its children's.
func (b *bumpRun) readPull(out map[string]string, s string) {
	repo, number, _ := strings.Cut(s, "#")
	r := b.cl.get(b.owner, "/repos/"+repo+"/pulls/"+number)
	if r.status == http.StatusNotFound {
		return // not opened yet
	}
	rest := obj(r.body)
	out[s+" (REST)"] = str(rest["updated_at"])
	if m := obj(rest["milestone"]); m != nil {
		out[fmt.Sprintf("%s milestone %v (REST)", repo, m["number"])] = str(m["updated_at"])
	}
	for _, c := range list(b.cl.get(b.owner, "/repos/"+repo+"/issues/"+number+"/comments?per_page=100").body) {
		out[fmt.Sprintf("issue comment %v (REST)", obj(c)["id"])] = str(obj(c)["updated_at"])
	}
	for _, c := range list(b.cl.get(b.owner, "/repos/"+repo+"/pulls/"+number+"/comments?per_page=100").body) {
		out[fmt.Sprintf("review comment %v (REST)", obj(c)["id"])] = str(obj(c)["updated_at"])
	}
	pr := obj(obj(b.gql(fmt.Sprintf(`{ %s { pullRequest(number: %s) {
		updatedAt
		milestone { number updatedAt }
		labels(first: 100) { nodes { name updatedAt } }
		comments(first: 100) { nodes { databaseId updatedAt } }
		reviews(first: 100) { nodes { databaseId updatedAt } }
		reviewThreads(first: 100) { nodes { comments(first: 100) { nodes { databaseId updatedAt } } } }
	} } }`, gqlRepoRoot(repo), number))["repository"])["pullRequest"])
	out[s+" (GraphQL)"] = str(pr["updatedAt"])
	if m := obj(pr["milestone"]); m != nil {
		out[fmt.Sprintf("%s milestone %v (GraphQL)", repo, m["number"])] = str(m["updatedAt"])
	}
	for _, l := range list(obj(pr["labels"])["nodes"]) {
		out[fmt.Sprintf("%s label %s (GraphQL)", repo, str(obj(l)["name"]))] = str(obj(l)["updatedAt"])
	}
	for _, c := range list(obj(pr["comments"])["nodes"]) {
		out[fmt.Sprintf("issue comment %v (GraphQL)", obj(c)["databaseId"])] = str(obj(c)["updatedAt"])
	}
	for _, r := range list(obj(pr["reviews"])["nodes"]) {
		out[fmt.Sprintf("review %v (GraphQL)", obj(r)["databaseId"])] = str(obj(r)["updatedAt"])
	}
	for _, th := range list(obj(pr["reviewThreads"])["nodes"]) {
		for _, c := range list(obj(obj(th)["comments"])["nodes"]) {
			out[fmt.Sprintf("review comment %v (GraphQL)", obj(c)["databaseId"])] = str(obj(c)["updatedAt"])
		}
	}
}

// gql runs a query as the owner and fails on any error.
func (b *bumpRun) gql(query string) map[string]any {
	b.t.Helper()
	r := b.cl.graphql(b.owner, query)
	if len(r.errors) != 0 {
		b.t.Fatalf("%s: %+v", query, r.errors)
	}
	return r.data
}

// restList reads a REST list as the owner.
func (b *bumpRun) restList(path string) []map[string]any {
	b.t.Helper()
	items := list(b.cl.get(b.owner, path).body)
	out := make([]map[string]any, 0, len(items))
	for _, x := range items {
		out = append(out, obj(x))
	}
	return out
}

// find is the ID of the first element of a REST list that matches, or fails.
func (b *bumpRun) find(path string, match func(map[string]any) bool) int64 {
	b.t.Helper()
	for _, x := range b.restList(path) {
		if match(x) {
			id, ok := x["id"].(float64)
			if !ok {
				b.t.Fatalf("%s: no id in %v", path, x)
			}
			return int64(id)
		}
	}
	b.t.Fatalf("%s: nothing matches", path)
	return 0
}

// issueType is the ID of acme's issue type of that name.
func (b *bumpRun) issueType(name string) int64 {
	b.t.Helper()
	return b.find("/orgs/acme/issue-types", func(x map[string]any) bool { return str(x["name"]) == name })
}

func login(x map[string]any) string { return str(obj(x["user"])["login"]) }

// unresolvedThread is the ID of an unresolved thread of acme/api#3 (its root
// comment's ID).
func (b *bumpRun) unresolvedThread() int64 {
	b.t.Helper()
	pr := obj(obj(b.gql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) {
		reviewThreads(first: 100) { nodes { isResolved comments(first: 1) { nodes { databaseId } } } } } } }`)["repository"])["pullRequest"])
	for _, th := range list(obj(pr["reviewThreads"])["nodes"]) {
		if resolved, _ := obj(th)["isResolved"].(bool); !resolved {
			id, _ := obj(list(obj(obj(th)["comments"])["nodes"])[0])["databaseId"].(float64)
			return int64(id)
		}
	}
	b.t.Fatal("acme/api#3 has no unresolved thread")
	return 0
}

const (
	p3 = `"repo":"acme/api","number":3`
)

// stackPushes make two branches, stack-a from main and stack-b from
// stack-a, for pull requests that stack on each other.
func stackPushes() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "stack-a", From: "main", Commits: []prdomain.PushedCommit{{Message: "Stack a", Files: []prdomain.File{{Path: "stack-a.txt", Content: "a\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "stack-b", From: "stack-a", Commits: []prdomain.PushedCommit{{Message: "Stack b", Files: []prdomain.File{{Path: "stack-b.txt", Content: "b\n"}}}}}),
	}
}

// nothing and pr3 are the commonest expectations.
var (
	nothing = subjects()
	pr3     = subjects("acme/api#3")
)

func bumpCases() []bumpCase {
	// Use the original PR head before later push cases create automatic suites.
	return slices.Concat(checkBumpCases(), commitCommentBumpCases(), deploymentBumpCases(), actionsBumpCases(), actionsConfigCases(), pullCases(), refCases(), issueCases(), issueLinkCases(), subscriptionBumpCases(), commentCases(), pendingCases(), repoCases(), orgCases(), issueTypeBumpCases(), membershipBumpCases(), teamCases(), queueBumpCases(), releaseBumpCases(), releaseReactionBumpCases())
}

// pullCases are what is done to a pull request itself, and pushes.
func pullCases() []bumpCase {
	return []bumpCase{
		// The pull request's own fields: each bumps it at once (captured).
		{name: "title edited", typ: "pr_edited", event: fixed(eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: 3, Title: new("Rework configuration loading (v2)")})), want: pr3},
		{name: "converted to draft", typ: "pr_converted_to_draft", event: fixed(eventlog.By("alice", prdomain.PRConvertedToDraft{Repo: "acme/api", Number: 3})), want: pr3},
		{name: "ready for review", typ: "pr_ready_for_review", event: fixed(eventlog.By("alice", prdomain.PRReadyForReview{Repo: "acme/api", Number: 3})), want: pr3},
		// Believed (card 222).
		{name: "auto-merge enabled", typ: "auto_merge_enabled", setup: []eventlog.Draft{eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}})},
			event: fixed(eventlog.By("alice", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 3, Method: gitmodel.Squash})), want: pr3},
		{name: "auto-merge disabled", typ: "auto_merge_disabled", event: fixed(eventlog.By("alice", prdomain.AutoMergeDisabled{Repo: "acme/api", Number: 3})), want: pr3},
		{name: "labelled", typ: "issue_labeled", event: fixed(eventlog.By("alice", prdomain.IssueLabeled{Repo: "acme/api", Number: 3, Label: "bug"})), want: pr3},
		{name: "unlabelled", typ: "issue_unlabeled", event: fixed(eventlog.By("alice", prdomain.IssueUnlabeled{Repo: "acme/api", Number: 3, Label: "bug"})), want: pr3},
		{name: "demilestoned", typ: "issue_demilestoned", event: fixed(eventlog.By("alice", prdomain.IssueDemilestoned{Repo: "acme/api", Number: 3})), want: pr3},
		{name: "milestoned", typ: "issue_milestoned", event: fixed(eventlog.By("alice", prdomain.IssueMilestoned{Repo: "acme/api", Number: 3, Milestone: 2})), want: pr3},
		// An assignment bumps only when it leaves the issue with one assignee
		// or with none (card 096, believed): the pull request has alice.
		{name: "a second assignee", typ: "issue_assigned", event: fixed(eventlog.By("alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 3, User: "bob"})), want: nothing},
		{name: "one of two taken off", typ: "issue_unassigned", event: fixed(eventlog.By("alice", prdomain.IssueUnassigned{Repo: "acme/api", Number: 3, User: "alice"})), want: nothing},
		{name: "the last taken off", typ: "issue_unassigned", event: fixed(eventlog.By("alice", prdomain.IssueUnassigned{Repo: "acme/api", Number: 3, User: "bob"})), want: pr3},
		{name: "the first assigned", typ: "issue_assigned", event: fixed(eventlog.By("alice", prdomain.IssueAssigned{Repo: "acme/api", Number: 3, User: "alice"})), want: pr3},
		{name: "review requested", typ: "pr_review_requested", event: fixed(eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Reviewer: "owen"})), want: pr3},
		{name: "review request removed", typ: "pr_review_request_removed", event: fixed(eventlog.By("alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 3, Reviewer: "owen"})), want: pr3},
		{name: "locked", typ: "issue_locked", event: fixed(eventlog.By("alice", prdomain.IssueLocked{Repo: "acme/api", Number: 3, Reason: "resolved"})), want: pr3},
		{name: "unlocked", typ: "issue_unlocked", event: fixed(eventlog.By("alice", prdomain.IssueUnlocked{Repo: "acme/api", Number: 3})), want: pr3},

		// Pushes: the head's pull requests at the push's time, whatever the
		// commits' dates (captured); not the base's (believed). acme/api's
		// rule dismisses stale approvals, so dana's approval of api#3 takes
		// the push's time too (captured).
		{name: "a push to the head with commits dated 2020", typ: "commits_pushed", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["stale approval"] = b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "APPROVED" })
			head := str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/pulls/3").body)["head"])["ref"])
			return []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: head, Commits: []prdomain.PushedCommit{{Message: "Old", Author: &prdomain.Person{Name: "Alice", Email: "alice@example.com", Date: new(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC))}, Files: []prdomain.File{{Path: "old.txt", Content: "old\n"}}}}})}
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("review %d", b.ids["stale approval"])}
		}},
		{name: "a push to the base", typ: "commits_pushed", event: fixed(eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Base moves", Files: []prdomain.File{{Path: "base.txt", Content: "base\n"}}}}})), want: nothing},

		// Opening sets updatedAt to createdAt; a merge bumps the pull request
		// and, as a push to its base, the open pull requests headed there.
		{name: "opened", typ: "pr_opened", setup: stackPushes(), watch: []string{"acme/api#15"},
			event: fixed(eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Stack a", Base: "main", Head: "stack-a"})), want: subjects("acme/api#15")},
		{name: "closed", typ: "pr_closed", event: fixed(eventlog.By("alice", prdomain.PRClosed{Repo: "acme/api", Number: 15})), want: subjects("acme/api#15")},
		{name: "reopened", typ: "pr_reopened", event: fixed(eventlog.By("alice", prdomain.PRReopened{Repo: "acme/api", Number: 15})), want: subjects("acme/api#15")},
		{name: "merged into another pull request's head", typ: "pr_merged", watch: []string{"acme/api#16"},
			setup: []eventlog.Draft{eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Stack b", Base: "stack-a", Head: "stack-b"})},
			event: fixed(eventlog.By("alice", prdomain.PRMerged{Repo: "acme/api", Number: 16, Method: gitmodel.MergeCommit})), want: subjects("acme/api#16", "acme/api#15")},
		{name: "head branch deleted", typ: "head_ref_deleted", event: fixed(eventlog.By("alice", prdomain.HeadRefDeleted{Repo: "acme/api", Number: 16})), want: subjects("acme/api#16")},
	}
}

// refCases are refs and branches written directly (cards 107 and 110), after
// pullCases, whose pull requests they move.
func refCases() []bumpCase {
	return []bumpCase{
		// Refs written directly (card 107): a tag made, moved and deleted
		// bumps nothing; a pull request's head moved by a ref update is a
		// push to it (believed: docs/domain-git.md).
		{name: "a tag made", typ: "ref_created", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.RefCreated{Repo: "acme/api", Ref: "refs/tags/bump", SHA: b.refSHA("heads/main")})}
		}, want: nothing},
		{name: "a pull request's head moved by a ref update", typ: "ref_updated",
			setup: []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "bump-ahead", From: "rework-config", Commits: []prdomain.PushedCommit{{Message: "Ahead", Files: []prdomain.File{{Path: "ahead.txt", Content: "ahead\n"}}}}})},
			event: func(b *bumpRun) []eventlog.Draft {
				if head := str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/pulls/3").body)["head"])["ref"]); head != "rework-config" {
					b.t.Fatalf("api#3's head is %q, not the rework-config the setup pushed ahead of", head)
				}
				return []eventlog.Draft{eventlog.By("alice", prdomain.RefUpdated{Repo: "acme/api", Ref: "refs/heads/rework-config", SHA: b.refSHA("heads/bump-ahead")})}
			}, want: pr3},
		{name: "a tag deleted", typ: "ref_deleted", event: fixed(eventlog.By("alice", prdomain.RefDeleted{Repo: "acme/api", Ref: "refs/tags/bump"})), want: nothing},

		// Branches (card 110): a branch no pull request names renamed bumps
		// nothing (bump-ahead heads no pull request); a merge into a pull request's head is a push to it
		// (believed: docs/domain-git.md).
		{name: "a branch renamed", typ: "branch_renamed", event: fixed(eventlog.By("alice", prdomain.BranchRenamed{Repo: "acme/api", Branch: "bump-ahead", NewName: "bump-renamed"})), want: nothing},
		{name: "a branch merged into a pull request's head", typ: "branches_merged",
			setup: []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "bump-side", From: "main", Commits: []prdomain.PushedCommit{{Message: "Side", Files: []prdomain.File{{Path: "bump-side.txt", Content: "side\n"}}}}})},
			event: fixed(eventlog.By("alice", prdomain.BranchesMerged{Repo: "acme/api", Base: "rework-config", Head: "bump-side"})), want: pr3},
		// Card 135: a pull request's base renamed retargets it, a base
		// change that bumps it; its head renamed bumps nothing (both
		// believed: docs/domain-pull-requests.md#retargets).
		{name: "a pull request's base renamed", typ: "branch_renamed",
			setup: []eventlog.Draft{eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: 3, Base: new("bump-side")})},
			event: fixed(eventlog.By("alice", prdomain.BranchRenamed{Repo: "acme/api", Branch: "bump-side", NewName: "bump-base"})), want: pr3},
		{name: "a pull request's head renamed", typ: "branch_renamed",
			event: fixed(eventlog.By("alice", prdomain.BranchRenamed{Repo: "acme/api", Branch: "rework-config", NewName: "rework-config-two"})), want: nothing},
		{name: "a pull request's head renamed back", typ: "branch_renamed",
			event: fixed(eventlog.By("alice", prdomain.BranchRenamed{Repo: "acme/api", Branch: "rework-config-two", NewName: "rework-config"})), want: nothing},
		{name: "a pull request's base renamed back", typ: "branch_renamed", setup: []eventlog.Draft{eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: 3, Base: new("main")})},
			event: fixed(eventlog.By("alice", prdomain.BranchRenamed{Repo: "acme/api", Branch: "bump-base", NewName: "bump-side"})), want: nothing},
		// Card 124: a revert's commit goes on a new branch, which no pull
		// request is from yet (believed: docs/domain-git.md#branches).
		{name: "a commit reverted onto a new branch", typ: "commit_reverted",
			setup: []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "bump-revert", From: "main", Commits: []prdomain.PushedCommit{{Message: "To revert", Files: []prdomain.File{{Path: "bump-revert.txt", Content: "revert\n"}}}}})},
			event: func(b *bumpRun) []eventlog.Draft {
				return []eventlog.Draft{eventlog.By("alice", prdomain.CommitReverted{Repo: "acme/api", Commit: b.refSHA("heads/bump-revert"), Onto: "bump-revert", Branch: "bump-reverted"})}
			}, want: nothing},

		// Card 274: a fork's sync bumps nothing of its upstream's.
		{name: "a fork synced", typ: "fork_synced", want: nothing, event: fixed(eventlog.By("alice", prdomain.ForkSynced{Repo: "alice/dotfiles", Branch: "main"})),
			setup: []eventlog.Draft{
				eventlog.By("alice", orgdomain.RepoForked{Source: "frank/dotfiles", Owner: "alice", Name: "dotfiles"}),
				eventlog.By("frank", prdomain.CommitsPushed{Repo: "frank/dotfiles", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Ahead of the fork", Files: []prdomain.File{{Path: "ahead.txt", Content: "ahead\n"}}}}}),
			}},

		// Contents (card 111): a file written, a file deleted and
		// createCommitOnBranch on a pull request's head are each a push to it
		// (a write captured in pr-bumps; the other two believed:
		// docs/domain-git.md#contents).
		{name: "a file written on a pull request's head", typ: "file_committed",
			event: fixed(eventlog.By("owen", prdomain.FileCommitted{Repo: "acme/api", Branch: "rework-config", Path: "bump-contents.txt", ContentBase64: "Y29udGVudHMK", Message: "Contents"})), want: pr3},
		{name: "a file deleted on a pull request's head", typ: "file_deleted", event: func(b *bumpRun) []eventlog.Draft {
			sha := str(obj(b.cl.get(b.owner, "/repos/acme/api/contents/bump-contents.txt?ref=rework-config").body)["sha"])
			return []eventlog.Draft{eventlog.By("alice", prdomain.FileDeleted{Repo: "acme/api", Branch: "rework-config", Path: "bump-contents.txt", SHA: sha, Message: "Drop contents"})}
		}, want: pr3},
		{name: "createCommitOnBranch on a pull request's head", typ: "branch_committed", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.BranchCommitted{Repo: "acme/api", Branch: "rework-config", ExpectedHeadID: b.refSHA("heads/rework-config"), Headline: "Committed", Additions: []prdomain.File{{Path: "bump-committed.txt", ContentBase64: "Y29tbWl0dGVkCg=="}}})}
		}, want: pr3},

		// Objects made directly (card 108) are reachable from no ref, so
		// they bump nothing.
		{name: "a blob made", typ: "blob_created", event: fixed(eventlog.By("alice", prdomain.BlobCreated{Repo: "acme/api", Content: "YmxvYgo="})), want: nothing},
		{name: "a tree made", typ: "tree_created", event: fixed(eventlog.By("alice", prdomain.TreeCreated{Repo: "acme/api", Entries: []prdomain.TreeEntrySpec{{Path: "t.txt", Mode: "100644", Type: "blob", Content: new("t\n")}}})), want: nothing},
		{name: "a commit made", typ: "commit_created", event: func(b *bumpRun) []eventlog.Draft {
			main := b.refSHA("heads/main")
			tree := str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/git/commits/"+main).body)["tree"])["sha"])
			sig := `{"name":"Alice","email":"alice@example.com","date":"2024-01-01T00:00:00Z"}`
			return []eventlog.Draft{eventlog.By("alice", prdomain.CommitCreated{Repo: "acme/api", Message: "Loose\n", Tree: tree, Parents: []string{main}, Author: RAW(sig), Committer: RAW(sig)})}
		}, want: nothing},
		{name: "an annotated tag made", typ: "tag_created", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.TagCreated{Repo: "acme/api", Tag: "loose", Message: "Loose\n", Object: b.refSHA("heads/main"), Tagger: prdomain.GitSignature{Name: "Alice", Email: "alice@example.com", Date: "2024-01-01T00:00:00Z"}})}
		}, want: nothing},
	}
}

// refSHA is the commit a ref of acme/api names, read over REST.
func (b *bumpRun) refSHA(ref string) string {
	b.t.Helper()
	sha := str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/git/ref/"+ref).body)["object"])["sha"])
	if sha == "" {
		b.t.Fatalf("no ref %s in acme/api", ref)
	}
	return sha
}

// issueCases are what is done to a plain issue, after pullCases: the
// issue takes the number after theirs.
func issueCases() []bumpCase {
	return []bumpCase{
		// A plain issue (card 089) takes the next number after the pull
		// requests'; opening sets updatedAt to createdAt, and an edit, a
		// close and a reopen bump it (captured, docs/domain-issues.md). Read
		// over REST alone (bumpRun.read's "issue" subject); GraphQL's
		// Repository.issue (card 092) reads the same row.
		{name: "issue opened", typ: "issue_opened", watch: []string{"issue acme/api#17"},
			event: fixed(eventlog.By("dana", prdomain.IssueOpened{Repo: "acme/api", Title: "A question"})), want: subjects("issue acme/api#17")},
		{name: "issue edited", typ: "issue_edited", event: fixed(eventlog.By("dana", prdomain.IssueEdited{Repo: "acme/api", Number: 17, Body: new("Why?")})), want: subjects("issue acme/api#17")},
		{name: "issue closed", typ: "issue_closed", event: fixed(eventlog.By("dana", prdomain.IssueClosed{Repo: "acme/api", Number: 17, Reason: prdomain.NotPlanned})), want: subjects("issue acme/api#17")},
		{name: "issue reopened", typ: "issue_reopened", event: fixed(eventlog.By("alice", prdomain.IssueReopened{Repo: "acme/api", Number: 17})), want: subjects("issue acme/api#17")},

		// Card 091: a closed issue's new reason and its type, set and
		// cleared, bump it (captured: issues-rest 063, 259 and 263).
		{name: "issue closed again", typ: "issue_closed", event: fixed(eventlog.By("dana", prdomain.IssueClosed{Repo: "acme/api", Number: 17})), want: subjects("issue acme/api#17")},
		{name: "issue reason changed", typ: "issue_reason_changed", event: fixed(eventlog.By("dana", prdomain.IssueReasonChanged{Repo: "acme/api", Number: 17, Reason: prdomain.NotPlanned})), want: subjects("issue acme/api#17")},
		{name: "issue type set", typ: "issue_type_changed", event: fixed(eventlog.By("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 17, Type: "Bug"})), want: subjects("issue acme/api#17")},
		{name: "issue type cleared", typ: "issue_type_changed", event: fixed(eventlog.By("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 17})), want: subjects("issue acme/api#17")},

		// Card 092: a transferred issue is bumped where it went, with the
		// target's next number, and nothing else moves; a deleted one
		// leaves nothing to bump (both believed).
		{name: "issue transferred", typ: "issue_transferred",
			setup: []eventlog.Draft{eventlog.By("alice", prdomain.IssueOpened{Repo: "acme/api", Title: "Belongs in ops"})},
			event: func(b *bumpRun) []eventlog.Draft {
				next := 1
				for _, is := range list(b.cl.get(b.owner, "/repos/acme/ops/issues?state=all&per_page=100").body) {
					if n := int(num(obj(is)["number"])); n >= next {
						next = n + 1
					}
				}
				b.ids["transferred"] = int64(next)
				b.watch = append(b.watch, fmt.Sprintf("issue acme/ops#%d", next))
				return []eventlog.Draft{eventlog.By("alice", prdomain.IssueTransferred{Repo: "acme/api", Number: 18, To: "acme/ops"})}
			},
			want: func(b *bumpRun) []string { return []string{fmt.Sprintf("issue acme/ops#%d", b.ids["transferred"])} }},
		{name: "issue deleted", typ: "issue_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", prdomain.IssueDeleted{Repo: "acme/ops", Number: int(b.ids["transferred"])})}
		}, want: subjects()},
	}
}

// issueLinkCases are card 097's: sub-issues, dependencies and pins bump
// neither issue they join (captured: issues-rest 222 to 244, where the parent,
// the sub-issues and the blocked issue read the same updated_at after; pins
// believed). #19 and #20 are two more plain issues, after the transferred #18.
func issueLinkCases() []bumpCase {
	const (
		p17 = `"repo":"acme/api","number":17`
		p19 = `"repo":"acme/api","number":19`
	)
	return []bumpCase{
		{name: "a second plain issue opened", typ: "issue_opened", watch: []string{"issue acme/api#19"},
			event: fixed(eventlog.By("dana", prdomain.IssueOpened{Repo: "acme/api", Title: "A sub-task"})), want: subjects("issue acme/api#19")},
		{name: "a third plain issue opened", typ: "issue_opened", watch: []string{"issue acme/api#20"},
			event: fixed(eventlog.By("dana", prdomain.IssueOpened{Repo: "acme/api", Title: "Another sub-task"})), want: subjects("issue acme/api#20")},
		{name: "sub-issue added", typ: "sub_issue_added", event: fixed(eventlog.By("alice", prdomain.SubIssueAdded{Repo: "acme/api", Number: 17, SubRepo: "acme/api", SubNumber: 19})), want: nothing},
		{name: "a second sub-issue added", typ: "sub_issue_added", event: fixed(eventlog.By("alice", prdomain.SubIssueAdded{Repo: "acme/api", Number: 17, SubRepo: "acme/api", SubNumber: 20})), want: nothing},
		{name: "sub-issue reprioritised", typ: "sub_issue_reprioritized", event: fixed(eventlog.By("alice", prdomain.SubIssueReprioritized{Repo: "acme/api", Number: 17, SubRepo: "acme/api", SubNumber: 20, Before: &prdomain.IssueKey{Repo: "acme/api", Number: 19}})), want: nothing},
		{name: "sub-issue removed", typ: "sub_issue_removed", event: fixed(eventlog.By("alice", prdomain.SubIssueRemoved{Repo: "acme/api", Number: 17, SubRepo: "acme/api", SubNumber: 19})), want: nothing},
		{name: "blocked by added", typ: "blocked_by_added", event: fixed(eventlog.By("alice", prdomain.BlockedByAdded{Repo: "acme/api", Number: 19, BlockerRepo: "acme/api", BlockerNumber: 17})), want: nothing},
		{name: "blocked by removed", typ: "blocked_by_removed", event: fixed(eventlog.By("alice", prdomain.BlockedByRemoved{Repo: "acme/api", Number: 19, BlockerRepo: "acme/api", BlockerNumber: 17})), want: nothing},
		{name: "issue pinned", typ: "issue_pinned", event: fixed(eventlog.By("alice", prdomain.IssuePinned{Repo: "acme/api", Number: 17})), want: nothing},
		{name: "issue unpinned", typ: "issue_unpinned", event: fixed(eventlog.By("alice", prdomain.IssueUnpinned{Repo: "acme/api", Number: 17})), want: nothing},
	}
}

// subscriptionBumpCases are card 101's: a thread subscription, set through
// updateSubscription, bumps nothing (believed, as a repository's watch
// bumps nothing).
func subscriptionBumpCases() []bumpCase {
	return []bumpCase{
		{name: "issue thread subscribed", typ: "issue_subscription_set", watch: []string{"issue acme/api#19"},
			event: fixed(eventlog.By("alice", prdomain.IssueSubscriptionSet{Repo: "acme/api", Number: 19, State: orgdomain.Subscribed})), want: nothing},
		{name: "issue thread unsubscribed", typ: "issue_subscription_set",
			event: fixed(eventlog.By("alice", prdomain.IssueSubscriptionSet{Repo: "acme/api", Number: 19, State: orgdomain.Unsubscribed})), want: nothing},
	}
}

// commentStateCases are card 094's: a comment pinned, unpinned, minimized and
// shown again, which bump nothing.
func commentStateCases() []bumpCase {
	return []bumpCase{
		{name: "issue comment pinned", typ: "issue_comment_pinned", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", prdomain.IssueCommentPinned{Repo: "acme/api", Number: 3, Comment: b.ids["erin's comment"]})}
		}, want: nothing},
		{name: "issue comment unpinned", typ: "issue_comment_unpinned", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", prdomain.IssueCommentUnpinned{Repo: "acme/api", Number: 3, Comment: b.ids["erin's comment"]})}
		}, want: nothing},
		{name: "comment minimized", typ: "comment_minimized", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.CommentMinimized{Repo: "acme/api", Number: 3, Comment: b.ids["erin's comment"], Classifier: prdomain.ClassifierOutdated})}
		}, want: nothing},
		{name: "comment unminimized", typ: "comment_unminimized", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.CommentUnminimized{Repo: "acme/api", Number: 3, Comment: b.ids["erin's comment"]})}
		}, want: nothing},
	}
}

// commentCases are comments, reviews, threads and reactions.
func commentCases() []bumpCase {
	return slices.Concat(commentHeadCases(), commentStateCases(), commentTailCases())
}

// commitCommentBumpCases are a commit comment's and its reactions' (cards 354 and 355): the
// commit's, and no pull request's.
func commitCommentBumpCases() []bumpCase {
	return []bumpCase{
		// A commit comment is the commit's too (card 354; believed).
		{name: "a comment on the head's commit", typ: "commit_comment_posted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: pullHead(b), Body: "On the head"})}
		}, want: nothing},
		{name: "a commit comment edited", typ: "commit_comment_edited", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["commit comment"] = b.find("/repos/acme/api/comments?per_page=100", func(x map[string]any) bool { return x["body"] == "On the head" })
			return []eventlog.Draft{eventlog.By("erin", prdomain.CommitCommentEdited{Repo: "acme/api", Comment: b.ids["commit comment"], Body: "On the head, again"})}
		}, want: nothing},
		{name: "a commit comment reacted to", typ: "commit_comment_reaction_added", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("dana", prdomain.CommitCommentReactionAdded{Repo: "acme/api", Comment: b.ids["commit comment"], Content: prdomain.Eyes})}
		}, want: nothing},
		{name: "the reaction taken back", typ: "commit_comment_reaction_removed", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("dana", prdomain.CommitCommentReactionRemoved{Repo: "acme/api", Comment: b.ids["commit comment"], Content: prdomain.Eyes})}
		}, want: nothing},
		{name: "a commit comment deleted", typ: "commit_comment_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.CommitCommentDeleted{Repo: "acme/api", Comment: b.ids["commit comment"]})}
		}, want: nothing},
	}
}

// deploymentBumpCases are deployments and environments (cards 370 and 371).
func deploymentBumpCases() []bumpCase {
	return []bumpCase{
		// A deployment is the commit's too, and its statuses its own (believed, card 370).
		{name: "the head deployed", typ: "deployment_created", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.DeploymentCreated{Repo: "acme/api", Ref: pullHead(b), SHA: pullHead(b), Task: "deploy", Environment: "bump", RequiredContexts: []string{}, AutoMerge: new(false)})}
		}, want: nothing},
		{name: "its deployment fails", typ: "deployment_status_created", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["deployment"], _ = strconv.ParseInt(b.lastSeq(), 10, 64)
			return []eventlog.Draft{eventlog.By("alice", prdomain.DeploymentStatusCreated{Repo: "acme/api", Deployment: b.ids["deployment"], State: prdomain.DeploymentFailure})}
		}, want: nothing},
		{name: "its deployment deleted", typ: "deployment_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.DeploymentDeleted{Repo: "acme/api", Deployment: b.ids["deployment"]})}
		}, want: nothing},
		// An environment is a setting of the repository's that none of its bodies has (believed, card 371).
		{name: "an environment configured", typ: "environment_configured",
			event: fixed(eventlog.By("owen", prdomain.EnvironmentConfigured{Repo: "acme/api", Name: "bump", WaitTimer: 5, BranchPolicy: prdomain.BranchPolicyCustom})), want: nothing},
		{name: "a name pattern added", typ: "deployment_branch_policy_created",
			event: fixed(eventlog.By("owen", prdomain.DeploymentBranchPolicyCreated{Repo: "acme/api", Environment: "bump", Name: "release/*", Target: prdomain.PolicyBranch})), want: nothing},
		{name: "the name pattern renamed", typ: "deployment_branch_policy_updated", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["name pattern"], _ = strconv.ParseInt(b.lastSeq(), 10, 64)
			return []eventlog.Draft{eventlog.By("owen", prdomain.DeploymentBranchPolicyUpdated{Repo: "acme/api", Environment: "bump", Policy: b.ids["name pattern"], Name: "releases/*"})}
		}, want: nothing},
		{name: "the name pattern removed", typ: "deployment_branch_policy_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", prdomain.DeploymentBranchPolicyDeleted{Repo: "acme/api", Environment: "bump", Policy: b.ids["name pattern"]})}
		}, want: nothing},
		// A job that waits for the environment's reviewer, and is let go: neither moves the pull request whose head it is of.
		{name: "a job's deployment reviewed", typ: "deployments_reviewed", event: func(b *bumpRun) []eventlog.Draft {
			b.en.appendEvents(eventlog.By("owen", prdomain.EnvironmentConfigured{Repo: "acme/api", Name: "bump", Reviewers: []prdomain.EnvironmentReviewer{{User: "alice"}}}))
			b.en.appendEvents(eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: "acme/api", Path: ".github/workflows/bump.yml", Name: "Bump", Event: "workflow_dispatch", SHA: pullHead(b), Branch: "rework-config", Title: "Bump", Jobs: prdomain.Plan{{Key: "ship", Name: "ship", Labels: []string{"x"}, Environment: &prdomain.JobEnvironment{Name: "bump"}}}}))
			runs := list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/workflows/bump.yml/runs").body)["workflow_runs"])
			if len(runs) != 1 {
				b.t.Fatalf("the run that waits: %v", runs)
			}
			return []eventlog.Draft{eventlog.By("alice", prdomain.DeploymentsReviewed{Repo: "acme/api", Run: int64(num(obj(runs[0])["id"])), Environments: []string{"bump"}, State: "rejected"})}
		}, want: nothing},
		{name: "the environment deleted", typ: "environment_deleted",
			event: fixed(eventlog.By("owen", prdomain.EnvironmentDeleted{Repo: "acme/api", Name: "bump"})), want: nothing},
	}
}

func checkBumpCases() []bumpCase {
	suiteSubject := func(b *bumpRun) string { return fmt.Sprintf("suite acme/api#%d", b.ids["check suite"]) }
	suiteOnly := func(b *bumpRun) []string { return []string{suiteSubject(b)} }
	return []bumpCase{
		// A check or status belongs to the commit, not the PR (believed, C9).
		{name: "a status on the head", typ: "status_posted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.StatusPosted{Repo: "acme/api", SHA: pullHead(b), State: prdomain.StatusSuccess, Context: "ci/bump"})}
		}, want: nothing},
		{name: "a suite on the head", typ: "check_suite_created", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("acme-ci[bot]", prdomain.CheckSuiteCreated{Repo: "acme/api", HeadSHA: pullHead(b)})}
		}, want: nothing},
		{name: "a check on the head", typ: "check_run_created", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("acme-ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: pullHead(b), Name: "ci/bump"})}
		}, want: nothing},
		{name: "a check completes", typ: "check_run_updated", event: func(b *bumpRun) []eventlog.Draft {
			runs := readCast(b.en).checkRuns
			run := restCheckRun(b.cl, b.owner, runs[len(runs)-1], variant{})
			if run.outcome != answered {
				b.t.Fatalf("check run for bump cases: %s %s", run.outcome, trim(run.detail))
			}
			b.ids["check run"] = int64(num(run.rows[0]["id"]))
			b.ids["check suite"] = int64(num(obj(run.rows[0]["check_suite"])["id"]))
			b.watch = append(b.watch, suiteSubject(b))
			return []eventlog.Draft{eventlog.By("acme-ci[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: b.ids["check run"], Conclusion: prdomain.ConclusionSuccess})}
		}, want: suiteOnly},
		{name: "a suite rerequested", typ: "check_suite_rerequested", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.CheckSuiteRerequested{Repo: "acme/api", Suite: b.ids["check suite"]})}
		}, want: suiteOnly},
		// A run update clears the queued rerequest before the next rerequest.
		{name: "a check reports after the suite rerequest", typ: "check_run_updated", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("acme-ci[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: b.ids["check run"], Conclusion: prdomain.ConclusionFailure})}
		}, want: suiteOnly},
		{name: "a check offers a button", typ: "check_run_updated", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("acme-ci[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: b.ids["check run"], Actions: []prdomain.CheckAction{{Label: "Fix", Description: "Fix it", Identifier: "fix"}}})}
		}, want: suiteOnly},
		{name: "its button pressed", typ: "check_run_action_requested", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.CheckRunActionRequested{Repo: "acme/api", Run: b.ids["check run"], Identifier: "fix"})}
		}, want: nothing},
		{name: "a check run rerequested", typ: "check_run_rerequested", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("acme-ci[bot]", prdomain.CheckRunRerequested{Repo: "acme/api", Run: b.ids["check run"]})}
		}, want: suiteOnly},
		{name: "automatic check suites disabled", typ: "check_suite_preferences_set", event: func(b *bumpRun) []eventlog.Draft {
			app := b.cl.get(b.owner, "/apps/"+world.CIApp)
			id := num(obj(app.body)["id"])
			if app.status != http.StatusOK || id <= 0 {
				b.t.Fatalf("CI App for bump case: %d %s", app.status, trim(app.raw))
			}
			return []eventlog.Draft{eventlog.By("owen", prdomain.CheckSuitePreferencesSet{Repo: "acme/api", AutoTriggerChecks: []prdomain.AutoTrigger{{AppID: int64(id)}}})}
		}, want: nothing},
	}
}

// pullHead is the head of acme/api#3.
func pullHead(b *bumpRun) string {
	return str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/pulls/3").body)["head"])["sha"])
}

// actionsBumpCases are a workflow run's and its workflow's (cards 296, 308 and 309): the
// commit's, as its checks are.
func actionsBumpCases() []bumpCase {
	return []bumpCase{
		// Its jobs, which come with it, are checks of the commit's too.
		{name: "a workflow run on the head", typ: "workflow_run_requested", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowRunRequested{Repo: "acme/api", Path: ".github/workflows/bump.yml", Name: "Bump", Event: "push", SHA: pullHead(b), Branch: "rework-config", Title: "Bump", Jobs: prdomain.Plan{{Key: "build", Name: "build", Labels: []string{"ubuntu-latest"}}}})}
		}, want: nothing},
		{name: "that run cancelled", typ: "workflow_run_cancel_requested", event: func(b *bumpRun) []eventlog.Draft {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: int64(num(latest["id"]))})}
		}, want: nothing},
		{name: "that run's logs deleted", typ: "workflow_run_logs_deleted", event: func(b *bumpRun) []eventlog.Draft {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowRunLogsDeleted{Repo: "acme/api", Run: int64(num(latest["id"]))})}
		}, want: nothing},
		{name: "and run again", typ: "workflow_run_rerequested", event: func(b *bumpRun) []eventlog.Draft {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: int64(num(latest["id"]))})}
		}, want: nothing},
		{name: "its job started", typ: "check_run_updated", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("github-actions[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: int64(latestBumpJob(b)), Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupID: 1, GroupName: "g"}})}
		}, want: nothing},
		{name: "and given its token", typ: "job_token_issued", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("github-actions[bot]", prdomain.JobTokenIssued{Repo: "acme/api", Job: int64(latestBumpJob(b)), Token: "bump-job"})}
		}, want: nothing},
		{name: "and done", typ: "check_run_updated", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("github-actions[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: int64(latestBumpJob(b)), Conclusion: prdomain.ConclusionSuccess, Artifacts: []prdomain.JobArtifact{{Name: "report", Files: map[string]string{"a.txt": "a"}}}})}
		}, want: nothing},
		{name: "and its artifact deleted", typ: "workflow_artifact_deleted", event: func(b *bumpRun) []eventlog.Draft {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/artifacts").body)["artifacts"])[0])
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowArtifactDeleted{Repo: "acme/api", Artifact: int64(num(latest["id"]))})}
		}, want: nothing},
		{name: "and once more", typ: "workflow_run_rerequested", event: func(b *bumpRun) []eventlog.Draft {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: int64(num(latest["id"]))})}
		}, want: nothing},
		{name: "and cancelled again", typ: "workflow_run_cancel_requested", event: func(b *bumpRun) []eventlog.Draft {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: int64(num(latest["id"]))})}
		}, want: nothing},
		{name: "its workflow turned off", typ: "workflow_disabled", event: fixed(eventlog.By("alice", prdomain.WorkflowDisabled{Repo: "acme/api", Path: ".github/workflows/bump.yml"})), want: nothing},
		{name: "and on", typ: "workflow_enabled", event: fixed(eventlog.By("alice", prdomain.WorkflowEnabled{Repo: "acme/api", Path: ".github/workflows/bump.yml"})), want: nothing},
		{name: "the run deleted", typ: "workflow_run_deleted", event: func(b *bumpRun) []eventlog.Draft {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return []eventlog.Draft{eventlog.By("alice", prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: int64(num(latest["id"]))})}
		}, want: nothing},
		{name: "a file to dispatch", typ: "file_committed", event: fixed(eventlog.By("owen", prdomain.FileCommitted{Repo: "acme/api", Branch: "main", Path: ".github/workflows/hand.yml", ContentBase64: "b246IFt3b3JrZmxvd19kaXNwYXRjaCwgcmVwb3NpdG9yeV9kaXNwYXRjaF0Kam9iczoge2E6IHtydW5zLW9uOiB1YnVudHUtbGF0ZXN0LCBzdGVwczogW3tydW46IGF9XX19Cg==", Message: "By hand"})), want: nothing},
		{name: "and dispatched", typ: "workflow_dispatched", event: fixed(eventlog.By("alice", prdomain.WorkflowDispatched{Repo: "acme/api", Path: ".github/workflows/hand.yml", Ref: "refs/heads/main"})), want: nothing},
		{name: "by an event of its own too", typ: "repository_dispatched", event: fixed(eventlog.By("alice", prdomain.RepositoryDispatched{Repo: "acme/api", Type: "go"})), want: nothing},
		{name: "a file on a schedule", typ: "file_committed", event: fixed(eventlog.By("owen", prdomain.FileCommitted{Repo: "acme/api", Branch: "main", Path: ".github/workflows/often.yml", ContentBase64: "b246IHtzY2hlZHVsZTogW3tjcm9uOiAnKi8zMCAqICogKiAqJ31dfQpqb2JzOiB7YToge3J1bnMtb246IHVidW50dS1sYXRlc3QsIHN0ZXBzOiBbe3J1bjogYX1dfX0K", Message: "Often"})), want: nothing},
		{name: "which is due", typ: "workflow_schedule_due", wait: 30 * time.Minute, want: nothing},
		{name: "and left out", typ: "workflow_schedules_left_out", event: func(b *bumpRun) string {
			until := b.now.Add(40 * time.Minute).Format(time.RFC3339)
			return fmt.Sprintf(`{"actor":"github-actions[bot]","type":"workflow_schedules_left_out","payload":{"until":%[1]q,"schedules":[{"repo":"acme/api","path":".github/workflows/often.yml","cron":"*/30 * * * *","from":%[1]q}]}}`, until)
		}, want: nothing},
		{name: "and deleted, as a template would give it on", typ: "file_deleted", event: fixed(eventlog.By("owen", prdomain.FileDeleted{Repo: "acme/api", Branch: "main", Path: ".github/workflows/often.yml", SHA: "afb7c7e70704c945a145f0d58c0bfef44465e537", Message: "Often no more"})), want: nothing},
		{name: "the runs of a push held back", typ: "file_committed", setup: []eventlog.Draft{eventlog.By("twin", consistdomain.ConsistencySet{WorkflowRunDelay: new(60)})}, event: fixed(eventlog.By("owen", prdomain.FileCommitted{Repo: "acme/api", Branch: "main", Path: ".github/workflows/held.yml", ContentBase64: "b246IHB1c2gKam9iczoge2E6IHtydW5zLW9uOiB1YnVudHUtbGF0ZXN0LCBzdGVwczogW3tydW46IGF9XX19Cg==", Message: "Held"})), want: nothing},
		{name: "and due", typ: "workflow_runs_due", wait: time.Minute, want: nothing},
		{name: "and not held any more", typ: "consistency_set", event: fixed(eventlog.By("twin", consistdomain.ConsistencySet{WorkflowRunDelay: new(0)})), want: nothing},
	}
}

// latestBumpJob is the ID of the only job of the latest workflow run.
func latestBumpJob(b *bumpRun) float64 {
	run := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
	jobs := obj(b.cl.get(b.owner, fmt.Sprintf("/repos/acme/api/actions/runs/%.0f/jobs", num(run["id"]))).body)["jobs"]
	if len(list(jobs)) == 0 {
		b.t.Fatal("the latest run has no jobs")
	}
	return num(obj(list(jobs)[0])["id"])
}

func commentHeadCases() []bumpCase {
	return []bumpCase{
		// Issue comments bump the pull request at once; an edit bumps the
		// comment too.
		{name: "issue comment posted", typ: "issue_comment_posted", event: fixed(eventlog.By("erin", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 3, Body: "Looks close."})), want: pr3},
		{name: "issue comment edited", typ: "issue_comment_edited", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["erin's comment"] = b.find("/repos/acme/api/issues/3/comments?per_page=100", func(x map[string]any) bool { return login(x) == "erin" && x["body"] == "Looks close." })
			return []eventlog.Draft{eventlog.By("erin", prdomain.IssueCommentEdited{Repo: "acme/api", Number: 3, Comment: b.ids["erin's comment"], Body: "Looks close to done."})}
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("issue comment %d", b.ids["erin's comment"])}
		}},
		{name: "reaction on the pull request", typ: "reaction_added", event: fixed(eventlog.By("erin", prdomain.ReactionAdded{Repo: "acme/api", Number: 3, Subject: prdomain.OnIssue, Content: prdomain.Heart})), want: nothing},
		{name: "reaction on the pull request removed", typ: "reaction_removed", event: fixed(eventlog.By("erin", prdomain.ReactionRemoved{Repo: "acme/api", Number: 3, Subject: prdomain.OnIssue, Content: prdomain.Heart})), want: nothing},
		{name: "reaction on an issue comment", typ: "reaction_added", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("bob", prdomain.ReactionAdded{Repo: "acme/api", Number: 3, Subject: prdomain.OnIssueComment, ID: b.ids["erin's comment"], Content: prdomain.ThumbsUp})}
		}, want: nothing},
	}
}

func commentTailCases() []bumpCase {
	return []bumpCase{
		{name: "issue comment deleted", typ: "issue_comment_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.IssueCommentDeleted{Repo: "acme/api", Number: 3, Comment: b.ids["erin's comment"]})}
		}, want: pr3},

		// Reviews bump the pull request (delayed on GitHub, at once in the
		// twin by default); a dismissal bumps the review too.
		{name: "review submitted", typ: "review_submitted", event: fixed(eventlog.By("owen", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 3, State: prdomain.Commented, Body: "One more look."})), want: pr3},
		{name: "reaction on a review", typ: "reaction_added", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["owen's review"] = b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return login(x) == "owen" })
			return []eventlog.Draft{eventlog.By("erin", prdomain.ReactionAdded{Repo: "acme/api", Number: 3, Subject: prdomain.OnReview, ID: b.ids["owen's review"], Content: prdomain.Rocket})}
		}, want: nothing},
		{name: "review dismissed", typ: "review_dismissed", setup: []eventlog.Draft{eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 3, State: prdomain.Approved})}, event: func(b *bumpRun) []eventlog.Draft {
			b.ids["approval"] = b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "APPROVED" })
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReviewDismissed{Repo: "acme/api", Number: 3, Review: b.ids["approval"], Message: "Out of date."})}
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("review %d", b.ids["approval"])}
		}},
		{name: "review edited", typ: "review_edited", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", prdomain.ReviewEdited{Repo: "acme/api", Number: 3, Review: b.ids["owen's review"], Body: "One more look, edited."})}
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("review %d", b.ids["owen's review"])}
		}},

		// Threads and review comments: resolving and editing don't bump the
		// pull request (captured); an edit bumps the comment; deleting a
		// reply does.
		{name: "thread resolved", typ: "review_thread_resolved", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["thread"] = b.unresolvedThread()
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReviewThreadResolved{Repo: "acme/api", Number: 3, Thread: b.ids["thread"]})}
		}, want: nothing},
		{name: "thread unresolved", typ: "review_thread_unresolved", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReviewThreadUnresolved{Repo: "acme/api", Number: 3, Thread: b.ids["thread"]})}
		}, want: nothing},
		{name: "review comment edited", typ: "review_comment_edited", event: func(b *bumpRun) []eventlog.Draft {
			b.ids["bob's comment"] = b.find("/repos/acme/api/pulls/3/comments?per_page=100", func(x map[string]any) bool { return login(x) == "bob" && x["in_reply_to_id"] == nil })
			return []eventlog.Draft{eventlog.By("bob", prdomain.ReviewCommentEdited{Repo: "acme/api", Number: 3, Comment: b.ids["bob's comment"], Body: "Edited."})}
		}, want: func(b *bumpRun) []string { return []string{fmt.Sprintf("review comment %d", b.ids["bob's comment"])} }},
		{name: "reaction on a review comment", typ: "reaction_added", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.ReactionAdded{Repo: "acme/api", Number: 3, Subject: prdomain.OnReviewComment, ID: b.ids["bob's comment"], Content: prdomain.Eyes})}
		}, want: nothing},
		{name: "file marked viewed", typ: "pr_file_viewed", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.PRFileViewed{Repo: "acme/api", Number: 3, Path: firstFile(b)})}
		}, want: nothing},
		{name: "file unmarked viewed", typ: "pr_file_unviewed", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("erin", prdomain.PRFileUnviewed{Repo: "acme/api", Number: 3, Path: firstFile(b)})}
		}, want: nothing},
		{name: "review comment deleted", typ: "review_comment_deleted", event: func(b *bumpRun) []eventlog.Draft {
			reply := b.restList("/repos/acme/api/pulls/3/comments?per_page=100")
			for _, x := range reply {
				if x["in_reply_to_id"] != nil {
					id, _ := x["id"].(float64)
					return []eventlog.Draft{eventlog.By(login(x), prdomain.ReviewCommentDeleted{Repo: "acme/api", Number: 3, Comment: int64(id)})}
				}
			}
			b.t.Fatal("acme/api#3 has no reply to delete")
			return ""
		}, want: pr3},
	}
}

// pendingCases are a pending review started and deleted, which bump nothing
// (captured 2026-12-02, review-extras: card 034).
func pendingCases() []bumpCase {
	return []bumpCase{
		{name: "review started", typ: "review_started", event: fixed(eventlog.By("owen", prdomain.ReviewStarted{Repo: "acme/api", Number: 3, Body: "Draft.", Comments: []prdomain.InlineComment{{Path: "config.go", SubjectType: prdomain.OnFile, Body: "About the file."}}})), want: nothing},
		// A comment added to it bumps nothing either (believed, as starting it;
		// card 122b).
		{name: "review comment drafted", typ: "review_comment_drafted", event: func(b *bumpRun) []eventlog.Draft {
			id := b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "PENDING" })
			return []eventlog.Draft{eventlog.By("owen", prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 3, Review: id, Comment: prdomain.InlineComment{Path: "config.go", SubjectType: prdomain.OnFile, Body: "And this."}})}
		}, want: nothing},
		{name: "review deleted", typ: "review_deleted", event: func(b *bumpRun) []eventlog.Draft {
			id := b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "PENDING" })
			return []eventlog.Draft{eventlog.By("owen", prdomain.ReviewDeleted{Repo: "acme/api", Number: 3, Review: id})}
		}, want: nothing},
	}
}

// repoCases are the repository's labels, milestones and rules.
func repoCases() []bumpCase {
	return []bumpCase{
		// The repository's labels, milestones and rules: their own updatedAt,
		// never the pull requests' (a rename and a rule change, captured).
		{name: "label created", typ: "label_created", event: fixed(eventlog.By("alice", prdomain.LabelCreated{Repo: "acme/api", Name: "urgent"})), want: nothing},
		{name: "label renamed on a pull request", typ: "label_changed", setup: []eventlog.Draft{eventlog.By("alice", prdomain.IssueLabeled{Repo: "acme/api", Number: 3, Label: "urgent"})},
			event: fixed(eventlog.By("alice", prdomain.LabelChanged{Repo: "acme/api", Label: "urgent", Name: new("critical")})), want: subjects("acme/api label critical")},
		// Deleting it bumps the pull request that carried it (delayed on
		// GitHub, captured; at once here, with no delay set).
		{name: "label deleted from a pull request", typ: "label_deleted",
			event: fixed(eventlog.By("alice", prdomain.LabelDeleted{Repo: "acme/api", Label: "critical"})), want: pr3},
		{name: "milestone created", typ: "milestone_created", event: fixed(eventlog.By("alice", prdomain.MilestoneCreated{Repo: "acme/api", Title: "v2.0"})), want: nothing},
		{name: "milestone changed", typ: "milestone_changed", event: fixed(eventlog.By("alice", prdomain.MilestoneChanged{Repo: "acme/api", Number: 2, Description: new("The next one")})), want: subjects("acme/api milestone 2")},
		// Deleting a milestone bumps what was in it (believed: GitHub gives each a
		// demilestoned event); pull request 3 was put in milestone 2 above.
		{name: "milestone deleted", typ: "milestone_deleted", event: fixed(eventlog.By("alice", prdomain.MilestoneDeleted{Repo: "acme/api", Number: 2})), want: pr3},
		{name: "branch protection rule's reviews edited", typ: "branch_protection_rule_edited", event: fixed(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 2, DismissStale: true}}})), want: nothing},
		// Required checks are a rule change too, and so are a rule made and one
		// deleted (believed).
		{name: "branch protection rule's checks edited", typ: "branch_protection_rule_edited", event: fixed(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/build"}}}}})), want: nothing},
		{name: "branch protection rule created", typ: "branch_protection_rule_created", event: fixed(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "release/*", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}})), want: nothing},
		{name: "branch protection rule deleted", typ: "branch_protection_rule_deleted", event: fixed(eventlog.By("owen", prdomain.BranchProtectionRuleDeleted{Repo: "acme/api", Pattern: "release/*"})), want: nothing},
		// A ruleset changes nothing's but its own (believed).
		{name: "ruleset created", typ: "repository_ruleset_created", event: fixed(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: "trunk", Enforcement: prdomain.EnforcementActive, Include: []string{"~DEFAULT_BRANCH"}}})), want: nothing},
		{name: "ruleset edited", typ: "repository_ruleset_edited", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", prdomain.RepositoryRulesetEdited{Repo: "acme/api", ID: RAW(b.lastSeq()), Ruleset: prdomain.Ruleset{Name: "trunk", Enforcement: prdomain.EnforcementActive, Include: []string{"~DEFAULT_BRANCH"}}})}
		}, want: nothing},
		{name: "ruleset deleted", typ: "repository_ruleset_deleted", setup: []eventlog.Draft{eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: RAW(strings.Replace(emptyRuleset, "trunk", "brief", 1))})},
			event: func(b *bumpRun) []eventlog.Draft {
				return []eventlog.Draft{eventlog.By("owen", prdomain.RepositoryRulesetDeleted{Repo: "acme/api", ID: RAW(b.lastSeq())})}
			}, want: nothing},
	}
}

// orgCases are the organisation domain's events.
// actionsConfigCases are the configuration of Actions (docs/actions-config.md): nothing of
// it shows in a read of the organisation or the repository (believed).
func actionsConfigCases() []bumpCase {
	return []bumpCase{
		{name: "a variable of Actions", typ: "actions_variable_created", event: fixed(eventlog.By("owen", orgdomain.ActionsVariableCreated{Org: "acme", Name: "TIER", Value: "1", Visibility: "selected"})), want: nothing},
		{name: "for a repository", typ: "actions_variable_repository_added", event: fixed(eventlog.By("owen", orgdomain.ActionsVariableRepositoryAdded{Org: "acme", Name: "TIER", Repo: "acme/api"})), want: nothing},
		{name: "and no more", typ: "actions_variable_repository_removed", event: fixed(eventlog.By("owen", orgdomain.ActionsVariableRepositoryRemoved{Org: "acme", Name: "TIER", Repo: "acme/api"})), want: nothing},
		{name: "changed", typ: "actions_variable_updated", event: fixed(eventlog.By("owen", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "TIER", Value: new("2")})), want: nothing},
		{name: "and deleted", typ: "actions_variable_deleted", event: fixed(eventlog.By("owen", orgdomain.ActionsVariableDeleted{Org: "acme", Name: "TIER"})), want: nothing},
		{name: "a secret of Actions", typ: "actions_secret_set", event: fixed(eventlog.By("owen", orgdomain.ActionsSecretSet{Org: "acme", Name: "NPM_TOKEN", Value: "npm_1", Visibility: "selected"})), want: nothing},
		{name: "for a repository", typ: "actions_secret_repository_added", event: fixed(eventlog.By("owen", orgdomain.ActionsSecretRepositoryAdded{Org: "acme", Name: "NPM_TOKEN", Repo: "acme/api"})), want: nothing},
		{name: "and no more", typ: "actions_secret_repository_removed", event: fixed(eventlog.By("owen", orgdomain.ActionsSecretRepositoryRemoved{Org: "acme", Name: "NPM_TOKEN", Repo: "acme/api"})), want: nothing},
		{name: "for another", typ: "actions_secret_repositories_set", event: fixed(eventlog.By("owen", orgdomain.ActionsSecretRepositoriesSet{Org: "acme", Name: "NPM_TOKEN", Repositories: []string{"acme/api"}})), want: nothing},
		{name: "and deleted", typ: "actions_secret_deleted", event: fixed(eventlog.By("owen", orgdomain.ActionsSecretDeleted{Org: "acme", Name: "NPM_TOKEN"})), want: nothing},
		{name: "Actions for selected repositories", typ: "actions_permissions_set", event: fixed(eventlog.By("owen", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: "selected"})), want: nothing},
		{name: "for one", typ: "actions_repository_enabled", event: fixed(eventlog.By("owen", orgdomain.ActionsRepositoryEnabled{Org: "acme", Repo: "acme/api"})), want: nothing},
		{name: "and not for it", typ: "actions_repository_disabled", event: fixed(eventlog.By("owen", orgdomain.ActionsRepositoryDisabled{Org: "acme", Repo: "acme/api"})), want: nothing},
		{name: "and for all again", typ: "actions_permissions_set", event: fixed(eventlog.By("owen", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: "all"})), want: nothing},
		{name: "artifacts and logs kept for 60 days", typ: "actions_settings_changed", event: fixed(eventlog.By("owen", orgdomain.ActionsSettingsChanged{Org: "acme", RetentionDays: new(60)})), want: nothing},
	}
}

func orgCases() []bumpCase {
	return slices.Concat([]bumpCase{
		// The organisation domain (believed, docs/domain.md).
		{name: "user created", typ: "user_created", event: fixed(eventlog.By("zed", orgdomain.UserCreated{Login: "zed", Name: "Zed"})), want: nothing},
		{name: "user's profile changed", typ: "user_profile_changed", event: fixed(eventlog.By("alice", orgdomain.UserProfileChanged{Login: "alice", Name: new("Alice A.")})), want: subjects("user alice")},
		{name: "user's company changed", typ: "user_profile_changed", event: fixed(eventlog.By("alice", orgdomain.UserProfileChanged{Login: "alice", Company: new("Acme Labs"), Hireable: new(false)})), want: subjects("user alice")},
		{name: "organisation created", typ: "org_created", event: fixed(eventlog.By("zed", orgdomain.OrgCreated{Login: "zorg"})), want: nothing},
		{name: "organisation's profile changed", typ: "org_profile_changed", event: fixed(eventlog.By("owen", orgdomain.OrgProfileChanged{Org: "acme", Location: new("Hobart")})), want: subjects("org acme")},
		{name: "organisation's setting changed", typ: "org_setting_changed", event: fixed(eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", MembersCanForkPrivateRepos: new(true)})), want: subjects("org acme")},
		{name: "organisation's plan set", typ: "org_plan_set", event: fixed(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10})), want: nothing},
		{name: "member invited", typ: "member_invited", event: fixed(eventlog.By("owen", orgdomain.MemberInvited{Org: "acme", Invitee: "zed", Role: orgdomain.RoleMember})), want: nothing},
		{name: "invitation accepted", typ: "invitation_accepted", event: fixed(eventlog.By("zed", orgdomain.InvitationAccepted{Org: "acme", Invitee: "zed"})), want: nothing},
		{name: "member's role changed", typ: "member_role_changed", event: fixed(eventlog.By("owen", orgdomain.MemberRoleChanged{Org: "acme", Member: "zed", Role: orgdomain.RoleAdmin})), want: nothing},
		{name: "membership publicised", typ: "membership_publicised", event: fixed(eventlog.By("zed", orgdomain.MembershipPublicised{Org: "acme", Member: "zed"})), want: nothing},
		{name: "membership concealed", typ: "membership_concealed", event: fixed(eventlog.By("zed", orgdomain.MembershipConcealed{Org: "acme", Member: "zed"})), want: nothing},
		{name: "member removed", typ: "member_removed", event: fixed(eventlog.By("owen", orgdomain.MemberRemoved{Org: "acme", Member: "zed"})), want: nothing},
		{name: "repository created", typ: "repo_created", watch: []string{"repo acme/web"}, event: fixed(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public, AutoInit: true})), want: subjects("repo acme/web"), wait: orgdomain.SetupTime}, // updated_at is when GitHub finishes creating it
		{name: "repository generated", typ: "repo_generated", setup: []eventlog.Draft{eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", IsTemplate: new(true)})}, event: fixed(eventlog.By("alice", orgdomain.RepoGenerated{Template: "acme/api", Owner: "alice", Name: "kit", Visibility: orgdomain.Public})), want: nothing},
		{name: "repository forked", typ: "repo_forked", event: fixed(eventlog.By("alice", orgdomain.RepoForked{Source: "acme/api", Owner: "alice", Name: "api"})), want: nothing},
		{name: "repository settings changed", typ: "repo_settings_changed", event: fixed(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", Homepage: new("https://example.com")})), want: subjects("repo acme/api")},
		{name: "repository topics replaced", typ: "repo_topics_replaced", event: fixed(eventlog.By("owen", orgdomain.RepoTopicsReplaced{Repo: "acme/api", Names: []string{"api"}})), want: subjects("repo acme/api")},
		{name: "repository made private", typ: "repo_visibility_changed", event: fixed(eventlog.By("owen", orgdomain.RepoVisibilityChanged{Repo: "acme/web", Visibility: orgdomain.Private})), want: subjects("repo acme/web")},
		{name: "repository archived", typ: "repo_archived", event: fixed(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/web"})), want: subjects("repo acme/web")},
		{name: "repository unarchived", typ: "repo_unarchived", event: fixed(eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/web"})), want: subjects("repo acme/web")},
		// A star and a watch move the repository's updated_at (captured:
		// org-writes repo-2 073 to 083; unstarring believed).
		{name: "repository starred", typ: "repo_starred", event: fixed(eventlog.By("owen", orgdomain.RepoStarred{Repo: "acme/api"})), want: subjects("repo acme/api")},
		{name: "repository unstarred", typ: "repo_unstarred", event: fixed(eventlog.By("owen", orgdomain.RepoUnstarred{Repo: "acme/api"})), want: subjects("repo acme/api")},
		{name: "repository watched", typ: "repo_subscription_set", event: fixed(eventlog.By("owen", orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Subscribed})), want: subjects("repo acme/api")},
		{name: "collaborator added", typ: "collaborator_added", event: fixed(eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "frank", Permission: orgdomain.Write})), want: nothing},
		{name: "collaborator's permission changed", typ: "collaborator_permission_changed", event: fixed(eventlog.By("owen", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "frank", Permission: orgdomain.Read})), want: nothing},
		{name: "collaborator removed", typ: "collaborator_removed", event: fixed(eventlog.By("owen", orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "frank"})), want: nothing},
		{name: "collaborator invited", typ: "collaborator_invited", event: fixed(eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/api", User: "frank", Permission: orgdomain.Read})), want: nothing},
		{name: "repository invitation removed", typ: "collaborator_invitation_removed", event: fixed(eventlog.By("owen", orgdomain.CollaboratorInvitationRemoved{Repo: "acme/api", User: "frank"})), want: nothing},
		{name: "repository invitation changed", typ: "collaborator_invitation_changed",
			setup: []eventlog.Draft{eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/web", User: "frank", Permission: orgdomain.Write})},
			event: fixed(eventlog.By("owen", orgdomain.CollaboratorInvitationChanged{Repo: "acme/web", User: "frank", Permission: orgdomain.Maintain})), want: nothing},
		// Declines the invitation the case above changed.
		{name: "repository invitation declined", typ: "collaborator_invitation_declined",
			event: fixed(eventlog.By("frank", orgdomain.CollaboratorInvitationDeclined{Repo: "acme/web", User: "frank"})), want: nothing},
		{name: "repository invitation accepted", typ: "collaborator_invitation_accepted",
			setup: []eventlog.Draft{eventlog.By("owen", orgdomain.CollaboratorInvited{Repo: "acme/web", User: "frank", Permission: orgdomain.Write})},
			event: fixed(eventlog.By("frank", orgdomain.CollaboratorInvitationAccepted{Repo: "acme/web", User: "frank"})), want: nothing},
	}, appCases(), ownWebhookCases("repository", `"repo":"acme/api"`), ownWebhookCases("organization", `"org":"acme"`), []bumpCase{
		{name: "two-factor set", typ: "user_two_factor_set", event: fixed(eventlog.By("zed", orgdomain.UserTwoFactorSet{Login: "zed", Method: orgdomain.TwoFactorSMS})), watch: []string{"user zed"}, want: nothing},
		// Flagging zed would refuse his later accepts: yan joins only to be flagged.
		{name: "flagged", typ: "user_flagged", setup: []eventlog.Draft{eventlog.By("yan", orgdomain.UserCreated{Login: "yan", Name: "Yan"})},
			event: fixed(eventlog.By("twin", orgdomain.UserFlagged{Login: "yan"})), watch: []string{"user yan"}, want: nothing},
		{name: "email set", typ: "user_email_set", event: fixed(eventlog.By("zed", orgdomain.UserEmailSet{Login: "zed", Email: "zed@example.test", Primary: true, Verified: true, Visibility: orgdomain.EmailPublic})), watch: []string{"user zed"}, want: nothing},
		// Card 078: frank is a collaborator on acme/web; the block takes it
		// and moves no updatedAt, the blocker's, the user's or the repository's.
		{name: "user blocked", typ: "user_blocked", event: fixed(eventlog.By("owen", orgdomain.UserBlocked{Blocker: "acme", User: "frank"})), watch: []string{"user frank", "repo acme/web"}, want: nothing},
		{name: "user unblocked", typ: "user_unblocked", event: fixed(eventlog.By("owen", orgdomain.UserUnblocked{Blocker: "acme", User: "frank"})), want: nothing},
		// Card 068: follows and keys bump nothing; social accounts bump the
		// user, as part of the profile (believed).
		{name: "user followed", typ: "user_followed", event: fixed(eventlog.By("zed", orgdomain.UserFollowed{Login: "zed", Target: "alice"})), watch: []string{"user zed"}, want: nothing},
		{name: "user unfollowed", typ: "user_unfollowed", event: fixed(eventlog.By("zed", orgdomain.UserUnfollowed{Login: "zed", Target: "alice"})), want: nothing},
		{name: "SSH key added", typ: "ssh_key_added", event: fixed(eventlog.By("zed", orgdomain.SSHKeyAdded{Login: "zed", Use: orgdomain.SSHAuthentication, Title: "Zed's", Key: zedKey})), want: nothing},
		{name: "SSH key removed", typ: "ssh_key_removed", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("zed", orgdomain.SSHKeyRemoved{Login: "zed", ID: b.find("/users/zed/keys", func(map[string]any) bool { return true })})}
		}, want: nothing},
		{name: "social account added", typ: "social_account_added", event: fixed(eventlog.By("zed", orgdomain.SocialAccountAdded{Login: "zed", URLs: []string{"https://x.com/zed"}})), want: subjects("user zed")},
		{name: "social account removed", typ: "social_account_removed", event: fixed(eventlog.By("zed", orgdomain.SocialAccountRemoved{Login: "zed", URLs: []string{"https://x.com/zed"}})), want: subjects("user zed")},
		// Card 080: an address's visibility and a status bump nothing
		// (believed).
		{name: "email visibility set", typ: "user_email_visibility_set", event: fixed(eventlog.By("alice", orgdomain.UserEmailVisibilitySet{Login: "alice", Visibility: orgdomain.EmailPrivate})), watch: []string{"user alice"}, want: nothing},
		{name: "user status changed", typ: "user_status_changed", event: fixed(eventlog.By("zed", orgdomain.UserStatusChanged{Login: "zed", Emoji: ":books:", Message: "Reading"})), want: nothing},
		{name: "what a workflow's token may do", typ: "workflow_permissions_set", event: fixed(eventlog.By("owen", orgdomain.WorkflowPermissionsSet{Org: "acme", Default: new("write")})), want: nothing},
		{name: "token issued", typ: "token_issued", event: fixed(eventlog.By("zed", orgdomain.TokenIssued{Token: "fake-token-zed", Login: "zed", Scopes: []string{"repo"}})), want: nothing},
		{name: "token revoked", typ: "token_revoked", event: fixed(eventlog.By("twin", orgdomain.TokenRevoked{Token: "fake-token-zed"})), want: nothing},
		// Last, as later cases would need the repository.
		{name: "repository deleted", typ: "repo_deleted", event: fixed(eventlog.By("owen", orgdomain.RepoDeleted{Repo: "acme/web"})), want: nothing},
	})
}

// ownWebhookCases are the events of a repository's own webhooks (card 251) and an
// organisation's (card 263): none moves what both APIs serve; the webhook's own
// updated_at is REST's alone (TestRepoWebhook and TestOrgWebhook in
// internal/projection/orgproj). kind begins their types, and owner is the member
// that says whose it is.
func ownWebhookCases(kind, owner string) []bumpCase {
	const hook = `{"url":"http://localhost:8182/hook","content_type":"json"}`
	of := func(typ, more string) func(*bumpRun) string {
		return func(b *bumpRun) string {
			if b.ids[kind] == 0 { // just made
				seq, err := strconv.ParseInt(b.lastSeq(), 10, 64)
				if err != nil {
					b.t.Fatal(err)
				}
				b.ids[kind] = orgdomain.RepoWebhookID(seq) // an organisation's is made alike
			}
			// Its first delivery, the ping, has its own ID.
			return fmt.Sprintf(`{"actor":"owen","type":"%s_webhook_%s","payload":{%s,"id":%d%s}}`,
				kind, typ, owner, b.ids[kind], strings.ReplaceAll(more, "ID", strconv.FormatInt(b.ids[kind], 10)))
		}
	}
	created := fmt.Sprintf(`{"actor":"owen","type":"%s_webhook_created","payload":{%s,"webhook":%s,"events":["push"]}}`, kind, owner, hook)
	cases := []bumpCase{
		{name: kind + " webhook created", typ: eventlog.Type(kind + "_webhook_created"), event: fixed(created), want: nothing},
		{name: kind + " webhook edited", typ: eventlog.Type(kind + "_webhook_edited"), event: of("edited", `,"webhook":`+hook+`,"events":["*"]`), want: nothing},
		{name: kind + " webhook pinged", typ: eventlog.Type(kind + "_webhook_pinged"), event: of("pinged", ""), want: nothing},
		{name: kind + " webhook redelivery requested", typ: eventlog.Type(kind + "_webhook_redelivery_requested"), event: of("redelivery_requested", `,"delivery":ID`), want: nothing},
		{name: kind + " webhook deleted", typ: eventlog.Type(kind + "_webhook_deleted"), event: of("deleted", ""), want: nothing},
	}
	if kind == "repository" { // only one of these can be tested
		cases = slices.Insert(cases, 3, bumpCase{name: "repository webhook tested", typ: "repository_webhook_tested", event: of("tested", ""), want: nothing})
	}
	return cases
}

// appCases are the App events.
func appCases() []bumpCase {
	return []bumpCase{
		// An installation's updatedAt is served by no implemented operation, so
		// these show only that nothing else moves; the projection's tests
		// cover the installation's own.
		{name: "App registered", typ: "app_registered", event: fixed(eventlog.By("owen", orgdomain.AppRegistered{Slug: "acme-writer", Name: "Acme Writer", Owner: "acme"})), want: nothing},
		{name: "App installed", typ: "app_installed", event: fixed(eventlog.By("owen", orgdomain.AppInstalled{App: "acme-writer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}})), want: nothing},
		{name: "App installation changed", typ: "app_installation_changed", event: fixed(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "acme-writer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"}, Permissions: map[string]string{"metadata": "read"}})), want: nothing},
		{name: "App permissions changed", typ: "app_permissions_changed", event: fixed(eventlog.By("owen", orgdomain.AppPermissionsChanged{App: "acme-writer", Permissions: map[string]string{"contents": "read", "metadata": "read"}})), want: nothing},
		{name: "App installation suspended", typ: "app_installation_suspended", event: fixed(eventlog.By("owen", orgdomain.AppInstallationSuspended{App: "acme-writer", Org: "acme"})), want: nothing},
		{name: "App installation unsuspended", typ: "app_installation_unsuspended", event: fixed(eventlog.By("owen", orgdomain.AppInstallationUnsuspended{App: "acme-writer", Org: "acme"})), want: nothing},
		{name: "App uninstalled", typ: "app_uninstalled", event: fixed(eventlog.By("owen", orgdomain.AppUninstalled{App: "acme-writer", Org: "acme"})), want: nothing},
		{name: "App webhook configured", typ: "app_webhook_configured",
			setup: []eventlog.Draft{eventlog.By("owen", orgdomain.AppRegistered{Slug: "acme-hooked", Name: "Acme Hooked", Owner: "acme", Webhook: &orgdomain.Webhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookJSON}})},
			event: fixed(eventlog.By("acme-hooked[bot]", orgdomain.AppWebhookConfigured{App: "acme-hooked", Secret: new("fake-secret")})), want: nothing},
		{name: "App webhook changed", typ: "app_webhook_changed", event: fixed(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "acme-hooked", Active: new(false)})), want: nothing},
	}
}

// membershipBumpCases are card 076's: zed (whom orgCases removed) invited
// and the invitation cancelled, then a member converted to an outside
// collaborator and removed as one, and the harness's limits. None moves an
// updatedAt (believed, as the other membership causes).
func membershipBumpCases() []bumpCase {
	return []bumpCase{
		// An invitation cancelled, a member converted to an
		// outside collaborator and removed as one, and the harness's limits
		// move no updatedAt (believed, as the other membership causes).
		{name: "organisation invitation cancelled", typ: "org_invitation_cancelled",
			setup: []eventlog.Draft{eventlog.By("owen", orgdomain.MemberInvited{Org: "acme", Invitee: "zed", Role: orgdomain.RoleMember})},
			event: fixed(eventlog.By("owen", orgdomain.OrgInvitationCancelled{Org: "acme", Invitee: "zed"})), want: nothing},
		{name: "member converted to outside collaborator", typ: "member_converted_to_outside_collaborator",
			setup: []eventlog.Draft{
				eventlog.By("owen", orgdomain.MemberInvited{Org: "acme", Invitee: "zed", Role: orgdomain.RoleMember}),
				eventlog.By("zed", orgdomain.InvitationAccepted{Org: "acme", Invitee: "zed"}),
				eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "zed", Permission: orgdomain.Write}),
			},
			event: fixed(eventlog.By("owen", orgdomain.MemberConvertedToOutsideCollaborator{Org: "acme", Member: "zed"})), want: nothing},
		{name: "outside collaborator removed", typ: "outside_collaborator_removed",
			event: fixed(eventlog.By("owen", orgdomain.OutsideCollaboratorRemoved{Org: "acme", User: "zed"})), want: nothing},
		{name: "invitation limits set", typ: "invitation_limits_set",
			event: fixed(eventlog.By("twin", orgdomain.InvitationLimitsSet{RateLimit: new(50)})), want: nothing},
		{name: "workflow runs dismissed", typ: "workflow_runs_dismissed",
			setup: []eventlog.Draft{eventlog.By("owen", prdomain.FileCommitted{Repo: "acme/api", Branch: "main", Path: ".github/workflows/bad.yml", ContentBase64: "b246IHB1c2gKbm9wZTogMQo=", Message: "m"})},
			event: fixed(eventlog.By("twin", prdomain.WorkflowRunsDismissed{Repo: "acme/api"})), want: nothing},
		{name: "workflow runs set", typ: "workflow_runs_set",
			event: fixed(eventlog.By("twin", orgdomain.WorkflowRunsSet{Repo: "acme/api"})), want: nothing},
	}
}

// issueTypeBumpCases (card 090): an organisation's issue types bump nothing,
// neither the organisation nor its repositories (believed).
func issueTypeBumpCases() []bumpCase {
	return []bumpCase{
		{name: "issue type created", typ: "issue_type_created", event: fixed(eventlog.By("owen", orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Color: orgdomain.IssueTypePurple, Enabled: true})), want: nothing},
		{name: "issue type updated", typ: "issue_type_updated", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", orgdomain.IssueTypeUpdated{Org: "acme", ID: b.issueType("Epic"), Name: new("Saga"), Enabled: new(false)})}
		}, want: nothing},
		{name: "issue type deleted", typ: "issue_type_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("owen", orgdomain.IssueTypeDeleted{Org: "acme", ID: b.issueType("Saga")})}
		}, want: nothing},
	}
}

// queueBumpCases are the merge queue's (cards 255 and 256, believed): two pull
// requests of its own into a branch with a queue, which lands two at a time and waits
// 90 minutes for the second.
func queueBumpCases() []bumpCase {
	const (
		rule  = `"merge_queue":{"method":"squash","grouping":"ALLGREEN","max_build":5,"min_merge":2,"min_merge_wait":90,"max_merge":5,"check_timeout":90}`
		pull  = `{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","base":"line","head":%q,"title":"In line"}}`
		setup = []eventlog.Draft{
			eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "line", From: "main", Commits: []prdomain.PushedCommit{{Message: "Line", Files: []prdomain.File{{Path: "line.txt", Content: "a\n"}}}}}),
			eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "in-line", From: "line", Commits: []prdomain.PushedCommit{{Message: "In line", Files: []prdomain.File{{Path: "in-line.txt", Content: "b\n"}}}}}),
			eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "next", From: "line", Commits: []prdomain.PushedCommit{{Message: "Next", Files: []prdomain.File{{Path: "next.txt", Content: "c\n"}}}}}),
			eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "last", From: "line", Commits: []prdomain.PushedCommit{{Message: "Last", Files: []prdomain.File{{Path: "last.txt", Content: "d\n"}}}}}),
		}
	)
	ruleset := func(name, rules string) string {
		return `{"actor":"owen","type":"repository_ruleset_created","payload":{"repo":"acme/api","ruleset":{"name":"` + name + `","enforcement":"active","include":["refs/heads/line"],"rules":{` + rules + `}}}}`
	}
	number := func(b *bumpRun, head string) string {
		n := ""
		for _, pr := range b.restList("/repos/acme/api/pulls?base=line&state=all") {
			if obj(pr["head"])["ref"] == head {
				n = fmt.Sprintf("%.0f", pr["number"])
			}
		}
		if s := "acme/api#" + n; !slices.Contains(b.watch, s) {
			b.watch = append(b.watch, s)
		}
		return n
	}
	event := func(typ, head string) func(*bumpRun) string {
		return func(b *bumpRun) string {
			return `{"actor":"alice","type":"` + typ + `","payload":{"repo":"acme/api","number":` + number(b, head) + `}}`
		}
	}
	return []bumpCase{
		{
			name: "enqueued", typ: "pr_enqueued", event: event("pr_enqueued", "in-line"), want: nothing,
			setup: []eventlog.Draft{
				eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "line", From: "main", Commits: []prdomain.PushedCommit{{Message: "Line", Files: []prdomain.File{{Path: "line.txt", Content: "a\n"}}}}}),
				eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "in-line", From: "line", Commits: []prdomain.PushedCommit{{Message: "In line", Files: []prdomain.File{{Path: "in-line.txt", Content: "b\n"}}}}}),
				eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "next", From: "line", Commits: []prdomain.PushedCommit{{Message: "Next", Files: []prdomain.File{{Path: "next.txt", Content: "c\n"}}}}}),
				eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "last", From: "line", Commits: []prdomain.PushedCommit{{Message: "Last", Files: []prdomain.File{{Path: "last.txt", Content: "d\n"}}}}}),
				eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: "line", Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/line"}, Rules: prdomain.RulesetRules{MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 2, MinMergeWait: 90, MaxMerge: 5, CheckTimeout: 90}}}}),
				eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "In line", Base: "line", Head: "in-line"}),
				eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "In line", Base: "line", Head: "next"}),
				eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "In line", Base: "line", Head: "last"}),
			},
		},
		{name: "dequeued", typ: "pr_dequeued", event: event("pr_dequeued", "in-line"), want: nothing},
		{name: "enqueued again", typ: "pr_enqueued", event: event("pr_enqueued", "in-line"), want: nothing},
		{name: "landed by the second", typ: "merge_group_merged", event: event("pr_enqueued", "next"), want: func(b *bumpRun) []string {
			return []string{"acme/api#" + number(b, "in-line"), "acme/api#" + number(b, "next")}
		}},
		{
			name: "refused as it comes to land", typ: "merge_group_refused", wait: 90 * time.Minute, want: nothing,
			event: func(b *bumpRun) []eventlog.Draft {
				b.en.appendEvents(event("pr_enqueued", "last")(b))
				return []eventlog.Draft{eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: "reviews", Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/line"}, Rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}}}}})}
			},
		},
		{
			name: "out of time", typ: "merge_group_timed_out", wait: 90 * time.Minute, want: nothing,
			event: func(b *bumpRun) []eventlog.Draft {
				b.en.appendEvents(eventlog.By("owen", prdomain.ReviewSubmitted{Repo: "acme/api", Number: RAW(number(b, "last")), State: prdomain.Approved}))
				b.en.appendEvents(event("pr_enqueued", "last")(b))
				return []eventlog.Draft{eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: "checks", Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/line"}, Rules: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}}}}})}
			},
		},
	}
}

// firstFile is the first changed file of acme/api#3, which file view events
// name.
func firstFile(b *bumpRun) string {
	files := b.restList("/repos/acme/api/pulls/3/files?per_page=100")
	if len(files) == 0 {
		b.t.Fatal("acme/api#3 has no changed files")
	}
	name, _ := files[0]["filename"].(string)
	return name
}

// releaseBumpCases are a release's (card 357): it is no pull request's, and the tag it
// makes is no branch (believed: docs/domain-releases.md).
func releaseBumpCases() []bumpCase {
	latest := func(b *bumpRun) float64 {
		return num(obj(list(b.cl.get(b.owner, "/repos/acme/api/releases").body)[0])["id"])
	}
	asset := func(b *bumpRun) float64 {
		return num(obj(list(obj(list(b.cl.get(b.owner, "/repos/acme/api/releases").body)[0])["assets"])[0])["id"])
	}
	return []bumpCase{
		{name: "a release drafted", typ: "release_created", event: fixed(eventlog.By("alice", prdomain.ReleaseCreated{Repo: "acme/api", TagName: "bump-release", Draft: true})), want: nothing},
		{name: "and edited", typ: "release_edited", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReleaseEdited{Repo: "acme/api", Release: int64(latest(b)), Name: new("Bump")})}
		}, want: nothing},
		{name: "and published", typ: "release_published", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReleasePublished{Repo: "acme/api", Release: int64(latest(b))})}
		}, want: nothing},
		{name: "an asset uploaded", typ: "release_asset_uploaded", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReleaseAssetUploaded{Repo: "acme/api", Release: int64(latest(b)), Name: "bump.txt", ContentType: "text/plain", File: blob.NewRef([]byte("a"))})}
		}, want: nothing},
		{name: "and renamed", typ: "release_asset_edited", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReleaseAssetEdited{Repo: "acme/api", Asset: int64(asset(b)), Name: new("bumped.txt")})}
		}, want: nothing},
		{name: "and downloaded", typ: "release_asset_downloaded", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("twin", prdomain.ReleaseAssetDownloaded{Repo: "acme/api", Asset: int64(asset(b))})}
		}, want: nothing},
		{name: "and deleted again", typ: "release_asset_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReleaseAssetDeleted{Repo: "acme/api", Asset: int64(asset(b))})}
		}, want: nothing},
		{name: "and deleted", typ: "release_deleted", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("alice", prdomain.ReleaseDeleted{Repo: "acme/api", Release: int64(latest(b))})}
		}, want: nothing},
	}
}
