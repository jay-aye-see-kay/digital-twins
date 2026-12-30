package prproj

import (
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The runner rules that run GitHub Actions' jobs (docs/actions.md#rules-that-run-jobs). The rules,
// and the jobs that aren't over, are the engine's rows (internal/engine/runners): here they are
// told of each job as it is queued, starts and ends, and what a rule has due becomes the report
// that a runner would make.

// RunnerRules is the module of the rules. It goes beside this one, which tells it of the jobs.
func RunnerRules(blobs blob.Source) projection.Module {
	return runners.Module(func(_ projection.DB, r runners.Rule[prdomain.JobOutcome]) error {
		return prdomain.CheckRunnerRule(blobs, r)
	})
}

func ruleJob(id int64) string { return strconv.FormatInt(id, 10) }

// jobOf is the job that a write makes or reports on, 0 for none.
func jobOf(ev eventlog.Event) int64 {
	switch p := ev.Payload.(type) {
	case prdomain.CheckRunCreated:
		return ev.Seq
	case prdomain.CheckRunUpdated:
		return p.Run
	}
	return 0
}

// tellRunners has the rules know what the write did to a job of the run, if it is about one: that
// it could be run now, that it runs or that it is over.
func tellRunners(tx projection.Tx, ev eventlog.Event, r prdomain.RunNow) {
	id := jobOf(ev)
	for place, j := range r.Jobs {
		if j.ID != id {
			continue
		}
		switch j.Status { //nolint:exhaustive // no runner gets one that is pending or waiting
		case prdomain.CheckQueued:
			n := prdomain.WorkflowRunNames{Repo: r.Repo, Attempt: r.Attempt}
			tx.Get(`SELECT w.path, wr.workflow_name, wr.event, COALESCE(s.head_branch, '') FROM workflow_runs wr JOIN workflows w ON w.id = wr.workflow_id JOIN check_suites s ON s.id = wr.suite_id WHERE wr.suite_id = ?`,
				[]any{r.Suite}, &n.Path, &n.Name, &n.Event, &n.Branch)
			runners.Wait(tx, ev.At, n.Offered(ruleJob(id), r.Plan[place-1]))
		case prdomain.CheckInProgress:
			runners.Start(tx, ev.At, ruleJob(id))
			stopRuled(tx, r, place)
		case prdomain.CheckCompleted:
			runners.Over(tx, ruleJob(id))
		}
	}
}

// stopRuled has the rule that runs a job end it as soon as its runner would, if that is told
// to stop, or if the job's time is up before its outcome.
func stopRuled(tx projection.Tx, r prdomain.RunNow, place int) {
	j := r.Jobs[place]
	if j.Status != prdomain.CheckInProgress {
		return
	}
	if due, ok := runners.Of[prdomain.JobOutcome](tx.DB, ruleJob(j.ID)); ok {
		if at, stops := (prdomain.Ruled{JobNow: j, Planned: r.Plan[place-1], Due: due}).StopsAt(); stops {
			runners.Stop(tx, at, ruleJob(j.ID))
		}
	}
}

// forgetGoneJobs has no rule say any more of the jobs that went with their run or repository.
func forgetGoneJobs(tx projection.Tx) {
	for _, j := range runners.Jobs[prdomain.JobOutcome](tx.DB) {
		if !tx.Has(`SELECT 1 FROM check_runs WHERE id = ?`, j.ID) {
			runners.Over(tx, j.ID)
		}
	}
}

// ruledReport is the report that a rule has a runner make next of a job, or why GitHub wouldn't
// have it. A job that can't end as its rule says fails, and its log says why.
func ruledReport(blobs blob.Source, db projection.DB, due runners.Due[prdomain.JobOutcome]) (prdomain.CheckRunUpdated, error) {
	var suite int64
	r := prdomain.Ruled{Due: due}
	db.Get(`SELECT suite_id, name FROM check_runs WHERE id = ?`, []any{due.Job}, &suite, &r.Name)
	run, _ := runNow(db, suite)
	for place, j := range run.Jobs {
		if ruleJob(j.ID) == due.Job {
			r.JobNow, r.Planned = j, run.Plan[place-1]
		}
	}
	taken := func(p prdomain.CheckRunUpdated) (prdomain.CheckRunUpdated, error) {
		p.Repo, p.Run = run.Repo, r.ID
		return p, checkCheckRunUpdated(blobs)(db, eventlog.Event{At: due.At, Actor: orgdomain.ActionsBot, Payload: p}, p)
	}
	up, err := taken(r.Reports())
	if err != nil && due.Ends {
		return taken(r.Fails(err))
	}
	return up, err
}

// rulesDue offers what the runner rules have due.
func rulesDue(blobs blob.Source) projection.Deadline {
	return func(db projection.DB, offer func(time.Time, eventlog.Draft) (goOn bool)) {
		live := func(due runners.Due[prdomain.JobOutcome]) (from time.Time, ok bool) {
			return from, !db.Has(`SELECT 1 FROM check_runs c JOIN repos r ON r.id = c.repo_id WHERE c.id = ? AND r.archived`, due.Job)
		}
		runners.Next(db, live, func(due runners.Due[prdomain.JobOutcome]) (goOn bool) {
			up, err := ruledReport(blobs, db, due)
			return err != nil || offer(due.At, eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: up})
		})
	}
}

// RuleHeld says why GitHub wouldn't have what a rule has due, "" if it would.
func RuleHeld(blobs blob.Source) func(projection.DB, runners.Due[prdomain.JobOutcome]) string {
	return func(db projection.DB, due runners.Due[prdomain.JobOutcome]) string {
		if _, err := ruledReport(blobs, db, due); err != nil {
			return err.Error()
		}
		return ""
	}
}
