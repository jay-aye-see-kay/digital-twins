// Package webhook derives the webhooks that an organisation's notification services are
// owed from the event log (docs/buildkite.md, "Webhooks").
//
// A webhook is an effect, so it is no event: Owes works each one out in the tick of the
// event that causes it, body included. How it is kept, sent, recorded and waited for is
// any twin's (internal/engine/outbox). What is here is what of it is Buildkite's: which
// webhook events an event is told as (notices.go), to which services, the request and
// its token or signature, and that a failure leads to nothing.
//
// The bodies are internal/buildkite/rest's, behind Renderer, so that the objects in them
// are those REST serves.
package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Timeout is how long whoever a webhook goes to has to answer, on a wall clock. No page
// says how long Buildkite gives them: it is the twin's choice, and what GitHub gives
// (docs/buildkite.md, K7).
const Timeout = 10 * time.Second

// World is what the rules and a renderer read, as an event leaves it.
type World struct {
	Who       *orgproj.Reader
	Pipelines *pipeproj.Reader
	Builds    *buildproj.Reader
	Hooks     *hookproj.Reader
}

// Subject is what a webhook event is about: a job with its build and pipeline, a build
// with its pipeline, an agent, or for a ping none of them.
type Subject struct {
	// Event is its name, such as build.finished.
	Event        string
	Organization orgproj.Organization
	Pipeline     *pipeproj.Pipeline
	Build        *buildproj.Build
	Job          *buildproj.Job
	Agent        *buildproj.Agent
}

// Renderer makes the bodies (rest.NewWebhookBodies). Render reads all that a body needs of
// the world, and complete then makes it of that alone, whenever and as often as it is asked
// (outbox.Call.Make): no clock, no random source, no request.
type Renderer interface {
	Render(ctx context.Context, w World, about Subject, to hookproj.Service) (complete func() ([]byte, error), err error)
}

// Outbox is the twin's outbox with Buildkite's rules: every webhook that the log has
// caused.
type Outbox struct {
	*outbox.Outbox

	proj     *projection.Projection
	world    World
	renderer Renderer
	// hooked is false until the log has a notification service: until then an event
	// costs a type assertion.
	hooked bool
}

var _ outbox.Rules = (*Outbox)(nil)

// New is an empty outbox over the projection, to be sent as cfg says, but for how long
// there is to answer. Every webhook is past until Loaded.
func New(proj *projection.Projection, w World, r Renderer, cfg outbox.Config) (*Outbox, error) {
	o := &Outbox{proj: proj, world: w, renderer: r}
	cfg.Timeout = Timeout
	var err error
	if o.Outbox, err = outbox.New(o, cfg); err != nil {
		return nil, err //nolint:wrapcheck // it names the config
	}
	return o, nil
}

// About is what a webhook is known by.
type About struct {
	// Service is the notification service it goes to, by its UUID, and Number its number
	// in the organisation, as an event names it.
	Service, Organization, Event string
	Number                       int
	Mode                         hookdomain.TokenMode
}

