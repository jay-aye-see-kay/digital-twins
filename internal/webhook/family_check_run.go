package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AboutCheck is what a check_run or check_suite payload is about: the run or
// the suite, by its ID, from which the renderer finds the rest.
type AboutCheck struct {
	ID int64
	// Identifier is requested_action's: the button's, as its App named it.
	Identifier string
}

// Actions that more than one event has.
const (
	created     = "created"
	deleted     = "deleted"
	completed   = "completed"
	rerequested = "rerequested"
)

// Why the twin can't make a check_run or check_suite delivery.
const (
	checkBornComplete = "whether a check run created already completed sends completed as well as created isn't documented (open question W6)"
	checkOwnSuite     = "whether a suite its App makes itself, by asking or by its first run, sends it requested isn't documented (open question W13)"
	checkAgain        = "whether a check run or suite that had completed is announced again as a run of it completes isn't documented (open question W35)"
	checkNoSuite      = "whether a branch made or moved other than by a push, at a commit the App has no suite for, makes one isn't documented, and here it doesn't (open question W36)"
)

// checkRun is the check_run event. created and completed go to every App that
// may read the repository's checks, whoever made the run; rerequested and
// requested_action to the run's App alone. A run that starts, or reports
// output, is not announced: GitHub has no action for it.
func checkRun() Family {
	return Family{Event: "check_run", Causes: map[eventlog.Type]Rule{
		prdomain.TypeCheckRunCreated: after(func(ctx context.Context, t *Tick, p prdomain.CheckRunCreated) error {
			run, err := t.checkRunState(ctx, t.Event.Seq)
			if err != nil {
				return err
			}
			to := Repository(run.RepoID)
			if p.CopyOf != 0 {
				return t.Owe(ctx, Notice{Action: created, To: to, Withheld: jobCopied})
			}
			if err := t.Owe(ctx, Notice{Action: created, To: to, About: AboutCheck{ID: run.ID}}); err != nil {
				return err
			}
			if run.Status != prdomain.CheckCompleted {
				return nil
			}
			return t.Owe(ctx, Notice{Action: completed, To: to, Withheld: checkBornComplete})
		}),
		prdomain.TypeCheckRunUpdated: before(func(ctx context.Context, t *Tick, p prdomain.CheckRunUpdated) (After, error) {
			was, err := t.checkRunState(ctx, p.Run)
			if err != nil {
				return nil, err
			}
			n := Notice{Action: completed, To: Repository(was.RepoID), About: AboutCheck{ID: p.Run}}
			switch {
			case !completes(p):
				return nil, nil
			case was.Status == prdomain.CheckCompleted:
				n.Withheld = checkAgain
			}
			return func(ctx context.Context) error { return t.Owe(ctx, n) }, nil
		}),
		// Of the moment before, as in the published samples: the suite in it is
		// still completed (open question W34).
		prdomain.TypeCheckRunRerequested: before(func(ctx context.Context, t *Tick, p prdomain.CheckRunRerequested) (After, error) {
			return nil, t.oweRunsApp(ctx, rerequested, AboutCheck{ID: p.Run})
		}),
		prdomain.TypeCheckRunActionRequested: after(func(ctx context.Context, t *Tick, p prdomain.CheckRunActionRequested) error {
			return t.oweRunsApp(ctx, "requested_action", AboutCheck{ID: p.Run, Identifier: p.Identifier})
		}),
	}}
}

// completes reports whether an update says its run is completed, which the
// domain takes only with a conclusion, given now or before.
func completes(p prdomain.CheckRunUpdated) bool {
	return p.Conclusion != "" || p.Status == prdomain.CheckCompleted
}

func (t *Tick) checkRunState(ctx context.Context, id int64) (prproj.CheckRunState, error) {
	run, err := t.Pulls.CheckRunState(ctx, id)
	if err != nil {
		return run, fmt.Errorf("%s: %w", t.event, err)
	}
	return run, nil
}

// oweRunsApp owes a notice about a run to the App that made it.
func (t *Tick) oweRunsApp(ctx context.Context, action string, about AboutCheck) error {
	run, err := t.checkRunState(ctx, about.ID)
	if err != nil {
		return err
	}
	return t.Owe(ctx, Notice{Action: action, To: Repository(run.RepoID).Only(run.AppID).Writing(), About: about})
}
