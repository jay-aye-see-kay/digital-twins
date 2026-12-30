package prproj

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The triggers of a write (docs/actions.md#what-a-workflow-file-starts): which refs it pushed, what
// it did to which pull requests, which merge groups it built. The rest are in
// run_triggers_other.go.

// Why the twin can't say what GitHub starts, or can't make it.
const (
	unknownRename    = "event-unclear: what renaming a branch starts isn't documented (W54, W23)"
	unknownNewRepo   = "event-unclear: whether the branches of a new repository beside its default one are pushed isn't documented (W55)"
	unknownRetarget  = "event-unclear: whether the automatic change of a deleted base branch is an `edited` isn't documented (W7)"
	unknownAutoMerge = "event-unclear: whether GitHub's own disabling of auto-merge is an `auto_merge_disabled` isn't documented (W72, Q83)"
	unknownFacet     = "event-unclear: whether deleting a label or a milestone is an activity of each pull request that has it isn't documented (W25)"
	unknownMilestone = "event-unclear: whether going from one milestone to another is a `demilestoned` too isn't documented (W100)"
	unknownReopened  = "event-unclear: whether a pull request reopened with another head is a `synchronize` too isn't documented (W22)"
	unknownApproval  = "approval-needed: GitHub makes the run and it waits for somebody with write to approve it, which isn't modelled: "
)

// happened is a write that is done, whose triggers are asked for.
type happened struct {
	db  projection.DB
	ev  eventlog.Event
	was wasBefore
	// over are the workflow runs, by their suites, that are over with it.
	over []int64
}

// whatHappened takes what the rows say of the write alone, until the next.
func whatHappened(tx projection.Tx, ev eventlog.Event) (happened, error) {
	h := happened{db: tx.DB, ev: ev, was: takeBefore(tx)}
	var err error
	h.over, err = queryAll(tx.Context(), tx, scanOne[int64], `DELETE FROM running WHERE over RETURNING suite_id`)
	slices.Sort(h.over)
	return h, err
}

// byAJob says that what the write did, a job did with its own token, which acts as
// GitHub Actions' bot: "events triggered by the GITHUB_TOKEN will not create a new workflow
// run", but for a pull request that it opens, reopens or pushes to, and the two dispatches.
func (h happened) byAJob() bool { return orgdomain.IsActions(h.ev.Actor) }

// triggers are all of the write's, in the order in which their runs are started.
func (h happened) triggers() ([]trigger, error) {
	var out []trigger
	pulls := h.pullActivities()
	for _, of := range []func() ([]trigger, error){
		h.pushes, func() ([]trigger, error) { return h.pullTriggers(pulls) }, h.groups, h.dispatches, h.schedules, h.runs,
	} {
		some, err := of()
		if err != nil {
			return nil, err
		}
		out = append(out, some...)
	}
	if h.byAJob() {
		return out, nil
	}
	for _, of := range []func() ([]trigger, error){h.others, h.reviews, h.releases, h.refs, func() ([]trigger, error) { return h.targets(pulls) }} {
		some, err := of()
		if err != nil {
			return nil, err
		}
		out = append(out, some...)
	}
	return out, nil
}

// repoAt is a repository by its ID, whoever asks.
func repoAt(db projection.DB, id int64) (a orgproj.RepoAccess, err error) {
	var name string
	db.Get(`SELECT o.login || '/' || r.name FROM repos r JOIN actors o ON o.id = r.owner_id WHERE r.id = ?`, []any{id}, &name)
	if a, err = orgproj.InRepo(db, eventlog.Event{Actor: orgdomain.HarnessActor}, name); err != nil {
		return a, fmt.Errorf("what starts in repository %d: %w", id, err)
	}
	return a, nil
}

// refMove is a ref that the write made, moved or deleted.
type refMove struct {
	repo          int64
	name          string
	before, after string // "" for none
	tag           bool   // an annotated tag's object
}

// short is a branch's or a tag's short name, and which it is, "" for another ref.
func (m refMove) short() (name, kind string) {
	if branch, ok := strings.CutPrefix(m.name, gitmodel.HeadsPrefix); ok {
		return branch, refBranch
	}
	if tag, ok := strings.CutPrefix(m.name, gitmodel.TagsPrefix); ok {
		return tag, refTag
	}
	return "", ""
}

// moves are the branches and tags that the write moved, by repository and name, but for those of
// which it did too many at once.
func (h happened) moves() []refMove {
	all := projection.All(h.db, func(r *sql.Rows) (m refMove, err error) {
		return m, r.Scan(&m.repo, &m.name, &m.before, &m.after, &m.tag)
	}, `SELECT repo_id, name, COALESCE(was_sha, ''), COALESCE(sha, ''), tag FROM ref_moves WHERE seq = ? ORDER BY repo_id, name`, h.ev.Seq)
	together := prdomain.WrittenTogether(h.ev.Payload)
	return slices.DeleteFunc(all, func(m refMove) bool {
		_, kind := m.short()
		return kind == "" || together != nil && (together.Branches > maxPushedBranches || kind == refTag && together.Tags > maxPushedTags)
	})
}

// GitHub's limits on what is pushed and compared.
const (
	// "Events will not be created if more than 5,000 branches are pushed at once. Events
	// will not be created for tags when more than three tags are pushed at once."
	maxPushedBranches = 5000
	maxPushedTags     = 3
	// "If a push contains more than 1,000 commits, the workflow will always run."
	maxFilteredCommits = 1000
	// "If the generated diff contains more than 3,000 files and the files the workflow
	// filter matches are not in the first 3,000 returned by the filter, the workflow will
	// not run."
	maxFilteredFiles = 3000
	// maxCommitsKnown is how many commits a push may bring for `github.event.commits` to be
	// known: the twin's own number.
	maxCommitsKnown = 250
)

// pushed is one ref that a write pushed.
type pushed struct {
	db            projection.DB
	seq           int64
	repo          orgproj.RepoAccess
	store         *gitmodel.Store
	ref           string
	before, after string // before is "" for a ref that is made
	commit        *gitmodel.Commit
	actor         string
}

// pushes are the branches and tags that the write pushed, those that a merge queue made after
// each repository's rest: a push, a merge, a write of contents, a ref made or moved, whichever
// way. One that is deleted starts nothing (believed, A47).
func (h happened) pushes() ([]trigger, error) {
	if h.byAJob() {
		return nil, nil
	}
	if _, fork := h.ev.Payload.(orgdomain.RepoForked); fork {
		return nil, nil
	}
	var (
		out, groups []trigger
		repo        orgproj.RepoAccess
		store       *gitmodel.Store
	)
	for _, m := range h.moves() {
		if m.after == "" || !m.tag && len(workflowsAt(h.db, m.repo, m.after)) == 0 {
			continue // as nearly always
		}
		if m.repo != repo.ID {
			out, groups = append(out, groups...), nil
			var err error
			if repo, err = repoAt(h.db, m.repo); err != nil {
				return nil, err
			}
			if store, err = loadStore(h.db.Context(), h.db, m.repo); err != nil {
				return nil, err
			}
		}
		commit, ok := commitAt(store, m.after)
		if !ok || !orgproj.StartsRuns(h.db, m.repo) {
			continue // a tag of something else has no files
		}
		name, kind := m.short()
		p := pushed{db: h.db, seq: h.ev.Seq, repo: repo, store: store, ref: m.name, before: m.before, after: m.after, commit: commit, actor: h.ev.Actor}
		queues := kind == refBranch && prdomain.IsQueueBranch(name)
		if queues {
			p.actor = orgdomain.MergeQueueBot
		}
		t := trigger{
			repo: repo, event: workflowfile.EventPush, actor: p.actor, sha: commit.SHA, branch: name, message: commit.Message,
			files: workflowsAt(h.db, m.repo, commit.SHA), from: commit.SHA, ref: m.name, admits: p.admits, known: p.known, title: subjectOf(commit),
		}
		switch h.ev.Payload.(type) {
		case prdomain.BranchRenamed:
			t.unknown = unknownRename
		case orgdomain.RepoGenerated: // "or when you create a repository from a template"
			if name != repo.DefaultBranch {
				t.unknown = unknownNewRepo
			}
		}
		if queues {
			groups = append(groups, t)
		} else {
			out = append(out, t)
		}
	}
	return append(out, groups...), nil
}

func subjectOf(c *gitmodel.Commit) string {
	subject, _, _ := strings.Cut(c.Message, "\n")
	return subject
}

// commitAt is the commit that a ref points at, by an annotated tag too.
func commitAt(g *gitmodel.Store, sha string) (*gitmodel.Commit, bool) {
	if c, ok := g.Commit(sha); ok {
		return c, true
	}
	o, ok := g.Peel(sha)
	if !ok {
		return nil, false
	}
	return g.Commit(o.SHA)
}

func (p pushed) admits(t workflowfile.Trigger) (bool, error) {
	if tag, ok := strings.CutPrefix(p.ref, gitmodel.TagsPrefix); ok {
		return t.Tag(tag) //nolint:wrapcheck // it names the pattern
	}
	if ok, err := t.Branch(strings.TrimPrefix(p.ref, gitmodel.HeadsPrefix)); !ok || err != nil || !t.FiltersPaths() {
		return ok, err //nolint:wrapcheck // as above
	}
	brought := p.brought()
	if len(brought) > maxFilteredCommits {
		return true, nil
	}
	base := p.before
	if base == "" {
		if len(brought) == 0 {
			return false, nil // nothing was pushed with the branch, so no file changed (believed)
		}
		// "Pushes to new branches: A two-dot diff against the parent of the ancestor of
		// the deepest commit pushed": along the first parents (believed).
		for sha := p.commit.SHA; brought[sha]; sha = base {
			base = ""
			if c, ok := p.store.Commit(sha); ok && len(c.Parents) > 0 {
				base = c.Parents[0]
			}
		}
	}
	files := p.store.DiffRange(base, p.commit.SHA)
	return changedAdmits(t, files)
}

// brought are the commits the push brought: to the branch, or for a new one to the
// repository.
func (p pushed) brought() map[string]bool {
	have := []string{p.before}
	if p.before == "" {
		have = nil
		for _, sha := range projection.All(p.db, scanOne[string], `SELECT COALESCE(IIF(m.seq = ?2, m.was_sha, m.sha), '') FROM ref_moves m WHERE m.repo_id = ?1`, p.repo.ID, p.seq) {
			if c, ok := commitAt(p.store, sha); ok {
				have = append(have, c.SHA)
			}
		}
		slices.Sort(have)
		have = slices.Compact(have)
	}
	return p.store.Missing(p.commit.SHA, have)
}

// errRenameUnclear is a change that a path filter lets in, or doesn't, by a file's old name.
var errRenameUnclear = errors.New("rename-unclear")

// changedAdmits asks a trigger's path filters about a change. Whether a renamed file counts
// under its old name too isn't documented, so where that decides it is refused.
func changedAdmits(t workflowfile.Trigger, files []gitmodel.FileDiff) (bool, error) {
	files = files[:min(len(files), maxFilteredFiles)]
	now := make([]string, len(files))
	for i, f := range files {
		now[i] = f.Path
	}
	byNew, err := t.Changed(now)
	if err != nil {
		return false, err //nolint:wrapcheck // it names the pattern
	}
	byBoth, err := t.Changed(prdomain.ChangedPaths(files))
	if err != nil {
		return false, err //nolint:wrapcheck // as above
	}
	if byNew != byBoth {
		return false, fmt.Errorf("%w: whether a renamed file counts under its old name too isn't documented, and here that decides", errRenameUnclear)
	}
	return byNew, nil
}

// groups are the merge groups that the write had a queue build, by the queue's bot: those
// whose branch it made.
func (h happened) groups() ([]trigger, error) {
	type group struct {
		repo                       int64
		base, commit, parent, name string
	}
	var out []trigger
	for _, g := range projection.All(h.db, func(r *sql.Rows) (g group, err error) {
		var number int
		err = r.Scan(&g.repo, &g.base, &number, &g.commit, &g.parent)
		g.name = prdomain.QueueBranch(g.base, number, g.parent)
		return g, err //nolint:wrapcheck // All says what it is of
	}, `SELECT p.repo_id, p.base_branch, p.number, e.group_sha, e.parent_sha FROM merge_queue_entries e CROSS JOIN pulls p ON p.id = e.pull_id
		WHERE e.group_sha IS NOT NULL AND EXISTS (SELECT 1 FROM ref_moves m WHERE m.seq = ? AND m.repo_id = p.repo_id AND m.sha = e.group_sha)
		ORDER BY p.repo_id, p.base_branch, e.position`, h.ev.Seq) {
		files := workflowsAt(h.db, g.repo, g.commit)
		if len(files) == 0 || !orgproj.StartsRuns(h.db, g.repo) ||
			!h.db.Has(`SELECT 1 FROM ref_moves WHERE seq = ? AND repo_id = ? AND name = ? AND sha = ?`, h.ev.Seq, g.repo, gitmodel.HeadsPrefix+g.name, g.commit) {
			continue
		}
		repo, err := repoAt(h.db, g.repo)
		if err != nil {
			return nil, err
		}
		store, err := loadStore(h.db.Context(), h.db, g.repo)
		if err != nil {
			return nil, err
		}
		c, ok := store.Commit(g.commit)
		if !ok {
			continue
		}
		t := trigger{
			repo: repo, event: workflowfile.EventMergeGroup, activity: "checks_requested", actor: orgdomain.MergeQueueBot, sha: c.SHA, branch: g.name,
			files: files, from: c.SHA, title: subjectOf(c), ref: gitmodel.HeadsPrefix + g.name,
			admits: func(t workflowfile.Trigger) (bool, error) { return t.Branch(g.base) },
		}
		t.known = func() map[string]workflowplan.Value {
			text := workflowplan.Text
			return withEvent(h.db, repo, t.event, t.actor, map[string]workflowplan.Value{ctxSHA: text(c.SHA), ctxRefType: text(refBranch)}, t.activity,
				field("merge_group", workflowplan.Part(
					field("head_sha", text(c.SHA)), field("head_ref", text(t.ref)), field("base_sha", text(g.parent)), field("base_ref", text(gitmodel.HeadsPrefix+g.base)),
					field("head_commit", commitValue(c)),
				)))
		}
		out = append(out, t)
	}
	return out, nil
}

// pullActivity is what the write did to a pull request.
type pullActivity struct {
	pull     int64
	activity string
	unknown  string
	// more is what the activity adds to the event's payload.
	more []workflowplan.Field

	repo   int64
	number int
}

// pullActivities are what the write did to pull requests, by repository and number, as the
// pull_request webhook has it (webhook.pullRequest). Nearly all of it is on their timelines.
func (h happened) pullActivities() []pullActivity {
	var out []pullActivity
	var named int64 // the one that the write names
	switch p := h.ev.Payload.(type) {
	case prdomain.PROpened:
		out = append(out, pullActivity{pull: h.ev.Seq, activity: doneOpened})
		named = h.ev.Seq
	case prdomain.IssueEvent:
		repo, number := p.Issue()
		if h.db.Get(`SELECT p.id FROM pulls p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`, []any{key(repo), number}, &named) {
			out = h.named(named, repo)
		}
	case prdomain.PREnqueued: // by its auto-merge, which that ends
		var pull int64
		if h.was.Auto && h.db.Get(`SELECT p.id FROM pulls p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`, []any{key(p.Repo), p.Number}, &pull) {
			out = append(out, pullActivity{pull: pull, activity: evAutoMergeDisabled, unknown: unknownAutoMerge})
		}
	case orgdomain.RepoDeleted, orgdomain.CollaboratorRemoved, orgdomain.UserBlocked:
		return nil
	}
	out = append(out, h.synchronized(named)...)
	out = append(out, h.onTimelines(named)...)
	for i := range out {
		h.db.Get(`SELECT repo_id, number FROM pulls WHERE id = ?`, []any{out[i].pull}, &out[i].repo, &out[i].number)
	}
	slices.SortStableFunc(out, func(a, b pullActivity) int {
		return cmp.Or(cmp.Compare(a.repo, b.repo), cmp.Compare(a.number, b.number))
	})
	return out
}

// named is what the write does to the pull request it names.
func (h happened) named(pull int64, repo string) (out []pullActivity) { //nolint:funlen,cyclop // a case a write
	add := func(activity, unknown string, more ...workflowplan.Field) {
		out = append(out, pullActivity{pull: pull, activity: activity, unknown: unknown, more: more})
	}
	switch p := h.ev.Payload.(type) {
	case prdomain.PREdited:
		is, _ := issueNow(h.db, `i.pull_id = ?`, pull)
		if h.was.Title != is.title || h.was.Body != is.body || h.db.Has(`SELECT 1 FROM issue_events WHERE seq = ? AND kind = ?`, h.ev.Seq, evBaseRefChanged) {
			add(doneEdited, "")
		}
	case prdomain.PRClosed, prdomain.PRMerged:
		add(doneClosed, "")
	case prdomain.PRReopened:
		add("reopened", "")
		if !h.db.Has(`SELECT 1 FROM pulls WHERE id = ? AND head_sha = ?`, pull, h.was.Head) {
			add("synchronize", unknownReopened)
		}
	case prdomain.PRReadyForReview:
		add("ready_for_review", "")
	case prdomain.PRConvertedToDraft:
		add("converted_to_draft", "")
	case prdomain.PRReviewRequested:
		add(evReviewRequested, "", reviewerFields(h.db, p.Reviewer, p.Team)...)
	case prdomain.PRReviewRequestRemoved:
		add(evReviewRequestRemoved, "", reviewerFields(h.db, p.Reviewer, p.Team)...)
	case prdomain.AutoMergeEnabled:
		add("auto_merge_enabled", "")
	case prdomain.AutoMergeDisabled:
		add(evAutoMergeDisabled, "")
	case prdomain.IssueLabeled:
		add(evLabeled, "", field("label", labelValue(h.db, repo, p.Label)))
	case prdomain.IssueUnlabeled:
		add(evUnlabeled, "", field("label", labelValue(h.db, repo, p.Label)))
	case prdomain.IssueAssigned:
		add(evAssigned, "", field("assignee", accountValue(h.db, p.User)))
	case prdomain.IssueUnassigned:
		add(evUnassigned, "", field("assignee", accountValue(h.db, p.User)))
	case prdomain.IssueMilestoned:
		if h.was.Milestone != 0 {
			add(evDemilestoned, unknownMilestone)
		}
		add(evMilestoned, "", field("milestone", milestoneValue(h.db, repo, p.Milestone)))
	case prdomain.IssueDemilestoned:
		add(evDemilestoned, "", field("milestone", milestoneValue(h.db, repo, h.was.Milestone)))
	case prdomain.IssueLocked:
		if !h.was.Locked {
			add(evLocked, "")
		}
	case prdomain.IssueUnlocked:
		if h.was.Locked {
			add(evUnlocked, "")
		}
	}
	return out
}

func reviewerFields(db projection.DB, user, team string) []workflowplan.Field {
	if team != "" {
		return []workflowplan.Field{field("requested_team", workflowplan.Part(field("slug", workflowplan.Text(team))))}
	}
	return []workflowplan.Field{field("requested_reviewer", accountValue(db, user))}
}

// synchronized are the open pull requests whose head the write moved, but for the one that it names
// if it opened that, or opened it again.
func (h happened) synchronized(named int64) (out []pullActivity) {
	if !prdomain.MovesRefs(h.ev.Payload) {
		return nil
	}
	return projection.All(h.db, func(r *sql.Rows) (a pullActivity, err error) {
		var before, after string
		err = r.Scan(&a.pull, &before, &after)
		a.activity, a.more = "synchronize", []workflowplan.Field{field("before", workflowplan.Text(before)), field("after", workflowplan.Text(after))}
		return a, err //nolint:wrapcheck // All says what it is of
	}, `SELECT m.pull_id, was.head_sha, m.head_sha FROM pull_moves m JOIN pull_moves was ON was.pull_id = m.pull_id AND was.pos = m.pos - 1 JOIN issues i ON i.pull_id = m.pull_id
		WHERE m.seq = ? AND m.head_sha <> was.head_sha AND i.state = 'open' AND m.pull_id <> ? ORDER BY m.pull_id, m.pos`, h.ev.Seq, named)
}

// onTimelines is what the write brought on for pull requests, whether it names them or not, by
// what it does to their branches, their merge queue and their code owners, or as it deletes a
// label or a milestone: named says which one's own activities are there already.
func (h happened) onTimelines(named int64) (out []pullActivity) {
	type event struct {
		pull       int64
		kind, user string
		merged     bool
		open       bool
	}
	events := projection.All(h.db, func(r *sql.Rows) (e event, err error) {
		return e, r.Scan(&e.pull, &e.kind, &e.user, &e.merged, &e.open)
	}, `SELECT i.pull_id, e.kind, COALESCE(u.login, ''), i.state = 'merged', i.state = 'open' FROM issue_events e JOIN issues i ON i.id = e.issue_id LEFT JOIN actors u ON u.id = e.user_id
		WHERE e.seq = ? AND i.pull_id IS NOT NULL ORDER BY u.login_key, e.id`, h.ev.Seq)
	_, renamed := h.ev.Payload.(prdomain.BranchRenamed)
	_, deleted := h.ev.Payload.(prdomain.LabelDeleted)
	_, gone := h.ev.Payload.(prdomain.MilestoneDeleted)
	_, disabled := h.ev.Payload.(prdomain.AutoMergeDisabled)
	_, asked := h.ev.Payload.(prdomain.PRReviewRequested)
	_, opened := h.ev.Payload.(prdomain.PROpened)
	_, reopened := h.ev.Payload.(prdomain.PRReopened)
	// Of one pull request's these come in this order.
	for _, of := range []struct {
		kinds    []string
		activity string
		unknown  string
		is       func(e event) bool
	}{
		{[]string{evUnlabeled}, evUnlabeled, unknownFacet, func(event) bool { return deleted }},
		{[]string{evDemilestoned}, evDemilestoned, unknownFacet, func(event) bool { return gone }},
		{[]string{evClosed}, doneClosed, "", func(e event) bool { return e.merged && e.pull != named }}, // its base took in its head, or it landed
		{[]string{evAutoBaseChanged}, doneEdited, unknownRetarget, func(event) bool { return true }},
		{[]string{evBaseRefChanged}, doneEdited, unknownRename, func(event) bool { return renamed }},
		{[]string{evAutoMergeDisabled}, evAutoMergeDisabled, unknownAutoMerge, func(event) bool { return !disabled }},
		{[]string{evRemovedFromQueue}, doneDequeued, "", func(event) bool { return true }},
		{[]string{evReviewRequested}, evReviewRequested, "", func(e event) bool { return e.open && !asked && (e.pull != named || !opened && !reopened) }},
	} {
		teams := map[int64]bool{}
		for _, e := range events {
			if !slices.Contains(of.kinds, e.kind) || !of.is(e) {
				continue
			}
			a := pullActivity{pull: e.pull, activity: of.activity, unknown: of.unknown}
			if e.kind == evReviewRequested {
				switch {
				case e.user != "":
					a.more = reviewerFields(h.db, e.user, "")
				case teams[e.pull]:
					continue // of several teams at once it is one
				default:
					teams[e.pull] = true
				}
			}
			out = append(out, a)
		}
	}
	return out
}

// actorOf is whose the runs of an activity are: a merge queue's bot removes a pull request, but
// for one that somebody dequeued.
func (h happened) actorOf(a pullActivity) string {
	if _, own := h.ev.Payload.(prdomain.PRDequeued); a.activity == doneDequeued && !own {
		return orgdomain.MergeQueueBot
	}
	return h.ev.Actor
}

// runsOf is a pull request whose activities workflows may run for: those of the repository
// that it is into. ok is false where the twin starts none, or GitHub none: of a fork of a private
// one "workflows only run when they are enabled", which they aren't by default.
func (h happened) runsOf(pull int64) (pr pullNow, repo orgproj.RepoAccess, ok bool, err error) {
	if pr, ok = pullAt(h.db, pull); !ok || !orgproj.StartsRuns(h.db, pr.repo) {
		return pr, repo, false, nil
	}
	repo, err = repoAt(h.db, pr.repo)
	return pr, repo, err == nil && (!pr.cross || !repo.Private), err
}

// pullTriggers are the write's activities of pull requests whose workflows run.
func (h happened) pullTriggers(activities []pullActivity) ([]trigger, error) {
	var out []trigger
	for _, a := range activities {
		pr, repo, ok, err := h.runsOf(a.pull)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		actor := h.actorOf(a)
		t, ok, err := h.pullTrigger(pr, repo, a, workflowfile.EventPull, actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if orgdomain.IsActions(actor) {
			if !slices.Contains([]string{doneOpened, "synchronize", "reopened"}, a.activity) {
				continue
			}
			t.unknown = unknownApproval + "a job did it with its own token"
		}
		if t.unknown == "" {
			if t.unknown, err = h.needsApproval(pr, repo, actor); err != nil {
				return nil, err
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// pullTrigger is an activity as something workflows run for. ok is false where none does:
// no workflow file is there, or "the pull request has a merge conflict".
func (h happened) pullTrigger(pr pullNow, repo orgproj.RepoAccess, a pullActivity, event, actor string) (t trigger, ok bool, err error) {
	var base string
	if !h.db.Get(`SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, []any{pr.repo, pr.base}, &base) {
		return t, false, nil
	}
	files := workflowsAt(h.db, pr.repo, base)
	if len(files) == 0 && len(workflowsAt(h.db, pr.repo, pr.headSHA)) == 0 {
		return t, false, nil
	}
	store, err := loadStore(h.db.Context(), h.db, pr.repo)
	if err != nil {
		return t, false, err
	}
	head, isCommit := store.Commit(pr.headSHA)
	if !isCommit {
		return t, false, nil
	}
	merged := pr.state == prdomain.Merged
	from, ref := base, gitmodel.HeadsPrefix+pr.base // "the fully qualified ref of the branch it was merged into"
	if !merged {
		// The files of the test merge.
		test, conflicts, err := store.TestMergeCommit(base, head.SHA, prdomain.GitHubIdentity(), prdomain.GitHubIdentity(), head.Committer.When)
		if err != nil || len(conflicts) > 0 {
			return t, false, nil //nolint:nilerr // two that have no merge have no runs
		}
		files, from, ref = workflowsOf(h.db, test), test.SHA, fmt.Sprintf("refs/pull/%d/merge", pr.number)
	}
	t = trigger{
		repo: repo, event: event, activity: a.activity, actor: actor, sha: head.SHA, branch: pr.head, message: head.Message,
		files: files, from: from, title: pr.title, ref: ref, unknown: a.unknown, admits: h.pullAdmits(pr),
	}
	t.known = func() map[string]workflowplan.Value {
		known := map[string]workflowplan.Value{ctxRefType: workflowplan.Text(refBranch)}
		if merged {
			known[ctxSHA] = workflowplan.Text(base)
		}
		return h.pullKnown(pr, repo, a, event, actor, known, base)
	}
	return t, true, nil
}

// pullKnown adds to what is known what every event of a pull request has.
func (h happened) pullKnown(pr pullNow, repo orgproj.RepoAccess, a pullActivity, event, actor string, known map[string]workflowplan.Value, base string) map[string]workflowplan.Value {
	known["base_ref"], known["head_ref"] = workflowplan.Text(pr.base), workflowplan.Text(pr.head)
	payload := []workflowplan.Field{field("pull_request", pullValue(h.db, repo, pr, base))}
	if event != eventReview && event != eventReviewComment {
		payload = append(payload, field("number", workflowplan.Number(float64(pr.number))))
	}
	return withEvent(h.db, repo, event, actor, known, a.activity, append(payload, a.more...)...)
}

// pullAdmits asks a trigger's filters about a pull request: the branch it is into, and the
// files it changes.
func (h happened) pullAdmits(pr pullNow) func(workflowfile.Trigger) (bool, error) {
	return func(on workflowfile.Trigger) (bool, error) {
		if ok, err := on.Branch(pr.base); !ok || err != nil || !on.FiltersPaths() {
			return ok, err //nolint:wrapcheck // it names the pattern
		}
		return changedAdmits(on, projection.All(h.db, func(r *sql.Rows) (f gitmodel.FileDiff, err error) { return f, r.Scan(&f.Path, &f.PreviousPath) },
			`SELECT path, COALESCE(previous_path, '') FROM pull_files WHERE pull_id = ? ORDER BY path`, pr.id))
	}
}

// targets are what the write did to pull requests, for the workflows of the default
// branch: "This event runs in the context of the default branch of the base repository,
// rather than in the context of the merge commit", with a conflict too, and whoever
// contributes ("Workflows triggered by pull_request_target events are run in the context of
// the base branch and will always run, regardless of approval settings").
func (h happened) targets(activities []pullActivity) ([]trigger, error) {
	var out []trigger
	for _, a := range activities {
		pr, repo, ok, err := h.runsOf(a.pull)
		if err != nil {
			return nil, err
		}
		var base string
		if !ok || !h.db.Get(`SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, []any{pr.repo, pr.base}, &base) {
			continue
		}
		actor := h.actorOf(a)
		t, ok := h.other(repo, otherActivity{event: workflowfile.EventPullTarget, activity: a.activity, title: pr.title, unknown: a.unknown}, actor)
		if !ok {
			continue
		}
		tip := t.sha
		t.known = func() map[string]workflowplan.Value {
			return h.pullKnown(pr, repo, a, workflowfile.EventPullTarget, actor, refKnown(h.db, repo, tip, repo.DefaultBranch, refBranch), base)
		}
		t.admits, t.sha, t.branch = h.pullAdmits(pr), pr.headSHA, pr.head // observed
		out = append(out, t)
	}
	return out, nil
}

// needsApproval says why a pull request from a fork of a public repository waits for
// somebody to approve its runs, "" for one that doesn't: "By default, all first-time
// contributors require approval", those "who have never had a commit or pull request merged
// into this repository", and "Both the pull request author and the actor of the pull request
// event triggering the workflow will be checked". Members and those who can write aren't
// "outside contributors" (believed).
func (h happened) needsApproval(pr pullNow, repo orgproj.RepoAccess, actor string) (string, error) {
	if !pr.cross {
		return "", nil
	}
	// The repository's policy (docs/actions-config.md#fork-pull-requests-that-wait-for-approval):
	// with all_external_contributors, "all users that are not a member or owner of this
	// repository".
	settings, err := orgproj.ActionsSettingsOf(h.db.Context(), h.db, repo.ID)
	if err != nil {
		return "", err
	}
	all := settings.ForkApproval == orgdomain.ApproveAllExternal
	for _, login := range []string{pr.login, actor} {
		as, err := orgproj.InRepo(h.db, eventlog.Event{Actor: login}, repo.FullName)
		if err != nil {
			return "", err
		}
		inside := as.Role.AtLeast(orgdomain.Write) || orgdomain.IsMergeQueue(login) ||
			h.db.Has(`SELECT 1 FROM memberships WHERE org_id = ? AND user_id = ? AND state = 'active'`, repo.OwnerID, as.By.ID)
		switch {
		case inside:
		case all:
			return unknownApproval + fmt.Sprintf("%s is no member or collaborator of %s, whose policy has all external contributors wait, and the pull request is from a fork", login, repo.FullName), nil
		case !h.contributed(repo, as.By):
			return unknownApproval + fmt.Sprintf("%s has never had a commit or a pull request merged into %s, and the pull request is from a fork", login, repo.FullName), nil
		}
	}
	return "", nil
}

// contributed says that somebody has a commit on the default branch, by their address, or a merged
// pull request.
func (h happened) contributed(repo orgproj.RepoAccess, by orgproj.Writer) bool {
	return h.db.Has(`SELECT 1 FROM pulls p JOIN issues i ON i.pull_id = p.id WHERE p.repo_id = ? AND i.state = 'merged' AND i.author_id = ?`, repo.ID, by.ID) ||
		h.db.Has(`WITH RECURSIVE reach (sha) AS (
				SELECT tip_sha FROM git_branches WHERE repo_id = ?1 AND name = ?2
				UNION SELECT p.parent_sha FROM git_parents p JOIN reach ON p.sha = reach.sha WHERE p.repo_id = ?1
			) SELECT 1 FROM git_commits c JOIN reach ON reach.sha = c.sha WHERE c.repo_id = ?1 AND (lower(c.author_email) = lower(?3)
				OR lower(c.author_email) IN (SELECT email_key FROM emails WHERE user_id = ?4 AND verified))`,
			repo.ID, repo.DefaultBranch, prdomain.ActorIdentity(by.Login, by.ID).Email, by.ID)
}