// Owes implements outbox.Rules. An attempt owes nothing, whatever came of it: no page
// says that Buildkite tries again (K7).
func (o *Outbox) Owes(ev eventlog.Event) (owed []outbox.Call, err error) {
	if !o.hooked {
		if _, ok := ev.Payload.(hookdomain.ServiceCreated); !ok {
			return nil, nil
		}
		o.hooked = true
	}
	// Reads here release nothing, as the log is in the middle of a tick.
	err = o.proj.Pinned(ev.At, func() error {
		owed, err = o.owed(context.Background(), ev)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("webhooks: %w", err)
	}
	return owed, nil
}

func (o *Outbox) owed(ctx context.Context, ev eventlog.Event) ([]outbox.Call, error) {
	notices, err := o.noticesOf(ctx, ev)
	if err != nil || len(notices) == 0 {
		return nil, err
	}
	var out []outbox.Call
	services := map[int64][]hookproj.Service{}
	for _, n := range notices {
		organization := n.about.Organization.ID
		if _, read := services[organization]; !read {
			if services[organization], err = o.world.Hooks.Enabled(ctx, organization); err != nil {
				return nil, err //nolint:wrapcheck // it says what it is
			}
		}
		for _, s := range services[organization] {
			if n.only != 0 && n.only != s.ID {
				continue
			}
			told, withheld := n.tells(s)
			if !told {
				continue
			}
			c, err := o.call(ctx, ev, n, s, withheld)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
	}
	return out, nil
}

// tells says whether a service is told of a notice, by the events it asks for and what
// it is narrowed to. withheld is why the twin can't know.
func (n notice) tells(s hookproj.Service) (told bool, withheld string) {
	about := n.about
	if !slices.Contains(s.Events, about.Event) {
		return false, ""
	}
	if about.Job != nil && len(s.Targets.Queues) > 0 && (about.Job.Queue == nil || !slices.Contains(s.Targets.Queues, *about.Job.Queue)) {
		return false, "" // "jobs whose queue ID is in the list"
	}
	if about.Pipeline != nil {
		if !pipedomain.MatchBranch(&s.Branches, about.Build.Branch) {
			return false, ""
		}
		listed := slices.Contains(s.Targets.Pipelines, about.Pipeline.UUID)
		switch s.Scope {
		case hookdomain.ScopeSomePipelines:
			return listed, n.withheld
		case hookdomain.ScopeExceptPipelines:
			return !listed, n.withheld
		case hookdomain.ScopeSomeClusters:
			return about.Pipeline.Cluster != nil && slices.Contains(s.Targets.Clusters, *about.Pipeline.Cluster), n.withheld
		case hookdomain.ScopeAll, hookdomain.ScopeSomeTeams:
		}
		return true, n.withheld
	}
	if about.Agent != nil {
		switch s.Scope {
		case hookdomain.ScopeSomePipelines:
			return true, "whether a webhook of some pipelines is told of agents isn't documented (K66)"
		case hookdomain.ScopeExceptPipelines: // "excluding a pipeline also excludes events from every agent in that pipeline's cluster"
			return !slices.Contains(n.clusters(s), about.Agent.Cluster), n.withheld
		case hookdomain.ScopeSomeClusters: // (believed; K66)
			return slices.Contains(s.Targets.Clusters, about.Agent.Cluster), n.withheld
		case hookdomain.ScopeAll, hookdomain.ScopeSomeTeams:
		}
	}
	return true, n.withheld
}

// call is a webhook as the outbox takes it: due as it is caused.
func (o *Outbox) call(ctx context.Context, ev eventlog.Event, n notice, s hookproj.Service, withheld string) (outbox.Call, error) {
	c := outbox.Call{
		URL: s.URL, InsecureSSL: !s.TLSVerify, Due: ev.At, Reason: withheld,
		About: About{Service: s.UUID, Number: s.Number, Organization: n.about.Organization.Slug, Event: n.about.Event, Mode: s.TokenMode},
	}
	if withheld != "" {
		return c, nil
	}
	var err error
	if c.Make, err = o.renderer.Render(ctx, o.world, n.about, s); err != nil {
		return c, fmt.Errorf("%s: %w", n.about.Event, err)
	}
	c.Headers = []outbox.Header{{Name: "Content-Type", Value: "application/json"}, {Name: "X-Buildkite-Event", Value: n.about.Event}}
	token := *s.Token
	if s.TokenMode == hookdomain.ModeToken {
		c.Headers = append(c.Headers, outbox.Header{Name: HeaderToken, Value: token})
		return c, nil
	}
	c.Stamp = func(at time.Time, body []byte) []outbox.Header {
		return []outbox.Header{{Name: HeaderSignature, Value: Sign(token, at, body)}}
	}
	return c, nil
}

// The headers of the two modes, of which a webhook has one.
const (
	HeaderToken     = "X-Buildkite-Token" //nolint:gosec // G101: a header's name
	HeaderSignature = "X-Buildkite-Signature"
)

// Sign is the value of X-Buildkite-Signature for a body that is sent at a time: the time in
// whole seconds, and "OpenSSL::HMAC.hexdigest("sha256", secret, "#{timestamp}.#{webhook_request_body}")",
// as the page's example verifies it. The time is that of the sending, "not the time when
// the underlying event occurred".
func Sign(token string, at time.Time, body []byte) string {
	stamp := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(stamp + "."))
	mac.Write(body)
	return "timestamp=" + stamp + ",signature=" + hex.EncodeToString(mac.Sum(nil))
}

// Attempt implements outbox.Rules.
func (*Outbox) Attempt(call int64, o outbox.Outcome) outbox.Attempt {
	p := hookdomain.DeliveryAttempted{Delivery: call, Ended: hookdomain.Broken, Duration: int64(o.Took / time.Second)}
	switch o.End {
	case outbox.TimedOut:
		p.Ended = hookdomain.TimedOut
	case outbox.Refused:
		p.Ended = hookdomain.Refused
	case outbox.Unresolved:
		p.Ended = hookdomain.Unresolved
	case outbox.Untrusted:
		p.Ended = hookdomain.Untrusted
	case outbox.Answered:
		p.Ended, p.Status, p.Cut = hookdomain.Answered, o.Code, o.Cut
		for _, h := range o.Headers {
			p.Headers = append(p.Headers, hookdomain.Header(h))
		}
		p = p.WithBody(o.Body)
	case outbox.Broken:
	}
	return p
}

// agentOf is which agent an event is about, and the webhook event it is told as, or two
// empty texts.
func agentOf(p eventlog.Payload) (ref builddomain.AgentRef, event string) {
	switch p := p.(type) {
	case builddomain.AgentConnected:
		return builddomain.AgentRef{Organization: p.Organization, Agent: p.Name}, hookdomain.EventAgentConnected
	case builddomain.AgentLost:
		return p.AgentRef, hookdomain.EventAgentLost
	case builddomain.AgentStopping:
		return p.AgentRef, hookdomain.EventAgentStopping
	case builddomain.AgentDisconnected: // or agent.stopped, if it was told to
		return p.AgentRef, hookdomain.EventAgentDisconnected
	}
	return builddomain.AgentRef{}, ""
}
