package builddomain

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The quotas of a build, "subject to default service quotas" (docs/buildkite.md, B6).
const (
	MaxJobsOfUpload = 500
	MaxUploads      = 500
	MaxJobs         = 4000
)

// Planned is a document's steps as a build has them: with the defaults of the top level
// put in, and each command's queue found.
type Planned struct {
	Steps []steps.Step
	// Queues has each step's queue, by its key: empty for none, which is every step
	// but a command, and any of a pipeline in no cluster.
	Queues []string
	// Rules are what decides when each step's job runs (jobs.New).
	Rules []jobs.Step
	// Env is the top level's variables, as JSON, or nil.
	Env json.RawMessage
}

// Where a refusal of the steps stands.
const (
	fieldSteps      = "configuration"
	fieldDefinition = "definition"
)

// PlanSteps plans a build of a pipeline as it is, or says why there can be none.
func PlanSteps(b pipedomain.Buildable) (Planned, []refusal.Reason) {
	out, refusals := planDocument(fieldSteps, b.Configuration, b.Dispatch, 0, nil)
	if len(refusals) > 0 && len(out.Steps) == 0 { // which a pipeline's own event refuses
		return out, refusals
	}
	refuse := func(words string) {
		refusals = append(refusals, refusal.Own(fieldSteps, words))
	}
	switch {
	case len(out.Steps) == 0:
		refuse("it has no steps, and no page says what a build of none is")
	case len(out.Steps) > MaxJobs:
		refuse(fmt.Sprintf("a build has %d jobs at most, and no page says what becomes of one with more", MaxJobs))
	default:
		if _, err := jobs.New(out.Rules); err != nil {
			refuse(err.Error())
		}
	}
	return out, refusals
}

// PlanUpload plans the steps that a job uploads to its build, whose jobs go where b
// says, by the number of the job's step and that which the first new job will have.
func PlanUpload(b pipedomain.Dispatch, definition string, uploader, first int) (Planned, []refusal.Reason) {
	return planDocument(fieldDefinition, definition, b, first, &uploader)
}

func planDocument(field, text string, b pipedomain.Dispatch, first int, uploader *int) (Planned, []refusal.Reason) {
	read, reasons := steps.Read([]byte(text))
	if len(reasons) > 0 {
		return Planned{}, []refusal.Reason{{Field: field, Words: reasons[0].String(), Twin: reasons[0].Reason.Whose() == steps.Twin}}
	}
	n := len(read.Steps)
	out := Planned{Steps: read.Steps, Queues: make([]string, n), Rules: make([]jobs.Step, n), Env: keptEnv(read.Kept)}
	var refusals []refusal.Reason
	for i := range out.Steps {
		s := &out.Steps[i]
		if s.Kind == steps.KindCommand {
			if why := out.defaults(i, read, b); why != "" {
				refusals = append(refusals, refusal.Own(field, fmt.Sprintf("steps[%d]: %s", i, why)))
			}
		}
		out.Rules[i] = jobs.Of(*s)
		out.Rules[i].Number, out.Rules[i].Uploader = first+i, uploader
	}
	return out, refusals
}

// keptEnv is the `env` among what a step or a document keeps, or nil.
func keptEnv(kept []steps.Kept) json.RawMessage {
	for _, k := range kept {
		if k.Name == "env" {
			return k.Value
		}
	}
	return nil
}

// Limit gives each command the timeout that it has, by those of its pipeline and its
// organisation (Timeouts.Over).
func (p *Planned) Limit(t pipedomain.Timeouts) {
	for _, s := range p.Steps {
		if s.Command != nil { // which defaults has made the plan's own
			s.Command.Timeout = t.Of(s.Command.Timeout)
		}
	}
}

