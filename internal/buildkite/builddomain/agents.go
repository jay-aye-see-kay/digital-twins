package builddomain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types of agents.
const (
	TypeAgentConnected    write.Type = "agent_connected"
	TypeAgentDisconnected write.Type = "agent_disconnected"
	TypeAgentLost         write.Type = "agent_lost"
	TypeAgentStopping     write.Type = "agent_stopping"
	TypeAgentPaused       write.Type = "agent_paused"
	TypeAgentResumed      write.Type = "agent_resumed"
)

// How long an agent is paused, in minutes: "initially 5", and seven days at most.
const (
	DefaultPause = 5
	MaxPause     = 10080
)

// ExitLost is the exit status of a job whose agent was lost.
const ExitLost = -1

// agent is one that is connected or stopping, as a rule asks of it.
type agent struct {
	id             int64
	cluster, queue int64
	tags           []string
	stopping, busy bool
	pausedUntil    time.Time // zero for not paused
}

// AgentActor is the agent of an organisation as a write's actor.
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

func (r AgentRef) find(db statedb.DB) (agent, error) {
	a, there := agentNamed(db, r.Organization, r.Agent)
	if !there {
		return a, missing(NoAgent, "%s has no agent %q that is connected", r.Organization, r.Agent)
	}
	return a, nil
}

// checked is the agent of a write that its rules have taken.
func (r AgentRef) checked(tx statedb.Tx) agent {
	a, err := r.find(tx.DB)
	if err != nil {
		panic(err)
	}
	return a
}

const (
	// here is that an agent hasn't gone.
	here = `a.disconnected_at IS NULL AND a.lost_at IS NULL`
	// atWork is that a job is an agent's now (jobs.State.AtWork), which is one of its at most.
	atWork = `j.finished_at IS NULL AND j.state IN ('accepted', 'running', 'canceling', 'timing_out')`
	busy   = `EXISTS (SELECT 1 FROM jobs j WHERE j.agent_id = a.id AND ` + atWork + `)`
)

func agentNamed(db statedb.DB, organization, name string) (a agent, there bool) {
	if name == "" {
		return a, false
	}
	var paused *string
	there = db.Get(`SELECT a.id, a.cluster_id, a.queue_id, a.tags, a.stopping_at IS NOT NULL, `+busy+`, a.paused_until
		FROM agents a WHERE a.organization_id = (SELECT id FROM organizations WHERE slug = ?) AND a.name = ? AND `+here, []any{organization, name},
		&a.id, &a.cluster, &a.queue, statedb.ScanJSON(&a.tags), &a.stopping, &a.busy, &paused)
	a.pausedUntil = maybeTime(paused)
	return a, there
}

// maybeTime is a time as a column has it that may be null: zero then.
func maybeTime(text *string) (at time.Time) {
	if text != nil {
		if err := statedb.ScanTime(&at).Scan(*text); err != nil {
			panic(err)
		}
	}
	return at
}

// job is the job that the agent has, with its build, if it has one.
func (a agent) job(db statedb.DB) (b build, j job, there bool) {
	var ref JobRef
	if !db.Get(`SELECT `+buildName+`, j.number FROM jobs j JOIN builds b ON b.id = j.build_id`+ofBuild+` WHERE j.agent_id = ? AND `+atWork, []any{a.id}, append(names(&ref.BuildRef), &ref.Job)...) {
		return b, j, false
	}
	b, j, err := ref.find(db)
	return b, j, err == nil
}

// takes refuses a job that Buildkite wouldn't have given the agent. Whether the job was
// the next in line isn't looked at.
func (a agent) takes(b build, j job, at time.Time) error {
	why := a.unsuited(b, j)
	switch {
	case a.busy:
		why = "it has a job"
	case at.Before(a.pausedUntil):
		why = "it is paused"
	}
	if why != "" {
		return fmt.Errorf("%w: the agent can't take the job: %s", write.ErrInvalid, why)
	}
	return nil
}

