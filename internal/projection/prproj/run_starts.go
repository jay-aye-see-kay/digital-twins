package prproj

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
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
// did is in the rows: a push in ref_moves, what was done to an issue in issue_events. Each such
// thing is a trigger (run_triggers.go), which has the workflow files that it is for, and each file
// that listens and that can be planned is a run, owed right after the write by whoever caused it,
// or a while later (run_held.go). One that the twin can't make is kept with the reason
// (runs_not_started). Nothing here refuses a write.

func runStartFeature() feature {
	return feature{Name: "run starts", Tables: slices.Concat([]string{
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
		// The standing dismissals of those to come (prdomain.StandingDismissal).
		`CREATE TABLE run_dismissals (
		seq INTEGER PRIMARY KEY, -- the write's that told it
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		reason TEXT NOT NULL,
		dismissed INTEGER NOT NULL DEFAULT 0,
		UNIQUE (repo_id, path, reason)
	) STRICT`,
	}, wasTables(), heldTables(), scheduleTables())}
}

// trigger is something that happened in a repository and that workflows may be for.
type trigger struct {
	repo                   orgproj.RepoAccess
	event, activity, actor string // activity is its type, "" for a push
	// sha and branch are the run's, ref the branch's or the tag's whole name, and message the
	// commit's, whose words may skip it, "" for none.
	sha, branch, ref, message string
	// files are the workflow files that say what runs, and from the commit that they are of.
	files []workflowAt
	from  string
	title string
	// admits asks a file's filters, nil for one that has none.
	admits func(workflowfile.Trigger) (bool, error)
	// known is the `github` context, but for what a workflow and its run add.
	known func() map[string]workflowplan.Value
	// path is the only workflow it is for, "" for any, and inputs what that one was sent, nil for a
	// run that has none.
	path   string
	inputs *workflowplan.Value
	// byRun is the run whose workflow_run it is.
	byRun int64
	// unknown is why the twin can't say whether GitHub starts a run, or can't make it.
	unknown string
}

