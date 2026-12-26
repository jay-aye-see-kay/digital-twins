package buildproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

const (
	// agentID is the agent that an event names by its organisation and name: the one of
	// the name that hasn't gone, of which there is one at most.
	agentID = `(SELECT id FROM agents WHERE organization_id = (SELECT id FROM organizations WHERE slug = ?) AND name = ? AND disconnected_at IS NULL AND lost_at IS NULL)`

	// atWork are the states of a job that is an agent's now (jobs.State.AtWork).
	atWork = `state IN ('accepted', 'running', 'canceling', 'timing_out')`
)

func theAgent(r builddomain.AgentRef, set ...any) []any { return append(set, r.Organization, r.Agent) }

func applyAgentConnected(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.AgentConnected) error {
	tags, err := json.Marshal(append([]string{}, p.Tags...))
	if err != nil {
		return fmt.Errorf("%w: tags: %w", projection.ErrApply, err)
	}
	// The harness is no user, so nobody is its creator.
	return exec(ctx, tx, `INSERT INTO agents (id, uuid, organization_id, cluster_id, queue_id, creator_id, name, tags, priority, hostname, ip_address, version, os, arch, connected_at, pause_timeout)
		SELECT ?, ?, o.id, c.id, q.id, (SELECT id FROM users WHERE email_key = ?), ?, ?, ?, nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), nullif(?, ''), ?, ?
		FROM organizations o JOIN clusters c ON c.organization_id = o.id JOIN queues q ON q.cluster_id = c.id
		WHERE o.slug = ? AND c.name = ? AND iif(? = '', q.id = c.default_queue_id, q.key = ?)`,
		ev.Seq, ids.UUID(ev.At, ev.Seq, 0), orgdomain.Fold(ev.Actor), p.Name, string(tags), p.Priority, p.Hostname, p.IPAddress, p.Version, p.OS, p.Arch,
		projection.FormatTime(ev.At), builddomain.DefaultPause, p.Organization, p.Cluster, p.QueueTag(), p.QueueTag())
}

func applyAgentDisconnected(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.AgentDisconnected) error {
	return exec(ctx, tx, `UPDATE agents SET disconnected_at = ? WHERE id = `+agentID, theAgent(p.AgentRef, projection.FormatTime(ev.At))...)
}

func applyAgentLost(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.AgentLost) error {
	builds, err := workOf(ctx, tx, p.AgentRef)
	if err != nil {
		return err
	}
	if len(builds) > 0 {
		if err := end(ctx, tx, ev, builddomain.Ending{Exit: new(builddomain.ExitLost)}, `j.agent_id = `+agentID+` AND j.`+atWork, theAgent(p.AgentRef)...); err != nil {
			return err
		}
	}
	return exec(ctx, tx, `UPDATE agents SET lost_at = ? WHERE id = `+agentID, theAgent(p.AgentRef, projection.FormatTime(ev.At))...)
}

// workOf are the builds of the jobs that an agent has, whether or not it has just gone:
// one or none.
func workOf(ctx context.Context, tx *sql.Tx, r builddomain.AgentRef) ([]int64, error) {
	builds, err := projection.QueryAll(ctx, tx, func(r *sql.Rows) (int64, error) {
		var id int64
		return id, r.Scan(&id)
	}, `SELECT j.build_id FROM jobs j WHERE j.`+atWork+` AND j.agent_id =
		(SELECT a.id FROM agents a JOIN organizations o ON o.id = a.organization_id WHERE o.slug = ? AND a.name = ? ORDER BY a.id DESC LIMIT 1)`, r.Organization, r.Agent)
	if err != nil {
		return nil, fmt.Errorf("an agent's work: %w", err)
	}
	return builds, nil
}

