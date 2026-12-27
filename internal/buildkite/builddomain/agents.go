package builddomain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of agents.
const (
	TypeAgentConnected    eventlog.Type = "agent_connected"
	TypeAgentDisconnected eventlog.Type = "agent_disconnected"
	TypeAgentLost         eventlog.Type = "agent_lost"
	TypeAgentStopping     eventlog.Type = "agent_stopping"
	TypeAgentPaused       eventlog.Type = "agent_paused"
	TypeAgentResumed      eventlog.Type = "agent_resumed"
)

// How long an agent is paused, in minutes: "initially 5", and seven days at most.
const (
	DefaultPause = 5
	MaxPause     = 10080
)

// ExitLost is the exit status of a job whose agent was lost.
const ExitLost = -1

// agent is one that is connected or stopping.
type agent struct {
	name, actor string
	priority    *int
	// finished and succeeded are the numbers of the last events by which a job of its ended,
	// and ended well.
	finished, succeeded int64

	cluster     int    // its number (pipedomain), which is one organisation's alone
	queue       string // its key
	tags        []string
	stopping    bool
	pausedUntil time.Time // zero for not paused
	timeout     int       // of its next pause, in minutes
	// job is the last it took, of a build of a pipeline.
	job      *job
	build    *build
	pipeline int
}

// AgentActor is the agent of an organisation as an event's actor.
func AgentActor(organization, name string) string {
	return orgdomain.AgentPrefix + organization + "/" + name
}

// AgentName is the name of an actor that is an agent of an organisation, or empty.
func AgentName(organization, actor string) string {
	name, ok := strings.CutPrefix(actor, AgentActor(organization, ""))
	if !ok {
		return ""
	}
	return name
}

// AgentRef names an agent that is connected or stopping. No two of an organisation's
// have one name at once (twin), and one that has gone leaves its name to another.
type AgentRef struct {
	Organization string `json:"organization"`
	Agent        string `json:"agent"` // its name
}

func (d *Domain) agent(r AgentRef) (*agent, error) {
	if a := d.agents[AgentActor(r.Organization, r.Agent)]; a != nil {
		return a, nil
	}
	return nil, missing(NoAgent, "%s has no agent %q that is connected", r.Organization, r.Agent)
}

// busy says whether the agent has a job, which goes with its pipeline.
func (d *Domain) busy(a *agent) bool {
	return a.job != nil && d.pipes.Has(a.pipeline) && a.job.now.State.AtWork()
}

// takes refuses a job that Buildkite wouldn't have given the agent. Whether the job was
// the next in line isn't looked at.
func (d *Domain) takes(a *agent, b *build, j *job, at time.Time) error {
	why := a.unsuited(b, j)
	switch {
	case d.busy(a):
		why = "it has a job"
	case at.Before(a.pausedUntil):
		why = "it is paused"
	}
	if why != "" {
		return fmt.Errorf("%w: the agent can't take the job: %s", eventlog.ErrInvalid, why)
	}
	return nil
}

// unsuited is why a job is none that the agent could take, however long it waits, or empty.
func (a *agent) unsuited(b *build, j *job) string {
	switch {
	case a.stopping:
		return "it is stopping"
	case a.cluster != b.cluster:
		return "the job isn't of its cluster"
	case a.queue != j.queue:
		return fmt.Sprintf("the job is for queue %q", j.queue)
	}
	if rule := unmatched(a.tags, j.step.Command.Agents); rule != "" {
		return "it lacks " + rule
	}
	return ""
}

// unmatched is the first rule that an agent's tags don't match, or empty: "agents that
// have all the specified tags", where a rule with no value or a * is for any value.
// Which queue is asked for is told apart before.
func unmatched(tags, rules []string) string {
	for _, rule := range rules {
		name, value, _ := strings.Cut(rule, "=")
		if name == tagQueue || rule == "*" {
			continue
		}
		if !slices.ContainsFunc(tags, func(tag string) bool {
			has, is, _ := strings.Cut(tag, "=")
			return has == name && (value == "" || value == "*" || is == value)
		}) {
			return rule
		}
	}
	return ""
}

