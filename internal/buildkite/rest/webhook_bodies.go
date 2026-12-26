package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/webhook"
)

// The bodies of webhooks (docs/buildkite.md, "Webhooks"): the objects that REST serves,
// made by the same code and held against the same description, as nobody's token reads
// them. So what REST shows only to a token that may write is as it is without: a
// webhook's receiver is told no secret of a pipeline.

// WebhookBodies renders them: the webhook.Renderer that a twin is given.
type WebhookBodies struct {
	api        string
	configured configurations
}

var _ webhook.Renderer = (*WebhookBodies)(nil)

// NewWebhookBodies returns the renderer. origin is where the bodies' addresses of the API are
// rooted, such as http://127.0.0.1:8081: where the receiver reaches the twin, as a webhook
// has no request to take it from.
func NewWebhookBodies(origin string) *WebhookBodies {
	return &WebhookBodies{api: strings.TrimRight(origin, "/")}
}

// sender is "the user who created the webhook", in the two fields of the examples.
type sender struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// body is a webhook's, in the order of the examples. Each kind of event has some of it.
type body struct {
	Event        string          `json:"event"`
	Job          json.RawMessage `json:"job,omitempty"`
	Build        json.RawMessage `json:"build,omitempty"`
	Pipeline     json.RawMessage `json:"pipeline,omitempty"`
	Agent        json.RawMessage `json:"agent,omitempty"`
	Service      *pinged         `json:"service,omitempty"`
	Organization json.RawMessage `json:"organization,omitempty"`
	Sender       sender          `json:"sender"`
}

// pinged is the service that a ping is from, in the fields of its example.
type pinged struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Settings struct {
		URL string `json:"url"`
	} `json:"settings"`
}

// Render implements webhook.Renderer. A build "does not contain job data", and has no
// pipeline either, as that is beside it (believed; K67).
func (p *WebhookBodies) Render(ctx context.Context, w webhook.World, about webhook.Subject, to hookproj.Service) (func() ([]byte, error), error) {
	x := &exchange{op: operation{id: "webhook " + about.Event}, api: p.api, token: orgproj.Token{Organization: about.Organization}, configured: &p.configured}
	ctx = context.WithValue(ctx, exchangeKey{}, x)
	s := &service{Config{Read: Readers{Who: w.Who, Pipelines: w.Pipelines, Builds: w.Builds, Hooks: w.Hooks}}}
	from := sender{to.CreatedBy.UUID, to.CreatedBy.Name}
	switch {
	case about.Agent != nil:
		has, err := s.jobOf(ctx, *about.Agent)
		if err != nil {
			return nil, err
		}
		return func() ([]byte, error) {
			agent, err := part[oas.Agent](x.agent(*about.Agent, has))
			return body{Event: about.Event, Agent: agent, Sender: from}.encode(err)
		}, nil
	case about.Build != nil:
		return s.buildBody(ctx, about, from)
	}
	ping := &pinged{ID: to.UUID, Provider: hookdomain.Provider}
	ping.Settings.URL = to.URL
	return func() ([]byte, error) {
		organization, err := part[oas.Organization](x.organization(about.Organization))
		return body{Event: about.Event, Service: ping, Organization: organization, Sender: from}.encode(err)
	}, nil
}

// buildBody is the body of a build's webhook, or of one of its jobs'.
func (s *service) buildBody(ctx context.Context, about webhook.Subject, from sender) (func() ([]byte, error), error) {
	x := exchangeFrom(ctx)
	counts, err := s.Read.Builds.Counts(ctx, []int64{about.Pipeline.ID})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	var agents map[int64]buildproj.Agent
	if about.Job != nil {
		if agents, err = s.agentsOf(ctx, []buildproj.Job{*about.Job}); err != nil {
			return nil, err
		}
	}
	return func() ([]byte, error) {
		at := x.buildAddress(*about.Pipeline, *about.Build)
		whole, err := x.pipeline(*about.Pipeline, counts[about.Pipeline.ID])
		if err != nil {
			return nil, err
		}
		out := body{Event: about.Event, Sender: from}
		out.Build, err = part[oas.Build](build(at, *about.Build))
		pipeline, err2 := part[oas.Pipeline](whole)
		if out.Pipeline = pipeline; about.Job == nil {
			return out.encode(err, err2)
		}
		job, err3 := part[oas.Job](x.job(at, *about.Job, agents))
		if err3 == nil {
			out.Job, err3 = withRetriedBy(job, about.Job.Source)
		}
		return out.encode(err, err2, err3)
	}, nil
}

// encode is the body as it is sent, unless making a part of it failed.
func (b body) encode(failed ...error) ([]byte, error) {
	if err := errors.Join(failed...); err != nil {
		return nil, err
	}
	var data bytes.Buffer
	e := json.NewEncoder(&data)
	e.SetEscapeHTML(false) // as REST's answers are
	if err := e.Encode(b); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	return bytes.TrimSpace(data.Bytes()), nil
}

// withRetriedBy is a job whose retry_source says who retried it, which the webhooks' page
// has in it and REST's hasn't: the name and the address of who did by hand, and null for a
// retry that Buildkite made.
func withRetriedBy(job json.RawMessage, source *buildproj.RetrySource) (json.RawMessage, error) {
	if source == nil {
		return job, nil
	}
	type person struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	type retrySource struct {
		JobID     string  `json:"job_id"`
		RetryType string  `json:"retry_type"`
		RetriedBy *person `json:"retried_by"`
	}
	as := retrySource{JobID: source.UUID, RetryType: source.Type}
	if source.By != nil {
		as.RetriedBy = &person{source.By.Name, source.By.Email}
	}
	whole, err := json.Marshal(as)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	was := fmt.Appendf(nil, `{"job_id":%q,"retry_type":%q}`, source.UUID, source.Type)
	if bytes.Count(job, was) != 1 {
		return nil, fmt.Errorf("%w: a retried job's retry_source isn't %s", ErrRepresentation, was)
	}
	return bytes.Replace(job, was, whole, 1), nil
}

// part is one object of a body, as REST would send it.
func part[T any, P interface {
	*T
	coder
}](o object) (json.RawMessage, error) {
	v, err := represent[T, P](o)
	if err != nil {
		return nil, err
	}
	var e jx.Encoder
	P(v).Encode(&e)
	return e.Bytes(), nil
}