// runRunStarts is the run_starts system. It runs once all that the write did is in the rows.
func runRunStarts(tx projection.Tx, ev eventlog.Event) error {
	s := starting{db: tx.DB, ev: ev, runs: owedRuns(tx.DB)}
	if p, ok := ev.Payload.(orgdomain.WorkflowRunsSet); ok && !p.Start {
		return forgetNotStarted(tx, ev)
	}
	if p, ok := ev.Payload.(prdomain.WorkflowRunsDismissed); ok { // which its change forgot
		return missingChanged(tx.Context(), tx, ev, gatePulls{where: `repo_id = (SELECT id FROM repos WHERE full_name_key = ?2)`, args: []any{key(p.Repo)}})
	}
	if p, ok := ev.Payload.(prdomain.WorkflowRunsDue); ok {
		if err := s.release(tx, p); err != nil {
			return err
		}
	}
	happened, err := whatHappened(tx, ev)
	if err != nil {
		return err
	}
	triggers, err := happened.triggers()
	if err != nil {
		return err
	}
	for _, t := range triggers {
		if err := s.start(tx, t); err != nil {
			return err
		}
	}
	if p, ok := ev.Payload.(prdomain.WorkflowSchedulesLeftOut); ok {
		if err := s.leftOut(tx, p); err != nil {
			return err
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

// starting is the runs that one write starts, after those that are owed still, and whether it noted
// one that it can't.
type starting struct {
	db    projection.DB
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
// (twin), or has it wait for its time.
func (s *starting) start(tx projection.Tx, t trigger) error {
	if (t.event == workflowfile.EventPush || t.event == workflowfile.EventPull) && workflowfile.Skips(t.message) {
		return nil
	}
	for _, f := range t.files {
		if t.path != "" && f.path != t.path || !f.mayListenFor(t.event) || workflowOff(s.db, t.repo.ID, f.path) {
			continue // "A disabled workflow does not respond to its triggers."
		}
		held, err := s.hold(tx, t, f)
		if err == nil && !held {
			err = s.startFile(tx, t, f)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func workflowOff(db projection.DB, repo int64, path string) bool {
	return db.Has(`SELECT 1 FROM workflows WHERE repo_id = ? AND path = ? AND state = ?`, repo, path, string(prdomain.WorkflowDisabledManually))
}

// startFile owes a workflow's run if its file listens for the trigger, or notes why it can't.
func (s *starting) startFile(tx projection.Tx, t trigger, f workflowAt) error {
	is, err := s.plan(t, f)
	switch {
	case err != nil:
		return err
	case is.missing != nil:
		if is.missing.None && tx.Has(`SELECT 1 FROM runs_not_started WHERE seq = ? AND none`, s.ev.Seq) {
			return nil // that there are too many is said once
		}
		return s.note(tx, t.repo.ID, *is.missing)
	case is.run == nil:
		return nil
	}
	s.runs = append(s.runs, *is.run)
	return oweRun(tx, t.actor, *is.run, is.hand)
}

// planned is what a trigger comes to for one workflow: a run with what a runner of its jobs is
// told, or one that can't be started, or neither for a file that doesn't listen.
type planned struct {
	run     *prdomain.WorkflowRunRequested
	hand    prdomain.RunHand
	missing *prdomain.NotStarted
}

func (s *starting) plan(t trigger, f workflowAt) (is planned, err error) {
	seq := s.ev.Seq + int64(len(s.runs)) + 1 // those before it come first, right after the write
	name := cmp.Or(f.workflow.Name, f.path)
	none := func(whose workflowfile.Party, why ...string) (planned, error) {
		n := t.missing(s.ev, f.path, whose, why...)
		n.Place = seq
		if len(f.unread) == 0 && slices.Contains(prdomain.EventsOfChecks(), t.event) {
			known, err := s.context(t, f.path, name, seq)
			if err != nil {
				return planned{}, err
			}
			n.Checks = workflowplan.Names(f.workflow, known)
		}
		return planned{missing: &n}, nil
	}
	if len(f.unread) > 0 {
		if whose := f.unread[0].Reason.Whose(); t.mayBeFor(f, whose) {
			return none(whose, texts(f.unread)...)
		}
		return is, nil
	}
	switch listens, err := t.listens(f.workflow.On); {
	case err != nil:
		return none(workflowfile.Twin, err.Error())
	case !listens:
		return is, nil
	case t.unknown != "":
		return none(workflowfile.Twin, t.unknown)
	case len(s.runs) == maxRunsStarted:
		n := t.missing(s.ev, f.path, workflowfile.GitHub, fmt.Sprintf("runs-too-many: GitHub starts %d runs in 10 seconds at most, and this one and those after it are blocked", maxRunsStarted))
		n.None = true
		return planned{missing: &n}, nil
	}
	known, err := s.context(t, f.path, name, seq)
	if err != nil {
		return is, err
	}
	plan, unplanned := workflowplan.Of(f.workflow, known)
	if len(unplanned) > 0 {
		return none(unplanned[0].Reason.Whose(), texts(unplanned)...)
	}
	run := prdomain.WorkflowRunRequested{
		Repo: t.repo.FullName, Path: f.path, Name: name, Event: t.event, SHA: t.sha, Branch: t.branch,
		Title: cmp.Or(plan.Title, t.title, name), Concurrency: prdomain.GroupOf(plan.Concurrency), ByRun: t.byRun, Jobs: prdomain.PlanOf(plan),
	}
	if err := mayRun(s.db, eventlog.Event{Seq: seq, At: s.ev.At, Actor: t.actor, Payload: run}, run); err != nil {
		return none(workflowfile.Twin, "run-refused: "+err.Error())
	}
	return planned{run: &run, hand: prdomain.RunHand{GitHub: known.GitHub, Inputs: known.Inputs, Vars: known.Vars, File: f.text, From: t.from}}, nil
}

// note keeps a run that isn't started, unless a standing dismissal is of it.
func (s *starting) note(tx projection.Tx, repo int64, n prdomain.NotStarted) error {
	for _, d := range standingDismissals(tx.DB, repo) {
		if (prdomain.WorkflowRunsDismissed{Path: d.Path, Reason: d.Reason}).Of(n) {
			tx.Exec(`UPDATE run_dismissals SET dismissed = dismissed + 1 WHERE seq = ?`, d.Since)
			return nil
		}
	}
	told, err := json.Marshal(n) //nolint:musttag // the twin's own, read back as it was written
	if err != nil {
		return fmt.Errorf("%w: a run not started: %w", projection.ErrFault, err)
	}
	s.noted = true
	tx.Exec(`INSERT INTO runs_not_started (seq, repo_id, sha, none, told) VALUES (?, ?, ?, ?, ?)`, s.ev.Seq, repo, n.SHA, n.None, string(told))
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
	s.db.Get(`SELECT last_run_number + 1 FROM workflows WHERE repo_id = ? AND path = ?`, []any{t.repo.ID, path}, &number)
	for _, run := range s.runs {
		if run.Repo == t.repo.FullName && run.Path == path {
			number++
		}
	}
	vars, err := orgproj.ActionsFor(s.db.Context(), s.db, orgproj.ActionsVariables, t.repo.ID)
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
	// `inputs` "is only available in … a workflow triggered by the workflow_dispatch event".
	inputs := workflowplan.Map()
	if t.inputs != nil {
		inputs = *t.inputs
	}
	return workflowplan.Context{GitHub: github, Inputs: inputs, Vars: workflowplan.Vars(have...)}, nil
}

// listens says that one of a file's triggers is for this one.
func (t trigger) listens(on []workflowfile.Trigger) (bool, error) {
	for _, o := range on {
		if o.Event == t.event && o.HasType(t.activity) {
			if t.admits == nil {
				return true, nil
			}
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
	text     string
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

// readWorkflow is a workflow file by its text.
func readWorkflow(db projection.DB, text string) (f *workflowFile) {
	err := projection.KeptBy(db, "workflow files", func() *readFiles { return &readFiles{} }, func(read *readFiles) error {
		if f = (*read)[text]; f != nil {
			return nil
		}
		f = &workflowFile{text: text}
		f.workflow, f.unread = workflowfile.Read([]byte(text))
		f.on, f.known = f.workflow.On, true
		if len(f.unread) > 0 {
			f.on, f.known = workflowfile.TriggersOf([]byte(text))
		}
		if len(*read) > maxFilesRead {
			clear(*read)
		}
		(*read)[text] = f
		return nil
	})
	if err != nil {
		panic(err) // as DB's own do
	}
	return f
}

// workflowsAt are the workflow files of a commit of a repository, by path.
func workflowsAt(db projection.DB, repo int64, sha string) []workflowAt {
	type file struct{ path, text string }
	var out []workflowAt
	for _, f := range projection.All(db, func(r *sql.Rows) (f file, err error) { return f, r.Scan(&f.path, &f.text) },
		`SELECT f.path, b.content FROM git_files f JOIN git_blobs b ON b.sha = f.blob_sha WHERE f.repo_id = ? AND f.sha = ? AND f.path > ? AND f.path < ? AND f.mode IN (?, ?) ORDER BY f.path`,
		repo, sha, workflowDir, workflowDir+"\U0010FFFF", string(gitmodel.ModeFile), string(gitmodel.ModeExec)) {
		if workflowPath.MatchString(f.path) {
			out = append(out, workflowAt{f.path, readWorkflow(db, f.text)})
		}
	}
	return out
}

// workflowsOf are those of a commit that no repository has, such as a test merge.
func workflowsOf(db projection.DB, c *gitmodel.Commit) []workflowAt {
	var out []workflowAt
	for _, path := range slices.Sorted(maps.Keys(c.Files)) {
		if mode := c.ModeOf(path); workflowPath.MatchString(path) && (mode == gitmodel.ModeFile || mode == gitmodel.ModeExec) {
			out = append(out, workflowAt{path, readWorkflow(db, c.Files[path])})
		}
	}
	return out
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
	if p.ByRun != 0 && (p.Event != eventWorkflowRun || !db.Has(`SELECT 1 FROM workflow_runs r JOIN workflows w ON w.id = r.workflow_id WHERE r.run_id = ? AND w.repo_id = ?`, p.ByRun, a.ID)) {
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
	if err := p.ValidJobs(); err != nil {
		return err
	}
	return p.Jobs.CheckEnvironments(p.Event, func(name string) (is string, policy prdomain.BranchPolicy) {
		db.Get(`SELECT name, policy FROM environments WHERE repo_id = ? AND name_key = ?`, []any{a.ID, key(name)}, &is, &policy)
		return is, policy
	})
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

// noteRun keeps that the twin started a run itself, whose hand it then is, or if somebody tells of
// one that it couldn't start, or that it was to start later, forgets that.
func noteRun(tx projection.Tx, ev eventlog.Event, repo int64, p prdomain.WorkflowRunRequested) (hand *string, err error) {
	if id, owed := owedID(tx.DB, ev); owed {
		tx.Exec(`INSERT INTO started_runs (repo_id, path, event, sha, branch, run_id) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO UPDATE SET run_id = excluded.run_id`,
			repo, p.Path, p.Event, p.SHA, p.Branch, ids.Child(ev.Seq, 2))
		tx.Get(`SELECT hand FROM owed WHERE id = ?`, []any{id}, &hand)
		return hand, nil
	}
	tx.ExecAll(`DELETE FROM runs_not_started WHERE id = (SELECT id FROM runs_not_started WHERE repo_id = ? AND sha = ? AND NOT none
		AND told ->> 'Path' = ? AND told ->> 'Event' = ? AND told ->> 'Branch' = ? ORDER BY id LIMIT 1)`, repo, p.SHA, p.Path, p.Event, p.Branch)
	return nil, toldHeld(tx, repo, p)
}