// AgentConnected is an agent registering and connecting: by the member who started it,
// who is shown as its creator, or by the harness, which says of nobody that they did.
type AgentConnected struct {
	Organization string `json:"organization"`
	Name         string `json:"name"`
	Cluster      string `json:"cluster"` // its name
	// Tags are such as queue=deploy. With no queue, it is the cluster's default one.
	Tags     []string `json:"tags,omitempty"`
	Priority *int     `json:"priority,omitempty"`
	// The rest is of its machine and program. What isn't said isn't shown.
	Hostname  string `json:"hostname,omitempty"`
	IPAddress string `json:"ip_address,omitempty"`
	Version   string `json:"version,omitempty"` // such as 3.100.0
	OS        string `json:"os,omitempty"`      // such as linux
	Arch      string `json:"arch,omitempty"`    // such as amd64
}

// EventType implements eventlog.Payload.
func (AgentConnected) EventType() eventlog.Type { return TypeAgentConnected }

func (p AgentConnected) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != eventlog.HarnessActor {
		if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: an agent has a name", eventlog.ErrInvalid)
	}
	for i, tag := range p.Tags {
		name, value, _ := strings.Cut(tag, "=")
		if name == "" || value == "" {
			return fmt.Errorf("%w: the tag %q isn't a key=value", eventlog.ErrInvalid, tag)
		}
		if _, before := tagged(p.Tags[:i], name); before > 0 {
			return fmt.Errorf("%w: %w: an agent with two tags called %s", eventlog.ErrInvalid, orgdomain.ErrNotImplemented, name)
		}
	}
	if _, _, err := p.queue(d); err != nil {
		return err
	}
	if d.agents[AgentActor(p.Organization, p.Name)] != nil {
		return fmt.Errorf("%w: agent %q of %s is connected", eventlog.ErrExists, p.Name, p.Organization)
	}
	return nil
}

// QueueTag is the queue that the agent's tags say, or empty.
func (p AgentConnected) QueueTag() string {
	key, _ := tagged(p.Tags, tagQueue)
	return key
}

func (p AgentConnected) queue(d *Domain) (cluster int, key string, err error) {
	return d.pipes.Queue(p.Organization, p.Cluster, p.QueueTag()) //nolint:wrapcheck // it says what it is
}

func (p AgentConnected) apply(d *Domain, _ eventlog.Event) {
	if cluster, queue, err := p.queue(d); err == nil {
		d.connected(&agent{name: p.Name, actor: AgentActor(p.Organization, p.Name), priority: p.Priority, cluster: cluster, queue: queue, tags: p.Tags, timeout: DefaultPause})
	}
}

// AgentDisconnected is an agent leaving, with its work done: it "gracefully
// disconnects, after completing any job".
type AgentDisconnected struct{ AgentRef }

// EventType implements eventlog.Payload.
func (AgentDisconnected) EventType() eventlog.Type { return TypeAgentDisconnected }

func (p AgentDisconnected) check(d *Domain, ev eventlog.Event) error {
	a, err := d.agent(p.AgentRef)
	if err != nil {
		return err
	}
	if ev.Actor != eventlog.HarnessActor && ev.Actor != AgentActor(p.Organization, p.Agent) {
		return fmt.Errorf("%w: %q can't disconnect agent %q", eventlog.ErrNotAllowed, ev.Actor, p.Agent)
	}
	if d.busy(a) {
		return fmt.Errorf("%w: agent %q has a job, which it finishes first", eventlog.ErrInvalid, p.Agent)
	}
	return nil
}

func (p AgentDisconnected) apply(d *Domain, _ eventlog.Event) {
	if a, err := d.agent(p.AgentRef); err == nil {
		d.disconnected(a)
	}
}

// AgentLost is Buildkite giving an agent up that it no longer hears from, which the
// harness tells. A job that it had ends with the exit status -1.
type AgentLost struct{ AgentRef }

// EventType implements eventlog.Payload.
func (AgentLost) EventType() eventlog.Type { return TypeAgentLost }