// defaults puts the document's agents and priority into a command step that has none,
// and finds its queue. It gives why it can't.
func (p *Planned) defaults(i int, read steps.Pipeline, b pipedomain.Dispatch) string {
	s := &p.Steps[i]
	command := *s.Command // the reader's may be shared
	s.Command = &command
	if command.Priority == nil {
		command.Priority = read.Priority
	}
	if command.Agents == nil {
		command.Agents = read.Agents
	}
	for _, rule := range read.Agents {
		tag, _, _ := strings.Cut(rule, "=")
		if _, said := tagged(command.Agents, tag); said == 0 {
			// "unless they are overridden by the step itself": by its own agents, or tag
			// by tag? Where the two readings agree there is nothing to ask (K27).
			return "it has `agents` of its own without the pipeline's `" + tag + "`, and no page says whether they add to the pipeline's"
		}
	}
	if !b.Clustered || command.Skip {
		return ""
	}
	key, said := tagged(command.Agents, tagQueue)
	_, exists := b.Queues[key]
	switch {
	case said > 1:
		return "it asks for several queues"
	case said == 0 && b.DefaultQueue == "":
		return "it names no queue, its cluster has no default one, and no page says what becomes of such a job"
	case said == 0:
		key = b.DefaultQueue
	case !exists:
		return "its cluster has no queue `" + key + "`, and no page says what becomes of such a job"
	}
	p.Queues[i] = key
	return ""
}

// tagQueue is the tag that "works differently from other tags".
const tagQueue = "queue"

// tagged is the last value that a list of tags has of one, and how many it has.
func tagged(tags []string, tag string) (value string, said int) {
	for _, t := range tags {
		if name, asked, _ := strings.Cut(t, "="); name == tag {
			value, said = asked, said+1
		}
	}
	return value, said
}

// origin is what the jobs of planned steps have of the job that uploaded them: its place,
// after which they come, how many uploads its build had before, and its scheduled_at:
// "Dynamically uploaded jobs inherit that job's scheduled_at, regardless of when the command
// runs". Those of a configuration have the build's creation alone.
type origin struct {
	place       string
	upload      int
	scheduledAt time.Time
}

// insert makes the jobs of the steps. The write makes something and then, of each step, the
// job and the step. expiry is in minutes.
func (p *Planned) insert(tx projection.Tx, ev eventlog.Event, build int64, from origin, expiry int) {
	at := projection.FormatTime(ev.At)
	for i, s := range p.Steps {
		command, priority, fields := &steps.Command{}, 0, any(nil)
		if s.Command != nil {
			command = s.Command
		}
		if command.Priority != nil {
			priority = *command.Priority
		}
		if s.Block != nil {
			fields = encoded(s.Block.Fields)
		}
		// A command alone is run somewhere, so no other job has a cluster.
		tx.Exec(`INSERT INTO jobs (uuid, build_id, number, place, rule, step_uuid, kind, step_key, label, command, agents, artifact_paths, priority, skip_reason, env,
				fields, timeout, retries, scheduled_at, cluster_id, queue_id, expiry, created_at)
			SELECT ?, b.id, ?, ?, ?, ?, ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), ?, nullif(?, ''), ?, nullif(?, ''), ?, ?, ?, ?, ?,
				iif(?, b.cluster_id, NULL), (SELECT q.id FROM queues q WHERE q.cluster_id = b.cluster_id AND q.key = ?), ?, ? FROM builds b WHERE b.id = ?`,
			ids.UUID(ev.At, ev.Seq, 2*i+1), p.Rules[i].Number, Placed(from.place, from.upload, i), encoded(p.Rules[i]), ids.UUID(ev.At, ev.Seq, 2*i+2), string(s.Kind), s.Key, s.Label, strings.Join(command.Commands, "\n"),
			encoded(append([]string{}, command.Agents...)), strings.Join(command.ArtifactPaths, ";"), priority, command.SkipReason, document(keptEnv(s.Kept)),
			fields, command.Timeout, encoded(Retries{Rule: command.Retry}), projection.FormatTime(from.scheduledAt), s.Kind == steps.KindCommand, p.Queues[i], expiry, at, build)
	}
	tx.Exec(`UPDATE builds SET jobs_made = jobs_made + ? WHERE id = ?`, len(p.Steps), build)
}

// document is a JSON document as a column has it, or null.
func document(d json.RawMessage) any {
	if d == nil {
		return nil
	}
	return string(d)
}

// withoutTag is a list of tags without those called something.
func withoutTag(tags []string, name string) []string {
	return slices.DeleteFunc(tags, func(tag string) bool { is, _, _ := strings.Cut(tag, "="); return is == name })
}
