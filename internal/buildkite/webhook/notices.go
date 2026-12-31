package webhook

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
func (n notice) clusters(s hookdomain.NotificationService) []string {
	var out []string
	for _, p := range s.Targets.Pipelines {
		if c := n.clusterOf[p]; c != "" {
			out = append(out, c)
		}
	}
	return out
}

// noticesOf are the webhook events that a write is told as, in the order they are sent.
// Those of builds and jobs come from what the write changed, and so whatever write it was.
func noticesOf(db statedb.DB, w write.Write) []notice {
	if ref, event := agentOf(w.Payload); event != "" {
		return append([]notice{agentNotice(db, ref.Organization, ref.Agent, event)}, buildNotices(db, w)...) // a lost agent's job ends because of it
	}
	switch p := w.Payload.(type) {
	case hookdomain.ServiceCreated:
		return ping(db, p.Organization, func(s hookdomain.NotificationService) bool { return s.ID == w.Seq }, "")
	case hookdomain.ServiceUpdated:
		return ping(db, p.Organization, func(s hookdomain.NotificationService) bool { return s.Number == p.Service }, "")
	case hookdomain.ServiceEnabled:
		return ping(db, p.Organization, func(s hookdomain.NotificationService) bool { return s.Number == p.Service }, "whether a webhook that is enabled is sent a ping isn't documented (K65)")
	}
	return buildNotices(db, w)
}

// ping is the notice that a service's settings have changed, for that service. One that
// is disabled is sent nothing.
func ping(db statedb.DB, slug string, is func(hookdomain.NotificationService) bool, withheld string) []notice {
	in := organization(db, func(o orgdomain.Organization) bool { return o.Slug == slug })
	for _, s := range hookdomain.Enabled(db, in.ID) {
		if is(s) {
			return []notice{{about: Subject{Event: hookdomain.EventPing, Organization: in}, only: s.ID, withheld: withheld}}
		}
	}
	return nil
}

// organization is the one that a write is of.
func organization(db statedb.DB, is func(orgdomain.Organization) bool) orgdomain.Organization {
	all := orgdomain.Organizations(db)
	return all[slices.IndexFunc(all, is)]
}

func agentNotice(db statedb.DB, slug, name, event string) notice {
	in, agent := organization(db, func(o orgdomain.Organization) bool { return o.Slug == slug }), builddomain.LastNamed(db, slug, name)
	if agent.State() == builddomain.Stopped { // "This happens when an agent is instructed to stop from the API"
		event = hookdomain.EventAgentStopped
	}
	return notice{about: Subject{Event: event, Organization: in, Agent: &agent}, clusterOf: pipedomain.ClustersOf(db, in.ID)}
}

// told is a webhook event of a build, or of one of its jobs, by its place in the change.
type told struct {
	event    string
	job      int // -1 for the build's own
	withheld string
}

// told is what a write of a type did to a build, as webhook events, each once: first that
// a new build is scheduled, then the jobs that were opened, began or ended, then what the
// build has come to, then the jobs that can now be run (twin).
func tellings(cause write.Type, c builddomain.BuildChange) []told {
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
		case j.State.Over() && !j.Was.Over() && j.Kind == steps.KindWait:
			out = append(out, told{hookdomain.EventJobFinished, i, "whether a wait that is over is announced as a finished job isn't documented (K62)"})
		case j.State.Over() && !j.Was.Over():
			out = append(out, told{hookdomain.EventJobFinished, i, ""})
		case j.State == jobs.Running:
			out = append(out, told{hookdomain.EventJobStarted, i, ""})
		case j.State == jobs.Scheduled:
			t := told{hookdomain.EventJobScheduled, i, ""}
			if j.Again {
				t.withheld = "whether a job that had to wait again is announced as scheduled again isn't documented (K68)"
			}
			scheduled = append(scheduled, t)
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
func entered(cause write.Type, c builddomain.BuildChange, opened bool) (event, withheld string) {
	if c.Was == c.State && (c.State != jobs.BuildBlocked || !opened) {
		return "", ""
	}
	const again = "whether a build that goes on is announced as %s again isn't documented (K61)"
	switch {
	case c.State.Over():
		if cause == builddomain.TypeBuildLifetimeReached && c.Was == jobs.BuildBlocked && c.State != jobs.BuildCanceled {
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
func buildNotices(db statedb.DB, w write.Write) (out []notice) {
	for _, c := range builddomain.Changes(db, w.Seq) {
		all := tellings(w.Type(), c)
		if len(all) == 0 {
			continue
		}
		build := builddomain.BuildByID(db, c.Build)
		pipeline := pipedomain.PipelinesByID(db, build.PipelineID)[build.PipelineID]
		in := organization(db, func(o orgdomain.Organization) bool { return o.ID == pipeline.OrganizationID })
		for _, t := range all {
			n := notice{about: Subject{Event: t.event, Organization: in, Pipeline: &pipeline, Build: &build}, withheld: t.withheld}
			if t.job >= 0 {
				n.about.Job = new(builddomain.JobByID(db, c.Jobs[t.job].Job))
			}
			out = append(out, n)
		}
	}
	return out
}
