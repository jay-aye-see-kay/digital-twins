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

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
	setup string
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
	if c.setup != "" {
		b.en.appendEvents(c.setup)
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
	// stackPushes make two branches, stack-a from main and stack-b from
	// stack-a, for pull requests that stack on each other.
	stackPushes = `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"stack-a","from":"main","commits":[{"message":"Stack a","files":[{"path":"stack-a.txt","content":"a\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"stack-b","from":"stack-a","commits":[{"message":"Stack b","files":[{"path":"stack-b.txt","content":"b\n"}]}]}}`
)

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
		{name: "title edited", typ: "pr_edited", event: fixed(`{"actor":"alice","type":"pr_edited","payload":{` + p3 + `,"title":"Rework configuration loading (v2)"}}`), want: pr3},
		{name: "converted to draft", typ: "pr_converted_to_draft", event: fixed(`{"actor":"alice","type":"pr_converted_to_draft","payload":{` + p3 + `}}`), want: pr3},
		{name: "ready for review", typ: "pr_ready_for_review", event: fixed(`{"actor":"alice","type":"pr_ready_for_review","payload":{` + p3 + `}}`), want: pr3},
		// Believed (card 222).
		{name: "auto-merge enabled", typ: "auto_merge_enabled", setup: `{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","allow_auto_merge":true}}`,
			event: fixed(`{"actor":"alice","type":"auto_merge_enabled","payload":{` + p3 + `,"method":"squash"}}`), want: pr3},
		{name: "auto-merge disabled", typ: "auto_merge_disabled", event: fixed(`{"actor":"alice","type":"auto_merge_disabled","payload":{` + p3 + `}}`), want: pr3},
		{name: "labelled", typ: "issue_labeled", event: fixed(`{"actor":"alice","type":"issue_labeled","payload":{` + p3 + `,"label":"bug"}}`), want: pr3},
		{name: "unlabelled", typ: "issue_unlabeled", event: fixed(`{"actor":"alice","type":"issue_unlabeled","payload":{` + p3 + `,"label":"bug"}}`), want: pr3},
		{name: "demilestoned", typ: "issue_demilestoned", event: fixed(`{"actor":"alice","type":"issue_demilestoned","payload":{` + p3 + `}}`), want: pr3},
		{name: "milestoned", typ: "issue_milestoned", event: fixed(`{"actor":"alice","type":"issue_milestoned","payload":{` + p3 + `,"milestone":2}}`), want: pr3},
		// An assignment bumps only when it leaves the issue with one assignee
		// or with none (card 096, believed): the pull request has alice.
		{name: "a second assignee", typ: "issue_assigned", event: fixed(`{"actor":"alice","type":"issue_assigned","payload":{` + p3 + `,"user":"bob"}}`), want: nothing},
		{name: "one of two taken off", typ: "issue_unassigned", event: fixed(`{"actor":"alice","type":"issue_unassigned","payload":{` + p3 + `,"user":"alice"}}`), want: nothing},
		{name: "the last taken off", typ: "issue_unassigned", event: fixed(`{"actor":"alice","type":"issue_unassigned","payload":{` + p3 + `,"user":"bob"}}`), want: pr3},
		{name: "the first assigned", typ: "issue_assigned", event: fixed(`{"actor":"alice","type":"issue_assigned","payload":{` + p3 + `,"user":"alice"}}`), want: pr3},
		{name: "review requested", typ: "pr_review_requested", event: fixed(`{"actor":"alice","type":"pr_review_requested","payload":{` + p3 + `,"reviewer":"owen"}}`), want: pr3},
		{name: "review request removed", typ: "pr_review_request_removed", event: fixed(`{"actor":"alice","type":"pr_review_request_removed","payload":{` + p3 + `,"reviewer":"owen"}}`), want: pr3},
		{name: "locked", typ: "issue_locked", event: fixed(`{"actor":"alice","type":"issue_locked","payload":{` + p3 + `,"reason":"resolved"}}`), want: pr3},
		{name: "unlocked", typ: "issue_unlocked", event: fixed(`{"actor":"alice","type":"issue_unlocked","payload":{` + p3 + `}}`), want: pr3},

		// Pushes: the head's pull requests at the push's time, whatever the
		// commits' dates (captured); not the base's (believed). acme/api's
		// rule dismisses stale approvals, so dana's approval of api#3 takes
		// the push's time too (captured).
		{name: "a push to the head with commits dated 2020", typ: "commits_pushed", event: func(b *bumpRun) string {
			b.ids["stale approval"] = b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "APPROVED" })
			head := str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/pulls/3").body)["head"])["ref"])
			return `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"` + head + `","commits":[{"message":"Old","author":{"name":"Alice","email":"alice@example.com","date":"2020-01-02T03:04:05Z"},"files":[{"path":"old.txt","content":"old\n"}]}]}}`
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("review %d", b.ids["stale approval"])}
		}},
		{name: "a push to the base", typ: "commits_pushed", event: fixed(`{"actor":"owen","type":"commits_pushed","payload":{"repo":"acme/api","branch":"main","commits":[{"message":"Base moves","files":[{"path":"base.txt","content":"base\n"}]}]}}`), want: nothing},

		// Opening sets updatedAt to createdAt; a merge bumps the pull request
		// and, as a push to its base, the open pull requests headed there.
		{name: "opened", typ: "pr_opened", setup: stackPushes, watch: []string{"acme/api#15"},
			event: fixed(`{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Stack a","base":"main","head":"stack-a"}}`), want: subjects("acme/api#15")},
		{name: "closed", typ: "pr_closed", event: fixed(`{"actor":"alice","type":"pr_closed","payload":{"repo":"acme/api","number":15}}`), want: subjects("acme/api#15")},
		{name: "reopened", typ: "pr_reopened", event: fixed(`{"actor":"alice","type":"pr_reopened","payload":{"repo":"acme/api","number":15}}`), want: subjects("acme/api#15")},
		{name: "merged into another pull request's head", typ: "pr_merged", watch: []string{"acme/api#16"},
			setup: `{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Stack b","base":"stack-a","head":"stack-b"}}`,
			event: fixed(`{"actor":"alice","type":"pr_merged","payload":{"repo":"acme/api","number":16,"method":"merge"}}`), want: subjects("acme/api#16", "acme/api#15")},
		{name: "head branch deleted", typ: "head_ref_deleted", event: fixed(`{"actor":"alice","type":"head_ref_deleted","payload":{"repo":"acme/api","number":16}}`), want: subjects("acme/api#16")},
	}
}

