package builddomain

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// jobAtWork are the states of a job that is an agent's now (jobs.State.AtWork).
const jobAtWork = `state IN ('accepted', 'running', 'canceling', 'timing_out')`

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
	Creator             *orgdomain.User // nil if nobody is named
	Cluster, Queue      string          // their UUIDs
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
func (r *Reader) Agents(ctx context.Context, organization int64, f AgentFilter, page statedb.PageArgs) (statedb.Paged[Agent], error) {
	c := conditions{[]string{`a.organization_id = ?`, `a.disconnected_at IS NULL`, `a.lost_at IS NULL`}, []any{organization}}
	for _, by := range []struct{ column, value string }{{`a.name`, f.Name}, {`a.hostname`, f.Hostname}, {`a.version`, f.Version}, {`q.uuid`, f.Queue}} {
		if by.value != "" {
			c.and(by.column+` = ?`, by.value)
		}
	}
	return r.agents(ctx, c, page)
}

// Agent is an organisation's agent with a UUID, wherever it is now, or
// orgdomain.ErrNotFound.
func (r *Reader) Agent(ctx context.Context, organization int64, uuid string) (Agent, error) {
	return only(r.agents(ctx, conditions{[]string{`a.organization_id = ?`, agentUUID}, []any{organization, uuid}}, statedb.PageArgs{Size: 1}))
}

// AgentsByID are some agents, by their IDs.
func (r *Reader) AgentsByID(ctx context.Context, agents []int64) (map[int64]Agent, error) {
	out := make(map[int64]Agent, len(agents))
	if len(agents) == 0 {
		return out, nil
	}
	got, err := r.agents(ctx, conditions{[]string{`a.id IN (SELECT value FROM json_each(?))`}, []any{pipedomain.IDs(agents)}}, statedb.PageArgs{Size: len(agents)})
	for _, a := range got.Items {
		out[a.ID] = a
	}
	return out, err
}

// agentUUID asks for one agent.
const agentUUID = `a.uuid = ?`

func (r *Reader) agents(ctx context.Context, c conditions, page statedb.PageArgs) (statedb.Paged[Agent], error) {
	return list(ctx, r, statedb.Spec[Agent]{
		Select: `a.id, a.uuid, a.name, c.uuid, q.uuid, q.key, a.tags, a.priority, a.hostname, a.ip_address, a.version, a.os, a.arch,
			a.connected_at, a.stopping_at, a.disconnected_at, a.lost_at, a.paused_until,
			(SELECT max(finished_at) FROM jobs WHERE agent_id = a.id AND finished_at IS NOT NULL),
			(SELECT max(id) FROM jobs WHERE agent_id = a.id AND ` + jobAtWork + `), (SELECT max(build_id) FROM jobs WHERE agent_id = a.id AND ` + jobAtWork + `),
			u.id IS NOT NULL, coalesce(u.id, 0), coalesce(u.uuid, ''), coalesce(u.email, ''), coalesce(u.name, ''), coalesce(u.created_at, a.connected_at)`,
		From:  `FROM agents a JOIN clusters c ON c.id = a.cluster_id JOIN queues q ON q.id = a.queue_id LEFT JOIN users u ON u.id = a.creator_id`,
		Where: c.where, Args: c.args, ID: `a.id`, Descending: true, Page: page,
		Scan: func(scan func(dest ...any) error) (Agent, error) {
			var (
				a     Agent
				u     orgdomain.User
				tags  string
				known bool
			)
			if err := scan(slices.Concat([]any{
				&a.ID, &a.UUID, &a.Name, &a.Cluster, &a.Queue, &a.QueueKey, &tags, &a.Priority, &a.Hostname, &a.IPAddress, &a.Version, &a.OS, &a.Arch,
				orgdomain.Time(&a.ConnectedAt), pipedomain.MaybeTime(&a.StoppingAt), pipedomain.MaybeTime(&a.DisconnectedAt), pipedomain.MaybeTime(&a.LostAt),
				pipedomain.MaybeTime(&a.PausedUntil), pipedomain.MaybeTime(&a.LastJobFinishedAt), &a.Job, &a.Build, &known,
			}, orgdomain.UserScan(&u))...); err != nil {
				return a, err
			}
			if known {
				a.Creator = &u
			}
			if err := json.Unmarshal([]byte(tags), &a.Tags); err != nil {
				return a, fmt.Errorf("%w: an agent: %w", statedb.ErrDatabase, err)
			}
			return a, nil
		},
	})
}
