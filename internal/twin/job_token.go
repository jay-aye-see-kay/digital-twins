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
		if _, err := t.held.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.JobTokenIssued{Repo: repo, Job: job, Token: token}}); err != nil {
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
// (docs/actions.md#handing-a-job-to-a-runner). It reads, and appends nothing.
//
// A job that isn't there is eventlog.ErrReference, and one of a run that the twin didn't
// start itself prdomain.ErrContextsUntold.
func (t *Twin) JobHandOff(ctx context.Context, job int64) (out prdomain.JobHandOff, err error) {
	err = t.Exclusive(func() error {
		repo, err := t.pulls.RepoOfJob(ctx, job)
		if errors.Is(err, prproj.ErrNotFound) {
			return fmt.Errorf("%w: job %d", eventlog.ErrReference, job)
		}
		if err != nil {
			return fmt.Errorf("the job's repository: %w", err)
		}
		for _, d := range t.held.Domains() {
			if pulls, ok := d.(*prdomain.Domain); ok {
				out, err = pulls.HandOff(repo, job)
				return err //nolint:wrapcheck // it names the job
			}
		}
		return fmt.Errorf("%w: no domain has jobs", eventlog.ErrReference)
	})
	if err != nil {
		return prdomain.JobHandOff{}, fmt.Errorf("hand job %d to a runner: %w", job, err)
	}
	return out, nil
}
