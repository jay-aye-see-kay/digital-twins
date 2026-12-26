package builddomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
)

// Planned is a pipeline's steps as a build of it has them: with the defaults of the
// top level put in, and each command's queue found.
type Planned struct {
	Steps []steps.Step
	// Queues has each step's queue, by its key: empty for none, which is every step
	// but a command, and any of a pipeline in no cluster.
	Queues []string
	Plan   jobs.Plan
	// Rules are Plan's steps, to make it again from.
	Rules []jobs.Step
}

// fieldSteps is where a refusal of the steps stands.
const fieldSteps = "configuration"

// PlanSteps plans a build of a pipeline as it is, or says why there can be none.
func PlanSteps(b pipedomain.Buildable) (Planned, []pipedomain.Refusal) {
	read, reasons := steps.Read([]byte(b.Configuration))
	if len(reasons) > 0 { // which a pipeline's own event refuses
		return Planned{}, []pipedomain.Refusal{{Field: fieldSteps, Words: reasons[0].String(), Twin: reasons[0].Reason.Whose() == steps.Twin}}
	}
	if len(read.Steps) == 0 {
		return Planned{}, []pipedomain.Refusal{{Field: fieldSteps, Words: "it has no steps, and no page says what a build of none is", Twin: true}}
	}
	out := Planned{Steps: read.Steps, Queues: make([]string, len(read.Steps)), Rules: make([]jobs.Step, len(read.Steps))}
	var refusals []pipedomain.Refusal
	for i := range out.Steps {
		s := &out.Steps[i]
		if s.Kind == steps.KindCommand {
			if why := out.defaults(i, read, b); why != "" {
				refusals = append(refusals, pipedomain.Refusal{Field: fieldSteps, Words: fmt.Sprintf("steps[%d]: %s", i, why), Twin: true})
			}
		}
		out.Rules[i] = jobs.Of(*s)
	}
	var err error
	if out.Plan, err = jobs.New(out.Rules); err != nil {
		refusals = append(refusals, pipedomain.Refusal{Field: fieldSteps, Words: err.Error(), Twin: true})
	}
	return out, refusals
}

// defaults puts the pipeline's agents and priority into a command step that has none,
// and finds its queue. It gives why it can't.
func (p *Planned) defaults(i int, read steps.Pipeline, b pipedomain.Buildable) string {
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
	key, said := tagged(command.Agents, "queue")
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

// tagged is the last value that agent rules ask of a tag, and how many do.
func tagged(rules []string, tag string) (value string, said int) {
	for _, rule := range rules {
		if name, asked, _ := strings.Cut(rule, "="); name == tag {
			value, said = asked, said+1
		}
	}
	return value, said
}
