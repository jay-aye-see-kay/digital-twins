package twin

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// JobToken gives a job of a workflow run its token (docs/actions.md#job-tokens), as GitHub
// does when a runner takes it: a job_token_issued event. token is its string, "" for one
// drawn from the seeded source. It is the control plane's: no API of GitHub's gives one.
//
// A job that isn't there is eventlog.ErrReference, one that isn't running
// prdomain.ErrJobNotRunning, and one that has its token eventlog.ErrExists.
func (t *Twin) JobToken(ctx context.Context, job int64, token string) (g orgproj.Grant, repo string, err error) {
	err = t.Exclusive(func() error {
		repo, err = t.pulls.RepoOfJob(ctx, job)
		if errors.Is(err, prproj.ErrNotFound) {
			return fmt.Errorf("%w: job %d", eventlog.ErrReference, job)
		}
		if err != nil {
			return fmt.Errorf("the job's repository: %w", err)
		}
		if token == "" {
			if token, err = t.Draws().Token(ctx); err != nil {
				return err
			}
		}
		if _, _, err := t.held.Do(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.JobTokenIssued{Repo: repo, Job: job, Token: token}}); err != nil {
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

// JobHandOff is a job of a workflow run as a runner is handed it, by the job's ID
// (docs/actions.md#handing-a-job-to-a-runner). What the run began with isn't in the state
// yet: tasks/ready/406-actions-runs.md.
func (*Twin) JobHandOff(_ context.Context, job int64) (prdomain.JobHandOff, error) {
	return prdomain.JobHandOff{}, fmt.Errorf("%w: hand job %d to a runner (406)", ErrNotYet, job)
}
