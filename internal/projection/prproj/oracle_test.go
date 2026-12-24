package prproj_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The oracles recompute derived state with code other than the systems', and
// compare after every event, so that "incremental equals rebuilt" can't hide
// two copies of the same mistake.

func str(r *sql.Rows) (string, error) {
	var s string
	return s, r.Scan(&s) //nolint:wrapcheck // a test
}

func (w *twin) strings(query string, args ...any) []string {
	w.t.Helper()
	out, err := projection.QueryAll(context.Background(), w.db(), str, query, args...)
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// TestDomainAgreesWithProjection compares the validation index with the
// tables after every event: the pull requests (state, branches, labels,
// people, commits, changed files, head), and every repository's branches and
// commits. The two hold git state separately, in the same git model, so this
// checks that what the domain believes and what is served can't drift.
func TestDomainAgreesWithProjection(t *testing.T) {
	t.Parallel()

	events, err := tellStory(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	checkDomainAgreement(t, events, []string{"acme/api", "acme/ops", "acme/auto"})
}

// TestLabAgreesWithProjection runs the same oracle over the lab world, whose
// merge-gate and review-extras chapters hold what the base world lacks: a
// review rule that gates merges, a moving base, a conflict and its
// resolution, and pending reviews.
func TestLabAgreesWithProjection(t *testing.T) {
	t.Parallel()

	w, err := lab.Tell()
	if err != nil {
		t.Fatal(err)
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	checkDomainAgreement(t, events, []string{lab.SandboxA, lab.SandboxB})
}

// TestStaleApprovals checks the two ways an approval goes stale under a rule
// that dismisses them, through the same oracle: a push to the pull request's
// head, and another pull request merged into its head (believed: a head move
// like a push, as mergeability treats it).
func TestStaleApprovals(t *testing.T) {
	t.Parallel()

	w := story.New(start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob", "carol"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Member("carol")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("carol", orgdomain.Write)
	api := w.Repo("acme/api").By("alice")
	api.RequireReviews("main", 1, true)
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Feature").File("f.txt", "f\n"))
	feature := api.OpenPR("bob", "Feature").Head("feature")
	feature.Number() // opened by bob
	feature.By("alice").Approve("")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("g.txt", "g\n")) // stale
	feature.By("alice").Approve("Again.")
	api.Branch("fix").From("feature").By("carol").Push(story.Commit("Fix").File("h.txt", "h\n"))
	fix := api.OpenPR("carol", "Fix").Head("fix").Base("feature")
	fix.Number()
	fix.By("alice").Merge(gitmodel.MergeCommit) // stale again
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	checkDomainAgreement(t, events, []string{"acme/api"})

	tw := newTwin(t)
	tw.replay(events, func(int, eventlog.Event) {})
	const where = ` FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = 'acme/api' AND p.number = 1`
	if got := tw.strings(`SELECT COALESCE(p.review_decision, '')` + where); got[0] != prproj.DecisionReviewRequired {
		t.Errorf("#1's reviewDecision = %q, want %s", got[0], prproj.DecisionReviewRequired)
	}
	if got := tw.strings(`SELECT count(*) FROM reviews x JOIN pulls p ON p.id = x.pull_id JOIN repos r ON r.id = p.repo_id
		WHERE r.full_name_key = 'acme/api' AND p.number = 1 AND x.dismissed = 1`); got[0] != "2" {
		t.Errorf("#1 has %s dismissed approvals, want 2", got[0])
	}
}

// TestForkHeadDeletedInTheFork: a branch of a fork is the head of pull
// requests upstream and in the fork itself. Deleting it through the fork's
// pull request freezes the open upstream one at its head and marks every one
// from the branch, upstream too, as having lost its head, in the domain as in
// the projection; a push that brings the branch back moves none of them.
func TestForkHeadDeletedInTheFork(t *testing.T) {
	t.Parallel()

	w := story.New(start(), story.WithStep(time.Second))
	w.User("alice")
	w.User("dave")
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.Wait(orgdomain.SetupTime)
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	fork := w.Repo("dave/api").By("dave")
	fork.Branch("b").From("main").Push(story.Commit("B").File("b.txt", "b\n"))
	closed := w.Repo("acme/api").OpenPR("dave", "B, first try").Head("b").HeadIn("dave/api")
	closed.Number() // acme/api#1
	closed.By("dave").Close()
	w.Repo("acme/api").OpenPR("dave", "B").Head("b").HeadIn("dave/api").Number() // acme/api#2
	inFork := fork.OpenPR("dave", "B in the fork").Head("b")
	inFork.Number() // dave/api#1
	inFork.By("dave").Close()
	inFork.By("dave").DeleteHeadBranch()
	fork.Branch("b").From("main").Push(story.Commit("B again").File("b.txt", "b again\n"))
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	checkDomainAgreement(t, events, []string{"acme/api", "dave/api"})

	tw := newTwin(t)
	tw.replay(events, nil)
	got := strings.Join(tw.strings(`SELECT r.full_name_key || '#' || p.number || ' ' || i.state || ' deleted=' || p.head_deleted || ' frozen=' || (p.frozen_head_sha IS NOT NULL)
		FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id ORDER BY r.full_name_key, p.number`), "; ")
	if want := "acme/api#1 closed deleted=1 frozen=1; acme/api#2 open deleted=1 frozen=1; dave/api#1 closed deleted=1 frozen=1"; got != want {
		t.Errorf("after the branch came back:\n got %s\nwant %s", got, want)
	}
	reopen := w.Repo("acme/api").PR(1).By("dave")
	reopen.Reopen()
	if err := w.Err(); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("reopening acme/api#1 after its head was deleted in the fork: %v, want ErrNotAllowed", err)
	}
}

func checkDomainAgreement(t *testing.T, events []eventlog.Event, repos []string) {
	t.Helper()
	w := newTwin(t)
	w.replay(events, func(i int, ev eventlog.Event) {
		for _, repo := range repos {
			w.checkRepo(i+1, ev, repo)
		}
	})
}

func (w *twin) checkRepo(step int, ev eventlog.Event, repo string) {
	w.t.Helper()
	g := w.pr.Git(repo)
	// Branches and the commits in the store.
	branches := g.Branches()
	wantBranches := make([]string, 0, len(branches))
	for _, b := range branches {
		tip, _ := g.Tip(b)
		wantBranches = append(wantBranches, b+"="+tip.SHA)
	}
	gotBranches := w.strings(`SELECT b.name || '=' || b.tip_sha FROM git_branches b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ? ORDER BY b.name`, repo)
	if !sameStrings(gotBranches, wantBranches) {
		w.t.Fatalf("step %d (%s): %s branches: projection %v, domain %v", step, ev.Type(), repo, gotBranches, wantBranches)
	}
	gotCommits := w.strings(`SELECT c.sha FROM git_commits c JOIN repos r ON r.id = c.repo_id WHERE r.full_name_key = ? ORDER BY c.sha`, repo)
	if want := g.Commits(); !sameStrings(gotCommits, want) {
		w.t.Fatalf("step %d (%s): %s commits: projection %v, domain %v", step, ev.Type(), repo, gotCommits, want)
	}
	bases := slices.Clone(branches)
	for _, n := range w.pr.PullNumbers(repo) {
		w.checkPull(step, ev, repo, n)
		if p, ok := w.pr.Pull(repo, n); ok {
			bases = append(bases, p.Base)
		}
	}
	w.checkRules(step, ev, repo, bases)
	w.checkSuites(step, ev, repo)
	// Both agree there are as many pull requests.
	if got := w.strings(`SELECT count(*) FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ?`, repo); got[0] != strconv.Itoa(len(w.pr.PullNumbers(repo))) {
		w.t.Fatalf("step %d (%s): %s has %s pull requests in the projection, %d in the domain", step, ev.Type(), repo, got[0], len(w.pr.PullNumbers(repo)))
	}
}

// checkRules compares a repository's protection rules, and which one each of
// the branches gets.
func (w *twin) checkRules(step int, ev eventlog.Event, repo string, branches []string) {
	w.t.Helper()
	rules := w.pr.Rules(repo)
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
	got := w.strings(`SELECT b.id || pattern || '/' || reviews || ' ' || approvals || ' ' || dismiss_stale || ' ' || checks || ' ' || strict || '/' ||
		COALESCE((SELECT group_concat(context, ',') FROM (SELECT context FROM required_checks WHERE rule_id = b.id ORDER BY position)), '')
		FROM branch_rules b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ? ORDER BY b.id`, repo)
	if !sameStrings(got, want) {
		w.t.Fatalf("step %d (%s): %s rules: projection %q, domain %q", step, ev.Type(), repo, got, want)
	}
	slices.Sort(branches)
	effective := []string{}
	for _, b := range slices.Compact(branches) {
		if r, ok := w.pr.EffectiveRule(repo, b); ok {
			effective = append(effective, fmt.Sprintf("%s=%d", b, r.ID))
		}
	}
	got = w.strings(`SELECT branch || '=' || rule_id FROM effective_rules e JOIN repos r ON r.id = e.repo_id WHERE r.full_name_key = ? ORDER BY branch`, repo)
	if !sameStrings(got, effective) {
		w.t.Fatalf("step %d (%s): %s effective rules: projection %v, domain %v", step, ev.Type(), repo, got, effective)
	}
}

func (w *twin) checkPull(step int, ev eventlog.Event, repo string, number int) { //nolint:funlen // a table of facets
	w.t.Helper()
	want, ok := w.pr.Pull(repo, number)
	if !ok {
		w.t.Fatalf("step %d: domain has no %s#%d", step, repo, number)
	}
	value := func(col string) string {
		got := w.strings(`SELECT `+col+wherePull, repo, number)
		if len(got) != 1 {
			w.t.Fatalf("step %d: %s#%d is not in the projection", step, repo, number)
		}
		return got[0]
	}
	// list is a list of one facet of the pull request, in the order given.
	list := func(from, col, order string) string {
		return strings.Join(w.strings(`SELECT `+col+` FROM `+from+` JOIN pulls p ON p.id = x.pull_id JOIN repos r ON r.id = p.repo_id
			WHERE r.full_name_key = ? AND p.number = ? ORDER BY `+order, repo, number), ",")
	}
	// issueList is a list of one facet the pull request has as an issue.
	issueList := func(from, col, order string) string {
		return strings.Join(w.strings(`SELECT `+col+` FROM `+from+` JOIN issues i ON i.id = x.issue_id JOIN repos r ON r.id = i.repo_id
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
			w.t.Fatalf("step %d (%s): %s#%d %s: projection %q, domain %q", step, ev.Type(), repo, number, f.what, f.got, f.want)
		}
	}
	// The conversations, the lock and the signatures (cards 170, 174) likewise.
	if got, verdicts := value(`p.conversations_open || p.base_locked || p.signatures`), flag(want.ConversationsOpen)+flag(want.BaseLocked)+string(want.Signatures); want.State == prdomain.Open && got != verdicts {
		w.t.Fatalf("step %d (%s): %s#%d conversations open, base locked, signatures: projection %s, domain %s", step, ev.Type(), repo, number, got, verdicts)
	}
	// The merge gate's conflict check is the mergeable system's test merge,
	// while the pull request is open (a closed one keeps its last).
	if want.State == prdomain.Open {
		if want.TestMergeErr != nil {
			w.t.Fatalf("step %d (%s): %s#%d: %v", step, ev.Type(), repo, number, want.TestMergeErr)
		}
		if got := value(`COALESCE(p.conflicting, -1)`); got != flag(len(want.Conflicts) > 0) {
			w.t.Fatalf("step %d (%s): %s#%d conflicting: projection %s, domain %v", step, ev.Type(), repo, number, got, want.Conflicts)
		}
		// The merge gate's checks rule is the checks_gate system's
		// (card 145), and its strict rule reads the test merge's
		// base_in_head.
		if got := value(`COALESCE(p.checks_gate, '')`); got != want.ChecksGate {
			w.t.Fatalf("step %d (%s): %s#%d checks gate: projection %q, domain %q", step, ev.Type(), repo, number, got, want.ChecksGate)
		}
		if got := value(`COALESCE(p.base_in_head, -1)`); got != flag(want.BaseInHead) {
			w.t.Fatalf("step %d (%s): %s#%d base in head: projection %s, domain %v", step, ev.Type(), repo, number, got, want.BaseInHead)
		}
	}
}

// wherePull is one pull request, by its repository and number.
const wherePull = ` FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`

// ownersAsked are the requests made of code owners, as x.
const ownersAsked = `(SELECT q.pull_id, 0 AS team, lower(a.login) AS name FROM pull_review_requests q JOIN actors a ON a.id = q.user_id WHERE q.as_code_owner
	UNION ALL SELECT q.pull_id, 1, '@' || t.slug FROM pull_team_review_requests q JOIN teams t ON t.id = q.team_id WHERE q.as_code_owner) x`

// sameStrings compares two lists, treating nil as empty.
func sameStrings(a, b []string) bool { return slices.Equal(nonNil(a), nonNil(b)) }

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// TestCountsAreWhatTheRowsSay recomputes every count a pull request carries
// from the rows, in Go, after every event.
func TestCountsAreWhatTheRowsSay(t *testing.T) {
	t.Parallel()

	events, err := tellStory(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	checkCounts(t, events)
}

func checkCounts(t *testing.T, events []eventlog.Event) {
	t.Helper()
	w := newTwin(t)
	w.replay(events, func(i int, ev eventlog.Event) {
		ctx := context.Background()
		pulls, err := projection.QueryAll(ctx, w.db(), str, `SELECT p.id || '|' || i.comment_count || '|' || p.review_comment_count || '|' || p.review_count || '|' ||
			p.commit_count || '|' || p.changed_files || '|' || p.additions || '|' || p.deletions FROM pulls p JOIN issues i ON i.pull_id = p.id ORDER BY p.id`)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range pulls {
			f := strings.Split(row, "|")
			count := func(q string) string { return w.strings(q, f[0])[0] }
			want := []string{
				f[0],
				count(`SELECT count(*) FROM issue_comments WHERE issue_id = (SELECT id FROM issues WHERE pull_id = ?)`),
				// A pending review and its comments count for nobody.
				count(`SELECT count(*) FROM review_comments c JOIN reviews r ON r.id = c.review_id WHERE c.pull_id = ? AND r.state <> 'pending'`),
				count(`SELECT count(*) FROM reviews WHERE pull_id = ? AND submitted_at IS NOT NULL`),
				count(`SELECT count(*) FROM pull_commits WHERE pull_id = ?`),
				count(`SELECT count(*) FROM pull_files WHERE pull_id = ?`),
				count(`SELECT COALESCE(sum(additions), 0) FROM pull_files WHERE pull_id = ?`),
				count(`SELECT COALESCE(sum(deletions), 0) FROM pull_files WHERE pull_id = ?`),
			}
			if got := strings.Join(want, "|"); got != row {
				t.Fatalf("event %d (%s): pull %s counts %s, recomputed %s", i+1, ev.Type(), f[0], row, got)
			}
		}
		// open_issues, the repository column the counts system writes, is the
		// number of open issues, plain issues and pull requests together.
		bad := w.strings(`SELECT r.full_name_key FROM repos r WHERE r.open_issues != (SELECT count(*) FROM issues i WHERE i.repo_id = r.id AND i.state = 'open')`)
		if len(bad) != 0 {
			t.Fatalf("event %d (%s): open_issues is wrong for %v", i+1, ev.Type(), bad)
		}
	})
}

// TestUpdatedAtFollowsTheDoc replays the log with a second implementation of
// the bump table, written from docs/domain-pull-requests.md "updatedAt" and
// not from bump.go, and compares every pull request's updated_at after every
// event, with the clock still (ties) and stepping.
func TestUpdatedAtFollowsTheDoc(t *testing.T) {
	t.Parallel()

	for _, step := range []time.Duration{0, time.Second} {
		events, err := tellStory(step).Events()
		if err != nil {
			t.Fatal(err)
		}
		checkUpdatedAt(t, events)
	}
}

func checkUpdatedAt(t *testing.T, events []eventlog.Event) {
	t.Helper()
	o := &bumpOracle{updated: map[string]string{}, opened: map[string]int{}, head: map[string]string{}, fork: map[string]string{}, base: map[string]string{}, open: map[string]bool{}, merged: map[string]bool{}, labels: map[string]map[string]bool{}, milestone: map[string]int{}, assignees: map[string]int{}}
	w := newTwin(t)
	w.replay(events, func(i int, ev eventlog.Event) {
		o.apply(ev)
		got := w.strings(`SELECT r.full_name_key || '#' || i.number || '=' || i.updated_at FROM issues i JOIN repos r ON r.id = i.repo_id ORDER BY 1`)
		want := make([]string, 0, len(o.updated))
		for k, v := range o.updated {
			want = append(want, k+"="+v)
		}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("event %d (%s): updated_at\n got %v\nwant %v", i+1, ev.Type(), got, want)
		}
	})
}

type bumpOracle struct {
	updated map[string]string // "repo#n" to the time
	opened  map[string]int    // pull requests opened per repo
	head    map[string]string // "repo#n" to its head branch
	fork    map[string]string // "repo#n" to the fork its head is in
	base    map[string]string // "repo#n" to its base branch
	open    map[string]bool
	merged  map[string]bool
	labels  map[string]map[string]bool // "repo#n" to the folded names of its labels
	// milestone is the number of the milestone each issue is in.
	milestone map[string]int
	// assignees is how many assignees each issue has (card 096).
	assignees map[string]int
}

// pushed bumps the open pull requests whose head is the branch.
func (o *bumpOracle) pushed(repo, branch, at string) {
	for k, head := range o.head {
		in, ofRepo := o.fork[k], strings.HasPrefix(k, strings.ToLower(repo)+"#")
		if head == branch && o.open[k] && (in == "" && ofRepo || strings.EqualFold(in, repo)) {
			o.updated[k] = at
		}
	}
}

// number takes the repository's next number, the counter plain issues and
// pull requests share, and is its key.
func (o *bumpOracle) number(repo string) string {
	repo = strings.ToLower(repo)
	o.opened[repo]++
	return fmt.Sprintf("%s#%d", repo, o.opened[repo])
}

// applyMoves applies an issue's deletion or transfer (card 092), and says
// whether it was one.
func (o *bumpOracle) applyMoves(ev eventlog.Event, at string, pullOf func() string) bool {
	switch p := ev.Payload.(type) {
	case prdomain.IssueDeleted:
		delete(o.updated, pullOf())
		delete(o.labels, pullOf())
		delete(o.milestone, pullOf())
		delete(o.assignees, pullOf())
	case prdomain.IssueTransferred:
		// It takes the target's next number, and is bumped there
		// (believed); its labels go with it (the target has them).
		from, k := pullOf(), o.number(p.To)
		o.updated[k], o.labels[k], o.assignees[k] = at, o.labels[from], o.assignees[from]
		delete(o.updated, from)
		delete(o.labels, from)
		delete(o.milestone, from)
		delete(o.assignees, from)
	default:
		return false
	}
	return true
}

// headDeleted bumps pull request k, whose head was deleted, and, when it is
// merged, retargets and bumps the open pull requests based on its head.
func (o *bumpOracle) headDeleted(repo, k, at string) {
	o.updated[k] = at
	if !o.merged[k] {
		return
	}
	for other, base := range o.base {
		if strings.HasPrefix(other, strings.ToLower(repo)+"#") && base == o.head[k] && o.open[other] {
			o.base[other], o.updated[other] = o.base[k], at
		}
	}
}

// renamed retargets and bumps the open pull requests based on the branch,
// and moves the open ones from it without a bump (card 135, believed).
func (o *bumpOracle) renamed(p prdomain.BranchRenamed, at string) {
	for k := range o.open {
		if !strings.HasPrefix(k, strings.ToLower(p.Repo)+"#") || !o.open[k] {
			continue
		}
		if o.base[k] == p.Branch {
			o.base[k], o.updated[k] = p.NewName, at
		}
		if o.head[k] == p.Branch {
			o.head[k] = p.NewName
		}
	}
}

// repoDeleted forgets a deleted repository's issues and pull requests.
func (o *bumpOracle) repoDeleted(repo string) {
	for k := range o.updated {
		if strings.HasPrefix(k, strings.ToLower(repo)+"#") {
			delete(o.updated, k)
		}
	}
}

func (o *bumpOracle) apply(ev eventlog.Event) { //nolint:funlen // one case for each kind of event
	at := projection.FormatTime(ev.At)
	key := func(repo string, n int) string { return fmt.Sprintf("%s#%d", strings.ToLower(repo), n) }
	pullOf := func() string {
		repo, n := ev.Payload.(prdomain.IssueEvent).Issue() //nolint:forcetypeassert // only called for cases that are pull events
		return key(repo, n)
	}
	if o.applyLabels(ev, at, pullOf) || o.applyMoves(ev, at, pullOf) || o.applyMilestones(ev, at, pullOf) || o.applyAssignees(ev, at, pullOf) {
		return
	}
	switch p := ev.Payload.(type) {
	case prdomain.PROpened:
		k := o.number(p.Repo)
		o.updated[k], o.head[k], o.base[k], o.open[k] = at, p.Head, p.Base, true
		if !strings.EqualFold(p.HeadRepo, p.Repo) {
			o.fork[k] = p.HeadRepo
		}
	case prdomain.IssueOpened:
		o.issueOpened(p, at)
	case prdomain.PREdited:
		k := pullOf()
		if p.Base != nil {
			o.base[k] = *p.Base
		}
		o.updated[k] = at
	case prdomain.CommitsPushed:
		o.pushed(p.Repo, p.Branch, at)
	case prdomain.PRClosed:
		k := pullOf()
		o.updated[k], o.open[k] = at, false
	case prdomain.PRMerged:
		// A merge is a push to the base (believed), so it bumps what a push
		// to the base would.
		k := pullOf()
		o.updated[k], o.open[k], o.merged[k] = at, false, true
		o.pushed(p.Repo, o.base[k], at)
	case prdomain.MergeGroupMerged: // as each merged by hand, with one push
		for _, n := range p.Numbers {
			k := key(p.Repo, n)
			o.updated[k], o.open[k], o.merged[k] = at, false, true
		}
		o.pushed(p.Repo, p.Branch, at)
	case prdomain.HeadRefDeleted:
		// A merged pull request's head deleted retargets the open pull
		// requests based on it onto its base, bumping them (believed).
		o.headDeleted(p.Repo, pullOf(), at)
	case prdomain.PRReopened:
		k := pullOf()
		o.updated[k], o.open[k] = at, true
	case prdomain.BranchRenamed:
		o.renamed(p, at)
	case orgdomain.RepoDeleted:
		o.repoDeleted(p.Repo)
	case prdomain.PRReadyForReview, prdomain.PRConvertedToDraft, prdomain.AutoMergeEnabled, prdomain.AutoMergeDisabled,
		prdomain.IssueEdited, prdomain.IssueClosed, prdomain.IssueReopened, prdomain.IssueReasonChanged, prdomain.IssueTypeChanged,
		prdomain.PRReviewRequested, prdomain.PRReviewRequestRemoved,
		prdomain.IssueLocked, prdomain.IssueUnlocked,
		prdomain.IssueCommentPosted, prdomain.IssueCommentEdited, prdomain.IssueCommentDeleted,
		prdomain.ReviewSubmitted, prdomain.ReviewDismissed, prdomain.ReviewEdited, prdomain.ReviewCommentDeleted:
		o.updated[pullOf()] = at
	}
	// Captured not to bump: reactions, thread resolution, review comment
	// edits, label renames and review rules. Nor do defining a label or
	// milestone, or mergeability (believed).
}

// applyAssignees is apply for an assignment, true if the event was one: it
// bumps only when it leaves the issue with one assignee, or a removal with
// none (card 096).
func (o *bumpOracle) applyAssignees(ev eventlog.Event, at string, pullOf func() string) bool {
	switch ev.Payload.(type) {
	case prdomain.IssueAssigned:
		k := pullOf()
		o.assignees[k]++
		if o.assignees[k] == 1 {
			o.updated[k] = at
		}
	case prdomain.IssueUnassigned:
		k := pullOf()
		o.assignees[k]--
		if o.assignees[k] == 0 {
			o.updated[k] = at
		}
	default:
		return false
	}
	return true
}

// issueOpened is an issue's opening: the labels and milestone given are its from
// the start.
func (o *bumpOracle) issueOpened(p prdomain.IssueOpened, at string) {
	k := o.number(p.Repo)
	o.updated[k], o.labels[k], o.assignees[k] = at, map[string]bool{}, len(p.Assignees)
	for _, l := range p.Labels {
		o.labels[k][strings.ToLower(l)] = true
	}
	if p.Milestone != 0 {
		o.milestone[k] = p.Milestone
	}
}

// applyMilestones is apply for a milestone deleted and an issue put in one or
// taken out, true if the event was one.
func (o *bumpOracle) applyMilestones(ev eventlog.Event, at string, pullOf func() string) bool {
	switch p := ev.Payload.(type) {
	case prdomain.MilestoneDeleted:
		// Every issue in it is bumped, as one demilestoned is (believed).
		for k, n := range o.milestone {
			if strings.HasPrefix(k, strings.ToLower(p.Repo)+"#") && n == p.Number {
				o.updated[k] = at
				delete(o.milestone, k)
			}
		}
	case prdomain.IssueMilestoned:
		k := pullOf()
		o.milestone[k], o.updated[k] = p.Milestone, at
	case prdomain.IssueDemilestoned:
		k := pullOf()
		delete(o.milestone, k)
		o.updated[k] = at
	default:
		return false
	}
	return true
}

// applyLabels is apply for labels on pull requests, true if the event was
// one: labelling bumps, and so does deleting a label the pull request has.
func (o *bumpOracle) applyLabels(ev eventlog.Event, at string, pullOf func() string) bool {
	switch p := ev.Payload.(type) {
	case prdomain.IssueLabeled:
		k := pullOf()
		if o.labels[k] == nil {
			o.labels[k] = map[string]bool{}
		}
		o.labels[k][strings.ToLower(p.Label)] = true
		o.updated[k] = at
	case prdomain.IssueUnlabeled:
		k := pullOf()
		delete(o.labels[k], strings.ToLower(p.Label))
		o.updated[k] = at
	case prdomain.LabelChanged:
		o.renameLabel(p)
	case prdomain.LabelDeleted:
		// Deleting a label bumps the pull requests that carried it (on the
		// delayed path, which this world leaves off).
		for k, names := range o.labels {
			if strings.HasPrefix(k, strings.ToLower(p.Repo)+"#") && names[strings.ToLower(p.Label)] {
				delete(names, strings.ToLower(p.Label))
				o.updated[k] = at
			}
		}
	default:
		return false
	}
	return true
}

// renameLabel follows a renamed label onto the pull requests that carry it.
func (o *bumpOracle) renameLabel(p prdomain.LabelChanged) {
	if p.Name == nil {
		return
	}
	for k, names := range o.labels {
		if strings.HasPrefix(k, strings.ToLower(p.Repo)+"#") && names[strings.ToLower(p.Label)] {
			delete(names, strings.ToLower(p.Label))
			names[strings.ToLower(*p.Name)] = true
		}
	}
}

// TestChildUpdatedAtFollowsTheDoc is TestUpdatedAtFollowsTheDoc for the
// children with an updatedAt of their own (docs/domain-pull-requests.md
// "updatedAt", the paragraph on children): a label's and a milestone's is
// their last change, a comment's its last edit (never a reaction), a review's
// its submission or its dismissal. Written from the doc, not bump.go.
func TestChildUpdatedAtFollowsTheDoc(t *testing.T) {
	t.Parallel()

	for _, step := range []time.Duration{0, time.Second} {
		events, err := tellStory(step).Events()
		if err != nil {
			t.Fatal(err)
		}
		o := &childOracle{updated: map[string]string{}, repo: map[string]string{}, labels: map[string]int64{}, milestones: map[string]int64{}, opened: map[string]int{}, emptiable: map[int64]int{}, pending: map[int64][]int64{}, numbered: map[string]int{}, inMilestone: map[string]string{}}
		w := newTwin(t)
		w.replay(events, func(i int, ev eventlog.Event) {
			o.apply(ev)
			got := w.strings(`SELECT 'label ' || id || '=' || updated_at FROM labels
				UNION ALL SELECT 'milestone ' || id || '=' || updated_at FROM milestones
				UNION ALL SELECT 'issue comment ' || id || '=' || updated_at FROM issue_comments
				UNION ALL SELECT 'review comment ' || id || '=' || updated_at FROM review_comments
				UNION ALL SELECT 'review ' || id || '=' || updated_at FROM reviews ORDER BY 1`)
			want := make([]string, 0, len(o.updated))
			for k, v := range o.updated {
				want = append(want, k+"="+v)
			}
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("step %v, event %d (%s): children's updated_at\n got %v\nwant %v", step, i+1, ev.Type(), got, want)
			}
		})
	}
}

type childOracle struct {
	updated    map[string]string // "kind id" to the time
	repo       map[string]string // "kind id" to its repository (folded), for a deletion
	labels     map[string]int64  // "repo name" (folded) to the label's ID
	milestones map[string]int64  // "repo number" to the milestone's ID
	opened     map[string]int    // milestones created per repo
	// emptiable is, per comment-only review with no body, how many comments
	// it has left: at none GitHub deletes it (observed 2026-11-29).
	emptiable map[int64]int
	// pending is, per pending review, its comments' IDs.
	pending map[int64][]int64
	// numbered is, per repo, the issue and pull request numbers taken, and
	// inMilestone the milestone ("repo number") each issue ("repo number") is
	// in, for the milestones an event moves the updated_at of.
	numbered    map[string]int
	inMilestone map[string]string
}

// issues takes the repository's next issue number.
func (o *childOracle) issues(repo string) int {
	o.numbered[strings.ToLower(repo)]++
	return o.numbered[strings.ToLower(repo)]
}

// enter puts the issue in the milestone, which takes the time.
func (o *childOracle) enter(issue, milestone, at string, id func(string, int64) string) {
	o.inMilestone[issue] = milestone
	o.updated[id("milestone", o.milestones[milestone])] = at
}

// leave takes the issue out of its milestone, if it is in one, which takes the
// time.
func (o *childOracle) leave(issue, at string, id func(string, int64) string) {
	if m, ok := o.inMilestone[issue]; ok {
		o.updated[id("milestone", o.milestones[m])] = at
		delete(o.inMilestone, issue)
	}
}

func (o *childOracle) apply(ev eventlog.Event) {
	at := projection.FormatTime(ev.At)
	id := func(kind string, n int64) string { return kind + " " + strconv.FormatInt(n, 10) }
	if o.applyLabelsAndMilestones(ev, at, id) || o.applyMilestoneMoves(ev, at, id) {
		return
	}
	set := func(repo, k string) {
		o.updated[k], o.repo[k] = at, strings.ToLower(repo)
	}
	if d, ok := ev.Payload.(orgdomain.RepoDeleted); ok {
		o.repoDeleted(d.Repo)
		return
	}
	if o.applyReviews(ev, set, id) {
		return
	}
	switch p := ev.Payload.(type) {
	case prdomain.IssueCommentPosted:
		set(p.Repo, id("issue comment", ev.Seq))
	case prdomain.IssueCommentEdited:
		o.updated[id("issue comment", p.Comment)] = at
	case prdomain.IssueCommentDeleted:
		delete(o.updated, id("issue comment", p.Comment))
	case prdomain.ReviewDismissed:
		o.updated[id("review", p.Review)] = at
	case prdomain.ReviewEdited:
		o.updated[id("review", p.Review)] = at
	case prdomain.ReviewCommentEdited:
		o.updated[id("review comment", p.Comment)] = at
	case prdomain.ReviewCommentDeleted:
		o.reviewCommentDeleted(p.Comment, id)
	}
	// Reactions, thread resolution and everything done to the pull request
	// itself leave the children alone.
}

// applyReviews is apply for a review's start, submission and deletion, true
// if the event was one.
func (o *childOracle) applyReviews(ev eventlog.Event, set func(repo, k string), id func(string, int64) string) bool {
	switch p := ev.Payload.(type) {
	case prdomain.ReviewStarted:
		set(p.Repo, id("review", ev.Seq))
		o.pending[ev.Seq] = nil
		for i := range p.Comments {
			c := ev.Seq*1000 + int64(i) + 1
			set(p.Repo, id("review comment", c))
			o.pending[ev.Seq] = append(o.pending[ev.Seq], c)
		}
	case prdomain.ReviewCommentDrafted:
		// A comment added to a pending review is made now; the review is
		// left alone (card 122b, believed).
		c := ev.Seq*1000 + 1
		set(p.Repo, id("review comment", c))
		o.pending[p.Review] = append(o.pending[p.Review], c)
	case prdomain.ReviewSubmitted:
		// Submitting a pending review moves it and its comments to the
		// submission (captured 2026-12-02).
		review := ev.Seq
		comments := make([]int64, len(p.Comments))
		for i := range p.Comments {
			comments[i] = ev.Seq*1000 + int64(i) + 1
		}
		if p.Review != 0 {
			review, comments = p.Review, o.pending[p.Review]
			delete(o.pending, p.Review)
		}
		set(p.Repo, id("review", review))
		for _, c := range comments {
			set(p.Repo, id("review comment", c))
		}
		if p.Review == 0 && p.State == prdomain.Commented && p.Body == "" {
			o.emptiable[ev.Seq] = len(p.Comments)
		}
	case prdomain.ReviewDeleted:
		delete(o.updated, id("review", p.Review))
		for _, c := range o.pending[p.Review] {
			delete(o.updated, id("review comment", c))
		}
		delete(o.pending, p.Review)
	default:
		return false
	}
	return true
}

// repoDeleted removes every child of a deleted repository.
func (o *childOracle) repoDeleted(repo string) {
	for k, r := range o.repo {
		if r == strings.ToLower(repo) {
			delete(o.updated, k)
			delete(o.repo, k)
		}
	}
}

// applyLabelsAndMilestones is apply for labels and milestones, true if the
// event was one.
func (o *childOracle) applyLabelsAndMilestones(ev eventlog.Event, at string, id func(string, int64) string) bool {
	repoKey := func(repo, s string) string { return strings.ToLower(repo) + " " + strings.ToLower(s) }
	switch p := ev.Payload.(type) {
	case orgdomain.RepoCreated:
		// GitHub's ten default labels, made a second after the repository is
		// set up, five a second, with IDs from the creation in their order.
		repo := p.Owner + "/" + p.Name
		for i, l := range prdomain.DefaultLabels() {
			lid := ev.Seq*1000 + int64(i) + 1
			o.labels[repoKey(repo, l.Name)] = lid
			k := id("label", lid)
			o.updated[k] = projection.FormatTime(ev.At.Add(orgdomain.SetupTime + time.Second + time.Duration(i/5)*time.Second))
			o.repo[k] = strings.ToLower(repo)
		}
		return true
	case prdomain.LabelCreated:
		lid := ev.Seq*1000 + 1
		o.labels[repoKey(p.Repo, p.Name)] = lid
		o.updated[id("label", lid)], o.repo[id("label", lid)] = at, strings.ToLower(p.Repo)
	case prdomain.LabelDeleted:
		lid := o.labels[repoKey(p.Repo, p.Label)]
		delete(o.labels, repoKey(p.Repo, p.Label))
		delete(o.updated, id("label", lid))
	case prdomain.LabelChanged:
		lid := o.labels[repoKey(p.Repo, p.Label)]
		if p.Name != nil {
			delete(o.labels, repoKey(p.Repo, p.Label))
			o.labels[repoKey(p.Repo, *p.Name)] = lid
		}
		o.updated[id("label", lid)] = at
	case prdomain.MilestoneCreated:
		o.opened[strings.ToLower(p.Repo)]++
		o.milestones[repoKey(p.Repo, strconv.Itoa(o.opened[strings.ToLower(p.Repo)]))] = ev.Seq
		o.updated[id("milestone", ev.Seq)], o.repo[id("milestone", ev.Seq)] = at, strings.ToLower(p.Repo)
	case prdomain.MilestoneChanged:
		o.updated[id("milestone", o.milestones[repoKey(p.Repo, strconv.Itoa(p.Number))])] = at
	default:
		return false
	}
	return true
}

// applyMilestoneMoves is apply for a milestone deleted, an issue opened,
// transferred or deleted, and an issue put in a milestone or taken out (card
// 095), true if the event was one.
func (o *childOracle) applyMilestoneMoves(ev eventlog.Event, at string, id func(string, int64) string) bool {
	repoKey := func(repo, s string) string { return strings.ToLower(repo) + " " + strings.ToLower(s) }
	switch p := ev.Payload.(type) {
	case prdomain.MilestoneDeleted:
		// The issues in it leave it, and its number is not used again.
		mk := repoKey(p.Repo, strconv.Itoa(p.Number))
		delete(o.updated, id("milestone", o.milestones[mk]))
		delete(o.milestones, mk)
		for k, m := range o.inMilestone {
			if m == mk {
				delete(o.inMilestone, k)
			}
		}
	case prdomain.IssueOpened:
		// The milestone an issue is opened in takes the opening (captured:
		// issues-rest 012).
		k := repoKey(p.Repo, strconv.Itoa(o.issues(p.Repo)))
		if p.Milestone != 0 {
			o.enter(k, repoKey(p.Repo, strconv.Itoa(p.Milestone)), at, id)
		}
	case prdomain.PROpened:
		o.issues(p.Repo)
	case prdomain.IssueTransferred:
		// It leaves its milestone without a bump (not modelled), and takes
		// the target's next number.
		delete(o.inMilestone, repoKey(p.Repo, strconv.Itoa(p.Number)))
		o.issues(p.To)
	case prdomain.IssueDeleted:
		delete(o.inMilestone, repoKey(p.Repo, strconv.Itoa(p.Number)))
	case prdomain.IssueMilestoned:
		// Both the milestone an issue leaves and the one it enters take the
		// event's time (captured: issues-rest 042 and 044).
		o.leave(repoKey(p.Repo, strconv.Itoa(p.Number)), at, id)
		o.enter(repoKey(p.Repo, strconv.Itoa(p.Number)), repoKey(p.Repo, strconv.Itoa(p.Milestone)), at, id)
	case prdomain.IssueDemilestoned:
		o.leave(repoKey(p.Repo, strconv.Itoa(p.Number)), at, id)
	default:
		return false
	}
	return true
}

// reviewCommentDeleted removes a review comment, and its review if that was
// the last comment of a comment-only review with no body.
func (o *childOracle) reviewCommentDeleted(comment int64, id func(string, int64) string) {
	delete(o.updated, id("review comment", comment))
	review := comment / 1000
	if left, ok := o.emptiable[review]; ok {
		o.emptiable[review] = left - 1
		if left == 1 {
			delete(o.updated, id("review", review))
		}
	}
}

// TestGeneratedFromTemplate: a repository made from a template has one new
// root commit per branch it takes, with the tip's files and modes, and the
// domain and the projection agree on it (orgdomain.RepoGenerated).
func TestGeneratedFromTemplate(t *testing.T) {
	t.Parallel()

	w := story.New(start(), story.WithStep(time.Second))
	w.User("alice")
	w.User("dave")
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.Wait(orgdomain.SetupTime)
	w.Repo("acme/api").By("alice").Branch("b").From("main").Push(story.Commit("B").Executable("run.sh", "#!/bin/sh\n"))
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", IsTemplate: new(true)})
	w.Do("dave", orgdomain.RepoGenerated{Template: "acme/api", Owner: "dave", Name: "kit", Visibility: orgdomain.Public})
	w.Do("dave", orgdomain.RepoGenerated{Template: "acme/api", Owner: "dave", Name: "all", Visibility: orgdomain.Private, IncludeAllBranches: true})
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	checkDomainAgreement(t, events, []string{"acme/api", "dave/kit", "dave/all"})

	tw := newTwin(t)
	tw.replay(events, nil)
	got := strings.Join(tw.strings(`SELECT r.full_name_key || ' ' || b.name || ' ' || c.message || ' parents=' ||
			(SELECT count(*) FROM git_parents p WHERE p.repo_id = c.repo_id AND p.sha = c.sha) || ' ' || c.author_name || '/' || c.committer_name ||
			' files=' || (SELECT group_concat(f.path || ':' || f.mode, ',') FROM git_files f WHERE f.repo_id = c.repo_id AND f.sha = c.sha)
		FROM git_branches b JOIN repos r ON r.id = b.repo_id JOIN git_commits c ON c.repo_id = b.repo_id AND c.sha = b.tip_sha
		WHERE r.full_name_key LIKE 'dave/%' ORDER BY r.full_name_key, b.name`), "; ")
	want := "dave/all b Initial commit parents=0 dave/GitHub files=README.md:100644,run.sh:100755; " +
		"dave/all main Initial commit parents=0 dave/GitHub files=README.md:100644; " +
		"dave/kit main Initial commit parents=0 dave/GitHub files=README.md:100644"
	if got != want {
		t.Errorf("generated branches:\n got %s\nwant %s", got, want)
	}
}

// checkSuites compares the domain's check suites (card 141) with the
// projection's: their IDs, Apps, commits, triggering actors, runs and
// whether a rerequest is pending, for suites made by a push, a run or a create.
func (w *twin) checkSuites(step int, ev eventlog.Event, repo string) {
	w.t.Helper()
	suites := w.pr.CheckSuites(repo)
	want := make([]string, 0, len(suites))
	for id, s := range suites {
		runs := make([]string, len(s.Runs))
		for i, r := range s.Runs {
			runs[i] = strconv.FormatInt(r, 10)
		}
		want = append(want, fmt.Sprintf("%d:%s:%s:%s:%t:%s", id, s.App, s.HeadSHA, s.TriggerActor, s.Rerequested, strings.Join(runs, ",")))
	}
	slices.Sort(want)
	got := w.strings(`SELECT s.id || ':' || a.slug_key || ':' || s.head_sha || ':' || t.login_key || ':' || IIF(s.rerequested, 'true', 'false') || ':' ||
			COALESCE((SELECT group_concat(c.id, ',') FROM (SELECT id FROM check_runs WHERE suite_id = s.id ORDER BY id) c), '')
		FROM check_suites s JOIN apps a ON a.id = s.app_id JOIN actors t ON t.id = s.trigger_actor_id
		JOIN repos r ON r.id = s.repo_id WHERE r.full_name_key = ?`, repo)
	slices.Sort(got)
	if !sameStrings(got, want) {
		w.t.Fatalf("step %d (%s): %s check suites: projection %v, domain %v", step, ev.Type(), repo, got, want)
	}
}
