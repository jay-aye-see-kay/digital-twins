package prtest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// CheckDomainAgreement compares the validation index with the
// tables after every event: the pull requests (state, branches, labels,
// people, commits, changed files, head), and every repository's branches and
// commits. The two hold git state separately, in the same git model, so this
// checks that what the domain believes and what is served can't drift.
func CheckDomainAgreement(t *testing.T, events []eventlog.Event, repos []string) {
	t.Helper()
	w := New(t)
	w.Replay(events, func(i int, ev eventlog.Event) {
		for _, repo := range repos {
			w.checkRepo(i+1, ev, repo)
		}
	})
}

func (w *Twin) checkRepo(step int, ev eventlog.Event, repo string) {
	w.T.Helper()
	g := w.PR.Git(repo)
	// Branches and the commits in the store.
	branches := g.Branches()
	wantBranches := make([]string, 0, len(branches))
	for _, b := range branches {
		tip, _ := g.Tip(b)
		wantBranches = append(wantBranches, b+"="+tip.SHA)
	}
	gotBranches := w.Strings(`SELECT b.name || '=' || b.tip_sha FROM git_branches b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ? ORDER BY b.name`, repo)
	if !slices.Equal(gotBranches, wantBranches) {
		w.T.Fatalf("step %d (%s): %s branches: projection %v, domain %v", step, ev.Type(), repo, gotBranches, wantBranches)
	}
	gotCommits := w.Strings(`SELECT c.sha FROM git_commits c JOIN repos r ON r.id = c.repo_id WHERE r.full_name_key = ? ORDER BY c.sha`, repo)
	if want := g.Commits(); !slices.Equal(gotCommits, want) {
		w.T.Fatalf("step %d (%s): %s commits: projection %v, domain %v", step, ev.Type(), repo, gotCommits, want)
	}
	bases := slices.Clone(branches)
	for _, n := range w.PR.PullNumbers(repo) {
		w.checkPull(step, ev, repo, n)
		if p, ok := w.PR.Pull(repo, n); ok {
			bases = append(bases, p.Base)
		}
	}
	w.checkRules(step, ev, repo, bases)
	w.checkSuites(step, ev, repo)
	// Both agree there are as many pull requests.
	if got := w.Strings(`SELECT count(*) FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ?`, repo); got[0] != strconv.Itoa(len(w.PR.PullNumbers(repo))) {
		w.T.Fatalf("step %d (%s): %s has %s pull requests in the projection, %d in the domain", step, ev.Type(), repo, got[0], len(w.PR.PullNumbers(repo)))
	}
}

// checkRules compares a repository's protection rules, and which one each of
// the branches gets.
func (w *Twin) checkRules(step int, ev eventlog.Event, repo string, branches []string) {
	w.T.Helper()
	rules := w.PR.Rules(repo)
	want := make([]string, 0, len(rules))
	for _, r := range rules {
		reviews, checks := prdomain.ReviewRule{}, prdomain.ChecksRule{}
		if r.Rule.Reviews != nil {
			reviews = *r.Rule.Reviews
		}
		if r.Rule.Checks != nil {
			checks = *r.Rule.Checks
		}
		contexts := make([]string, 0, len(checks.Required))
		for _, c := range checks.Required {
			contexts = append(contexts, c.Context)
		}
		bit := map[bool]int{true: 1}
		want = append(want, fmt.Sprint(r.ID, r.Pattern, "/", bit[r.Rule.Reviews != nil], reviews.Approvals, bit[reviews.DismissStale],
			bit[r.Rule.Checks != nil], bit[checks.Strict], "/", strings.Join(contexts, ",")))
	}
	got := w.Strings(`SELECT b.id || pattern || '/' || reviews || ' ' || approvals || ' ' || dismiss_stale || ' ' || checks || ' ' || strict || '/' ||
		COALESCE((SELECT group_concat(context, ',') FROM (SELECT context FROM required_checks WHERE rule_id = b.id ORDER BY position)), '')
		FROM branch_rules b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ? ORDER BY b.id`, repo)
	if !slices.Equal(got, want) {
		w.T.Fatalf("step %d (%s): %s rules: projection %q, domain %q", step, ev.Type(), repo, got, want)
	}
	slices.Sort(branches)
	effective := []string{}
	for _, b := range slices.Compact(branches) {
		if r, ok := w.PR.EffectiveRule(repo, b); ok {
			effective = append(effective, fmt.Sprintf("%s=%d", b, r.ID))
		}
	}
	got = w.Strings(`SELECT branch || '=' || rule_id FROM effective_rules e JOIN repos r ON r.id = e.repo_id WHERE r.full_name_key = ? ORDER BY branch`, repo)
	if !slices.Equal(got, effective) {
		w.T.Fatalf("step %d (%s): %s effective rules: projection %v, domain %v", step, ev.Type(), repo, got, effective)
	}
}

