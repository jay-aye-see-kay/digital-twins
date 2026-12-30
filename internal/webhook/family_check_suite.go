package webhook

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// checkSuite is the check_suite event. requested and rerequested go to the
// suite's App alone; completed to every App that may read the repository's
// checks, whoever's the suite is.
func checkSuite(known []write.Payload) Family {
	causes := map[write.Type]Rule{
		prdomain.TypeCheckSuiteCreated: after(func(ctx context.Context, c *Cause, _ prdomain.CheckSuiteCreated) error {
			return c.oweSuitesMade(ctx, checkOwnSuite)
		}),
		prdomain.TypeCheckRunCreated: suiteCompleted(func(ctx context.Context, c *Cause, p prdomain.CheckRunCreated) (prdb.CheckSuiteState, error) {
			if p.CheckSuite != 0 { // a GitHub Actions job names its suite
				return c.Pulls.CheckSuiteState(ctx, p.CheckSuite)
			}
			repo, err := c.Orgs.RepoID(ctx, p.Repo)
			if err != nil {
				return prdb.CheckSuiteState{}, fmt.Errorf("the run's repository: %w", err)
			}
			return c.Pulls.CheckSuiteStateFor(ctx, repo, strings.TrimSuffix(c.Write.Actor, orgdomain.BotSuffix), p.HeadSHA)
		}, func(c *Cause, p prdomain.CheckRunCreated) (int64, bool) { return c.Write.Seq, p.Conclusion != "" }),
		prdomain.TypeCheckRunUpdated: suiteCompleted(func(ctx context.Context, c *Cause, p prdomain.CheckRunUpdated) (prdb.CheckSuiteState, error) {
			run, err := c.checkRunState(ctx, p.Run)
			if err != nil {
				return prdb.CheckSuiteState{}, err
			}
			return c.Pulls.CheckSuiteState(ctx, run.SuiteID)
		}, func(_ *Cause, p prdomain.CheckRunUpdated) (int64, bool) { return p.Run, completes(p) }),
		// Of the moment before, as in the published samples: a completed suite,
		// with its conclusion (open question W34).
		prdomain.TypeCheckSuiteRerequested: before(func(ctx context.Context, c *Cause, p prdomain.CheckSuiteRerequested) (After, error) {
			suite, err := c.Pulls.CheckSuiteState(ctx, p.Suite)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.event, err)
			}
			return nil, c.Owe(ctx, Notice{Action: rerequested, To: Repository(suite.RepoID).Only(suite.AppID).Writing(), About: AboutCheck{ID: suite.ID}})
		}),
		prdomain.TypeRefCreated:     suiteless(func(p prdomain.RefCreated) (string, string) { return p.Repo, p.Ref }),
		prdomain.TypeRefUpdated:     suiteless(func(p prdomain.RefUpdated) (string, string) { return p.Repo, p.Ref }),
		prdomain.TypeCommitReverted: suiteless(func(p prdomain.CommitReverted) (string, string) { return p.Repo, gitmodel.HeadsPrefix + p.Branch }),
	}
	// Whatever is a push to the checks API, a type added later included.
	for _, p := range known {
		if _, _, _, pushes := prdomain.PushOf(p); pushes {
			causes[p.WriteType()] = after(func(ctx context.Context, c *Cause, _ write.Payload) error {
				return c.oweSuitesMade(ctx, "")
			})
		}
		if prdomain.MovesQueues(p) {
			also(causes, p.WriteType(), groupsMoved(func(ctx context.Context, c *Cause, g groupMoves) error {
				for _, made := range g.made {
					if err := c.oweNoSuites(ctx, g.repo, strings.TrimPrefix(made.HeadRef, gitmodel.HeadsPrefix), orgdomain.MergeQueueBot); err != nil {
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
func (c *Cause) oweSuitesMade(ctx context.Context, withheld string) error {
	made, err := c.Pulls.CheckSuitesMadeBy(ctx, c.Write.Seq)
	if err != nil {
		return fmt.Errorf("%s: %w", c.event, err)
	}
	for _, s := range made {
		if err := c.Owe(ctx, Notice{Action: "requested", To: Repository(s.RepoID).Only(s.AppID).Writing(), About: AboutCheck{ID: s.ID}, Withheld: withheld}); err != nil {
			return err
		}
	}
	return nil
}

// suiteCompleted is the rule of a run's events: completed, if the suite's
// status, which follows from its runs, becomes so. earlier is the run's suite as
// it was, ErrNotFound for none; ran is the run, and whether the event completes
// it. A run that makes its suite owes requested too.
func suiteCompleted[P write.Payload](earlier func(context.Context, *Cause, P) (prdb.CheckSuiteState, error), ran func(*Cause, P) (int64, bool)) Rule {
	return before(func(ctx context.Context, c *Cause, p P) (After, error) {
		was, err := earlier(ctx, c, p)
		if err != nil && !errors.Is(err, prdb.ErrNotFound) {
			return nil, fmt.Errorf("%s: %w", c.event, err)
		}
		return func(ctx context.Context) error {
			if err := c.oweSuitesMade(ctx, checkOwnSuite); err != nil {
				return err
			}
			id, completes := ran(c, p)
			run, err := c.checkRunState(ctx, id)
			if err != nil {
				return err
			}
			now, err := c.Pulls.CheckSuiteState(ctx, run.SuiteID)
			if err != nil {
				return fmt.Errorf("%s: %w", c.event, err)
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
			return c.Owe(ctx, n)
		}, nil
	})
}

// suiteless is the rule of an event that puts a branch at a commit and isn't a
// push to the checks API (prdomain.PushOf): it withholds requested from each
// App that a push would have made a suite for.
func suiteless[P write.Payload](of func(P) (repo, ref string)) Rule {
	return after(func(ctx context.Context, c *Cause, p P) error {
		repo, ref := of(p)
		branch, ok := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
		if !ok {
			return nil
		}
		id, err := c.Orgs.RepoID(ctx, repo)
		if err != nil {
			return fmt.Errorf("%s: %w", c.event, err)
		}
		return c.oweNoSuites(ctx, id, branch, "")
	})
}

// oweNoSuites withholds requested from each App that a push to the branch would have
// made a suite for. sender is who moved it, "" for the write's actor.
func (c *Cause) oweNoSuites(ctx context.Context, repo int64, branch, sender string) error {
	apps, err := c.Pulls.AppsWithoutSuite(ctx, repo, branch)
	if err != nil {
		return fmt.Errorf("%s: %w", c.event, err)
	}
	for _, app := range apps {
		if err := c.Owe(ctx, Notice{Action: "requested", To: Repository(repo).Only(app).Writing(), Sender: sender, Withheld: checkNoSuite}); err != nil {
			return err
		}
	}
	return nil
}
