package prproj

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The workflow runs that a write starts (docs/actions.md#what-a-workflow-file-starts). What it
// did is in the rows: a push in ref_moves. Each such thing is a trigger, which finds the workflow
// files of its commit, and each file that listens and that can be planned is a run, owed right
// after the write by whoever caused it. One that the twin can't make is kept with the reason
// (runs_not_started). Nothing here refuses a write.
//
// 406: every trigger but a push, runs that come later (workflow_run_delay), and dismissals.

func runStartFeature() feature {
	return feature{Name: "run starts", Tables: []string{
		// The workflow runs that the twin started by itself, deleted ones too: the last for each
		// that somebody could tell again (prdomain.WorkflowRunRequested).
		`CREATE TABLE started_runs (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		event TEXT NOT NULL,
		sha TEXT NOT NULL,
		branch TEXT NOT NULL,
		run_id INTEGER NOT NULL,
		PRIMARY KEY (repo_id, path, event, sha, branch)
	) STRICT, WITHOUT ROWID`,
		// Those that GitHub makes, or may make, and the twin couldn't (prdomain.NotStarted).
		`CREATE TABLE runs_not_started (
		id INTEGER PRIMARY KEY, -- their order
		seq INTEGER NOT NULL, -- the write's that would have started it
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		sha TEXT NOT NULL,
		none INTEGER NOT NULL, -- no list is refused for it
		told TEXT NOT NULL -- all of it, as JSON
	) STRICT`,
		`CREATE INDEX runs_not_started_by_commit ON runs_not_started (repo_id, sha, id)`,
		`CREATE INDEX runs_not_started_by_write ON runs_not_started (seq)`,
	}}
}

// trigger is something that happened in a repository and that workflows may be for.
type trigger struct {
	repo                   orgproj.RepoAccess
	event, activity, actor string // activity is its type, "" for a push
	// sha and branch are the run's, ref the branch's or the tag's whole name, and message the
	// commit's, whose words may skip it.
	sha, branch, ref, message string
	from                      *gitmodel.Commit // whose files say what runs
	title                     string
	// admits asks a file's filters.
	admits func(workflowfile.Trigger) (bool, error)
	// known is the `github` context, but for what a workflow and its run add.
	known func() map[string]workflowplan.Value
	// unknown is why the twin can't say whether GitHub starts a run.
	unknown string
}

// runRunStarts is the run_starts system. It runs once all that the write did is in the rows.
func runRunStarts(tx projection.Tx, ev eventlog.Event) error {
	if p, ok := ev.Payload.(orgdomain.WorkflowRunsSet); ok && !p.Start {
		return forgetNotStarted(tx, ev)
	}
	if !prdomain.MovesRefs(ev.Payload) || orgdomain.IsActions(ev.Actor) {
		// "Events triggered by the GITHUB_TOKEN will not create a new workflow run."
		return nil
	}
	s := starting{tx: tx, ev: ev}
	for _, repo := range projection.All(tx.DB, scanOne[string], `SELECT DISTINCT o.login || '/' || r.name FROM ref_moves m JOIN repos r ON r.id = m.repo_id JOIN actors o ON o.id = r.owner_id
		WHERE m.seq = ? ORDER BY r.id`, ev.Seq) {
		a, err := orgproj.InRepo(tx.DB, eventlog.Event{Actor: orgdomain.HarnessActor}, repo)
		if err != nil {
			return fmt.Errorf("what starts in %s: %w", repo, err)
		}
		if !orgproj.StartsRuns(tx.DB, a.ID) {
			continue
		}
		triggers, err := pushesTo(tx.DB, ev, a)
		if err != nil {
			return err
		}
		for _, t := range triggers {
			if err := s.start(t); err != nil {
				return err
			}
		}
	}
	if !s.noted {
		return nil
	}
	// A run that couldn't be started is missing on whatever is at its commit.
	return missingChanged(tx.Context(), tx, ev, gatePulls{
		where: `id IN (SELECT p.id FROM runs_not_started n JOIN pulls p ON p.repo_id = n.repo_id AND p.head_sha = n.sha WHERE n.seq = ?2)`, args: []any{ev.Seq},
	})
}

// forgetNotStarted forgets the runs that couldn't be started where the harness has turned that
// off: nothing says any more that they are missing, and no merge waits for them.
func forgetNotStarted(tx projection.Tx, ev eventlog.Event) error {
	for _, repo := range projection.All(tx.DB, scanOne[int64], `SELECT DISTINCT repo_id FROM runs_not_started ORDER BY repo_id`) {
		if orgproj.StartsRuns(tx.DB, repo) {
			continue
		}
		tx.ExecAll(`DELETE FROM runs_not_started WHERE repo_id = ?`, repo)
		if err := missingChanged(tx.Context(), tx, ev, gatePulls{where: `repo_id = ?2`, args: []any{repo}}); err != nil {
			return err
		}
	}
	return nil
}

// missingChanged has what the missing runs hold worked out again: the gate of these pull requests,
// and what the entries of the merge queues wait for, whose groups may be what a run is missing on.
func missingChanged(ctx context.Context, tx projection.Tx, ev eventlog.Event, in gatePulls) error {
	if err := runMergeQueues(ctx, tx, ev); err != nil {
		return err
	}
	return gateAgain(ctx, tx, ev, in)
}

// starting is the runs that one write starts, and whether it noted one that it can't.
type starting struct {
	tx    projection.Tx
	ev    eventlog.Event
	runs  []prdomain.WorkflowRunRequested
	noted bool
}

// maxRunsStarted is how many runs one write starts at most: "500 workflow runs / 10
// seconds. When the limit is reached, the workflow runs that were supposed to be triggered
// … will be blocked". Of runs that several writes start in ten seconds nothing is counted, as
// a harness's clock may stand still.
const maxRunsStarted = 500

// start owes a run of each workflow that listens for a trigger, in the order of their paths
// (twin).
func (s *starting) start(t trigger) error {
	if workflowfile.Skips(t.message) {
		return nil
	}
	files, err := workflowsOf(s.tx.DB, t.from)
	if err != nil {
		return err
	}
	for _, f := range files {
		if !f.mayListenFor(t.event) || s.tx.Has(`SELECT 1 FROM workflows WHERE repo_id = ? AND path = ? AND state = ?`, t.repo.ID, f.path, string(prdomain.WorkflowDisabledManually)) {
			continue // "A disabled workflow does not respond to its triggers."
		}
		if err := s.startFile(t, f); err != nil {
			return err
		}
	}
	return nil
}

// startFile owes a workflow's run if its file listens for the trigger, or notes why it can't.
func (s *starting) startFile(t trigger, f workflowAt) error {
	seq := s.ev.Seq + int64(len(s.runs)) + 1 // those before it come first, right after the write
	name := cmp.Or(f.workflow.Name, f.path)
	none := func(whose workflowfile.Party, why ...string) error {
		n := t.missing(s.ev, f.path, whose, why...)
		n.Place = seq
		if len(f.unread) == 0 && slices.Contains(prdomain.EventsOfChecks(), t.event) {
			known, err := s.context(t, f.path, name, seq)
			if err != nil {
				return err
			}
			n.Checks = workflowplan.Names(f.workflow, known)
		}
		return s.note(t.repo.ID, n)
	}
	if len(f.unread) > 0 {
		if whose := f.unread[0].Reason.Whose(); t.mayBeFor(f, whose) {
			return none(whose, texts(f.unread)...)
		}
		return nil
	}
	switch listens, err := t.listens(f.workflow.On); {
	case err != nil:
		return none(workflowfile.Twin, err.Error())
	case !listens:
		return nil
	case t.unknown != "":
		return none(workflowfile.Twin, t.unknown)
	case len(s.runs) == maxRunsStarted:
		n := t.missing(s.ev, f.path, workflowfile.GitHub, fmt.Sprintf("runs-too-many: GitHub starts %d runs in 10 seconds at most, and this one and those after it are blocked", maxRunsStarted))
		if n.None = true; s.tx.Has(`SELECT 1 FROM runs_not_started WHERE seq = ? AND none`, s.ev.Seq) {
			return nil // said once
		}
		return s.note(t.repo.ID, n)
	}
	known, err := s.context(t, f.path, name, seq)
	if err != nil {
		return err
	}
	plan, unplanned := workflowplan.Of(f.workflow, known)
	if len(unplanned) > 0 {
		return none(unplanned[0].Reason.Whose(), texts(unplanned)...)
	}
	run := prdomain.WorkflowRunRequested{
		Repo: t.repo.FullName, Path: f.path, Name: name, Event: t.event, SHA: t.sha, Branch: t.branch,
		Title: cmp.Or(plan.Title, t.title, name), Concurrency: prdomain.GroupOf(plan.Concurrency), Jobs: prdomain.PlanOf(plan),
	}
	if err := mayRun(s.tx.DB, eventlog.Event{Seq: seq, At: s.ev.At, Actor: t.actor, Payload: run}, run); err != nil {
		return none(workflowfile.Twin, "run-refused: "+err.Error())
	}
	s.runs = append(s.runs, run)
	return oweRun(s.tx, t.actor, run)
}

// note keeps a run that isn't started.
func (s *starting) note(repo int64, n prdomain.NotStarted) error {
	told, err := json.Marshal(n) //nolint:musttag // the twin's own, read back as it was written
	if err != nil {
		return fmt.Errorf("%w: a run not started: %w", projection.ErrFault, err)
	}
	s.noted = true
	s.tx.Exec(`INSERT INTO runs_not_started (seq, repo_id, sha, none, told) VALUES (?, ?, ?, ?, ?)`, s.ev.Seq, repo, n.SHA, n.None, string(told))
	return nil
}

// missing is a run of a workflow that isn't started for the trigger.
func (t trigger) missing(ev eventlog.Event, path string, whose workflowfile.Party, why ...string) prdomain.NotStarted {
	return prdomain.NotStarted{
		Seq: ev.Seq, At: ev.At, Actor: t.actor, Repo: t.repo.FullName, Path: path, Event: t.event, Activity: t.activity, SHA: t.sha, Branch: t.branch,
		Whose: whose, Why: why,
	}
}

// context is what an expression in a workflow file can ask of the run it is planned for, whose
// request will have this sequence.
func (s *starting) context(t trigger, path, name string, seq int64) (workflowplan.Context, error) {
	number := 1
	s.tx.Get(`SELECT last_run_number + 1 FROM workflows WHERE repo_id = ? AND path = ?`, []any{t.repo.ID, path}, &number)
	for _, run := range s.runs {
		if run.Repo == t.repo.FullName && run.Path == path {
			number++
		}
	}
	vars, err := orgproj.ActionsFor(s.tx.Context(), s.tx, orgproj.ActionsVariables, t.repo.ID)
	if err != nil {
		return workflowplan.Context{}, err
	}
	have := make([]workflowplan.Field, len(vars))
	for i, v := range vars {
		have[i] = workflowplan.Field{Name: v.Name, Value: workflowplan.Text(v.Value)}
	}
	text, github := workflowplan.Text, maps.Clone(t.known())
	github["event_name"], github["ref"], github["actor"] = text(t.event), text(t.ref), text(t.actor)
	short := t.ref
	for _, prefix := range []string{gitmodel.HeadsPrefix, gitmodel.TagsPrefix, "refs/pull/"} {
		short = strings.TrimPrefix(short, prefix)
	}
	github["ref_name"] = text(short)
	github["workflow"], github["workflow_ref"] = text(name), text(t.repo.FullName+"/"+path+"@"+t.ref)
	if sha, ok := github["sha"]; ok {
		github["workflow_sha"] = sha
	}
	github["run_id"], github["run_number"] = text(strconv.FormatInt(ids.Child(seq, 2), 10)), text(strconv.Itoa(number))
	return workflowplan.Context{GitHub: github, Inputs: workflowplan.Map(), Vars: workflowplan.Vars(have...)}, nil
}

// listens says that one of a file's triggers is for this one.
func (t trigger) listens(on []workflowfile.Trigger) (bool, error) {
	for _, o := range on {
		if o.Event == t.event && o.HasType(t.activity) {
			return t.admits(o)
		}
	}
	return false, nil
}

// mayBeFor says that a file which can't be read whole may be for the trigger. What GitHub
// shows of one that it refuses isn't known, nor on which events (A30), so any push counts;
// for the rest it is what its `on` says, if that can be read.
func (t trigger) mayBeFor(f workflowAt, whose workflowfile.Party) bool {
	if t.event == workflowfile.EventPush && (whose == workflowfile.GitHub || !f.known) {
		return true
	}
	if !f.known {
		return (workflowfile.Trigger{Event: t.event}).HasType(t.activity) && (t.event == workflowfile.EventPull || t.event == workflowfile.EventMergeGroup)
	}
	listens, err := t.listens(f.on)
	return listens || err != nil
}

func texts[R fmt.Stringer](refusals []R) []string {
	out := make([]string, len(refusals))
	for i, r := range refusals {
		out[i] = r.String()
	}
	return out
}

// workflowFile is a workflow file as it was read: whole, or why not, and then what it is for, if
// that can be told.
type workflowFile struct {
	workflow workflowfile.Workflow
	unread   []workflowfile.Refusal
	on       []workflowfile.Trigger
	known    bool // on is
}

// workflowAt is a workflow file of a commit.
type workflowAt struct {
	path string
	*workflowFile
}

// mayListenFor says quickly that a file may be for an event.
func (f *workflowFile) mayListenFor(event string) bool {
	return !f.known || len(f.unread) > 0 || slices.ContainsFunc(f.on, func(on workflowfile.Trigger) bool { return on.Event == event })
}

// readFiles are the workflow files that were read, by their text, which says all there is to
// them: so each is read once, whichever commits have it (projection.KeptBy).
type readFiles map[string]*workflowFile

// maxFilesRead is how many are remembered.
const maxFilesRead = 1000

// workflowsOf are the workflow files of a commit, by path.
func workflowsOf(db projection.DB, c *gitmodel.Commit) ([]workflowAt, error) {
	var out []workflowAt
	for path := range c.Files {
		if mode := c.ModeOf(path); strings.HasPrefix(path, workflowDir) && workflowPath.MatchString(path) && (mode == gitmodel.ModeFile || mode == gitmodel.ModeExec) {
			out = append(out, workflowAt{path: path})
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	slices.SortFunc(out, func(a, b workflowAt) int { return cmp.Compare(a.path, b.path) })
	return out, projection.KeptBy(db, "workflow files", func() *readFiles { return &readFiles{} }, func(read *readFiles) error { //nolint:wrapcheck // it is nil
		if len(*read) > maxFilesRead {
			clear(*read)
		}
		for i := range out {
			text := c.Files[out[i].path]
			f := (*read)[text]
			if f == nil {
				f = &workflowFile{}
				f.workflow, f.unread = workflowfile.Read([]byte(text))
				f.on, f.known = f.workflow.On, true
				if len(f.unread) > 0 {
					f.on, f.known = workflowfile.TriggersOf([]byte(text))
				}
				(*read)[text] = f
			}
			out[i].workflowFile = f
		}
		return nil
	})
}

// mayRun is why a workflow run can't be requested, whoever tells of it, the twin too.
func mayRun(db projection.DB, ev eventlog.Event, p prdomain.WorkflowRunRequested) error {
	if err := p.StartedByAJob(ev.Actor); err != nil {
		return err
	}
	a, err := triggers(db, ev, p)
	if err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	if p.ByRun != 0 && (p.Event != "workflow_run" || !db.Has(`SELECT 1 FROM workflow_runs r JOIN workflows w ON w.id = r.workflow_id WHERE r.run_id = ? AND w.repo_id = ?`, p.ByRun, a.ID)) {
		return fmt.Errorf("%w: run %d, whose workflow_run is to start one for %s", eventlog.ErrReference, p.ByRun, p.Event)
	}
	if !db.Has(`SELECT 1 FROM git_commits WHERE repo_id = ? AND sha = ?`, a.ID, p.SHA) {
		return fmt.Errorf("%w: commit %s in %s", eventlog.ErrReference, p.SHA, p.Repo)
	}
	if !db.Has(`SELECT 1 FROM git_branches WHERE repo_id = ?1 AND name = ?2 UNION ALL SELECT 1 FROM git_refs WHERE repo_id = ?1 AND name = ?3 UNION ALL SELECT 1 FROM pulls WHERE repo_id = ?1 AND head_branch = ?2`,
		a.ID, p.Branch, gitmodel.TagsPrefix+p.Branch) {
		return fmt.Errorf("%w: %q is no branch or tag of %s, nor the head of a pull request to it", eventlog.ErrReference, p.Branch, p.Repo)
	}
	var disabled bool
	var last int
	db.Get(`SELECT state = ?, last_run_number FROM workflows WHERE repo_id = ? AND path = ?`, []any{string(prdomain.WorkflowDisabledManually), a.ID, p.Path}, &disabled, &last)
	switch {
	case disabled:
		return fmt.Errorf("%w: %w: %s in %s", eventlog.ErrNotAllowed, prdomain.ErrWorkflowDisabled, p.Path, p.Repo)
	case p.RunNumber != 0 && p.RunNumber <= last:
		return fmt.Errorf("%w: run number %d of %s, which has run %d", eventlog.ErrInvalid, p.RunNumber, p.Path, last)
	}
	// 406: a pull request's run with a job whose environment has a policy of refs.
	return p.ValidJobs()
}

// triggers is who may trigger a run: whoever can see the repository, and the merge queue's bot
// and GitHub Actions' own, which GitHub has in every one.
func triggers(db projection.DB, ev eventlog.Event, p prdomain.WorkflowRunRequested) (orgproj.RepoAccess, error) {
	if orgdomain.IsMergeQueue(ev.Actor) || orgdomain.IsActions(ev.Actor) || p.OfNobody() {
		return actionsAccess(db, ev, p.Repo)
	}
	return repoAccess(db, ev, p.Repo, orgdomain.Read)
}

// actionsAccess is where GitHub Actions may report: any repository but an archived one.
func actionsAccess(db projection.DB, ev eventlog.Event, repo string) (orgproj.RepoAccess, error) {
	a, err := orgproj.InRepo(db, ev, repo)
	if err != nil {
		return a, err
	}
	return a, a.RequireLive()
}

// checkWorkflowRunRequested: a run is one that GitHub could make (mayRun), and unless the twin
// owes it none that it started already, which would be there twice.
func checkWorkflowRunRequested(db projection.DB, ev eventlog.Event, p prdomain.WorkflowRunRequested) error {
	if err := mayRun(db, ev, p); err != nil {
		return err
	}
	var repo, run int64
	if _, owed := owedID(db, ev); owed || !db.Get(`SELECT s.repo_id, s.run_id FROM started_runs s JOIN repos r ON r.id = s.repo_id WHERE r.full_name_key = ? AND s.path = ? AND s.event = ? AND s.sha = ? AND s.branch = ?`,
		[]any{key(p.Repo), p.Path, p.Event, p.SHA, p.Branch}, &repo, &run) || !orgproj.StartsRuns(db, repo) {
		return nil
	}
	return fmt.Errorf("%w: %w: run %d of %s, for %s. Report on its jobs, or say with a %s that you tell of the repository's runs", eventlog.ErrExists, prdomain.ErrRunStarted, run, p.Path, p.Event, orgdomain.TypeWorkflowRunsSet)
}

// noteRun keeps that the twin started a run itself, or if somebody tells of one that it couldn't
// start, forgets that.
func noteRun(tx projection.Tx, ev eventlog.Event, repo int64, p prdomain.WorkflowRunRequested) error {
	if _, owed := owedID(tx.DB, ev); owed {
		tx.Exec(`INSERT INTO started_runs (repo_id, path, event, sha, branch, run_id) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET run_id = excluded.run_id`,
			repo, p.Path, p.Event, p.SHA, p.Branch, ids.Child(ev.Seq, 2))
		return nil
	}
	tx.ExecAll(`DELETE FROM runs_not_started WHERE id = (SELECT id FROM runs_not_started WHERE repo_id = ? AND sha = ? AND NOT none
		AND told ->> 'Path' = ? AND told ->> 'Event' = ? AND told ->> 'Branch' = ? ORDER BY id LIMIT 1)`, repo, p.SHA, p.Path, p.Event, p.Branch)
	return nil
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

// Why the twin can't say what GitHub starts, or can't make it.
const (
	unknownRename  = "event-unclear: what renaming a branch starts isn't documented (W54, W23)"
	unknownNewRepo = "event-unclear: whether the branches of a new repository beside its default one are pushed isn't documented (W55)"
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

// pushesTo are the branches and tags of a repository that a write pushed, in the order of their
// names, those that a merge queue made after the rest: a push, a merge, a write of contents, a
// ref made or moved, whichever way. One that is deleted starts nothing (believed, A47).
func pushesTo(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess) ([]trigger, error) {
	together := prdomain.WrittenTogether(ev.Payload)
	moves := projection.All(db, func(r *sql.Rows) (p pushed, err error) {
		p = pushed{db: db, seq: ev.Seq, repo: a, actor: ev.Actor}
		return p, r.Scan(&p.ref, &p.before, &p.after)
	}, `SELECT name, COALESCE(was_sha, ''), sha FROM ref_moves WHERE repo_id = ? AND seq = ? AND sha IS NOT NULL ORDER BY name`, a.ID, ev.Seq)
	if len(moves) == 0 {
		return nil, nil
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return nil, err
	}
	var own, groups []trigger
	for _, p := range moves {
		branch, isBranch := strings.CutPrefix(p.ref, gitmodel.HeadsPrefix)
		tag, isTag := strings.CutPrefix(p.ref, gitmodel.TagsPrefix)
		if !isBranch && !isTag || together != nil && (together.Branches > maxPushedBranches || isTag && together.Tags > maxPushedTags) {
			continue
		}
		var ok bool
		if p.commit, ok = commitAt(store, p.after); !ok {
			continue // a tag of something else, which has no files
		}
		name := branch
		if isTag {
			name = tag
		}
		p.store = store
		if prdomain.IsQueueBranch(branch) {
			p.actor = orgdomain.MergeQueueBot
		}
		title, _, _ := strings.Cut(p.commit.Message, "\n")
		t := trigger{
			repo: a, event: workflowfile.EventPush, actor: p.actor, sha: p.commit.SHA, branch: name, message: p.commit.Message, from: p.commit, ref: p.ref,
			admits: p.admits, known: p.known, title: title,
		}
		switch ev.Payload.(type) {
		case prdomain.BranchRenamed:
			t.unknown = unknownRename
		case orgdomain.RepoGenerated: // "or when you create a repository from a template"
			if name != a.DefaultBranch {
				t.unknown = unknownNewRepo
			}
		}
		if p.actor == orgdomain.MergeQueueBot {
			groups = append(groups, t)
		} else {
			own = append(own, t)
		}
	}
	return append(own, groups...), nil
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
	return changedAdmits(t, p.store.DiffRange(base, p.commit.SHA))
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