func (w *Twin) checkPull(step int, ev eventlog.Event, repo string, number int) { //nolint:funlen // a table of facets
	w.T.Helper()
	want, ok := w.PR.Pull(repo, number)
	if !ok {
		w.T.Fatalf("step %d: domain has no %s#%d", step, repo, number)
	}
	value := func(col string) string {
		got := w.Strings(`SELECT `+col+wherePull, repo, number)
		if len(got) != 1 {
			w.T.Fatalf("step %d: %s#%d is not in the projection", step, repo, number)
		}
		return got[0]
	}
	// list is a list of one facet of the pull request, in the order given.
	list := func(from, col, order string) string {
		return strings.Join(w.Strings(`SELECT `+col+` FROM `+from+` JOIN pulls p ON p.id = x.pull_id JOIN repos r ON r.id = p.repo_id
			WHERE r.full_name_key = ? AND p.number = ? ORDER BY `+order, repo, number), ",")
	}
	// issueList is a list of one facet the pull request has as an issue.
	issueList := func(from, col, order string) string {
		return strings.Join(w.Strings(`SELECT `+col+` FROM `+from+` JOIN issues i ON i.id = x.issue_id JOIN repos r ON r.id = i.repo_id
			WHERE r.full_name_key = ? AND i.number = ? ORDER BY `+order, repo, number), ",")
	}
	flag := func(b bool) string { return strconv.Itoa(map[bool]int{true: 1, false: 0}[b]) }
	for _, f := range []struct{ what, got, want string }{
		{"state", value(`i.state`), string(want.State)},
		{"draft", value(`p.is_draft`), flag(want.Draft)},
		{"locked", value(`i.locked`), flag(want.Locked)},
		{"branches", value(`p.base_branch || '<-' || p.head_branch`), want.Base + "<-" + want.Head},
		{"author", value(`(SELECT login FROM actors WHERE id = i.author_id)`), want.Author},
		{"head", value(`COALESCE(p.head_sha, '')`), want.HeadSHA},
		{"head deleted", value(`p.head_deleted`), flag(want.HeadDeleted)},
		{"auto-merge", value(`COALESCE((SELECT a.login || ' ' || am.method FROM auto_merges am JOIN actors a ON a.id = am.enabler_id WHERE am.pull_id = p.id), '')`), want.AutoMerge},
		{"milestone", value(`COALESCE((SELECT m.number FROM milestones m WHERE m.id = i.milestone_id), 0)`), strconv.Itoa(want.Milestone)},
		{"labels", issueList(`issue_labels x JOIN labels l ON l.id = x.label_id`, `l.name_key`, `l.name_key`), strings.Join(want.Labels, ",")},
		{"assignees", issueList(`issue_assignees x JOIN actors a ON a.id = x.user_id`, `lower(a.login)`, `lower(a.login)`), strings.Join(want.Assignees, ",")},
		{"review requests", list(`pull_review_requests x JOIN actors a ON a.id = x.user_id`, `lower(a.login)`, `lower(a.login)`), strings.Join(want.Requested, ",")},
		{"team review requests", list(`pull_team_review_requests x JOIN teams t ON t.id = x.team_id`, `'@' || t.slug`, `t.slug`), strings.Join(want.RequestedTeams, ",")},
		{"code owners asked", list(ownersAsked, `x.name`, `x.team, x.name`), strings.Join(want.CodeOwners, ",")},
		{"commits", list(`pull_commits x`, `x.sha`, `x.pos`), strings.Join(want.Commits, ",")},
		{"files", list(`pull_files x`, `x.path`, `x.path`), strings.Join(want.Files, ",")},
		// The merge gate's reading of the reviews is the reviews system's.
		{"review decision", value(`COALESCE(p.review_decision, '') || ' ' || p.review_asked || ' ' || p.review_unknown`), fmt.Sprint(want.Decision.Value, " ", flag(want.Decision.Asked), " ", want.Decision.Unknown)},
	} {
		if f.got != f.want {
			w.T.Fatalf("step %d (%s): %s#%d %s: projection %q, domain %q", step, ev.Type(), repo, number, f.what, f.got, f.want)
		}
	}
	// The conversations, the lock and the signatures (cards 170, 174) likewise.
	if got, verdicts := value(`p.conversations_open || p.base_locked || p.signatures`), flag(want.ConversationsOpen)+flag(want.BaseLocked)+string(want.Signatures); want.State == prdomain.Open && got != verdicts {
		w.T.Fatalf("step %d (%s): %s#%d conversations open, base locked, signatures: projection %s, domain %s", step, ev.Type(), repo, number, got, verdicts)
	}
	// The merge gate's conflict check is the mergeable system's test merge,
	// while the pull request is open (a closed one keeps its last).
	if want.State == prdomain.Open {
		if want.TestMergeErr != nil {
			w.T.Fatalf("step %d (%s): %s#%d: %v", step, ev.Type(), repo, number, want.TestMergeErr)
		}
		if got := value(`COALESCE(p.conflicting, -1)`); got != flag(len(want.Conflicts) > 0) {
			w.T.Fatalf("step %d (%s): %s#%d conflicting: projection %s, domain %v", step, ev.Type(), repo, number, got, want.Conflicts)
		}
		// The merge gate's checks rule is the checks_gate system's
		// (card 145), and its strict rule reads the test merge's
		// base_in_head.
		if got := value(`COALESCE(p.checks_gate, '')`); got != want.ChecksGate {
			w.T.Fatalf("step %d (%s): %s#%d checks gate: projection %q, domain %q", step, ev.Type(), repo, number, got, want.ChecksGate)
		}
		if got := value(`COALESCE(p.base_in_head, -1)`); got != flag(want.BaseInHead) {
			w.T.Fatalf("step %d (%s): %s#%d base in head: projection %s, domain %v", step, ev.Type(), repo, number, got, want.BaseInHead)
		}
	}
}

