package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// notice is one webhook event, before it is known who hears it.
type notice struct {
	about Subject
	// withheld is why the twin can't say whether Buildkite sends it.
	withheld string
	// only, if not 0, is the one service that it is for.
	only int64
	// clusterOf is the cluster that each pipeline of the organisation is in, by their
	// UUIDs, for a notice about an agent.
	clusterOf map[string]string
}

// clusters are those of the pipelines that a service is about.
func (n notice) clusters(s hookproj.Service) []string {
	var out []string
	for _, p := range s.Targets.Pipelines {
		if c := n.clusterOf[p]; c != "" {
			out = append(out, c)
		}
	}
	return out
}

// noticesOf are the webhook events that an event is told as, in the order they are sent.
// Those of builds and jobs come from what the event changed, and so whatever event it was.
func (o *Outbox) noticesOf(ctx context.Context, ev eventlog.Event) ([]notice, error) {
	if ref, event := agentOf(ev.Payload); event != "" {
		first, err := o.agentNotice(ctx, ref.Organization, ref.Agent, event)
		if err != nil {
			return nil, err
		}
		rest, err := o.buildNotices(ctx, ev)
		return append([]notice{first}, rest...), err // a lost agent's job ends because of it
	}
	switch p := ev.Payload.(type) {
	case hookdomain.ServiceCreated:
		return o.ping(ctx, p.Organization, func(s hookproj.Service) bool { return s.ID == ev.Seq }, "")
	case hookdomain.ServiceUpdated:
		return o.ping(ctx, p.Organization, func(s hookproj.Service) bool { return s.Number == p.Service }, "")
	case hookdomain.ServiceEnabled:
		return o.ping(ctx, p.Organization, func(s hookproj.Service) bool { return s.Number == p.Service }, "whether a webhook that is enabled is sent a ping isn't documented (K65)")
	}
	return o.buildNotices(ctx, ev)
}