// refCases are refs and branches written directly (cards 107 and 110), after
// pullCases, whose pull requests they move.
func refCases() []bumpCase {
	return []bumpCase{
		// Refs written directly (card 107): a tag made, moved and deleted
		// bumps nothing; a pull request's head moved by a ref update is a
		// push to it (believed: docs/domain-git.md).
		{name: "a tag made", typ: "ref_created", event: func(b *bumpRun) string {
			return `{"actor":"alice","type":"ref_created","payload":{"repo":"acme/api","ref":"refs/tags/bump","sha":"` + b.refSHA("heads/main") + `"}}`
		}, want: nothing},
		{name: "a pull request's head moved by a ref update", typ: "ref_updated",
			setup: `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"bump-ahead","from":"rework-config","commits":[{"message":"Ahead","files":[{"path":"ahead.txt","content":"ahead\n"}]}]}}`,
			event: func(b *bumpRun) string {
				if head := str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/pulls/3").body)["head"])["ref"]); head != "rework-config" {
					b.t.Fatalf("api#3's head is %q, not the rework-config the setup pushed ahead of", head)
				}
				return `{"actor":"alice","type":"ref_updated","payload":{"repo":"acme/api","ref":"refs/heads/rework-config","sha":"` + b.refSHA("heads/bump-ahead") + `"}}`
			}, want: pr3},
		{name: "a tag deleted", typ: "ref_deleted", event: fixed(`{"actor":"alice","type":"ref_deleted","payload":{"repo":"acme/api","ref":"refs/tags/bump"}}`), want: nothing},

		// Branches (card 110): a branch no pull request names renamed bumps
		// nothing (bump-ahead heads no pull request); a merge into a pull request's head is a push to it
		// (believed: docs/domain-git.md).
		{name: "a branch renamed", typ: "branch_renamed", event: fixed(`{"actor":"alice","type":"branch_renamed","payload":{"repo":"acme/api","branch":"bump-ahead","new_name":"bump-renamed"}}`), want: nothing},
		{name: "a branch merged into a pull request's head", typ: "branches_merged",
			setup: `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"bump-side","from":"main","commits":[{"message":"Side","files":[{"path":"bump-side.txt","content":"side\n"}]}]}}`,
			event: fixed(`{"actor":"alice","type":"branches_merged","payload":{"repo":"acme/api","base":"rework-config","head":"bump-side"}}`), want: pr3},
		// Card 135: a pull request's base renamed retargets it, a base
		// change that bumps it; its head renamed bumps nothing (both
		// believed: docs/domain-pull-requests.md#retargets).
		{name: "a pull request's base renamed", typ: "branch_renamed",
			setup: `{"actor":"alice","type":"pr_edited","payload":{` + p3 + `,"base":"bump-side"}}`,
			event: fixed(`{"actor":"alice","type":"branch_renamed","payload":{"repo":"acme/api","branch":"bump-side","new_name":"bump-base"}}`), want: pr3},
		{name: "a pull request's head renamed", typ: "branch_renamed",
			event: fixed(`{"actor":"alice","type":"branch_renamed","payload":{"repo":"acme/api","branch":"rework-config","new_name":"rework-config-two"}}`), want: nothing},
		{name: "a pull request's head renamed back", typ: "branch_renamed",
			event: fixed(`{"actor":"alice","type":"branch_renamed","payload":{"repo":"acme/api","branch":"rework-config-two","new_name":"rework-config"}}`), want: nothing},
		{name: "a pull request's base renamed back", typ: "branch_renamed", setup: `{"actor":"alice","type":"pr_edited","payload":{` + p3 + `,"base":"main"}}`,
			event: fixed(`{"actor":"alice","type":"branch_renamed","payload":{"repo":"acme/api","branch":"bump-base","new_name":"bump-side"}}`), want: nothing},
		// Card 124: a revert's commit goes on a new branch, which no pull
		// request is from yet (believed: docs/domain-git.md#branches).
		{name: "a commit reverted onto a new branch", typ: "commit_reverted",
			setup: `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"bump-revert","from":"main","commits":[{"message":"To revert","files":[{"path":"bump-revert.txt","content":"revert\n"}]}]}}`,
			event: func(b *bumpRun) string {
				return `{"actor":"alice","type":"commit_reverted","payload":{"repo":"acme/api","commit":"` + b.refSHA("heads/bump-revert") + `","onto":"bump-revert","branch":"bump-reverted"}}`
			}, want: nothing},

		// Card 274: a fork's sync bumps nothing of its upstream's.
		{name: "a fork synced", typ: "fork_synced", want: nothing, event: fixed(`{"actor":"alice","type":"fork_synced","payload":{"repo":"alice/dotfiles","branch":"main"}}`),
			setup: `{"actor":"alice","type":"repo_forked","payload":{"source":"frank/dotfiles","owner":"alice","name":"dotfiles"}}
{"actor":"frank","type":"commits_pushed","payload":{"repo":"frank/dotfiles","branch":"main","commits":[{"message":"Ahead of the fork","files":[{"path":"ahead.txt","content":"ahead\n"}]}]}}`},

		// Contents (card 111): a file written, a file deleted and
		// createCommitOnBranch on a pull request's head are each a push to it
		// (a write captured in pr-bumps; the other two believed:
		// docs/domain-git.md#contents).
		{name: "a file written on a pull request's head", typ: "file_committed",
			event: fixed(`{"actor":"owen","type":"file_committed","payload":{"repo":"acme/api","branch":"rework-config","path":"bump-contents.txt","content_base64":"Y29udGVudHMK","message":"Contents"}}`), want: pr3},
		{name: "a file deleted on a pull request's head", typ: "file_deleted", event: func(b *bumpRun) string {
			sha := str(obj(b.cl.get(b.owner, "/repos/acme/api/contents/bump-contents.txt?ref=rework-config").body)["sha"])
			return `{"actor":"alice","type":"file_deleted","payload":{"repo":"acme/api","branch":"rework-config","path":"bump-contents.txt","sha":"` + sha + `","message":"Drop contents"}}`
		}, want: pr3},
		{name: "createCommitOnBranch on a pull request's head", typ: "branch_committed", event: func(b *bumpRun) string {
			return `{"actor":"alice","type":"branch_committed","payload":{"repo":"acme/api","branch":"rework-config","expected_head_oid":"` + b.refSHA("heads/rework-config") +
				`","headline":"Committed","additions":[{"path":"bump-committed.txt","content_base64":"Y29tbWl0dGVkCg=="}]}}`
		}, want: pr3},

		// Objects made directly (card 108) are reachable from no ref, so
		// they bump nothing.
		{name: "a blob made", typ: "blob_created", event: fixed(`{"actor":"alice","type":"blob_created","payload":{"repo":"acme/api","content":"YmxvYgo="}}`), want: nothing},
		{name: "a tree made", typ: "tree_created", event: fixed(`{"actor":"alice","type":"tree_created","payload":{"repo":"acme/api","tree":[{"path":"t.txt","mode":"100644","type":"blob","content":"t\n"}]}}`), want: nothing},
		{name: "a commit made", typ: "commit_created", event: func(b *bumpRun) string {
			main := b.refSHA("heads/main")
			tree := str(obj(obj(b.cl.get(b.owner, "/repos/acme/api/git/commits/"+main).body)["tree"])["sha"])
			sig := `{"name":"Alice","email":"alice@example.com","date":"2024-01-01T00:00:00Z"}`
			return `{"actor":"alice","type":"commit_created","payload":{"repo":"acme/api","message":"Loose\n","tree":"` + tree + `","parents":["` + main + `"],"author":` + sig + `,"committer":` + sig + `}}`
		}, want: nothing},
		{name: "an annotated tag made", typ: "tag_created", event: func(b *bumpRun) string {
			return `{"actor":"alice","type":"tag_created","payload":{"repo":"acme/api","tag":"loose","message":"Loose\n","object":"` + b.refSHA("heads/main") + `","tagger":{"name":"Alice","email":"alice@example.com","date":"2024-01-01T00:00:00Z"}}}`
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
			event: fixed(`{"actor":"dana","type":"issue_opened","payload":{"repo":"acme/api","title":"A question"}}`), want: subjects("issue acme/api#17")},
		{name: "issue edited", typ: "issue_edited", event: fixed(`{"actor":"dana","type":"issue_edited","payload":{"repo":"acme/api","number":17,"body":"Why?"}}`), want: subjects("issue acme/api#17")},
		{name: "issue closed", typ: "issue_closed", event: fixed(`{"actor":"dana","type":"issue_closed","payload":{"repo":"acme/api","number":17,"reason":"not_planned"}}`), want: subjects("issue acme/api#17")},
		{name: "issue reopened", typ: "issue_reopened", event: fixed(`{"actor":"alice","type":"issue_reopened","payload":{"repo":"acme/api","number":17}}`), want: subjects("issue acme/api#17")},

		// Card 091: a closed issue's new reason and its type, set and
		// cleared, bump it (captured: issues-rest 063, 259 and 263).
		{name: "issue closed again", typ: "issue_closed", event: fixed(`{"actor":"dana","type":"issue_closed","payload":{"repo":"acme/api","number":17}}`), want: subjects("issue acme/api#17")},
		{name: "issue reason changed", typ: "issue_reason_changed", event: fixed(`{"actor":"dana","type":"issue_reason_changed","payload":{"repo":"acme/api","number":17,"reason":"not_planned"}}`), want: subjects("issue acme/api#17")},
		{name: "issue type set", typ: "issue_type_changed", event: fixed(`{"actor":"alice","type":"issue_type_changed","payload":{"repo":"acme/api","number":17,"type":"Bug"}}`), want: subjects("issue acme/api#17")},
		{name: "issue type cleared", typ: "issue_type_changed", event: fixed(`{"actor":"alice","type":"issue_type_changed","payload":{"repo":"acme/api","number":17}}`), want: subjects("issue acme/api#17")},

		// Card 092: a transferred issue is bumped where it went, with the
		// target's next number, and nothing else moves; a deleted one
		// leaves nothing to bump (both believed).
		{name: "issue transferred", typ: "issue_transferred",
			setup: `{"actor":"alice","type":"issue_opened","payload":{"repo":"acme/api","title":"Belongs in ops"}}`,
			event: func(b *bumpRun) string {
				next := 1
				for _, is := range list(b.cl.get(b.owner, "/repos/acme/ops/issues?state=all&per_page=100").body) {
					if n := int(num(obj(is)["number"])); n >= next {
						next = n + 1
					}
				}
				b.ids["transferred"] = int64(next)
				b.watch = append(b.watch, fmt.Sprintf("issue acme/ops#%d", next))
				return `{"actor":"alice","type":"issue_transferred","payload":{"repo":"acme/api","number":18,"to":"acme/ops"}}`
			},
			want: func(b *bumpRun) []string { return []string{fmt.Sprintf("issue acme/ops#%d", b.ids["transferred"])} }},
		{name: "issue deleted", typ: "issue_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"owen","type":"issue_deleted","payload":{"repo":"acme/ops","number":%d}}`, b.ids["transferred"])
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
			event: fixed(`{"actor":"dana","type":"issue_opened","payload":{"repo":"acme/api","title":"A sub-task"}}`), want: subjects("issue acme/api#19")},
		{name: "a third plain issue opened", typ: "issue_opened", watch: []string{"issue acme/api#20"},
			event: fixed(`{"actor":"dana","type":"issue_opened","payload":{"repo":"acme/api","title":"Another sub-task"}}`), want: subjects("issue acme/api#20")},
		{name: "sub-issue added", typ: "sub_issue_added", event: fixed(`{"actor":"alice","type":"sub_issue_added","payload":{` + p17 + `,"sub_repo":"acme/api","sub_number":19}}`), want: nothing},
		{name: "a second sub-issue added", typ: "sub_issue_added", event: fixed(`{"actor":"alice","type":"sub_issue_added","payload":{` + p17 + `,"sub_repo":"acme/api","sub_number":20}}`), want: nothing},
		{name: "sub-issue reprioritised", typ: "sub_issue_reprioritized", event: fixed(`{"actor":"alice","type":"sub_issue_reprioritized","payload":{` + p17 + `,"sub_repo":"acme/api","sub_number":20,"before":{"repo":"acme/api","number":19}}}`), want: nothing},
		{name: "sub-issue removed", typ: "sub_issue_removed", event: fixed(`{"actor":"alice","type":"sub_issue_removed","payload":{` + p17 + `,"sub_repo":"acme/api","sub_number":19}}`), want: nothing},
		{name: "blocked by added", typ: "blocked_by_added", event: fixed(`{"actor":"alice","type":"blocked_by_added","payload":{` + p19 + `,"blocker_repo":"acme/api","blocker_number":17}}`), want: nothing},
		{name: "blocked by removed", typ: "blocked_by_removed", event: fixed(`{"actor":"alice","type":"blocked_by_removed","payload":{` + p19 + `,"blocker_repo":"acme/api","blocker_number":17}}`), want: nothing},
		{name: "issue pinned", typ: "issue_pinned", event: fixed(`{"actor":"alice","type":"issue_pinned","payload":{` + p17 + `}}`), want: nothing},
		{name: "issue unpinned", typ: "issue_unpinned", event: fixed(`{"actor":"alice","type":"issue_unpinned","payload":{` + p17 + `}}`), want: nothing},
	}
}

