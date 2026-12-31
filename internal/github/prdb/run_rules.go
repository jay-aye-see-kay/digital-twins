package prdb

import (
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The runner rules that run GitHub Actions' jobs (docs/actions.md#rules-that-run-jobs). The rules,
// and the jobs that aren't over, are the engine's rows (internal/engine/runners): here they are
// told of each job as it is queued, starts and ends, and what a rule has due becomes the report
// that a runner would make.

// RunnerRules is the module of the rules. It goes beside this one, which tells it of the jobs.
func RunnerRules() statedb.Module {
	return runners.Module(func(db statedb.DB, r runners.Rule[prdomain.JobOutcome]) error {
		return prdomain.CheckRunnerRule(blob.In(db), r)
	})
}

func ruleJob(id int64) string { return strconv.FormatInt(id, 10) }

// jobOf is the job that a write makes or reports on, 0 for none.
func jobOf(w write.Write) int64 {
	switch p := w.Payload.(type) {
	case prdomain.CheckRunCreated:
		return w.Seq
	case prdomain.CheckRunUpdated:
		return p.Run
	}
	return 0
}

// tellRunners has the rules know what the write did to a job of the run, if it is about one: that
// it could be run now, that it runs or that it is over.
func tellRunners(tx statedb.Tx, w write.Write, r prdomain.RunNow) {
	id := jobOf(w)
	for place, j := range r.Jobs {
		if j.ID != id {
			continue
		}
		switch j.Status { //nolint:exhaustive // no runner gets one that is pending or waiting
		case prdomain.CheckQueued:
			n := prdomain.WorkflowRunNames{Repo: r.Repo, Attempt: r.Attempt}
			tx.Get(`SELECT w.path, wr.workflow_name, wr.event, COALESCE(s.head_branch, '') FROM workflow_runs wr JOIN workflows w ON w.id = wr.workflow_id JOIN check_suites s ON s.id = wr.suite_id WHERE wr.suite_id = ?`,
				[]any{r.Suite}, &n.Path, &n.Name, &n.Event, &n.Branch)
			runners.Wait(tx, w.At, n.Offered(ruleJob(id), r.Plan[place-1]))
		case prdomain.CheckInProgress:
			runners.Start(tx, w.At, ruleJob(id))
			stopRuled(tx, r, place)
		case prdomain.CheckCompleted:
			runners.Over(tx, ruleJob(id))
		}
	}
}

// stopRuled has the rule that runs a job end it as soon as its runner would, if that is told
// to stop, or if the job's time is up before its outcome.
func stopRuled(tx statedb.Tx, r prdomain.RunNow, place int) {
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
func forgetGoneJobs(tx statedb.Tx) {
	for _, j := range runners.Jobs[prdomain.JobOutcome](tx.DB) {
		if !tx.Has(`SELECT 1 FROM check_runs WHERE id = ?`, j.ID) {
			runners.Over(tx, j.ID)
		}
	}
}

// ruledJob is a job that a rule has something due of, and its run.
func ruledJob(db statedb.DB, due runners.Due[prdomain.JobOutcome]) (r prdomain.Ruled, run prdomain.RunNow) {
	var suite int64
	r.Due = due
	db.Get(`SELECT suite_id, name FROM check_runs WHERE id = ?`, []any{due.Job}, &suite, &r.Name)
	run, _ = runNow(db, suite, due.At)
	r.Repo = run.Repo
	for place, j := range run.Jobs {
		if ruleJob(j.ID) == due.Job {
			r.JobNow, r.Planned = j, run.Plan[place-1]
		}
	}
	return r, run
}

// ruledReport is the report that a rule has a runner make next of a job, or why GitHub wouldn't
// have it. A job that can't end as its rule says fails, and its log says why.
func ruledReport(db statedb.DB, due runners.Due[prdomain.JobOutcome]) (prdomain.CheckRunUpdated, error) {
	r, run := ruledJob(db, due)
	taken := func(p prdomain.CheckRunUpdated) (prdomain.CheckRunUpdated, error) {
		return p, checkReport(db, write.Write{At: due.At, Actor: orgdomain.ActionsBot, Payload: p}, p, &run)
	}
	up, err := taken(r.Reports())
	if err != nil && due.Ends {
		return taken(r.Fails(err))
	}
	return up, err
}

// rulesDue offers what the runner rules have due. A start in a repository that isn't archived is
// always taken. An end may not be, or not as the rule has it.
func rulesDue(db statedb.DB, until time.Time, offer func(time.Time, func() write.Draft) (goOn bool)) {
	live := func(due runners.Due[prdomain.JobOutcome]) (from time.Time, ok bool) {
		return from, !db.Has(`SELECT 1 FROM check_runs c JOIN repos r ON r.id = c.repo_id WHERE c.id = ? AND r.archived`, due.Job)
	}
	by := func(up prdomain.CheckRunUpdated) write.Draft {
		return write.Draft{Actor: orgdomain.ActionsBot, Payload: up}
	}
	runners.Next(db, until, live, func(due runners.Due[prdomain.JobOutcome]) (goOn bool) {
		if !due.Ends {
			return offer(due.At, func() write.Draft {
				job, _ := ruledJob(db, due)
				return by(job.Reports())
			})
		}
		up, err := ruledReport(db, due)
		return err != nil || offer(due.At, func() write.Draft { return by(up) })
	})
}

// RuleHeld says why GitHub wouldn't have what a rule has due, "" if it would.
func RuleHeld(db statedb.DB, due runners.Due[prdomain.JobOutcome]) string {
	if _, err := ruledReport(db, due); err != nil {
		return err.Error()
	}
	return ""
}