// deriveAgents works out again the build whose job an agent has, or had until an event.
func deriveAgents(ctx context.Context, tx *sql.Tx, r builddomain.AgentRef, c change) error {
	builds, err := workOf(ctx, tx, r)
	if err != nil {
		return err
	}
	for _, id := range builds {
		if err := derive(ctx, tx, id, c); err != nil {
			return err
		}
	}
	return nil
}

func applyAgentStopping(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.AgentStopping) error {
	at := projection.FormatTime(ev.At)
	if p.Force {
		builds, err := workOf(ctx, tx, p.AgentRef)
		if err != nil {
			return err
		}
		for _, id := range builds {
			// No page has a reason for it, and one that was cancelled before keeps its own.
			if _, err := tx.ExecContext(ctx, `UPDATE builds SET canceled_at = ? WHERE id = ? AND canceled_at IS NULL`, at, id); err != nil {
				return fmt.Errorf("%w: a stopped agent's build: %w", projection.ErrDatabase, err)
			}
		}
	}
	return exec(ctx, tx, `UPDATE agents SET stopping_at = ? WHERE id = `+agentID, theAgent(p.AgentRef, at)...)
}

func applyAgentPaused(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p builddomain.AgentPaused) error {
	var timeout int
	if err := tx.QueryRowContext(ctx, `UPDATE agents SET pause_note = ?, pause_timeout = coalesce(?, pause_timeout) WHERE id = `+agentID+` RETURNING pause_timeout`,
		theAgent(p.AgentRef, p.Note, p.TimeoutInMinutes)...).Scan(&timeout); err != nil {
		return fmt.Errorf("%w: an agent's pause: %w", projection.ErrDatabase, err)
	}
	return exec(ctx, tx, `UPDATE agents SET paused_until = ? WHERE id = `+agentID,
		theAgent(p.AgentRef, projection.FormatTime(ev.At.Add(time.Duration(timeout)*time.Minute)))...)
}

func applyAgentResumed(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p builddomain.AgentResumed) error {
	return exec(ctx, tx, `UPDATE agents SET paused_until = NULL, pause_note = NULL WHERE id = `+agentID, theAgent(p.AgentRef)...)
}

// ConnectionState is whether an agent is there, in REST's words.
type ConnectionState string

// The states of a told agent's connection.
const (
	Connected    ConnectionState = "connected"
	Stopping     ConnectionState = "stopping"
	Stopped      ConnectionState = "stopped"
	Disconnected ConnectionState = "disconnected"
	Lost         ConnectionState = "lost"
)

// Agent is an agent.
type Agent struct {
	ID                  int64
	UUID, Name          string
	Creator             *orgproj.User // nil if nobody is named
	Cluster, Queue      string        // their UUIDs
	QueueKey            string
	Tags                []string
	Priority            *int
	Hostname, IPAddress *string
	Version, OS, Arch   *string
	ConnectedAt         time.Time
	// StoppingAt is when it was told to stop, and DisconnectedAt and LostAt when it went.
	StoppingAt, DisconnectedAt, LostAt, PausedUntil, LastJobFinishedAt *time.Time
	// Job is the ID of the job it has, or nil, and of which Build.
	Job, Build *int64
}

// State is the agent's connection.
func (a Agent) State() ConnectionState {
	switch {
	case a.LostAt != nil:
		return Lost
	case a.DisconnectedAt != nil && a.StoppingAt != nil:
		return Stopped
	case a.DisconnectedAt != nil:
		return Disconnected
	case a.StoppingAt != nil:
		return Stopping
	}
	return Connected
}

// AgentFilter is what a list of agents is narrowed by. What is empty asks for nothing.
type AgentFilter struct {
	Name, Hostname, Version string
	Queue                   string // its UUID
}

