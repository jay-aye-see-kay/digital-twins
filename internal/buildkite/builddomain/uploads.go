package builddomain

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

func (p StepsUploaded) check(d state, ev eventlog.Event) error {
	b, j, err := d.reported(ev, p.JobRef, "uploading steps", working()...)
	if err != nil {
		return err
	}
	if b.past(ev.At) {
		return fmt.Errorf("%w: the build has reached its maximum lifetime", eventlog.ErrInvalid)
	}
	if b.canceled {
		return fmt.Errorf("%w: You can only change the pipeline of a running build", eventlog.ErrInvalid) // its page's words
	}
	if b.uploads >= MaxUploads {
		return fmt.Errorf("%w: a build has %d uploads at most", eventlog.ErrInvalid, MaxUploads)
	}
	planned, refusals := PlanUpload(pipedomain.DispatchIn(d.DB, b.cluster), p.Definition, j.step, b.made)
	if err := refusal.Because(refusals...); err != nil {
		return err
	}
	if n := len(planned.Steps); n > MaxJobsOfUpload || b.made+n > MaxJobs {
		return fmt.Errorf("%w: %d jobs: an upload makes %d at most, and a build has %d", eventlog.ErrInvalid, n, MaxJobsOfUpload, MaxJobs)
	}
	var rules []jobs.Step
	for _, one := range jobsOf(d.DB, b.id) {
		if !p.Replace || !one.was.State.Pending() {
			rules = append(rules, one.rule)
		}
	}
	for _, s := range planned.Steps {
		if s.Key != "" && slices.ContainsFunc(rules, func(r jobs.Step) bool { return r.Key == s.Key }) {
			return fmt.Errorf("%w: %s", eventlog.ErrInvalid, steps.KeyTakenMessage(s.Key))
		}
	}
	at := slices.IndexFunc(rules, func(r jobs.Step) bool { return r.Number == j.step })
	if _, err := jobs.New(slices.Insert(rules, at+1, planned.Rules...)); err != nil {
		return fmt.Errorf("%w: %w: %w", eventlog.ErrInvalid, orgdomain.ErrNotImplemented, err)
	}
	return nil
}

func (p StepsUploaded) apply(tx projection.Tx, ev eventlog.Event) {
	b, j := p.checked(tx)
	planned, _ := PlanUpload(pipedomain.DispatchIn(tx.DB, b.cluster), p.Definition, j.step, b.made)
	settings := settingsOf(tx.DB, p.Organization)
	planned.Limit(pipedomain.BuildableOf(tx.DB, b.pipeline).Timeouts.Over(settings.Timeouts)) // as it is by now (believed)
	// The step of a retry that is pending goes as any other's, and its earlier attempts are
	// left as what was, in no step (believed).
	for _, one := range jobsOf(tx.DB, b.id) {
		switch {
		case !one.was.State.Pending():
		case p.Replace:
			tx.ExecAll(`UPDATE jobs SET replaced = 1 WHERE build_id = ? AND place = ?`, b.id, one.place)
			tx.Exec(`DELETE FROM jobs WHERE id = ?`, one.id)
			runners.Over(tx, runnerJob(one.id))
		default: // it may have more to wait for now
			tx.Exec(`UPDATE jobs SET turn = 0 WHERE id = ?`, one.id)
		}
	}
	var scheduledAt time.Time // "jobs inherit scheduled_at from pipeline upload jobs"
	tx.Get(`SELECT scheduled_at FROM jobs WHERE id = ?`, []any{j.id}, projection.ScanTime(&scheduledAt))
	planned.insert(tx, ev, b.id, origin{j.place, b.uploads, scheduledAt}, settings.Expiry)
	if planned.Env != nil {
		// The variables of its top level go over those of the build's uploads before it: they are
		// for every command that hasn't started, whoever uploaded it, and for later uploads.
		all := map[string]json.RawMessage{}
		tx.Get(`SELECT uploads_env FROM builds WHERE id = ?`, []any{b.id}, projection.ScanJSON(&all))
		if err := json.Unmarshal(planned.Env, &all); err != nil {
			panic(err)
		}
		tx.Exec(`UPDATE builds SET uploads_env = ? WHERE id = ?`, encoded(all), b.id)
	}
	tx.Exec(`UPDATE builds SET uploads = uploads + 1 WHERE id = ?`, b.id)
	j.leaves(tx, p.JobRef, p)
	derive(tx, ev, b.id, cause{})
}
