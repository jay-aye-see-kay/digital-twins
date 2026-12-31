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
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TypeStepsUploaded is the write type of StepsUploaded.
const TypeStepsUploaded write.Type = "steps_uploaded"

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

// WriteType implements write.Payload.
func (StepsUploaded) WriteType() write.Type { return TypeStepsUploaded }

// upload is what a job adds to its build.
type upload struct {
	job     job
	planned Planned
}

func checkStepsUploaded(db statedb.DB, w write.Write, p StepsUploaded) (u upload, err error) {
	if u.job, err = reported(db, w, p.JobRef, "uploading steps", working()...); err != nil {
		return u, err
	}
	j, b := u.job, u.job.build
	if b.past(w.At) {
		return u, fmt.Errorf("%w: the build has reached its maximum lifetime", write.ErrInvalid)
	}
	if b.canceled {
		return u, fmt.Errorf("%w: You can only change the pipeline of a running build", write.ErrInvalid) // its page's words
	}
	if b.uploads >= MaxUploads {
		return u, fmt.Errorf("%w: a build has %d uploads at most", write.ErrInvalid, MaxUploads)
	}
	planned, refusals := PlanUpload(pipedomain.DispatchIn(db, b.cluster), p.Definition, j.step, b.made)
	u.planned = planned
	if err := refusal.Because(refusals...); err != nil {
		return u, err
	}
	if n := len(planned.Steps); n > MaxJobsOfUpload || b.made+n > MaxJobs {
		return u, fmt.Errorf("%w: %d jobs: an upload makes %d at most, and a build has %d", write.ErrInvalid, n, MaxJobsOfUpload, MaxJobs)
	}
	var rules []jobs.Step
	for _, one := range jobsOf(db, b.id) {
		if !p.Replace || !one.was.State.Pending() {
			rules = append(rules, one.rule)
		}
	}
	for _, s := range planned.Steps {
		if s.Key != "" && slices.ContainsFunc(rules, func(r jobs.Step) bool { return r.Key == s.Key }) {
			return u, fmt.Errorf("%w: %s", write.ErrInvalid, steps.KeyTakenMessage(s.Key))
		}
	}
	at := slices.IndexFunc(rules, func(r jobs.Step) bool { return r.Number == j.step })
	if _, err := jobs.New(slices.Insert(rules, at+1, planned.Rules...)); err != nil {
		return u, fmt.Errorf("%w: %w: %w", write.ErrInvalid, orgdomain.ErrNotImplemented, err)
	}
	return u, nil
}

func applyStepsUploaded(tx statedb.Tx, w write.Write, p StepsUploaded, u upload) {
	j, b, planned := u.job, u.job.build, u.planned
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
	tx.Get(`SELECT scheduled_at FROM jobs WHERE id = ?`, []any{j.id}, statedb.ScanTime(&scheduledAt))
	planned.insert(tx, w, b.id, origin{j.place, b.uploads, scheduledAt}, settings.Expiry)
	if planned.Env != nil {
		// The variables of its top level go over those of the build's uploads before it: they are
		// for every command that hasn't started, whoever uploaded it, and for later uploads.
		all := map[string]json.RawMessage{}
		tx.Get(`SELECT uploads_env FROM builds WHERE id = ?`, []any{b.id}, statedb.ScanJSON(&all))
		if err := json.Unmarshal(planned.Env, &all); err != nil {
			panic(err)
		}
		tx.Exec(`UPDATE builds SET uploads_env = ? WHERE id = ?`, encoded(all), b.id)
	}
	tx.Exec(`UPDATE builds SET uploads = uploads + 1 WHERE id = ?`, b.id)
	j.leaves(tx, p.JobRef, p)
	derive(tx, w, b.id, cause{})
}
