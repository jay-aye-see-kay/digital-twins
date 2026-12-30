package server

import (
	"maps"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// ownControl is GitHub's half of the /_twin control plane, beside the one every
// twin has (internal/engine/control):
//
//	GET, POST, DELETE /_twin/faults  the fault rules in force, and what each has done
//	GET, PUT /_twin/consistency  the consistency settings
//	GET, PUT /_twin/actions  whether the twin starts workflow runs, and those it couldn't
//	POST /_twin/actions/dismiss  forget those
//	GET, PUT /_twin/limits  GitHub's limits on invitations (card 076)
//	GET, PUT /_twin/rate-limits  whether GitHub's rate limits are in force
//	GET  /_twin/webhooks  the deliveries Apps' webhooks are owed (outbox.Outbox.Routes)
//	POST /_twin/webhooks/deliver  send what is due, and say whether all is settled
//	POST /_twin/webhooks/wait  answer once all is settled
//	POST /_twin/actions/token  give a running job of a workflow run its token (a job_token_issued event)
//	GET  /_twin/actions/job  a job of a workflow run as a runner is handed it: its workflow file and its contexts
//	GET  /_twin/actions/artifacts  what the jobs of a job's run have left, each with a link to its archive
//	POST /_twin/actions/artifacts  have a running job leave an artifact, whose zip is the body (a check_run_updated event)
//	GET, POST, DELETE /_twin/runners  the rules that run workflows' jobs, what each has done, and
//	                         the jobs that wait
type ownControl struct {
	twin *twin.Twin
	// artifacts makes the links that artifacts are downloaded from.
	artifacts artifact.Links
}

func (c *ownControl) routes() control.Routes {
	s := c.twin.Shell
	out := control.Routes{
		"/_twin/faults":          control.Rules(s, c.faults, wantFault, scriptFault, faultdomain.FaultsCleared{}),
		"/_twin/consistency":     control.Settings(s, c.consistency, wantConsistency, setConsistency),
		"/_twin/actions":         control.Settings(s, c.actions, wantActions, setActions),
		"/_twin/actions/dismiss": {http.MethodPost: control.Causes(s, c.actions, wantDismissal, dismissRuns)},
		"/_twin/limits":          control.Settings(s, c.limits, wantLimits, setLimits),
		control.RateLimitsPath:   control.RateLimits(s, c.twin, ratelimit.Table),
		control.RunnersPath:      c.twin.RunnerRules(),
	}
	out["/_twin/actions/token"] = map[string]http.HandlerFunc{http.MethodPost: c.jobToken}
	out["/_twin/actions/job"] = map[string]http.HandlerFunc{http.MethodGet: c.jobHandOff}
	out[artifactsPath] = map[string]http.HandlerFunc{http.MethodPost: c.jobArtifact, http.MethodGet: c.runArtifacts}
	maps.Copy(out, c.webhooks())
	return out
}
