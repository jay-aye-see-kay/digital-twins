package twin

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// JobArtifact has a job of a workflow run that runs leave an artifact, whose archive is data
// (docs/actions.md#artifacts): a report of the job's (check_run_updated) with nothing else
// in it. It is the control plane's: no API of GitHub's makes one.
//
// A job that isn't there is eventlog.ErrReference, and what the log refuses
// eventlog.ErrInvalid: then nothing is stored either.
func (t *Twin) JobArtifact(ctx context.Context, job int64, a prdomain.JobArtifact, data []byte) (made prproj.Artifact, repo string, err error) {
	ref := blob.NewRef(data)
	a.Zip = &ref
	store, err := t.Blobs()
	switch {
	case err == nil:
		_, withdraw := store.Offer(data)
		defer withdraw()
	case !errors.Is(err, engine.ErrNoBlobs):
		return prproj.Artifact{}, "", err //nolint:wrapcheck // the twin's own, and says so
	}
	err = t.Exclusive(func() error {
		repo, err = t.pulls.RepoOfJob(ctx, job)
		if errors.Is(err, prproj.ErrNotFound) {
			return fmt.Errorf("%w: job %d", eventlog.ErrReference, job)
		}
		if err != nil {
			return fmt.Errorf("the job's repository: %w", err)
		}
		done, _, err := t.held.Do(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{Repo: repo, Run: job, Artifacts: []prdomain.JobArtifact{a}}})
		if err != nil {
			return err //nolint:wrapcheck // it names the event
		}
		if made, err = t.pulls.ArtifactFile(ctx, ids.Child(done[0].Seq, 1)); err != nil {
			return fmt.Errorf("the artifact just made: %w", err)
		}
		return nil
	})
	return made, repo, err //nolint:wrapcheck // as above
}

// RunArtifacts are the artifacts of the workflow run that a job is of, the newest first,
// for the job's runner. A job that isn't there is eventlog.ErrReference.
func (t *Twin) RunArtifacts(ctx context.Context, job int64) (out []prproj.Artifact, err error) {
	err = t.Exclusive(func() error {
		if _, err := t.pulls.RepoOfJob(ctx, job); errors.Is(err, prproj.ErrNotFound) {
			return fmt.Errorf("%w: job %d", eventlog.ErrReference, job)
		} else if err != nil {
			return fmt.Errorf("the job's repository: %w", err)
		}
		out, err = t.pulls.ArtifactsOfRunOf(ctx, job)
		return err //nolint:wrapcheck // it says what it read
	})
	if err != nil {
		return nil, fmt.Errorf("the artifacts of the run of job %d: %w", job, err)
	}
	return out, nil
}
