package server

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What Buildkite's website is for, or an agent's own API, and its REST API isn't
// (docs/buildkite.md#setting-a-world-up).

type ownControl struct{ twin *twin.Twin }

func (c ownControl) routes() control.Routes {
	s := c.twin.Shell
	return control.Routes{
		"/__control/users/{email}":              {http.MethodPut: control.Arranges(s, wantUser, c.putUser)},
		"/__control/orgs/{slug}":                {http.MethodPut: control.Arranges(s, wantOrg, putOrg)},
		"/__control/orgs/{slug}/agents/{agent}": {http.MethodPut: control.Arranges(s, wantAgent, putAgent)},
	}
}

// idJSON is the answer to a PUT, as REST shows the ID.
type idJSON struct {
	ID string `json:"id"`
}

const wantUser = `a user, such as {"name": "Ada", "tokens": {"ada-token": {"organization": "initech", "description": "CI", "scopes": ["read_builds"]}}}`

// userJSON is what a PUT of a user changes. The name is said once, as they sign up.
type userJSON struct {
	Name   *string               `json:"name"`
	Tokens map[string]*tokenJSON `json:"tokens"`
}

// tokenJSON is a token to be, in GET /v2/access-token's words. A null one is to be no longer.
type tokenJSON struct {
	Organization string     `json:"organization"`
	Description  string     `json:"description"`
	Scopes       []string   `json:"scopes"`
	ExpiresAt    *time.Time `json:"expires_at"`
}

func (c ownControl) putUser(r *http.Request, db projection.DB, do engine.Doer, body userJSON) (any, error) {
	email := r.PathValue("email")
	var writes []eventlog.Draft
	if _, name, there := orgdomain.User(db, email); !there {
		p := orgdomain.UserCreated{Email: email}
		if body.Name != nil {
			p.Name = *body.Name
		}
		writes = append(writes, eventlog.Draft{Actor: email, Payload: p})
	} else if err := control.Same("name of "+email, body.Name, name); err != nil {
		return nil, err
	}
	tokens, err := control.Tokens(email, body.Tokens, func(token string, t *tokenJSON) (string, bool, error) {
		is, err := c.twin.Reader().Token(r.Context(), token)
		if errors.Is(err, orgproj.ErrNotFound) {
			return "", false, nil
		}
		return is.User.Email, err == nil && t != nil && t.is(is, email), err //nolint:wrapcheck // it says what it is
	}, func(token string, t *tokenJSON) eventlog.Payload {
		if t == nil {
			return orgdomain.APITokenRevoked{Token: token}
		}
		return orgdomain.APITokenIssued{Token: token, User: email, Organization: t.Organization, Description: t.Description, Scopes: t.Scopes, ExpiresAt: t.ExpiresAt}
	})
	if err != nil {
		return nil, err
	}
	if _, err := do(append(writes, tokens...)...); err != nil {
		return nil, err
	}
	id, _, _ := orgdomain.User(db, email)
	return idJSON{id}, nil
}

func (t tokenJSON) is(is orgproj.Token, email string) bool {
	return orgdomain.Fold(is.User.Email) == orgdomain.Fold(email) && is.Organization.Slug == t.Organization && is.Description == t.Description && slices.Equal(is.Scopes, t.Scopes) &&
		(is.ExpiresAt == nil) == (t.ExpiresAt == nil) && (t.ExpiresAt == nil || is.ExpiresAt.Equal(*t.ExpiresAt))
}

const wantOrg = `an organization, such as {"owner": "ada@initech.test", "name": "Initech", "members": {"ben@initech.test": "admin"}, "clusters": {"Default cluster": {"default_queue": "default"}}}`

// orgJSON is what a PUT of an organisation changes. The name is said once, as it is made.
type orgJSON struct {
	// Owner makes it, and is its first administrator. Of one that is there they have to be one.
	Owner string  `json:"owner"`
	Name  *string `json:"name"`
	// Members are more administrators, by their addresses.
	Members map[string]orgdomain.Role `json:"members"`
	// Clusters are by their names, which nobody can change. The first administrator makes them.
	Clusters map[string]clusterJSON `json:"clusters"`

	// Its settings, in minutes, and the requests a minute that it may make.
	DefaultTimeout *int            `json:"default_command_step_timeout"`
	MaximumTimeout *int            `json:"maximum_command_step_timeout"`
	Expiry         *int            `json:"scheduled_job_expiry"`
	Lifetime       *int            `json:"maximum_build_lifetime"`
	RateLimits     *rateLimitsJSON `json:"rate_limits"`
}

// clusterJSON is a cluster as Buildkite's interface makes one, with a queue, by its key, that is
// the default one. REST makes the rest of its queues.
type clusterJSON struct {
	DefaultQueue string `json:"default_queue"`
}

