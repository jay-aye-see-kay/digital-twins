package twin

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// JobToken gives a job of a workflow run its token (docs/actions.md#job-tokens), as GitHub
// does when a runner takes it: a job_token_issued write. token is its string, "" for one
// drawn from the seeded source. It is the control plane's: no API of GitHub's gives one.
//
// A job that isn't there is write.ErrReference, one that isn't running
// prdomain.ErrJobNotRunning, and one that has its token write.ErrExists.
func (t *Twin) JobToken(ctx context.Context, job int64, token string) (g orgdb.Grant, repo string, err error) {
	err = t.Exclusive(func() error {
		repo, err = t.pulls.RepoOfJob(ctx, job)
		if errors.Is(err, prdb.ErrNotFound) {
			return fmt.Errorf("%w: job %d", write.ErrReference, job)
		}
		if err != nil {
			return fmt.Errorf("the job's repository: %w", err)
		}
		if token == "" {
			if token, err = t.Draws().Token(ctx); err != nil {
				return err
			}
		}
		if _, _, err := t.held.Do(write.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.JobTokenIssued{Repo: repo, Job: job, Token: token}}); err != nil {
			return err //nolint:wrapcheck // it names the event
		}
		c, err := t.reader.CredentialForToken(ctx, token)
		if err != nil {
			return fmt.Errorf("the token just made: %w", err)
		}
		g = *c.Installation
		return nil
	})
	return g, repo, err
}

// JobHandOff is a job of a workflow run as a runner is handed it (prdb.JobHandOff).
func (t *Twin) JobHandOff(ctx context.Context, job int64) (out prdomain.JobHandOff, err error) {
	err = t.Exclusive(func() error {
		return t.state.Ask(ctx, func(db statedb.DB) error { //nolint:contextcheck // the DB has the context
			out, err = prdb.JobHandOff(db, job)
			return err //nolint:wrapcheck // as above
		})
	})
	if err != nil {
		return prdomain.JobHandOff{}, fmt.Errorf("hand job %d to a runner: %w", job, err)
	}
	return out, nil
}
