package builddomain

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TypeStepsUploaded is the event type of StepsUploaded.
const TypeStepsUploaded eventlog.Type = "steps_uploaded"

// StepsUploaded is a job that runs adding steps to its build, as
// `buildkite-agent pipeline upload` does. They go in right after the job's step.
type StepsUploaded struct {
	JobRef

	// Definition is the document as it was uploaded, which an agent sends as JSON with
	// the variables put in. It can be YAML, as a pipeline's configuration.
	Definition string `json:"definition"`
	// Replace takes away the rest of the build's jobs, those that jobs.State.Pending
	// has, before it adds these.
	Replace bool `json:"replace,omitempty"`
}

// EventType implements eventlog.Payload.
func (StepsUploaded) EventType() eventlog.Type { return TypeStepsUploaded }

func (p StepsUploaded) check(d *Domain, ev eventlog.Event) error {
	b, j, err := d.reported(ev, p.JobRef, "uploading steps", working()...)
	if err != nil {
		return err
	}
	if b.past(ev.At) {
		return fmt.Errorf("%w: the build has reached its maximum lifetime", eventlog.ErrInvalid)
	}
	if b.told.Canceled {
		return fmt.Errorf("%w: You can only change the pipeline of a running build", eventlog.ErrInvalid) // its page's words
	}
	if b.uploads >= MaxUploads {
		return fmt.Errorf("%w: a build has %d uploads at most", eventlog.ErrInvalid, MaxUploads)
	}
	planned, refusals := PlanUpload(d.pipes.Dispatch(b.cluster), p.Definition, j.rule.Number, len(b.made))
	if err := pipedomain.Refused(refusals); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	if n := len(planned.Steps); n > MaxJobsOfUpload || len(b.made)+n > MaxJobs {
		return fmt.Errorf("%w: %d jobs: an upload makes %d at most, and a build has %d", eventlog.ErrInvalid, n, MaxJobsOfUpload, MaxJobs)
	}
	next := &build{made: slices.Clone(b.made), list: p.kept(b)}
	for _, s := range planned.Steps {
		if s.Key != "" && slices.ContainsFunc(next.list, func(j *job) bool { return j.rule.Key == s.Key }) {
			return fmt.Errorf("%w: %s", eventlog.ErrInvalid, steps.KeyTakenMessage(s.Key))
		}
	}
	if err := next.add(planned, j, ev.At); err != nil {
		return fmt.Errorf("%w: %w: %w", eventlog.ErrInvalid, orgdomain.ErrNotImplemented, err)
	}
	return nil
}

// kept are the build's jobs that the upload leaves. The step of a retry that is pending
// goes as any other's, and its earlier attempts are left as what was (believed).
func (p StepsUploaded) kept(b *build) []*job {
	if !p.Replace {
		return b.list
	}
	return slices.DeleteFunc(slices.Clone(b.list), func(j *job) bool { return j.now.State.Pending() })
}

func (p StepsUploaded) apply(d *Domain, ev eventlog.Event) {
	b, j, err := d.job(p.JobRef)
	if err != nil {
		return
	}
	planned, _ := PlanUpload(d.pipes.Dispatch(b.cluster), p.Definition, j.rule.Number, len(b.made))
	settings := d.settingsOf(p.Organization)
	if _, pipeline, err := d.pipes.Buildable(p.Organization, p.Pipeline); err == nil { // as it is by now (believed)
		planned.Limit(pipeline.Timeouts.Over(settings.Timeouts))
	}
	b.list = p.kept(b)
	for i, was := range b.made {
		if was != nil && p.Replace && was.now.State.Pending() {
			d.withdraw(b, was)
			b.made[i] = nil
		}
	}
	if err := b.add(planned, j, MinutesAfter(ev.At, settings.Expiry)); err != nil {
		return // which check refuses
	}
	for _, j := range b.list { // which may have more to wait for now
		j.report.Turn = j.report.Turn && !j.now.State.Pending()
	}
	b.uploads++
	d.did(b, j, p.JobRef, p)
	d.derive(b)
}