// unsuited is why a job is none that the agent could take, however long it waits, or empty.
func (a agent) unsuited(b build, j job) string {
	switch {
	case a.stopping:
		return "it is stopping"
	case b.cluster == nil || a.cluster != *b.cluster:
		return "the job isn't of its cluster"
	case j.queue == nil || a.queue != *j.queue:
		return fmt.Sprintf("the job is for queue %q", j.queueKey)
	}
	if rule := unmatched(a.tags, j.agents); rule != "" {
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

// WriteType implements write.Payload.
func (AgentConnected) WriteType() write.Type { return TypeAgentConnected }

func checkAgentConnected(db statedb.DB, w write.Write, p AgentConnected) error {
	if w.Actor != write.HarnessActor {
		if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: an agent has a name", write.ErrInvalid)
	}
	for i, tag := range p.Tags {
		name, value, _ := strings.Cut(tag, "=")
		if name == "" || value == "" {
			return fmt.Errorf("%w: the tag %q isn't a key=value", write.ErrInvalid, tag)
		}
		if _, before := tagged(p.Tags[:i], name); before > 0 {
			return fmt.Errorf("%w: %w: an agent with two tags called %s", write.ErrInvalid, orgdomain.ErrNotImplemented, name)
		}
	}
	if _, err := p.queue(db); err != nil {
		return err
	}
	if _, there := agentNamed(db, p.Organization, p.Name); there {
		return fmt.Errorf("%w: agent %q of %s is connected", write.ErrExists, p.Name, p.Organization)
	}
	return nil
}

// There is the UUID of the agent that this has made, if it is connected and as this has it.
func (p AgentConnected) There(db statedb.DB) (uuid string, there bool) {
	there = db.Get(`SELECT a.uuid FROM agents a JOIN organizations o ON o.id = a.organization_id JOIN clusters c ON c.id = a.cluster_id
		WHERE o.slug = ? AND a.name = ? AND `+here+` AND c.name = ? AND a.tags = ? AND a.priority IS ?
			AND (coalesce(a.hostname, ''), coalesce(a.ip_address, ''), coalesce(a.version, ''), coalesce(a.os, ''), coalesce(a.arch, '')) = (?, ?, ?, ?, ?)`,
		[]any{p.Organization, p.Name, p.Cluster, p.encodedTags(), p.Priority, p.Hostname, p.IPAddress, p.Version, p.OS, p.Arch}, &uuid)
	return uuid, there
}

func (p AgentConnected) encodedTags() string { return encoded(append([]string{}, p.Tags...)) }

// queue is the ID of the one that the agent's tags say, or its cluster's default one.
func (p AgentConnected) queue(db statedb.DB) (id int64, err error) {
	key, _ := tagged(p.Tags, tagQueue)
	return pipedomain.QueueID(db, p.Organization, p.Cluster, key) //nolint:wrapcheck // it says what it is
}

func applyAgentConnected(tx statedb.Tx, w write.Write, p AgentConnected) {
	queue, err := p.queue(tx.DB)
	if err != nil {
		panic(err)
	}
	// The harness is no user, so nobody is its creator.
	tx.Exec(`INSERT INTO agents (id, uuid, organization_id, cluster_id, queue_id, creator_id, name, tags, priority, hostname, ip_address, version, os, arch, connected_at, pause_timeout)
		SELECT ?, ?, c.organization_id, c.id, q.id, (SELECT id FROM users WHERE email_key = ?), ?, ?, ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), ?, ?
		FROM queues q JOIN clusters c ON c.id = q.cluster_id WHERE q.id = ?`,
		w.Seq, ids.UUID(w.At, w.Seq, 0), orgdomain.Fold(w.Actor), p.Name, p.encodedTags(), p.Priority, p.Hostname, p.IPAddress, p.Version, p.OS, p.Arch,
		statedb.FormatTime(w.At), DefaultPause, queue)
}

// AgentDisconnected is an agent leaving, with its work done: it "gracefully
// disconnects, after completing any job".
type AgentDisconnected struct{ AgentRef }

// WriteType implements write.Payload.
func (AgentDisconnected) WriteType() write.Type { return TypeAgentDisconnected }

func checkAgentDisconnected(db statedb.DB, w write.Write, p AgentDisconnected) error {
	a, err := p.find(db)
	if err != nil {
		return err
	}
	if w.Actor != write.HarnessActor && w.Actor != AgentActor(p.Organization, p.Agent) {
		return fmt.Errorf("%w: %q can't disconnect agent %q", write.ErrNotAllowed, w.Actor, p.Agent)
	}
	if a.busy {
		return fmt.Errorf("%w: agent %q has a job, which it finishes first", write.ErrInvalid, p.Agent)
	}
	return nil
}

func applyAgentDisconnected(tx statedb.Tx, w write.Write, p AgentDisconnected) {
	tx.Exec(`UPDATE agents SET disconnected_at = ? WHERE id = ?`, statedb.FormatTime(w.At), p.checked(tx).id)
}

// AgentLost is Buildkite giving an agent up that it no longer hears from, which the
// harness tells. A job that it had ends with the exit status -1.
type AgentLost struct{ AgentRef }

// WriteType implements write.Payload.
func (AgentLost) WriteType() write.Type { return TypeAgentLost }

func checkAgentLost(db statedb.DB, w write.Write, p AgentLost) error {
	if w.Actor != write.HarnessActor {
		return fmt.Errorf("%w: the harness says that an agent is lost, as told agents have no heartbeat", write.ErrNotAllowed)
	}
	_, err := p.find(db)
	return err
}

func applyAgentLost(tx statedb.Tx, w write.Write, p AgentLost) {
	a := p.checked(tx)
	b, j, busy := a.job(tx.DB)
	tx.Exec(`UPDATE agents SET lost_at = ? WHERE id = ?`, statedb.FormatTime(w.At), a.id)
	if busy {
		b.end(tx, w, j, Ending{Exit: new(ExitLost)})
	}
}

// AgentStopping is a user telling an agent "to stop accepting new build jobs and shut
// itself down". When it has gone, which it says itself, it is stopped.
type AgentStopping struct {
	AgentRef

	// Force is that a job it has is cancelled, and its build.
	Force bool `json:"force,omitempty"`
}

// WriteType implements write.Payload.
func (AgentStopping) WriteType() write.Type { return TypeAgentStopping }

func checkAgentStopping(db statedb.DB, w write.Write, p AgentStopping) error {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	a, err := p.find(db)
	if err != nil {
		return err
	}
	if a.stopping {
		return why(AgentLeaving, fmt.Sprintf("agent %q is stopping", p.Agent))
	}
	return nil
}

func applyAgentStopping(tx statedb.Tx, w write.Write, p AgentStopping) {
	a, at := p.checked(tx), statedb.FormatTime(w.At)
	tx.Exec(`UPDATE agents SET stopping_at = ? WHERE id = ?`, at, a.id)
	if b, _, busy := a.job(tx.DB); busy && p.Force { // "the job and the build will be canceled"
		// No page has a reason for it, and one that was cancelled before keeps its own.
		tx.ExecAll(`UPDATE builds SET canceled_at = ? WHERE id = ? AND canceled_at IS NULL`, at, b.id)
		derive(tx, w, b.id, cause{})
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

// WriteType implements write.Payload.
func (AgentPaused) WriteType() write.Type { return TypeAgentPaused }

func checkAgentPaused(db statedb.DB, w write.Write, p AgentPaused) error {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	const field = "timeout_in_minutes"
	switch t := p.TimeoutInMinutes; {
	case t != nil && *t > MaxPause:
		return refusal.Because(refusal.Reason{Field: field, Words: fmt.Sprintf("must be less than or equal to %d", MaxPause)})
	case t != nil && *t < 1:
		return refusal.Because(refusal.Own(field, "no page says what a pause of no time is"))
	}
	a, err := p.find(db)
	switch {
	case err != nil:
		return err
	case a.stopping:
		return why(AgentLeaving, fmt.Sprintf("agent %q is stopping", p.Agent))
	case w.At.Before(a.pausedUntil):
		return why(AgentHeld, fmt.Sprintf("agent %q is already paused", p.Agent))
	}
	return nil
}

func applyAgentPaused(tx statedb.Tx, w write.Write, p AgentPaused) {
	a := p.checked(tx)
	tx.Exec(`UPDATE agents SET pause_note = ?, pause_timeout = coalesce(?, pause_timeout) WHERE id = ?`, p.Note, p.TimeoutInMinutes, a.id)
	var minutes int
	tx.Get(`SELECT pause_timeout FROM agents WHERE id = ?`, []any{a.id}, &minutes)
	tx.Exec(`UPDATE agents SET paused_until = ? WHERE id = ?`, statedb.FormatTime(MinutesAfter(w.At, minutes)), a.id)
}

// AgentResumed is a user ending an agent's pause.
type AgentResumed struct{ AgentRef }

// WriteType implements write.Payload.
func (AgentResumed) WriteType() write.Type { return TypeAgentResumed }

func checkAgentResumed(db statedb.DB, w write.Write, p AgentResumed) error {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	a, err := p.find(db)
	if err != nil {
		return err
	}
	if !w.At.Before(a.pausedUntil) {
		return why(AgentNotPaused, fmt.Sprintf("agent %q isn't paused", p.Agent))
	}
	return nil
}

func applyAgentResumed(tx statedb.Tx, _ write.Write, p AgentResumed) {
	tx.Exec(`UPDATE agents SET paused_until = NULL, pause_note = NULL WHERE id = ?`, p.checked(tx).id)
}
