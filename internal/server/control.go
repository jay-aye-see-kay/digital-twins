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
//	PUT  /__control/users/{login}, /__control/orgs/{login}  an account: made, or changed
//	PUT  /__control/apps/{slug}  an App, and its private key
//	PUT, DELETE /__control/apps/{slug}/installations/{account}  where it is installed
//	PUT  /__control/packages/{package_type}/{owner}/{package_name}  a package's settings
//	POST /__control/repos/{owner}/{repo}/push  a push without git
//	POST /__control/repos/{owner}/{repo}/check-runs/{check_run_id}/request-action  press a check run's button
//	GET, POST, DELETE /__control/faults  the fault rules in force, and what each has done
//	GET, PUT /__control/consistency  the consistency settings
//	GET, PUT /__control/actions  whether the twin starts workflow runs, and those it couldn't
//	POST /__control/actions/dismiss  forget those
//	GET, PUT /__control/invitation-limits  GitHub's limits on invitations (card 076)
//	GET, PUT /__control/rate-limits  whether GitHub's rate limits are in force
//	GET  /__control/webhooks  the deliveries Apps' webhooks are owed (outbox.Outbox.Routes)
//	POST /__control/webhooks/deliver  send what is due, and say whether all is settled
//	POST /__control/webhooks/wait  answer once all is settled
//	POST /__control/runner/token  give a running job of a workflow run its token (a job_token_issued event)
//	GET  /__control/runner/job  a job of a workflow run as a runner is handed it: its workflow file and its contexts
//	POST /__control/runner/job  what its runner says of it (a check_run_updated event)
//	GET  /__control/runner/artifacts  what the jobs of a job's run have left, each with a link to its archive
//	POST /__control/runner/artifacts  have a running job leave an artifact, whose zip is the body (a check_run_updated event)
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
		"/__control/faults":            control.Rules(s, c.faults, wantFault, scriptFault, faultdomain.FaultsCleared{}),
		"/__control/consistency":       control.Settings(s, c.consistency, wantConsistency, setConsistency),
		"/__control/actions":           control.Settings(s, c.actions, wantActions, setActions),
		"/__control/actions/dismiss":   {http.MethodPost: control.Causes(s, c.actions, wantDismissal, dismissRuns)},
		"/__control/invitation-limits": control.Settings(s, c.limits, wantLimits, setLimits),
		control.RateLimitsPath:         control.RateLimits(s, c.twin, ratelimit.Table),
		control.RunnersPath:            c.twin.RunnerRules(),
	}
	out["/__control/users/{login}"] = map[string]http.HandlerFunc{http.MethodPut: control.Arranges(s, wantUser, c.putUser)}
	out["/__control/orgs/{login}"] = map[string]http.HandlerFunc{http.MethodPut: control.Arranges(s, wantOrg, c.putOrg)}
	out["/__control/apps/{slug}"] = map[string]http.HandlerFunc{http.MethodPut: control.Arranges(s, wantApp, c.putApp)}
	out["/__control/apps/{slug}/installations/{account}"] = map[string]http.HandlerFunc{
		http.MethodPut: control.Arranges(s, wantInstallation, c.putInstallation), http.MethodDelete: control.Arranges(s, "no body", c.uninstall),
	}
	out["/__control/packages/{package_type}/{owner}/{package_name...}"] = map[string]http.HandlerFunc{http.MethodPut: control.Arranges(s, wantPackage, c.putPackage)}
	out["/__control/repos/{owner}/{repo}/push"] = map[string]http.HandlerFunc{http.MethodPost: control.Arranges(s, wantPush, c.push)}
	out["/__control/repos/{owner}/{repo}/check-runs/{check_run_id}/request-action"] = map[string]http.HandlerFunc{http.MethodPost: control.Arranges(s, wantButton, c.requestAction)}
	out["/__control/runner/token"] = map[string]http.HandlerFunc{http.MethodPost: c.jobToken}
	out["/__control/runner/job"] = map[string]http.HandlerFunc{http.MethodGet: c.jobHandOff, http.MethodPost: control.Arranges(s, wantReport, c.jobReport)}
	out[artifactsPath] = map[string]http.HandlerFunc{http.MethodPost: c.jobArtifact, http.MethodGet: c.runArtifacts}
	maps.Copy(out, c.webhooks())
	return out
}
