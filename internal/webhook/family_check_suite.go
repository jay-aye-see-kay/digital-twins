package webhook

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// checkSuite is the check_suite event. requested and rerequested go to the
// suite's App alone; completed to every App that may read the repository's
// checks, whoever's the suite is.
func checkSuite() Family {
	causes := map[eventlog.Type]Rule{
		prdomain.TypeCheckSuiteCreated: after(func(ctx context.Context, t *Tick, _ prdomain.CheckSuiteCreated) error {
			return t.oweSuitesMade(ctx, checkOwnSuite)
		}),
		prdomain.TypeCheckRunCreated: suiteCompleted(func(ctx context.Context, t *Tick, p prdomain.CheckRunCreated) (prproj.CheckSuiteState, error) {
			if p.CheckSuite != 0 { // a GitHub Actions job names its suite
				return t.Pulls.CheckSuiteState(ctx, p.CheckSuite)
			}
			repo, err := t.Orgs.RepoID(ctx, p.Repo)
			if err != nil {
				return prproj.CheckSuiteState{}, fmt.Errorf("the run's repository: %w", err)
			}
			return t.Pulls.CheckSuiteStateFor(ctx, repo, strings.TrimSuffix(t.Event.Actor, orgdomain.BotSuffix), p.HeadSHA)
		}, func(t *Tick, p prdomain.CheckRunCreated) (int64, bool) { return t.Event.Seq, p.Conclusion != "" }),
		prdomain.TypeCheckRunUpdated: suiteCompleted(func(ctx context.Context, t *Tick, p prdomain.CheckRunUpdated) (prproj.CheckSuiteState, error) {
			run, err := t.checkRunState(ctx, p.Run)
			if err != nil {
				return prproj.CheckSuiteState{}, err
			}
			return t.Pulls.CheckSuiteState(ctx, run.SuiteID)
		}, func(_ *Tick, p prdomain.CheckRunUpdated) (int64, bool) { return p.Run, completes(p) }),
		// Of the moment before, as in the published samples: a completed suite,
		// with its conclusion (open question W34).
		prdomain.TypeCheckSuiteRerequested: before(func(ctx context.Context, t *Tick, p prdomain.CheckSuiteRerequested) (After, error) {
			suite, err := t.Pulls.CheckSuiteState(ctx, p.Suite)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.event, err)
			}
			return nil, t.Owe(ctx, Notice{Action: rerequested, To: Repository(suite.RepoID).Only(suite.AppID).Writing(), About: AboutCheck{ID: suite.ID}})
		}),
		prdomain.TypeRefCreated:     suiteless(func(p prdomain.RefCreated) (string, string) { return p.Repo, p.Ref }),
		prdomain.TypeRefUpdated:     suiteless(func(p prdomain.RefUpdated) (string, string) { return p.Repo, p.Ref }),
		prdomain.TypeCommitReverted: suiteless(func(p prdomain.CommitReverted) (string, string) { return p.Repo, gitmodel.HeadsPrefix + p.Branch }),
	}
	// Whatever is a push to the checks API, a type added later included.
	for _, p := range new(prdomain.Domain).Payloads() {
		if _, _, _, pushes := prdomain.PushOf(p); pushes {
			causes[p.EventType()] = after(func(ctx context.Context, t *Tick, _ eventlog.Payload) error {
				return t.oweSuitesMade(ctx, "")
			})
		}
		if prdomain.MovesQueues(p) {
			also(causes, p.EventType(), groupsMoved(func(ctx context.Context, t *Tick, g groupMoves) error {
				for _, made := range g.made {
					if err := t.oweNoSuites(ctx, g.repo, strings.TrimPrefix(made.HeadRef, gitmodel.HeadsPrefix), orgdomain.MergeQueueBot); err != nil {
						return err
					}
				}
				return nil
			}))
		}
	}
	return Family{Event: "check_suite", Causes: causes}
}

// oweSuitesMade owes requested to the App of each suite the event made.
func (t *Tick) oweSuitesMade(ctx context.Context, withheld string) error {
	made, err := t.Pulls.CheckSuitesMadeBy(ctx, t.Event.Seq)
	if err != nil {
		return fmt.Errorf("%s: %w", t.event, err)
	}
	for _, s := range made {
		if err := t.Owe(ctx, Notice{Action: "requested", To: Repository(s.RepoID).Only(s.AppID).Writing(), About: AboutCheck{ID: s.ID}, Withheld: withheld}); err != nil {
			return err
		}
	}
	return nil
}

// suiteCompleted is the rule of a run's events: completed, if the suite's
// status, which follows from its runs, becomes so. earlier is the run's suite as
// it was, ErrNotFound for none; ran is the run, and whether the event completes
// it. A run that makes its suite owes requested too.
func suiteCompleted[P eventlog.Payload](earlier func(context.Context, *Tick, P) (prproj.CheckSuiteState, error), ran func(*Tick, P) (int64, bool)) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		was, err := earlier(ctx, t, p)
		if err != nil && !errors.Is(err, prproj.ErrNotFound) {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		return func(ctx context.Context) error {
			if err := t.oweSuitesMade(ctx, checkOwnSuite); err != nil {
				return err
			}
			id, completes := ran(t, p)
			run, err := t.checkRunState(ctx, id)
			if err != nil {
				return err
			}
			now, err := t.Pulls.CheckSuiteState(ctx, run.SuiteID)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			n := Notice{Action: completed, To: Repository(now.RepoID), About: AboutCheck{ID: now.ID}}
			switch {
			case now.Status != prdomain.CheckCompleted:
				return nil
			case was.Status == prdomain.CheckCompleted && !completes:
				return nil // a report on a run of a suite that had completed
			case was.Status == prdomain.CheckCompleted:
				n.Withheld = checkAgain
			}
			return t.Owe(ctx, n)
		}, nil
	})
}

// suiteless is the rule of an event that puts a branch at a commit and isn't a
// push to the checks API (prdomain.PushOf): it withholds requested from each
// App that a push would have made a suite for.
func suiteless[P eventlog.Payload](of func(P) (repo, ref string)) Rule {
	return after(func(ctx context.Context, t *Tick, p P) error {
		repo, ref := of(p)
		branch, ok := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
		if !ok {
			return nil
		}
		id, err := t.Orgs.RepoID(ctx, repo)
		if err != nil {
			return fmt.Errorf("%s: %w", t.event, err)
		}
		return t.oweNoSuites(ctx, id, branch, "")
	})
}

// oweNoSuites withholds requested from each App that a push to the branch would have
// made a suite for. sender is who moved it, "" for the event's actor.
func (t *Tick) oweNoSuites(ctx context.Context, repo int64, branch, sender string) error {
	apps, err := t.Pulls.AppsWithoutSuite(ctx, repo, branch)
	if err != nil {
		return fmt.Errorf("%s: %w", t.event, err)
	}
	for _, app := range apps {
		if err := t.Owe(ctx, Notice{Action: "requested", To: Repository(repo).Only(app).Writing(), Sender: sender, Withheld: checkNoSuite}); err != nil {
			return err
		}
	}
	return nil
}