// ping is the notice that a service's settings have changed, for that service. One that
// is disabled is sent nothing.
func (o *Outbox) ping(ctx context.Context, slug string, is func(hookproj.Service) bool, withheld string) ([]notice, error) {
	organization, err := o.organization(ctx, func(o orgproj.Organization) bool { return o.Slug == slug })
	if err != nil {
		return nil, err
	}
	all, err := o.world.Hooks.Enabled(ctx, organization.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	for _, s := range all {
		if is(s) {
			return []notice{{about: Subject{Event: hookdomain.EventPing, Organization: organization}, only: s.ID, withheld: withheld}}, nil
		}
	}
	return nil, nil
}

func (o *Outbox) organization(ctx context.Context, is func(orgproj.Organization) bool) (orgproj.Organization, error) {
	all, err := o.world.Who.Organizations(ctx)
	if err != nil {
		return orgproj.Organization{}, err //nolint:wrapcheck // it says what it is
	}
	if i := slices.IndexFunc(all, is); i >= 0 {
		return all[i], nil
	}
	return orgproj.Organization{}, fmt.Errorf("an organization: %w", orgproj.ErrNotFound)
}

func (o *Outbox) agentNotice(ctx context.Context, slug, name, event string) (notice, error) {
	organization, err := o.organization(ctx, func(o orgproj.Organization) bool { return o.Slug == slug })
	if err != nil {
		return notice{}, err
	}
	agent, err := o.world.Builds.LastNamed(ctx, slug, name)
	if err != nil {
		return notice{}, fmt.Errorf("an agent: %w", err)
	}
	if agent.State() == buildproj.Stopped { // "This happens when an agent is instructed to stop from the API"
		event = hookdomain.EventAgentStopped
	}
	clusterOf, err := o.world.Pipelines.ClustersOf(ctx, organization.ID)
	if err != nil {
		return notice{}, err //nolint:wrapcheck // it says what it is
	}
	return notice{about: Subject{Event: event, Organization: organization, Agent: &agent}, clusterOf: clusterOf}, nil
}

// told is a webhook event of a build, or of one of its jobs, by its place in the change.
type told struct {
	event    string
	job      int // -1 for the build's own
	withheld string
}

// The states and the event of builds that this twin has once card 322 is in, by name so
// that either comes first.
const (
	jobTimedOut  jobs.State    = "timed_out"
	jobExpired   jobs.State    = "expired"
	lifetimeOver eventlog.Type = "build_lifetime_reached"
)

func over(s jobs.State) bool {
	return slices.Contains([]jobs.State{jobs.Finished, jobs.Canceled, jobs.Broken, jobTimedOut, jobExpired}, s)
}

// told is what an event of a type did to a build, as webhook events, each once: first that
// a new build is scheduled, then the jobs that were opened, began or ended, then what the
// build has come to, then the jobs that can now be run (twin).
func tellings(cause eventlog.Type, c buildproj.BuildChange) []told {
	var out, scheduled []told
	if c.Was == "" {
		out = append(out, told{hookdomain.EventBuildScheduled, -1, ""})
	}
	opened := false
	for i, j := range c.Jobs {
		opened = opened || j.Opened
		switch {
		case j.Opened:
			out = append(out, told{hookdomain.EventJobActivated, i, ""})
		case j.Kind == steps.KindBlock, j.Kind == steps.KindInput:
			// One that is cancelled or can never be opened was never activated (K63).
		case over(j.State) && !over(j.Was) && j.Kind == steps.KindWait:
			out = append(out, told{hookdomain.EventJobFinished, i, "whether a wait that is over is announced as a finished job isn't documented (K62)"})
		case over(j.State) && !over(j.Was):
			out = append(out, told{hookdomain.EventJobFinished, i, ""})
		case j.State == jobs.Running:
			out = append(out, told{hookdomain.EventJobStarted, i, ""})
		case j.State == jobs.Scheduled:
			scheduled = append(scheduled, told{hookdomain.EventJobScheduled, i, ""})
		}
	}
	if event, withheld := entered(cause, c, opened); event != "" {
		out = append(out, told{event, -1, withheld})
	}
	return append(out, scheduled...)
}

// entered is the webhook event of the state that a build has come to, or empty if it was in it
// before. One that was blocked goes on as somebody opens a block, so if it is blocked still
// it has come to a block again (K60).
func entered(cause eventlog.Type, c buildproj.BuildChange, opened bool) (event, withheld string) {
	if c.Was == c.State && (c.State != jobs.BuildBlocked || !opened) {
		return "", ""
	}
	const again = "whether a build that goes on is announced as %s again isn't documented (K61)"
	switch {
	case c.State.Over():
		if cause == lifetimeOver && c.Was == jobs.BuildBlocked && c.State != jobs.BuildCanceled {
			return "", "" // "When Buildkite Pipelines marks an overdue blocked build as passed or failed, it does not send customer webhooks"
		}
		return hookdomain.EventBuildFinished, ""
	case c.State == jobs.BuildFailing:
		return hookdomain.EventBuildFailing, ""
	case c.State == jobs.BuildRunning && c.Was == jobs.BuildFailing:
		return hookdomain.EventBuildRunning, fmt.Sprintf(again, "running")
	case c.State == jobs.BuildRunning:
		return hookdomain.EventBuildRunning, ""
	case c.State == jobs.BuildScheduled && c.Was != "": // a new one is told of first
		return hookdomain.EventBuildScheduled, fmt.Sprintf(again, "scheduled")
	}
	return "", ""
}

// buildNotices are those of the builds that the event changed, and of their jobs.
func (o *Outbox) buildNotices(ctx context.Context, ev eventlog.Event) ([]notice, error) {
	changes, err := o.world.Builds.Changes(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	var out []notice
	for _, c := range changes {
		all := tellings(ev.Type(), c)
		if len(all) == 0 {
			continue
		}
		build, err := o.world.Builds.ByID(ctx, c.Build)
		if err != nil {
			return nil, fmt.Errorf("a build: %w", err)
		}
		pipelines, err := o.world.Pipelines.ByID(ctx, []int64{build.PipelineID})
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
		pipeline, ok := pipelines[build.PipelineID]
		if !ok {
			return nil, fmt.Errorf("%w: a build's pipeline", projection.ErrDatabase)
		}
		organization, err := o.organization(ctx, func(o orgproj.Organization) bool { return o.ID == pipeline.OrganizationID })
		if err != nil {
			return nil, err
		}
		for _, t := range all {
			n := notice{about: Subject{Event: t.event, Organization: organization, Pipeline: &pipeline, Build: &build}, withheld: t.withheld}
			if t.job >= 0 {
				job, err := o.world.Builds.JobByID(ctx, c.Jobs[t.job].Job)
				if err != nil {
					return nil, fmt.Errorf("a job: %w", err)
				}
				n.about.Job = &job
			}
			out = append(out, n)
		}
	}
	return out, nil
}
