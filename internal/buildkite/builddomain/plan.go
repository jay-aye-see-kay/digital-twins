package builddomain

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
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
func PlanSteps(b pipedomain.Buildable) (Planned, []pipedomain.Refusal) {
	out, refusals := planDocument(fieldSteps, b.Configuration, b.Dispatch, 0, nil)
	if len(refusals) > 0 && len(out.Steps) == 0 { // which a pipeline's own event refuses
		return out, refusals
	}
	refuse := func(words string) {
		refusals = append(refusals, pipedomain.Refusal{Field: fieldSteps, Words: words, Twin: true})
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
func PlanUpload(b pipedomain.Dispatch, definition string, uploader, first int) (Planned, []pipedomain.Refusal) {
	return planDocument(fieldDefinition, definition, b, first, &uploader)
}

func planDocument(field, text string, b pipedomain.Dispatch, first int, uploader *int) (Planned, []pipedomain.Refusal) {
	read, reasons := steps.Read([]byte(text))
	if len(reasons) > 0 {
		return Planned{}, []pipedomain.Refusal{{Field: field, Words: reasons[0].String(), Twin: reasons[0].Reason.Whose() == steps.Twin}}
	}
	n := len(read.Steps)
	out := Planned{Steps: read.Steps, Queues: make([]string, n), Rules: make([]jobs.Step, n), Env: keptEnv(read.Kept)}
	var refusals []pipedomain.Refusal
	for i := range out.Steps {
		s := &out.Steps[i]
		if s.Kind == steps.KindCommand {
			if why := out.defaults(i, read, b); why != "" {
				refusals = append(refusals, pipedomain.Refusal{Field: field, Words: fmt.Sprintf("steps[%d]: %s", i, why), Twin: true})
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

// StepEnv is the variables of a step's own, as JSON, or nil.
func (p *Planned) StepEnv(i int) json.RawMessage { return keptEnv(p.Steps[i].Kept) }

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