type rateLimitsJSON struct {
	REST     *int `json:"rest"`
	RESTUser *int `json:"rest_user"`
}

func putOrg(r *http.Request, db projection.DB, do engine.Doer, body orgJSON) (any, error) {
	slug := r.PathValue("slug")
	switch _, name, there := orgdomain.Organization(db, slug); {
	case !there && body.Owner == "":
		return nil, fmt.Errorf("%w: there is no organization %q, and a new one has an owner", eventlog.ErrInvalid, slug)
	case !there:
		p := orgdomain.OrganizationCreated{Slug: slug}
		if body.Name != nil {
			p.Name = *body.Name
		}
		if _, err := do(eventlog.Draft{Actor: body.Owner, Payload: p}); err != nil {
			return nil, err
		}
	default:
		if err := control.Same("name of "+slug, body.Name, name); err != nil {
			return nil, err
		}
		if body.Owner != "" {
			if err := orgdomain.RequireMember(db, slug, body.Owner); err != nil {
				return nil, err //nolint:wrapcheck // it says what it is
			}
		}
	}
	var writes []eventlog.Draft
	harness := func(p eventlog.Payload) {
		writes = append(writes, eventlog.Draft{Actor: eventlog.HarnessActor, Payload: p})
	}
	for _, email := range slices.Sorted(maps.Keys(body.Members)) {
		if role := body.Members[email]; role != orgdomain.Admin || orgdomain.RequireMember(db, slug, email) != nil {
			harness(orgdomain.MemberAdded{Organization: slug, User: email, Role: role})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(body.Clusters)) {
		for _, p := range pipedomain.ClusterWith(db, slug, name, body.Clusters[name].DefaultQueue) {
			writes = append(writes, eventlog.Draft{Actor: orgdomain.Administrator(db, slug), Payload: p})
		}
	}
	timeouts := builddomain.TimeoutsSet{Organization: slug, Default: body.DefaultTimeout, Maximum: body.MaximumTimeout, Expiry: body.Expiry, Lifetime: body.Lifetime}
	if timeouts != (builddomain.TimeoutsSet{Organization: slug}) {
		harness(timeouts)
	}
	if l := body.RateLimits; l != nil {
		harness(orgdomain.RateLimitsSet{Organization: slug, REST: l.REST, RESTUser: l.RESTUser})
	}
	if _, err := do(writes...); err != nil {
		return nil, err
	}
	id, _, _ := orgdomain.Organization(db, slug)
	return idJSON{id}, nil
}

const wantAgent = `an agent, such as {"cluster": "Default cluster", "tags": ["queue=deploy"]}, or how one goes: {"connection_state": "disconnected"} or "lost"`

// agentJSON is an agent that connects, or how one that is connected goes.
type agentJSON struct {
	ConnectionState buildproj.ConnectionState `json:"connection_state"` // connected if it is left out

	Cluster   string   `json:"cluster"` // its name
	Tags      []string `json:"tags"`
	Priority  *int     `json:"priority"`
	Hostname  string   `json:"hostname"`
	IPAddress string   `json:"ip_address"`
	Version   string   `json:"version"`
	OS        string   `json:"os"`
	Arch      string   `json:"arch"`
}

func putAgent(r *http.Request, db projection.DB, do engine.Doer, body agentJSON) (any, error) {
	slug, name := r.PathValue("slug"), r.PathValue("agent")
	ref := builddomain.AgentRef{Organization: slug, Agent: name}
	var gone eventlog.Payload
	switch body.ConnectionState { //nolint:exhaustive // the others are REST's to say, or come of these
	case "", buildproj.Connected:
		p := builddomain.AgentConnected{
			Organization: slug, Name: name, Cluster: body.Cluster, Tags: body.Tags, Priority: body.Priority,
			Hostname: body.Hostname, IPAddress: body.IPAddress, Version: body.Version, OS: body.OS, Arch: body.Arch,
		}
		id, there := p.There(db)
		if !there {
			if _, err := do(eventlog.Draft{Actor: orgdomain.Administrator(db, slug), Payload: p}); err != nil {
				return nil, err
			}
			id, _ = p.There(db)
		}
		return idJSON{id}, nil
	case buildproj.Disconnected:
		gone = builddomain.AgentDisconnected{AgentRef: ref}
	case buildproj.Lost:
		gone = builddomain.AgentLost{AgentRef: ref}
	default:
		return nil, fmt.Errorf("%w: the connection_state is connected, disconnected or lost, not %q", eventlog.ErrInvalid, body.ConnectionState)
	}
	if !reflect.DeepEqual(body, agentJSON{ConnectionState: body.ConnectionState}) {
		return nil, fmt.Errorf("%w: an agent that goes has nothing else changed", eventlog.ErrInvalid)
	}
	_, err := do(eventlog.Draft{Actor: eventlog.HarnessActor, Payload: gone})
	return nil, err
}
