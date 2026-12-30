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

// ownControl is GitHub's half of the /__control control plane, beside the one every
// twin has (internal/engine/control):
//
//	GET, POST, DELETE /__control/faults  the fault rules in force, and what each has done
//	GET, PUT /__control/consistency  the consistency settings
//	GET, PUT /__control/actions  whether the twin starts workflow runs, and those it couldn't
//	POST /__control/actions/dismiss  forget those
//	GET, PUT /__control/limits  GitHub's limits on invitations (card 076)
//	GET, PUT /__control/rate-limits  whether GitHub's rate limits are in force
//	GET  /__control/webhooks  the deliveries Apps' webhooks are owed (outbox.Outbox.Routes)
//	POST /__control/webhooks/deliver  send what is due, and say whether all is settled
//	POST /__control/webhooks/wait  answer once all is settled
//	POST /__control/actions/token  give a running job of a workflow run its token (a job_token_issued event)
//	GET  /__control/actions/job  a job of a workflow run as a runner is handed it: its workflow file and its contexts
//	GET  /__control/actions/artifacts  what the jobs of a job's run have left, each with a link to its archive
//	POST /__control/actions/artifacts  have a running job leave an artifact, whose zip is the body (a check_run_updated event)
//	GET, POST, DELETE /__control/runners  the rules that run workflows' jobs, what each has done, and
//	                         the jobs that wait
type ownControl struct {
	twin *twin.Twin
	// artifacts makes the links that artifacts are downloaded from.
	artifacts artifact.Links
}

func (c *ownControl) routes() control.Routes {
	s := c.twin.Shell
	out := control.Routes{
		"/__control/faults":          control.Rules(s, c.faults, wantFault, scriptFault, faultdomain.FaultsCleared{}),
		"/__control/consistency":     control.Settings(s, c.consistency, wantConsistency, setConsistency),
		"/__control/actions":         control.Settings(s, c.actions, wantActions, setActions),
		"/__control/actions/dismiss": {http.MethodPost: control.Causes(s, c.actions, wantDismissal, dismissRuns)},
		"/__control/limits":          control.Settings(s, c.limits, wantLimits, setLimits),
		control.RateLimitsPath:       control.RateLimits(s, c.twin, ratelimit.Table),
		control.RunnersPath:          c.twin.RunnerRules(),
	}
	out["/__control/actions/token"] = map[string]http.HandlerFunc{http.MethodPost: c.jobToken}
	out["/__control/actions/job"] = map[string]http.HandlerFunc{http.MethodGet: c.jobHandOff}
	out[artifactsPath] = map[string]http.HandlerFunc{http.MethodPost: c.jobArtifact, http.MethodGet: c.runArtifacts}
	maps.Copy(out, c.webhooks())
	return out
}