// subscriptionBumpCases are card 101's: a thread subscription, set through
// updateSubscription, bumps nothing (believed, as a repository's watch
// bumps nothing).
func subscriptionBumpCases() []bumpCase {
	return []bumpCase{
		{name: "issue thread subscribed", typ: "issue_subscription_set", watch: []string{"issue acme/api#19"},
			event: fixed(`{"actor":"alice","type":"issue_subscription_set","payload":{"repo":"acme/api","number":19,"state":"subscribed"}}`), want: nothing},
		{name: "issue thread unsubscribed", typ: "issue_subscription_set",
			event: fixed(`{"actor":"alice","type":"issue_subscription_set","payload":{"repo":"acme/api","number":19,"state":"removed"}}`), want: nothing},
	}
}

// commentStateCases are card 094's: a comment pinned, unpinned, minimized and
// shown again, which bump nothing.
func commentStateCases() []bumpCase {
	return []bumpCase{
		{name: "issue comment pinned", typ: "issue_comment_pinned", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"owen","type":"issue_comment_pinned","payload":{`+p3+`,"comment":%d}}`, b.ids["erin's comment"])
		}, want: nothing},
		{name: "issue comment unpinned", typ: "issue_comment_unpinned", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"owen","type":"issue_comment_unpinned","payload":{`+p3+`,"comment":%d}}`, b.ids["erin's comment"])
		}, want: nothing},
		{name: "comment minimized", typ: "comment_minimized", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"comment_minimized","payload":{`+p3+`,"comment":%d,"classifier":"outdated"}}`, b.ids["erin's comment"])
		}, want: nothing},
		{name: "comment unminimized", typ: "comment_unminimized", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"comment_unminimized","payload":{`+p3+`,"comment":%d}}`, b.ids["erin's comment"])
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
		{name: "a comment on the head's commit", typ: "commit_comment_posted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"commit_comment_posted","payload":{"repo":"acme/api","sha":%q,"body":"On the head"}}`, pullHead(b))
		}, want: nothing},
		{name: "a commit comment edited", typ: "commit_comment_edited", event: func(b *bumpRun) string {
			b.ids["commit comment"] = b.find("/repos/acme/api/comments?per_page=100", func(x map[string]any) bool { return x["body"] == "On the head" })
			return fmt.Sprintf(`{"actor":"erin","type":"commit_comment_edited","payload":{"repo":"acme/api","comment":%d,"body":"On the head, again"}}`, b.ids["commit comment"])
		}, want: nothing},
		{name: "a commit comment reacted to", typ: "commit_comment_reaction_added", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"dana","type":"commit_comment_reaction_added","payload":{"repo":"acme/api","comment":%d,"content":"eyes"}}`, b.ids["commit comment"])
		}, want: nothing},
		{name: "the reaction taken back", typ: "commit_comment_reaction_removed", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"dana","type":"commit_comment_reaction_removed","payload":{"repo":"acme/api","comment":%d,"content":"eyes"}}`, b.ids["commit comment"])
		}, want: nothing},
		{name: "a commit comment deleted", typ: "commit_comment_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"commit_comment_deleted","payload":{"repo":"acme/api","comment":%d}}`, b.ids["commit comment"])
		}, want: nothing},
	}
}

// deploymentBumpCases are deployments and environments (cards 370 and 371).
func deploymentBumpCases() []bumpCase {
	return []bumpCase{
		// A deployment is the commit's too, and its statuses its own (believed, card 370).
		{name: "the head deployed", typ: "deployment_created", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"deployment_created","payload":{"repo":"acme/api","ref":%q,"sha":%q,"task":"deploy","environment":"bump","required_contexts":[],"auto_merge":false}}`, pullHead(b), pullHead(b))
		}, want: nothing},
		{name: "its deployment fails", typ: "deployment_status_created", event: func(b *bumpRun) string {
			b.ids["deployment"], _ = strconv.ParseInt(b.lastSeq(), 10, 64)
			return fmt.Sprintf(`{"actor":"alice","type":"deployment_status_created","payload":{"repo":"acme/api","deployment":%d,"state":"failure"}}`, b.ids["deployment"])
		}, want: nothing},
		{name: "its deployment deleted", typ: "deployment_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"deployment_deleted","payload":{"repo":"acme/api","deployment":%d}}`, b.ids["deployment"])
		}, want: nothing},
		// An environment is a setting of the repository's that none of its bodies has (believed, card 371).
		{name: "an environment configured", typ: "environment_configured",
			event: fixed(`{"actor":"owen","type":"environment_configured","payload":{"repo":"acme/api","name":"bump","wait_timer":5,"deployment_branch_policy":"custom_branch_policies"}}`), want: nothing},
		{name: "a name pattern added", typ: "deployment_branch_policy_created",
			event: fixed(`{"actor":"owen","type":"deployment_branch_policy_created","payload":{"repo":"acme/api","environment":"bump","name":"release/*","type":"branch"}}`), want: nothing},
		{name: "the name pattern renamed", typ: "deployment_branch_policy_updated", event: func(b *bumpRun) string {
			b.ids["name pattern"], _ = strconv.ParseInt(b.lastSeq(), 10, 64)
			return fmt.Sprintf(`{"actor":"owen","type":"deployment_branch_policy_updated","payload":{"repo":"acme/api","environment":"bump","policy":%d,"name":"releases/*"}}`, b.ids["name pattern"])
		}, want: nothing},
		{name: "the name pattern removed", typ: "deployment_branch_policy_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"owen","type":"deployment_branch_policy_deleted","payload":{"repo":"acme/api","environment":"bump","policy":%d}}`, b.ids["name pattern"])
		}, want: nothing},
		// A job that waits for the environment's reviewer, and is let go: neither moves the pull request whose head it is of.
		{name: "a job's deployment reviewed", typ: "deployments_reviewed", event: func(b *bumpRun) string {
			b.en.appendEvents(`{"actor":"owen","type":"environment_configured","payload":{"repo":"acme/api","name":"bump","reviewers":[{"user":"alice"}]}}`)
			b.en.appendEvents(fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/api","path":".github/workflows/bump.yml","name":"Bump","event":"workflow_dispatch","sha":%q,"branch":"rework-config","title":"Bump","jobs":[{"key":"ship","name":"ship","labels":["x"],"environment":{"name":"bump"}}]}}`, pullHead(b)))
			runs := list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/workflows/bump.yml/runs").body)["workflow_runs"])
			if len(runs) != 1 {
				b.t.Fatalf("the run that waits: %v", runs)
			}
			return fmt.Sprintf(`{"actor":"alice","type":"deployments_reviewed","payload":{"repo":"acme/api","run":%.0f,"environments":["bump"],"state":"rejected"}}`, num(obj(runs[0])["id"]))
		}, want: nothing},
		{name: "the environment deleted", typ: "environment_deleted",
			event: fixed(`{"actor":"owen","type":"environment_deleted","payload":{"repo":"acme/api","name":"bump"}}`), want: nothing},
	}
}