// Agents are an organisation's that are connected or stopping, the newest first.
func (r *Reader) Agents(ctx context.Context, organization int64, f AgentFilter, page projection.PageArgs) (projection.Paged[Agent], error) {
	c := conditions{[]string{`a.organization_id = ?`, `a.disconnected_at IS NULL`, `a.lost_at IS NULL`}, []any{organization}}
	for _, by := range []struct{ column, value string }{{`a.name`, f.Name}, {`a.hostname`, f.Hostname}, {`a.version`, f.Version}, {`q.uuid`, f.Queue}} {
		if by.value != "" {
			c.and(by.column+` = ?`, by.value)
		}
	}
	return r.agents(ctx, c, page)
}

// Agent is an organisation's agent with a UUID, wherever it is now, or
// orgproj.ErrNotFound.
func (r *Reader) Agent(ctx context.Context, organization int64, uuid string) (Agent, error) {
	return only(r.agents(ctx, conditions{[]string{`a.organization_id = ?`, agentUUID}, []any{organization, uuid}}, projection.PageArgs{Size: 1}))
}

// AgentsByID are some agents, by their IDs.
func (r *Reader) AgentsByID(ctx context.Context, agents []int64) (map[int64]Agent, error) {
	out := make(map[int64]Agent, len(agents))
	if len(agents) == 0 {
		return out, nil
	}
	got, err := r.agents(ctx, conditions{[]string{`a.id IN (SELECT value FROM json_each(?))`}, []any{pipeproj.IDs(agents)}}, projection.PageArgs{Size: len(agents)})
	for _, a := range got.Items {
		out[a.ID] = a
	}
	return out, err
}

// agentUUID asks for one agent.
const agentUUID = `a.uuid = ?`

func (r *Reader) agents(ctx context.Context, c conditions, page projection.PageArgs) (projection.Paged[Agent], error) {
	return list(ctx, r, projection.Spec[Agent]{
		Select: `a.id, a.uuid, a.name, c.uuid, q.uuid, q.key, a.tags, a.priority, a.hostname, a.ip_address, a.version, a.os, a.arch,
			a.connected_at, a.stopping_at, a.disconnected_at, a.lost_at, a.paused_until,
			(SELECT max(finished_at) FROM jobs WHERE agent_id = a.id AND finished_at IS NOT NULL),
			(SELECT max(id) FROM jobs WHERE agent_id = a.id AND ` + atWork + `), (SELECT max(build_id) FROM jobs WHERE agent_id = a.id AND ` + atWork + `),
			u.id IS NOT NULL, coalesce(u.id, 0), coalesce(u.uuid, ''), coalesce(u.email, ''), coalesce(u.name, ''), coalesce(u.created_at, a.connected_at)`,
		From:  `FROM agents a JOIN clusters c ON c.id = a.cluster_id JOIN queues q ON q.id = a.queue_id LEFT JOIN users u ON u.id = a.creator_id`,
		Where: c.where, Args: c.args, ID: `a.id`, Descending: true, Page: page,
		Scan: func(scan func(dest ...any) error) (Agent, error) {
			var (
				a     Agent
				u     orgproj.User
				tags  string
				known bool
			)
			if err := scan(slices.Concat([]any{
				&a.ID, &a.UUID, &a.Name, &a.Cluster, &a.Queue, &a.QueueKey, &tags, &a.Priority, &a.Hostname, &a.IPAddress, &a.Version, &a.OS, &a.Arch,
				orgproj.Time(&a.ConnectedAt), pipeproj.MaybeTime(&a.StoppingAt), pipeproj.MaybeTime(&a.DisconnectedAt), pipeproj.MaybeTime(&a.LostAt),
				pipeproj.MaybeTime(&a.PausedUntil), pipeproj.MaybeTime(&a.LastJobFinishedAt), &a.Job, &a.Build, &known,
			}, orgproj.UserScan(&u))...); err != nil {
				return a, err
			}
			if known {
				a.Creator = &u
			}
			if err := json.Unmarshal([]byte(tags), &a.Tags); err != nil {
				return a, fmt.Errorf("%w: an agent: %w", projection.ErrDatabase, err)
			}
			return a, nil
		},
	})
}