// wherePull is one pull request, by its repository and number.
const wherePull = ` FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`

// ownersAsked are the requests made of code owners, as x.
const ownersAsked = `(SELECT q.pull_id, 0 AS team, lower(a.login) AS name FROM pull_review_requests q JOIN actors a ON a.id = q.user_id WHERE q.as_code_owner
	UNION ALL SELECT q.pull_id, 1, '@' || t.slug FROM pull_team_review_requests q JOIN teams t ON t.id = q.team_id WHERE q.as_code_owner) x`

// checkSuites compares the domain's check suites (card 141) with the
// projection's: their IDs, Apps, commits, triggering actors, runs and
// whether a rerequest is pending, for suites made by a push, a run or a create.
func (w *Twin) checkSuites(step int, ev eventlog.Event, repo string) {
	w.T.Helper()
	suites := w.PR.CheckSuites(repo)
	want := make([]string, 0, len(suites))
	for id, s := range suites {
		runs := make([]string, len(s.Runs))
		for i, r := range s.Runs {
			runs[i] = strconv.FormatInt(r, 10)
		}
		want = append(want, fmt.Sprintf("%d:%s:%s:%s:%t:%s", id, s.App, s.HeadSHA, s.TriggerActor, s.Rerequested, strings.Join(runs, ",")))
	}
	slices.Sort(want)
	got := w.Strings(`SELECT s.id || ':' || a.slug_key || ':' || s.head_sha || ':' || t.login_key || ':' || IIF(s.rerequested, 'true', 'false') || ':' ||
			COALESCE((SELECT group_concat(c.id, ',') FROM (SELECT id FROM check_runs WHERE suite_id = s.id ORDER BY id) c), '')
		FROM check_suites s JOIN apps a ON a.id = s.app_id JOIN actors t ON t.id = s.trigger_actor_id
		JOIN repos r ON r.id = s.repo_id WHERE r.full_name_key = ?`, repo)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		w.T.Fatalf("step %d (%s): %s check suites: projection %v, domain %v", step, ev.Type(), repo, got, want)
	}
}