func checkBumpCases() []bumpCase {
	suiteSubject := func(b *bumpRun) string { return fmt.Sprintf("suite acme/api#%d", b.ids["check suite"]) }
	suiteOnly := func(b *bumpRun) []string { return []string{suiteSubject(b)} }
	return []bumpCase{
		// A check or status belongs to the commit, not the PR (believed, C9).
		{name: "a status on the head", typ: "status_posted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"status_posted","payload":{"repo":"acme/api","sha":%q,"state":"success","context":"ci/bump"}}`, pullHead(b))
		}, want: nothing},
		{name: "a suite on the head", typ: "check_suite_created", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"acme-ci[bot]","type":"check_suite_created","payload":{"repo":"acme/api","head_sha":%q}}`, pullHead(b))
		}, want: nothing},
		{name: "a check on the head", typ: "check_run_created", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"acme-ci[bot]","type":"check_run_created","payload":{"repo":"acme/api","head_sha":%q,"name":"ci/bump"}}`, pullHead(b))
		}, want: nothing},
		{name: "a check completes", typ: "check_run_updated", event: func(b *bumpRun) string {
			runs := readCast(b.en).checkRuns
			run := restCheckRun(b.cl, b.owner, runs[len(runs)-1], variant{})
			if run.outcome != answered {
				b.t.Fatalf("check run for bump cases: %s %s", run.outcome, trim(run.detail))
			}
			b.ids["check run"] = int64(num(run.rows[0]["id"]))
			b.ids["check suite"] = int64(num(obj(run.rows[0]["check_suite"])["id"]))
			b.watch = append(b.watch, suiteSubject(b))
			return fmt.Sprintf(`{"actor":"acme-ci[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%d,"conclusion":"success"}}`, b.ids["check run"])
		}, want: suiteOnly},
		{name: "a suite rerequested", typ: "check_suite_rerequested", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"check_suite_rerequested","payload":{"repo":"acme/api","suite":%d}}`, b.ids["check suite"])
		}, want: suiteOnly},
		// A run update clears the queued rerequest before the next rerequest.
		{name: "a check reports after the suite rerequest", typ: "check_run_updated", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"acme-ci[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%d,"conclusion":"failure"}}`, b.ids["check run"])
		}, want: suiteOnly},
		{name: "a check offers a button", typ: "check_run_updated", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"acme-ci[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%d,"actions":[{"label":"Fix","description":"Fix it","identifier":"fix"}]}}`, b.ids["check run"])
		}, want: suiteOnly},
		{name: "its button pressed", typ: "check_run_action_requested", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"check_run_action_requested","payload":{"repo":"acme/api","run":%d,"identifier":"fix"}}`, b.ids["check run"])
		}, want: nothing},
		{name: "a check run rerequested", typ: "check_run_rerequested", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"acme-ci[bot]","type":"check_run_rerequested","payload":{"repo":"acme/api","run":%d}}`, b.ids["check run"])
		}, want: suiteOnly},
		{name: "automatic check suites disabled", typ: "check_suite_preferences_set", event: func(b *bumpRun) string {
			app := b.cl.get(b.owner, "/apps/"+world.CIApp)
			id := num(obj(app.body)["id"])
			if app.status != http.StatusOK || id <= 0 {
				b.t.Fatalf("CI App for bump case: %d %s", app.status, trim(app.raw))
			}
			return fmt.Sprintf(`{"actor":"owen","type":"check_suite_preferences_set","payload":{"repo":"acme/api","auto_trigger_checks":[{"app_id":%.0f,"setting":false}]}}`, id)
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
		{name: "a workflow run on the head", typ: "workflow_run_requested", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/api","path":".github/workflows/bump.yml","name":"Bump","event":"push","sha":%q,"branch":"rework-config","title":"Bump","jobs":[{"key":"build","name":"build","labels":["ubuntu-latest"]}]}}`, pullHead(b))
		}, want: nothing},
		{name: "that run cancelled", typ: "workflow_run_cancel_requested", event: func(b *bumpRun) string {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_run_cancel_requested","payload":{"repo":"acme/api","run":%.0f}}`, num(latest["id"]))
		}, want: nothing},
		{name: "that run's logs deleted", typ: "workflow_run_logs_deleted", event: func(b *bumpRun) string {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_run_logs_deleted","payload":{"repo":"acme/api","run":%.0f}}`, num(latest["id"]))
		}, want: nothing},
		{name: "and run again", typ: "workflow_run_rerequested", event: func(b *bumpRun) string {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_run_rerequested","payload":{"repo":"acme/api","run":%.0f}}`, num(latest["id"]))
		}, want: nothing},
		{name: "its job started", typ: "check_run_updated", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%.0f,"status":"in_progress","runner":{"id":1,"name":"r","group_id":1,"group_name":"g"}}}`, latestBumpJob(b))
		}, want: nothing},
		{name: "and given its token", typ: "job_token_issued", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"github-actions[bot]","type":"job_token_issued","payload":{"repo":"acme/api","job":%.0f,"token":"bump-job"}}`, latestBumpJob(b))
		}, want: nothing},
		{name: "and done", typ: "check_run_updated", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"github-actions[bot]","type":"check_run_updated","payload":{"repo":"acme/api","run":%.0f,"conclusion":"success","artifacts":[{"name":"report","files":{"a.txt":"a"}}]}}`, latestBumpJob(b))
		}, want: nothing},
		{name: "and its artifact deleted", typ: "workflow_artifact_deleted", event: func(b *bumpRun) string {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/artifacts").body)["artifacts"])[0])
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_artifact_deleted","payload":{"repo":"acme/api","artifact":%.0f}}`, num(latest["id"]))
		}, want: nothing},
		{name: "and once more", typ: "workflow_run_rerequested", event: func(b *bumpRun) string {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_run_rerequested","payload":{"repo":"acme/api","run":%.0f}}`, num(latest["id"]))
		}, want: nothing},
		{name: "and cancelled again", typ: "workflow_run_cancel_requested", event: func(b *bumpRun) string {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_run_cancel_requested","payload":{"repo":"acme/api","run":%.0f}}`, num(latest["id"]))
		}, want: nothing},
		{name: "its workflow turned off", typ: "workflow_disabled", event: fixed(`{"actor":"alice","type":"workflow_disabled","payload":{"repo":"acme/api","path":".github/workflows/bump.yml"}}`), want: nothing},
		{name: "and on", typ: "workflow_enabled", event: fixed(`{"actor":"alice","type":"workflow_enabled","payload":{"repo":"acme/api","path":".github/workflows/bump.yml"}}`), want: nothing},
		{name: "the run deleted", typ: "workflow_run_deleted", event: func(b *bumpRun) string {
			latest := obj(list(obj(b.cl.get(b.owner, "/repos/acme/api/actions/runs").body)["workflow_runs"])[0])
			return fmt.Sprintf(`{"actor":"alice","type":"workflow_run_deleted","payload":{"repo":"acme/api","run":%.0f}}`, num(latest["id"]))
		}, want: nothing},
		{name: "a file to dispatch", typ: "file_committed", event: fixed(`{"actor":"owen","type":"file_committed","payload":{"repo":"acme/api","branch":"main","path":".github/workflows/hand.yml","message":"By hand","content_base64":"b246IFt3b3JrZmxvd19kaXNwYXRjaCwgcmVwb3NpdG9yeV9kaXNwYXRjaF0Kam9iczoge2E6IHtydW5zLW9uOiB1YnVudHUtbGF0ZXN0LCBzdGVwczogW3tydW46IGF9XX19Cg=="}}`), want: nothing},
		{name: "and dispatched", typ: "workflow_dispatched", event: fixed(`{"actor":"alice","type":"workflow_dispatched","payload":{"repo":"acme/api","path":".github/workflows/hand.yml","ref":"refs/heads/main"}}`), want: nothing},
		{name: "by an event of its own too", typ: "repository_dispatched", event: fixed(`{"actor":"alice","type":"repository_dispatched","payload":{"repo":"acme/api","event_type":"go"}}`), want: nothing},
		{name: "a file on a schedule", typ: "file_committed", event: fixed(`{"actor":"owen","type":"file_committed","payload":{"repo":"acme/api","branch":"main","path":".github/workflows/often.yml","message":"Often","content_base64":"b246IHtzY2hlZHVsZTogW3tjcm9uOiAnKi8zMCAqICogKiAqJ31dfQpqb2JzOiB7YToge3J1bnMtb246IHVidW50dS1sYXRlc3QsIHN0ZXBzOiBbe3J1bjogYX1dfX0K"}}`), want: nothing},
		{name: "which is due", typ: "workflow_schedule_due", wait: 30 * time.Minute, want: nothing},
		{name: "and left out", typ: "workflow_schedules_left_out", event: func(b *bumpRun) string {
			until := b.now.Add(40 * time.Minute).Format(time.RFC3339)
			return fmt.Sprintf(`{"actor":"github-actions[bot]","type":"workflow_schedules_left_out","payload":{"until":%[1]q,"schedules":[{"repo":"acme/api","path":".github/workflows/often.yml","cron":"*/30 * * * *","from":%[1]q}]}}`, until)
		}, want: nothing},
		{name: "and deleted, as a template would give it on", typ: "file_deleted", event: fixed(`{"actor":"owen","type":"file_deleted","payload":{"repo":"acme/api","branch":"main","path":".github/workflows/often.yml","message":"Often no more","sha":"afb7c7e70704c945a145f0d58c0bfef44465e537"}}`), want: nothing},
		{name: "the runs of a push held back", typ: "file_committed", setup: `{"actor":"twin","type":"consistency_set","payload":{"workflow_run_delay":60}}`, event: fixed(`{"actor":"owen","type":"file_committed","payload":{"repo":"acme/api","branch":"main","path":".github/workflows/held.yml","message":"Held","content_base64":"b246IHB1c2gKam9iczoge2E6IHtydW5zLW9uOiB1YnVudHUtbGF0ZXN0LCBzdGVwczogW3tydW46IGF9XX19Cg=="}}`), want: nothing},
		{name: "and due", typ: "workflow_runs_due", wait: time.Minute, want: nothing},
		{name: "and not held any more", typ: "consistency_set", event: fixed(`{"actor":"twin","type":"consistency_set","payload":{"workflow_run_delay":0}}`), want: nothing},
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
		{name: "issue comment posted", typ: "issue_comment_posted", event: fixed(`{"actor":"erin","type":"issue_comment_posted","payload":{` + p3 + `,"body":"Looks close."}}`), want: pr3},
		{name: "issue comment edited", typ: "issue_comment_edited", event: func(b *bumpRun) string {
			b.ids["erin's comment"] = b.find("/repos/acme/api/issues/3/comments?per_page=100", func(x map[string]any) bool { return login(x) == "erin" && x["body"] == "Looks close." })
			return fmt.Sprintf(`{"actor":"erin","type":"issue_comment_edited","payload":{`+p3+`,"comment":%d,"body":"Looks close to done."}}`, b.ids["erin's comment"])
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("issue comment %d", b.ids["erin's comment"])}
		}},
		{name: "reaction on the pull request", typ: "reaction_added", event: fixed(`{"actor":"erin","type":"reaction_added","payload":{` + p3 + `,"subject":"issue","content":"heart"}}`), want: nothing},
		{name: "reaction on the pull request removed", typ: "reaction_removed", event: fixed(`{"actor":"erin","type":"reaction_removed","payload":{` + p3 + `,"subject":"issue","content":"heart"}}`), want: nothing},
		{name: "reaction on an issue comment", typ: "reaction_added", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"bob","type":"reaction_added","payload":{`+p3+`,"subject":"issue_comment","id":%d,"content":"+1"}}`, b.ids["erin's comment"])
		}, want: nothing},
	}
}

func commentTailCases() []bumpCase {
	return []bumpCase{
		{name: "issue comment deleted", typ: "issue_comment_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"issue_comment_deleted","payload":{`+p3+`,"comment":%d}}`, b.ids["erin's comment"])
		}, want: pr3},

		// Reviews bump the pull request (delayed on GitHub, at once in the
		// twin by default); a dismissal bumps the review too.
		{name: "review submitted", typ: "review_submitted", event: fixed(`{"actor":"owen","type":"review_submitted","payload":{` + p3 + `,"state":"commented","body":"One more look."}}`), want: pr3},
		{name: "reaction on a review", typ: "reaction_added", event: func(b *bumpRun) string {
			b.ids["owen's review"] = b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return login(x) == "owen" })
			return fmt.Sprintf(`{"actor":"erin","type":"reaction_added","payload":{`+p3+`,"subject":"review","id":%d,"content":"rocket"}}`, b.ids["owen's review"])
		}, want: nothing},
		{name: "review dismissed", typ: "review_dismissed", setup: `{"actor":"bob","type":"review_submitted","payload":{` + p3 + `,"state":"approved"}}`, event: func(b *bumpRun) string {
			b.ids["approval"] = b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "APPROVED" })
			return fmt.Sprintf(`{"actor":"alice","type":"review_dismissed","payload":{`+p3+`,"review":%d,"message":"Out of date."}}`, b.ids["approval"])
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("review %d", b.ids["approval"])}
		}},
		{name: "review edited", typ: "review_edited", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"owen","type":"review_edited","payload":{`+p3+`,"review":%d,"body":"One more look, edited."}}`, b.ids["owen's review"])
		}, want: func(b *bumpRun) []string {
			return []string{"acme/api#3", fmt.Sprintf("review %d", b.ids["owen's review"])}
		}},

		// Threads and review comments: resolving and editing don't bump the
		// pull request (captured); an edit bumps the comment; deleting a
		// reply does.
		{name: "thread resolved", typ: "review_thread_resolved", event: func(b *bumpRun) string {
			b.ids["thread"] = b.unresolvedThread()
			return fmt.Sprintf(`{"actor":"alice","type":"review_thread_resolved","payload":{`+p3+`,"thread":%d}}`, b.ids["thread"])
		}, want: nothing},
		{name: "thread unresolved", typ: "review_thread_unresolved", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"review_thread_unresolved","payload":{`+p3+`,"thread":%d}}`, b.ids["thread"])
		}, want: nothing},
		{name: "review comment edited", typ: "review_comment_edited", event: func(b *bumpRun) string {
			b.ids["bob's comment"] = b.find("/repos/acme/api/pulls/3/comments?per_page=100", func(x map[string]any) bool { return login(x) == "bob" && x["in_reply_to_id"] == nil })
			return fmt.Sprintf(`{"actor":"bob","type":"review_comment_edited","payload":{`+p3+`,"comment":%d,"body":"Edited."}}`, b.ids["bob's comment"])
		}, want: func(b *bumpRun) []string { return []string{fmt.Sprintf("review comment %d", b.ids["bob's comment"])} }},
		{name: "reaction on a review comment", typ: "reaction_added", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"reaction_added","payload":{`+p3+`,"subject":"review_comment","id":%d,"content":"eyes"}}`, b.ids["bob's comment"])
		}, want: nothing},
		{name: "file marked viewed", typ: "pr_file_viewed", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"pr_file_viewed","payload":{`+p3+`,"path":%q}}`, firstFile(b))
		}, want: nothing},
		{name: "file unmarked viewed", typ: "pr_file_unviewed", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"erin","type":"pr_file_unviewed","payload":{`+p3+`,"path":%q}}`, firstFile(b))
		}, want: nothing},
		{name: "review comment deleted", typ: "review_comment_deleted", event: func(b *bumpRun) string {
			reply := b.restList("/repos/acme/api/pulls/3/comments?per_page=100")
			for _, x := range reply {
				if x["in_reply_to_id"] != nil {
					id, _ := x["id"].(float64)
					return fmt.Sprintf(`{"actor":%q,"type":"review_comment_deleted","payload":{`+p3+`,"comment":%d}}`, login(x), int64(id))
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
		{name: "review started", typ: "review_started", event: fixed(`{"actor":"owen","type":"review_started","payload":{` + p3 + `,"body":"Draft.","comments":[{"path":"config.go","subject_type":"file","body":"About the file."}]}}`), want: nothing},
		// A comment added to it bumps nothing either (believed, as starting it;
		// card 122b).
		{name: "review comment drafted", typ: "review_comment_drafted", event: func(b *bumpRun) string {
			id := b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "PENDING" })
			return fmt.Sprintf(`{"actor":"owen","type":"review_comment_drafted","payload":{`+p3+`,"review":%d,"comment":{"path":"config.go","subject_type":"file","body":"And this."}}}`, id)
		}, want: nothing},
		{name: "review deleted", typ: "review_deleted", event: func(b *bumpRun) string {
			id := b.find("/repos/acme/api/pulls/3/reviews?per_page=100", func(x map[string]any) bool { return x["state"] == "PENDING" })
			return fmt.Sprintf(`{"actor":"owen","type":"review_deleted","payload":{`+p3+`,"review":%d}}`, id)
		}, want: nothing},
	}
}

// repoCases are the repository's labels, milestones and rules.
func repoCases() []bumpCase {
	return []bumpCase{
		// The repository's labels, milestones and rules: their own updatedAt,
		// never the pull requests' (a rename and a rule change, captured).
		{name: "label created", typ: "label_created", event: fixed(`{"actor":"alice","type":"label_created","payload":{"repo":"acme/api","name":"urgent"}}`), want: nothing},
		{name: "label renamed on a pull request", typ: "label_changed", setup: `{"actor":"alice","type":"issue_labeled","payload":{` + p3 + `,"label":"urgent"}}`,
			event: fixed(`{"actor":"alice","type":"label_changed","payload":{"repo":"acme/api","label":"urgent","name":"critical"}}`), want: subjects("acme/api label critical")},
		// Deleting it bumps the pull request that carried it (delayed on
		// GitHub, captured; at once here, with no delay set).
		{name: "label deleted from a pull request", typ: "label_deleted",
			event: fixed(`{"actor":"alice","type":"label_deleted","payload":{"repo":"acme/api","label":"critical"}}`), want: pr3},
		{name: "milestone created", typ: "milestone_created", event: fixed(`{"actor":"alice","type":"milestone_created","payload":{"repo":"acme/api","title":"v2.0"}}`), want: nothing},
		{name: "milestone changed", typ: "milestone_changed", event: fixed(`{"actor":"alice","type":"milestone_changed","payload":{"repo":"acme/api","number":2,"description":"The next one"}}`), want: subjects("acme/api milestone 2")},
		// Deleting a milestone bumps what was in it (believed: GitHub gives each a
		// demilestoned event); pull request 3 was put in milestone 2 above.
		{name: "milestone deleted", typ: "milestone_deleted", event: fixed(`{"actor":"alice","type":"milestone_deleted","payload":{"repo":"acme/api","number":2}}`), want: pr3},
		{name: "branch protection rule's reviews edited", typ: "branch_protection_rule_edited", event: fixed(`{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"reviews":{"approvals":2,"dismiss_stale":true}}}}`), want: nothing},
		// Required checks are a rule change too, and so are a rule made and one
		// deleted (believed).
		{name: "branch protection rule's checks edited", typ: "branch_protection_rule_edited", event: fixed(`{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"reviews":{"approvals":1,"dismiss_stale":true},"checks":{"strict":true,"required":[{"context":"ci/build"}]}}}}`), want: nothing},
		{name: "branch protection rule created", typ: "branch_protection_rule_created", event: fixed(`{"actor":"owen","type":"branch_protection_rule_created","payload":{"repo":"acme/api","pattern":"release/*","rule":{"reviews":{"approvals":1}}}}`), want: nothing},
		{name: "branch protection rule deleted", typ: "branch_protection_rule_deleted", event: fixed(`{"actor":"owen","type":"branch_protection_rule_deleted","payload":{"repo":"acme/api","pattern":"release/*"}}`), want: nothing},
		// A ruleset changes nothing's but its own (believed).
		{name: "ruleset created", typ: "repository_ruleset_created", event: fixed(`{"actor":"owen","type":"repository_ruleset_created","payload":{"repo":"acme/api","ruleset":` + emptyRuleset + `}}`), want: nothing},
		{name: "ruleset edited", typ: "repository_ruleset_edited", event: func(b *bumpRun) string {
			return `{"actor":"owen","type":"repository_ruleset_edited","payload":{"repo":"acme/api","id":` + b.lastSeq() + `,"ruleset":` + emptyRuleset + `}}`
		}, want: nothing},
		{name: "ruleset deleted", typ: "repository_ruleset_deleted", setup: `{"actor":"owen","type":"repository_ruleset_created","payload":{"repo":"acme/api","ruleset":` + strings.Replace(emptyRuleset, "trunk", "brief", 1) + `}}`,
			event: func(b *bumpRun) string {
				return `{"actor":"owen","type":"repository_ruleset_deleted","payload":{"repo":"acme/api","id":` + b.lastSeq() + `}}`
			}, want: nothing},
	}
}

// orgCases are the organisation domain's events.
// actionsConfigCases are the configuration of Actions (docs/actions-config.md): nothing of
// it shows in a read of the organisation or the repository (believed).
func actionsConfigCases() []bumpCase {
	return []bumpCase{
		{name: "a variable of Actions", typ: "actions_variable_created", event: fixed(`{"actor":"owen","type":"actions_variable_created","payload":{"org":"acme","name":"TIER","value":"1","visibility":"selected"}}`), want: nothing},
		{name: "for a repository", typ: "actions_variable_repository_added", event: fixed(`{"actor":"owen","type":"actions_variable_repository_added","payload":{"org":"acme","name":"TIER","repo":"acme/api"}}`), want: nothing},
		{name: "and no more", typ: "actions_variable_repository_removed", event: fixed(`{"actor":"owen","type":"actions_variable_repository_removed","payload":{"org":"acme","name":"TIER","repo":"acme/api"}}`), want: nothing},
		{name: "changed", typ: "actions_variable_updated", event: fixed(`{"actor":"owen","type":"actions_variable_updated","payload":{"org":"acme","name":"TIER","value":"2"}}`), want: nothing},
		{name: "and deleted", typ: "actions_variable_deleted", event: fixed(`{"actor":"owen","type":"actions_variable_deleted","payload":{"org":"acme","name":"TIER"}}`), want: nothing},
		{name: "a secret of Actions", typ: "actions_secret_set", event: fixed(`{"actor":"owen","type":"actions_secret_set","payload":{"org":"acme","name":"NPM_TOKEN","value":"npm_1","visibility":"selected"}}`), want: nothing},
		{name: "for a repository", typ: "actions_secret_repository_added", event: fixed(`{"actor":"owen","type":"actions_secret_repository_added","payload":{"org":"acme","name":"NPM_TOKEN","repo":"acme/api"}}`), want: nothing},
		{name: "and no more", typ: "actions_secret_repository_removed", event: fixed(`{"actor":"owen","type":"actions_secret_repository_removed","payload":{"org":"acme","name":"NPM_TOKEN","repo":"acme/api"}}`), want: nothing},
		{name: "for another", typ: "actions_secret_repositories_set", event: fixed(`{"actor":"owen","type":"actions_secret_repositories_set","payload":{"org":"acme","name":"NPM_TOKEN","repositories":["acme/api"]}}`), want: nothing},
		{name: "and deleted", typ: "actions_secret_deleted", event: fixed(`{"actor":"owen","type":"actions_secret_deleted","payload":{"org":"acme","name":"NPM_TOKEN"}}`), want: nothing},
		{name: "Actions for selected repositories", typ: "actions_permissions_set", event: fixed(`{"actor":"owen","type":"actions_permissions_set","payload":{"org":"acme","enabled_repositories":"selected"}}`), want: nothing},
		{name: "for one", typ: "actions_repository_enabled", event: fixed(`{"actor":"owen","type":"actions_repository_enabled","payload":{"org":"acme","repo":"acme/api"}}`), want: nothing},
		{name: "and not for it", typ: "actions_repository_disabled", event: fixed(`{"actor":"owen","type":"actions_repository_disabled","payload":{"org":"acme","repo":"acme/api"}}`), want: nothing},
		{name: "and for all again", typ: "actions_permissions_set", event: fixed(`{"actor":"owen","type":"actions_permissions_set","payload":{"org":"acme","enabled_repositories":"all"}}`), want: nothing},
		{name: "artifacts and logs kept for 60 days", typ: "actions_settings_changed", event: fixed(`{"actor":"owen","type":"actions_settings_changed","payload":{"org":"acme","retention_days":60}}`), want: nothing},
	}
}

func orgCases() []bumpCase {
	return slices.Concat([]bumpCase{
		// The organisation domain (believed, docs/domain.md).
		{name: "user created", typ: "user_created", event: fixed(`{"actor":"zed","type":"user_created","payload":{"login":"zed","name":"Zed"}}`), want: nothing},
		{name: "user's profile changed", typ: "user_profile_changed", event: fixed(`{"actor":"alice","type":"user_profile_changed","payload":{"login":"alice","name":"Alice A."}}`), want: subjects("user alice")},
		{name: "user's company changed", typ: "user_profile_changed", event: fixed(`{"actor":"alice","type":"user_profile_changed","payload":{"login":"alice","company":"Acme Labs","hireable":false}}`), want: subjects("user alice")},
		{name: "organisation created", typ: "org_created", event: fixed(`{"actor":"zed","type":"org_created","payload":{"login":"zorg"}}`), want: nothing},
		{name: "organisation's profile changed", typ: "org_profile_changed", event: fixed(`{"actor":"owen","type":"org_profile_changed","payload":{"org":"acme","location":"Hobart"}}`), want: subjects("org acme")},
		{name: "organisation's setting changed", typ: "org_setting_changed", event: fixed(`{"actor":"owen","type":"org_setting_changed","payload":{"org":"acme","members_can_fork_private_repositories":true}}`), want: subjects("org acme")},
		{name: "organisation's plan set", typ: "org_plan_set", event: fixed(`{"actor":"twin","type":"org_plan_set","payload":{"org":"acme","name":"team","space":976562499,"private_repos":10000,"seats":10}}`), want: nothing},
		{name: "member invited", typ: "member_invited", event: fixed(`{"actor":"owen","type":"member_invited","payload":{"org":"acme","invitee":"zed","role":"member"}}`), want: nothing},
		{name: "invitation accepted", typ: "invitation_accepted", event: fixed(`{"actor":"zed","type":"invitation_accepted","payload":{"org":"acme","invitee":"zed"}}`), want: nothing},
		{name: "member's role changed", typ: "member_role_changed", event: fixed(`{"actor":"owen","type":"member_role_changed","payload":{"org":"acme","member":"zed","role":"admin"}}`), want: nothing},
		{name: "membership publicised", typ: "membership_publicised", event: fixed(`{"actor":"zed","type":"membership_publicised","payload":{"org":"acme","member":"zed"}}`), want: nothing},
		{name: "membership concealed", typ: "membership_concealed", event: fixed(`{"actor":"zed","type":"membership_concealed","payload":{"org":"acme","member":"zed"}}`), want: nothing},
		{name: "member removed", typ: "member_removed", event: fixed(`{"actor":"owen","type":"member_removed","payload":{"org":"acme","member":"zed"}}`), want: nothing},
		{name: "repository created", typ: "repo_created", watch: []string{"repo acme/web"}, event: fixed(`{"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"web","visibility":"public","auto_init":true}}`), want: subjects("repo acme/web"), wait: orgdomain.SetupTime}, // updated_at is when GitHub finishes creating it
		{name: "repository generated", typ: "repo_generated", setup: `{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","is_template":true}}`, event: fixed(`{"actor":"alice","type":"repo_generated","payload":{"template":"acme/api","owner":"alice","name":"kit","visibility":"public"}}`), want: nothing},
		{name: "repository forked", typ: "repo_forked", event: fixed(`{"actor":"alice","type":"repo_forked","payload":{"source":"acme/api","owner":"alice","name":"api"}}`), want: nothing},
		{name: "repository settings changed", typ: "repo_settings_changed", event: fixed(`{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","homepage":"https://example.com"}}`), want: subjects("repo acme/api")},
		{name: "repository topics replaced", typ: "repo_topics_replaced", event: fixed(`{"actor":"owen","type":"repo_topics_replaced","payload":{"repo":"acme/api","names":["api"]}}`), want: subjects("repo acme/api")},
		{name: "repository made private", typ: "repo_visibility_changed", event: fixed(`{"actor":"owen","type":"repo_visibility_changed","payload":{"repo":"acme/web","visibility":"private"}}`), want: subjects("repo acme/web")},
		{name: "repository archived", typ: "repo_archived", event: fixed(`{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/web"}}`), want: subjects("repo acme/web")},
		{name: "repository unarchived", typ: "repo_unarchived", event: fixed(`{"actor":"owen","type":"repo_unarchived","payload":{"repo":"acme/web"}}`), want: subjects("repo acme/web")},
		// A star and a watch move the repository's updated_at (captured:
		// org-writes repo-2 073 to 083; unstarring believed).
		{name: "repository starred", typ: "repo_starred", event: fixed(`{"actor":"owen","type":"repo_starred","payload":{"repo":"acme/api"}}`), want: subjects("repo acme/api")},
		{name: "repository unstarred", typ: "repo_unstarred", event: fixed(`{"actor":"owen","type":"repo_unstarred","payload":{"repo":"acme/api"}}`), want: subjects("repo acme/api")},
		{name: "repository watched", typ: "repo_subscription_set", event: fixed(`{"actor":"owen","type":"repo_subscription_set","payload":{"repo":"acme/api","state":"subscribed"}}`), want: subjects("repo acme/api")},
		{name: "collaborator added", typ: "collaborator_added", event: fixed(`{"actor":"owen","type":"collaborator_added","payload":{"repo":"acme/api","user":"frank","permission":"write"}}`), want: nothing},
		{name: "collaborator's permission changed", typ: "collaborator_permission_changed", event: fixed(`{"actor":"owen","type":"collaborator_permission_changed","payload":{"repo":"acme/api","user":"frank","permission":"read"}}`), want: nothing},
		{name: "collaborator removed", typ: "collaborator_removed", event: fixed(`{"actor":"owen","type":"collaborator_removed","payload":{"repo":"acme/api","user":"frank"}}`), want: nothing},
		{name: "collaborator invited", typ: "collaborator_invited", event: fixed(`{"actor":"owen","type":"collaborator_invited","payload":{"repo":"acme/api","user":"frank","permission":"read"}}`), want: nothing},
		{name: "repository invitation removed", typ: "collaborator_invitation_removed", event: fixed(`{"actor":"owen","type":"collaborator_invitation_removed","payload":{"repo":"acme/api","user":"frank"}}`), want: nothing},
		{name: "repository invitation changed", typ: "collaborator_invitation_changed",
			setup: `{"actor":"owen","type":"collaborator_invited","payload":{"repo":"acme/web","user":"frank","permission":"write"}}`,
			event: fixed(`{"actor":"owen","type":"collaborator_invitation_changed","payload":{"repo":"acme/web","user":"frank","permission":"maintain"}}`), want: nothing},
		// Declines the invitation the case above changed.
		{name: "repository invitation declined", typ: "collaborator_invitation_declined",
			event: fixed(`{"actor":"frank","type":"collaborator_invitation_declined","payload":{"repo":"acme/web","user":"frank"}}`), want: nothing},
		{name: "repository invitation accepted", typ: "collaborator_invitation_accepted",
			setup: `{"actor":"owen","type":"collaborator_invited","payload":{"repo":"acme/web","user":"frank","permission":"write"}}`,
			event: fixed(`{"actor":"frank","type":"collaborator_invitation_accepted","payload":{"repo":"acme/web","user":"frank"}}`), want: nothing},
	}, appCases(), ownWebhookCases("repository", `"repo":"acme/api"`), ownWebhookCases("organization", `"org":"acme"`), []bumpCase{
		{name: "two-factor set", typ: "user_two_factor_set", event: fixed(`{"actor":"zed","type":"user_two_factor_set","payload":{"login":"zed","method":"sms"}}`), watch: []string{"user zed"}, want: nothing},
		// Flagging zed would refuse his later accepts: yan joins only to be flagged.
		{name: "flagged", typ: "user_flagged", setup: `{"actor":"yan","type":"user_created","payload":{"login":"yan","name":"Yan"}}`,
			event: fixed(`{"actor":"twin","type":"user_flagged","payload":{"login":"yan"}}`), watch: []string{"user yan"}, want: nothing},
		{name: "email set", typ: "user_email_set", event: fixed(`{"actor":"zed","type":"user_email_set","payload":{"login":"zed","email":"zed@example.test","primary":true,"verified":true,"visibility":"public"}}`), watch: []string{"user zed"}, want: nothing},
		// Card 078: frank is a collaborator on acme/web; the block takes it
		// and moves no updatedAt, the blocker's, the user's or the repository's.
		{name: "user blocked", typ: "user_blocked", event: fixed(`{"actor":"owen","type":"user_blocked","payload":{"blocker":"acme","user":"frank"}}`), watch: []string{"user frank", "repo acme/web"}, want: nothing},
		{name: "user unblocked", typ: "user_unblocked", event: fixed(`{"actor":"owen","type":"user_unblocked","payload":{"blocker":"acme","user":"frank"}}`), want: nothing},
		// Card 068: follows and keys bump nothing; social accounts bump the
		// user, as part of the profile (believed).
		{name: "user followed", typ: "user_followed", event: fixed(`{"actor":"zed","type":"user_followed","payload":{"login":"zed","target":"alice"}}`), watch: []string{"user zed"}, want: nothing},
		{name: "user unfollowed", typ: "user_unfollowed", event: fixed(`{"actor":"zed","type":"user_unfollowed","payload":{"login":"zed","target":"alice"}}`), want: nothing},
		{name: "SSH key added", typ: "ssh_key_added", event: fixed(`{"actor":"zed","type":"ssh_key_added","payload":{"login":"zed","use":"authentication","title":"Zed's","key":"` + zedKey + `"}}`), want: nothing},
		{name: "SSH key removed", typ: "ssh_key_removed", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"zed","type":"ssh_key_removed","payload":{"login":"zed","id":%d}}`, b.find("/users/zed/keys", func(map[string]any) bool { return true }))
		}, want: nothing},
		{name: "social account added", typ: "social_account_added", event: fixed(`{"actor":"zed","type":"social_account_added","payload":{"login":"zed","urls":["https://x.com/zed"]}}`), want: subjects("user zed")},
		{name: "social account removed", typ: "social_account_removed", event: fixed(`{"actor":"zed","type":"social_account_removed","payload":{"login":"zed","urls":["https://x.com/zed"]}}`), want: subjects("user zed")},
		// Card 080: an address's visibility and a status bump nothing
		// (believed).
		{name: "email visibility set", typ: "user_email_visibility_set", event: fixed(`{"actor":"alice","type":"user_email_visibility_set","payload":{"login":"alice","visibility":"private"}}`), watch: []string{"user alice"}, want: nothing},
		{name: "user status changed", typ: "user_status_changed", event: fixed(`{"actor":"zed","type":"user_status_changed","payload":{"login":"zed","emoji":":books:","message":"Reading"}}`), want: nothing},
		{name: "what a workflow's token may do", typ: "workflow_permissions_set", event: fixed(`{"actor":"owen","type":"workflow_permissions_set","payload":{"org":"acme","default_workflow_permissions":"write"}}`), want: nothing},
		{name: "token issued", typ: "token_issued", event: fixed(`{"actor":"zed","type":"token_issued","payload":{"token":"fake-token-zed","login":"zed","scopes":["repo"]}}`), want: nothing},
		{name: "token revoked", typ: "token_revoked", event: fixed(`{"actor":"twin","type":"token_revoked","payload":{"token":"fake-token-zed"}}`), want: nothing},
		// Last, as later cases would need the repository.
		{name: "repository deleted", typ: "repo_deleted", event: fixed(`{"actor":"owen","type":"repo_deleted","payload":{"repo":"acme/web"}}`), want: nothing},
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
		{name: "App registered", typ: "app_registered", event: fixed(`{"actor":"owen","type":"app_registered","payload":{"slug":"acme-writer","name":"Acme Writer","owner":"acme"}}`), want: nothing},
		{name: "App installed", typ: "app_installed", event: fixed(`{"actor":"owen","type":"app_installed","payload":{"app":"acme-writer","org":"acme","repository_selection":"all","permissions":{"metadata":"read"}}}`), want: nothing},
		{name: "App installation changed", typ: "app_installation_changed", event: fixed(`{"actor":"owen","type":"app_installation_changed","payload":{"app":"acme-writer","org":"acme","repository_selection":"selected","repositories":["api"],"permissions":{"metadata":"read"}}}`), want: nothing},
		{name: "App permissions changed", typ: "app_permissions_changed", event: fixed(`{"actor":"owen","type":"app_permissions_changed","payload":{"app":"acme-writer","permissions":{"metadata":"read","contents":"read"}}}`), want: nothing},
		{name: "App installation suspended", typ: "app_installation_suspended", event: fixed(`{"actor":"owen","type":"app_installation_suspended","payload":{"app":"acme-writer","org":"acme"}}`), want: nothing},
		{name: "App installation unsuspended", typ: "app_installation_unsuspended", event: fixed(`{"actor":"owen","type":"app_installation_unsuspended","payload":{"app":"acme-writer","org":"acme"}}`), want: nothing},
		{name: "App uninstalled", typ: "app_uninstalled", event: fixed(`{"actor":"owen","type":"app_uninstalled","payload":{"app":"acme-writer","org":"acme"}}`), want: nothing},
		{name: "App webhook configured", typ: "app_webhook_configured",
			setup: `{"actor":"owen","type":"app_registered","payload":{"slug":"acme-hooked","name":"Acme Hooked","owner":"acme","webhook":{"url":"http://localhost:8181/hook","content_type":"json"}}}`,
			event: fixed(`{"actor":"acme-hooked[bot]","type":"app_webhook_configured","payload":{"app":"acme-hooked","secret":"fake-secret"}}`), want: nothing},
		{name: "App webhook changed", typ: "app_webhook_changed", event: fixed(`{"actor":"owen","type":"app_webhook_changed","payload":{"app":"acme-hooked","active":false}}`), want: nothing},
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
			setup: `{"actor":"owen","type":"member_invited","payload":{"org":"acme","invitee":"zed","role":"member"}}`,
			event: fixed(`{"actor":"owen","type":"org_invitation_cancelled","payload":{"org":"acme","invitee":"zed"}}`), want: nothing},
		{name: "member converted to outside collaborator", typ: "member_converted_to_outside_collaborator",
			setup: `{"actor":"owen","type":"member_invited","payload":{"org":"acme","invitee":"zed","role":"member"}}
{"actor":"zed","type":"invitation_accepted","payload":{"org":"acme","invitee":"zed"}}
{"actor":"owen","type":"collaborator_added","payload":{"repo":"acme/api","user":"zed","permission":"write"}}`,
			event: fixed(`{"actor":"owen","type":"member_converted_to_outside_collaborator","payload":{"org":"acme","member":"zed"}}`), want: nothing},
		{name: "outside collaborator removed", typ: "outside_collaborator_removed",
			event: fixed(`{"actor":"owen","type":"outside_collaborator_removed","payload":{"org":"acme","user":"zed"}}`), want: nothing},
		{name: "invitation limits set", typ: "invitation_limits_set",
			event: fixed(`{"actor":"twin","type":"invitation_limits_set","payload":{"rate_limit":50}}`), want: nothing},
		{name: "workflow runs dismissed", typ: "workflow_runs_dismissed",
			setup: `{"actor":"owen","type":"file_committed","payload":{"repo":"acme/api","branch":"main","path":".github/workflows/bad.yml","message":"m","content_base64":"b246IHB1c2gKbm9wZTogMQo="}}`,
			event: fixed(`{"actor":"twin","type":"workflow_runs_dismissed","payload":{"repo":"acme/api"}}`), want: nothing},
		{name: "workflow runs set", typ: "workflow_runs_set",
			event: fixed(`{"actor":"twin","type":"workflow_runs_set","payload":{"repo":"acme/api","start":false}}`), want: nothing},
	}
}

// issueTypeBumpCases (card 090): an organisation's issue types bump nothing,
// neither the organisation nor its repositories (believed).
func issueTypeBumpCases() []bumpCase {
	return []bumpCase{
		{name: "issue type created", typ: "issue_type_created", event: fixed(`{"actor":"owen","type":"issue_type_created","payload":{"org":"acme","name":"Epic","color":"purple","enabled":true}}`), want: nothing},
		{name: "issue type updated", typ: "issue_type_updated", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"owen","type":"issue_type_updated","payload":{"org":"acme","id":%d,"name":"Saga","enabled":false}}`, b.issueType("Epic"))
		}, want: nothing},
		{name: "issue type deleted", typ: "issue_type_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"owen","type":"issue_type_deleted","payload":{"org":"acme","id":%d}}`, b.issueType("Saga"))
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
		setup = `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"line","from":"main","commits":[{"message":"Line","files":[{"path":"line.txt","content":"a\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"in-line","from":"line","commits":[{"message":"In line","files":[{"path":"in-line.txt","content":"b\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"next","from":"line","commits":[{"message":"Next","files":[{"path":"next.txt","content":"c\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"last","from":"line","commits":[{"message":"Last","files":[{"path":"last.txt","content":"d\n"}]}]}}
`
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
			setup: setup + ruleset("line", rule) + "\n" + fmt.Sprintf(pull, "in-line") + "\n" + fmt.Sprintf(pull, "next") + "\n" + fmt.Sprintf(pull, "last"),
		},
		{name: "dequeued", typ: "pr_dequeued", event: event("pr_dequeued", "in-line"), want: nothing},
		{name: "enqueued again", typ: "pr_enqueued", event: event("pr_enqueued", "in-line"), want: nothing},
		{name: "landed by the second", typ: "merge_group_merged", event: event("pr_enqueued", "next"), want: func(b *bumpRun) []string {
			return []string{"acme/api#" + number(b, "in-line"), "acme/api#" + number(b, "next")}
		}},
		{
			name: "refused as it comes to land", typ: "merge_group_refused", wait: 90 * time.Minute, want: nothing,
			event: func(b *bumpRun) string {
				b.en.appendEvents(event("pr_enqueued", "last")(b))
				return ruleset("reviews", `"pull_request":{"reviews":{"approvals":1}}`)
			},
		},
		{
			name: "out of time", typ: "merge_group_timed_out", wait: 90 * time.Minute, want: nothing,
			event: func(b *bumpRun) string {
				b.en.appendEvents(`{"actor":"owen","type":"review_submitted","payload":{"repo":"acme/api","number":` + number(b, "last") + `,"state":"approved"}}`)
				b.en.appendEvents(event("pr_enqueued", "last")(b))
				return ruleset("checks", `"checks":{"required":[{"context":"ci"}]}`)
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
		{name: "a release drafted", typ: "release_created", event: fixed(`{"actor":"alice","type":"release_created","payload":{"repo":"acme/api","tag_name":"bump-release","draft":true}}`), want: nothing},
		{name: "and edited", typ: "release_edited", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"release_edited","payload":{"repo":"acme/api","release":%.0f,"name":"Bump"}}`, latest(b))
		}, want: nothing},
		{name: "and published", typ: "release_published", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"release_published","payload":{"repo":"acme/api","release":%.0f}}`, latest(b))
		}, want: nothing},
		{name: "an asset uploaded", typ: "release_asset_uploaded", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"release_asset_uploaded","payload":{"repo":"acme/api","release":%.0f,"name":"bump.txt","content_type":"text/plain","file":{"digest":"sha256:ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb","size":1,"data":"YQ=="}}}`, latest(b))
		}, want: nothing},
		{name: "and renamed", typ: "release_asset_edited", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"release_asset_edited","payload":{"repo":"acme/api","asset":%.0f,"name":"bumped.txt"}}`, asset(b))
		}, want: nothing},
		{name: "and downloaded", typ: "release_asset_downloaded", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"twin","type":"release_asset_downloaded","payload":{"repo":"acme/api","asset":%.0f}}`, asset(b))
		}, want: nothing},
		{name: "and deleted again", typ: "release_asset_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"release_asset_deleted","payload":{"repo":"acme/api","asset":%.0f}}`, asset(b))
		}, want: nothing},
		{name: "and deleted", typ: "release_deleted", event: func(b *bumpRun) string {
			return fmt.Sprintf(`{"actor":"alice","type":"release_deleted","payload":{"repo":"acme/api","release":%.0f}}`, latest(b))
		}, want: nothing},
	}
}
