package prdb

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Workflow runs that come a while after what they are for (card 346, workflow_run_delay,
// docs/consistency.md#workflow-runs). Until then there is no run, no check and nothing that is
// said to be missing, as on GitHub: the clock brings WorkflowRunsDue, and they follow it. What
// they are of is as it was when it happened.

func heldTables() []string {
	return []string{
		// The runs that a write was to start, by the write. No repository's deletion takes them, as
		// their time comes even so, and brings none.
		`CREATE TABLE held_runs (
		of INTEGER PRIMARY KEY,
		due TEXT NOT NULL,
		runs TEXT NOT NULL -- a JSON list of heldRun
	) STRICT`,
		`CREATE INDEX held_runs_due ON held_runs (due, of)`,
	}
}

// heldRun is a trigger as it was, and one workflow that may be for it.
type heldRun struct {
	Repo                   int64
	Event, Activity, Actor string
	SHA, Branch, Ref, From string
	Title, Unknown         string
	ByRun                  int64
	Known                  map[string]workflowplan.Value
	Path, Text             string
	Listens                bool // its filters let it
	Told                   bool // somebody told of the run meanwhile
}

// hold keeps a workflow's run for later, if it is for the trigger, and says whether runs wait. A
// dispatch's don't, as its answer can name the run, nor a schedule's, whose time is its own.
func (s *starting) hold(tx statedb.Tx, t trigger, f workflowAt) (held bool, err error) {
	var delay int64
	if tx.Get(`SELECT workflow_run_delay FROM consistency`, nil, &delay); delay == 0 ||
		slices.Contains([]string{workflowfile.EventDispatch, workflowfile.EventRepoDispatch, workflowfile.EventSchedule}, t.event) {
		return false, nil
	}
	listens, err := t.listens(f.on)
	if err == nil && !listens && (len(f.unread) == 0 || !t.mayBeFor(f, f.unread[0].Reason.Whose())) {
		return true, nil
	}
	run := heldRun{
		Repo: t.repo.ID, Event: t.event, Activity: t.activity, Actor: t.actor, SHA: t.sha, Branch: t.branch, Ref: t.ref, From: t.from, Title: t.title, Unknown: t.unknown, ByRun: t.byRun,
		Known: t.known(), Path: f.path, Text: f.text, Listens: listens,
	}
	if err != nil { // whether it does is unknown, which is said as anything else that is
		run.Listens, run.Unknown = true, err.Error()
	}
	var all []heldRun
	tx.Get(`SELECT runs FROM held_runs WHERE of = ?`, []any{s.write.Seq}, statedb.ScanJSON(&all))
	runs, err := json.Marshal(append(all, run)) //nolint:musttag // the twin's own, read back as it was written
	if err != nil {
		return true, fmt.Errorf("%w: runs that wait: %w", statedb.ErrFault, err)
	}
	tx.Exec(`INSERT INTO held_runs (of, due, runs) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET runs = excluded.runs`,
		s.write.Seq, statedb.FormatTime(s.write.At.Add(time.Duration(delay)*time.Second)), string(runs))
	return true, nil
}

// release starts the runs of a write whose time has come, of the workflows that are still on.
func (s *starting) release(tx statedb.Tx, p prdomain.WorkflowRunsDue) error {
	var runs []heldRun
	tx.Get(`DELETE FROM held_runs WHERE of = ? RETURNING runs`, []any{p.Of}, statedb.ScanJSON(&runs))
	for _, r := range runs {
		if r.Told || !orgdb.StartsRuns(tx.DB, r.Repo) || workflowOff(tx.DB, r.Repo, r.Path) {
			continue
		}
		repo, _ := orgdb.RepoAt(tx.DB, r.Repo)
		if err := s.startFile(tx, trigger{
			repo: repo, event: r.Event, activity: r.Activity, actor: r.Actor, sha: r.SHA, branch: r.Branch, ref: r.Ref, from: r.From, title: r.Title, unknown: r.Unknown, byRun: r.ByRun,
			admits: func(workflowfile.Trigger) (bool, error) { return r.Listens, nil },
			known:  func() map[string]workflowplan.Value { return r.Known },
		}, workflowAt{r.Path, readWorkflow(tx.DB, r.Text)}); err != nil {
			return err
		}
	}
	return nil
}

// toldHeld has a run that somebody tells of not be started as well.
func toldHeld(tx statedb.Tx, repo int64, p prdomain.WorkflowRunRequested) error {
	for _, of := range statedb.All(tx.DB, scanOne[int64], `SELECT of FROM held_runs ORDER BY of`) {
		var runs []heldRun
		tx.Get(`SELECT runs FROM held_runs WHERE of = ?`, []any{of}, statedb.ScanJSON(&runs))
		i := slices.IndexFunc(runs, func(r heldRun) bool {
			return !r.Told && r.Repo == repo && r.Path == p.Path && r.Event == p.Event && r.SHA == p.SHA && r.Branch == p.Branch
		})
		if i < 0 {
			continue
		}
		runs[i].Told = true
		all, err := json.Marshal(runs) //nolint:musttag // as above
		if err != nil {
			return fmt.Errorf("%w: runs that wait: %w", statedb.ErrFault, err)
		}
		tx.Exec(`UPDATE held_runs SET runs = ? WHERE of = ?`, string(all), of)
		return nil
	}
	return nil
}

// heldDue offers the runs that wait.
func heldDue(db statedb.DB, _ time.Time, offer func(time.Time, func() write.Draft) (goOn bool)) {
	var due time.Time
	var p prdomain.WorkflowRunsDue
	for i := 0; db.Get(`SELECT of, due FROM held_runs ORDER BY due, of LIMIT 1 OFFSET ?`, []any{i}, &p.Of, statedb.ScanTime(&due)); i++ {
		if !offer(due, func() write.Draft { return write.Draft{Actor: orgdomain.ActionsBot, Payload: p} }) {
			return
		}
	}
}

var errNoneHeld = errors.New("no workflow runs wait for their time")

// onlyActions refuses what only GitHub Actions says, which is the twin.
func onlyActions(w write.Write) error {
	if !orgdomain.IsActions(w.Actor) {
		return fmt.Errorf("%w: a %s by %q: only %s makes one", write.ErrNotAllowed, w.Type(), w.Actor, orgdomain.ActionsBot)
	}
	return nil
}

func checkWorkflowRunsDue(db statedb.DB, w write.Write, p prdomain.WorkflowRunsDue) error {
	if err := onlyActions(w); err != nil {
		return err
	}
	var due time.Time
	if !db.Get(`SELECT due FROM held_runs WHERE of = ?`, []any{p.Of}, statedb.ScanTime(&due)) {
		return fmt.Errorf("%w: %w: event %d", write.ErrReference, errNoneHeld, p.Of)
	}
	if w.At.Before(due) {
		return fmt.Errorf("%w: the workflow runs of event %d aren't due before %s", write.ErrInvalid, p.Of, due.Format(time.RFC3339))
	}
	return nil
}
