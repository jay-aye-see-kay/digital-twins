package builddomain

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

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
func Agents(db statedb.DB, organization int64, f AgentFilter, page statedb.PageArgs) statedb.Paged[Agent] {
	c := conditions{[]string{`a.organization_id = ?`, here}, []any{organization}}
	for _, by := range []struct{ column, value string }{{`a.name`, f.Name}, {`a.hostname`, f.Hostname}, {`a.version`, f.Version}, {`q.uuid`, f.Queue}} {
		if by.value != "" {
			c.and(by.column+` = ?`, by.value)
		}
	}
	return orgdomain.Page(db, agentsWhere(c), page)
}

const agentUUID = `a.uuid = ?`

// AgentByUUID is an organisation's agent with a UUID, wherever it is now.
func AgentByUUID(db statedb.DB, organization int64, uuid string) (Agent, bool) {
	return orgdomain.First(db, agentsWhere(conditions{[]string{`a.organization_id = ?`, agentUUID}, []any{organization, uuid}}))
}

// AgentsByID are some agents, by their IDs.
func AgentsByID(db statedb.DB, agents ...int64) map[int64]Agent {
	out := make(map[int64]Agent, len(agents))
	if len(agents) == 0 {
		return out
	}
	for _, a := range orgdomain.Page(db, agentsWhere(conditions{[]string{`a.id IN (SELECT value FROM json_each(?))`}, []any{pipedomain.IDs(agents)}}), statedb.PageArgs{Size: len(agents)}).Items {
		out[a.ID] = a
	}
	return out
}

// LastNamed is the last agent of an organisation, by its slug, that had a name, whether
// or not it has gone since. There is one.
func LastNamed(db statedb.DB, organization, name string) Agent {
	return orgdomain.The(db, agentsWhere(conditions{[]string{`a.organization_id = (SELECT id FROM organizations WHERE slug = ?)`, `a.name = ?`}, []any{organization, name}}))
}

func agentsWhere(c conditions) statedb.Spec[Agent] {
	return statedb.Spec[Agent]{
		Select: `a.id, a.uuid, a.name, c.uuid, q.uuid, q.key, a.tags, a.priority, a.hostname, a.ip_address, a.version, a.os, a.arch,
			a.connected_at, a.stopping_at, a.disconnected_at, a.lost_at, a.paused_until,
			(SELECT max(finished_at) FROM jobs WHERE agent_id = a.id AND finished_at IS NOT NULL),
			(SELECT max(j.id) FROM jobs j WHERE j.agent_id = a.id AND ` + atWork + `), (SELECT max(j.build_id) FROM jobs j WHERE j.agent_id = a.id AND ` + atWork + `),
			u.id IS NOT NULL, coalesce(u.id, 0), coalesce(u.uuid, ''), coalesce(u.email, ''), coalesce(u.name, ''), coalesce(u.created_at, a.connected_at)`,
		From:  `FROM agents a JOIN clusters c ON c.id = a.cluster_id JOIN queues q ON q.id = a.queue_id LEFT JOIN users u ON u.id = a.creator_id`,
		Where: c.where, Args: c.args, ID: `a.id`, Descending: true,
		Scan: func(scan func(dest ...any) error) (Agent, error) {
			var (
				a     Agent
				u     orgdomain.User
				known bool
			)
			if err := scan(slices.Concat([]any{
				&a.ID, &a.UUID, &a.Name, &a.Cluster, &a.Queue, &a.QueueKey, statedb.ScanJSON(&a.Tags), &a.Priority, &a.Hostname, &a.IPAddress, &a.Version, &a.OS, &a.Arch,
				statedb.ScanTime(&a.ConnectedAt), statedb.ScanMaybeTime(&a.StoppingAt), statedb.ScanMaybeTime(&a.DisconnectedAt), statedb.ScanMaybeTime(&a.LostAt),
				statedb.ScanMaybeTime(&a.PausedUntil), statedb.ScanMaybeTime(&a.LastJobFinishedAt), &a.Job, &a.Build, &known,
			}, u.Columns())...); err != nil {
				return a, err
			}
			if known {
				a.Creator = &u
			}
			return a, nil
		},
	}
}