func (p AgentLost) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != eventlog.HarnessActor {
		return fmt.Errorf("%w: the harness says that an agent is lost, as told agents have no heartbeat", eventlog.ErrNotAllowed)
	}
	_, err := d.agent(p.AgentRef)
	return err
}

func (p AgentLost) apply(d *Domain, ev eventlog.Event) {
	a, err := d.agent(p.AgentRef)
	if err != nil {
		return
	}
	if d.busy(a) {
		d.end(a.build, a.job, Ending{Exit: new(ExitLost)}, ev.At)
	}
	d.disconnected(a)
}

// AgentStopping is a user telling an agent "to stop accepting new build jobs and shut
// itself down". When it has gone, which it says itself, it is stopped.
type AgentStopping struct {
	AgentRef

	// Force is that a job it has is cancelled, and its build.
	Force bool `json:"force,omitempty"`
}

// EventType implements eventlog.Payload.
func (AgentStopping) EventType() eventlog.Type { return TypeAgentStopping }

func (p AgentStopping) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	a, err := d.agent(p.AgentRef)
	if err != nil {
		return err
	}
	if a.stopping {
		return why(AgentLeaving, fmt.Sprintf("agent %q is stopping", p.Agent))
	}
	return nil
}

func (p AgentStopping) apply(d *Domain, _ eventlog.Event) {
	if a, err := d.agent(p.AgentRef); err == nil {
		a.stopping = true
		if p.Force && d.busy(a) { // "the job and the build will be canceled"
			a.build.told.Canceled = true
			d.derive(a.build)
		}
	}
}

// AgentPaused is a user keeping new jobs from an agent, until they resume it or its
// timeout is over.
type AgentPaused struct {
	AgentRef

	Note *string `json:"note,omitempty"`
	// TimeoutInMinutes is what the agent's last pause had if it is left out, and 5 for
	// the first.
	TimeoutInMinutes *int `json:"timeout_in_minutes,omitempty"`
}

// EventType implements eventlog.Payload.
func (AgentPaused) EventType() eventlog.Type { return TypeAgentPaused }

func (p AgentPaused) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	const field = "timeout_in_minutes"
	switch t := p.TimeoutInMinutes; {
	case t != nil && *t > MaxPause:
		return refusal.Because(refusal.Reason{Field: field, Words: fmt.Sprintf("must be less than or equal to %d", MaxPause)}) //nolint:wrapcheck // as above
	case t != nil && *t < 1:
		return refusal.Because(refusal.Own(field, "no page says what a pause of no time is")) //nolint:wrapcheck // as above
	}
	a, err := d.agent(p.AgentRef)
	switch {
	case err != nil:
		return err
	case a.stopping:
		return why(AgentLeaving, fmt.Sprintf("agent %q is stopping", p.Agent))
	case ev.At.Before(a.pausedUntil):
		return why(AgentHeld, fmt.Sprintf("agent %q is already paused", p.Agent))
	}
	return nil
}

func (p AgentPaused) apply(d *Domain, ev eventlog.Event) {
	a, err := d.agent(p.AgentRef)
	if err != nil {
		return
	}
	if p.TimeoutInMinutes != nil {
		a.timeout = *p.TimeoutInMinutes
	}
	a.pausedUntil = ev.At.Add(time.Duration(a.timeout) * time.Minute)
}

// AgentResumed is a user ending an agent's pause.
type AgentResumed struct{ AgentRef }

// EventType implements eventlog.Payload.
func (AgentResumed) EventType() eventlog.Type { return TypeAgentResumed }

func (p AgentResumed) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	a, err := d.agent(p.AgentRef)
	if err != nil {
		return err
	}
	if !ev.At.Before(a.pausedUntil) {
		return why(AgentNotPaused, fmt.Sprintf("agent %q isn't paused", p.Agent))
	}
	return nil
}

func (p AgentResumed) apply(d *Domain, _ eventlog.Event) {
	if a, err := d.agent(p.AgentRef); err == nil {
		a.pausedUntil = time.Time{}
	}
}
