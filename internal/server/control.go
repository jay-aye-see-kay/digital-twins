package server

import (
	"maps"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// ownControl is GitHub's half of the /_twin control plane, beside the one every
// twin has (internal/engine/control):
//
//	GET  /_twin/faults    the fault rules in force, and what each has done
//	POST /_twin/faults    script a fault rule (a fault_scripted event)
//	DELETE /_twin/faults  clear the rules (a faults_cleared event)
//	GET  /_twin/consistency  the consistency settings in force
//	POST /_twin/consistency  change them (a consistency_set event)
//	GET  /_twin/actions   whether the twin starts workflow runs, and those it couldn't
//	POST /_twin/actions   turn that off or on (a workflow_runs_set event)
//	POST /_twin/actions/dismiss  forget those (a workflow_runs_dismissed event)
//	GET  /_twin/runners   the runner rules in force, what each has done, and the jobs that wait
//	POST /_twin/runners   script a rule that runs workflows' jobs (a runner_scripted event)
//	DELETE /_twin/runners clear the rules (a runners_cleared event)
//	GET  /_twin/limits    GitHub's limits the harness sets (card 076)
//	POST /_twin/limits    change them (an invitation_limits_set event)
//	GET  /_twin/webhooks  the deliveries Apps' webhooks are owed (outbox.Outbox.Routes)
//	POST /_twin/webhooks/deliver  send what is due, and say whether all is settled
//	POST /_twin/webhooks/wait  answer once all is settled, or an event has come
//	POST /_twin/actions/token  give a running job of a workflow run its token (a job_token_issued event)
//	GET  /_twin/actions/job  a job of a workflow run as a runner is handed it: its workflow file and its contexts
//	GET  /_twin/actions/artifacts  what the jobs of a job's run have left, each with a link to its archive
//	POST /_twin/actions/artifacts  have a running job leave an artifact, whose zip is the body (a check_run_updated event)
type ownControl struct {
	twin *twin.Twin
	// runners are the methods of control.RunnersPath.
	runners map[string]http.HandlerFunc
	// artifacts makes the links that artifacts are downloaded from, nil without a blob store.
	artifacts *artifact.Links
}

func (c *ownControl) routes() control.Routes {
	s := c.twin.Shell
	out := control.Routes{
		"/_twin/faults": {
			http.MethodGet: control.Reads(c.faults), http.MethodPost: control.Causes(s, wantFault, scriptFault),
			http.MethodDelete: control.Clears(s, faultdomain.FaultsCleared{}),
		},
		"/_twin/consistency":     {http.MethodGet: control.Reads(c.consistency), http.MethodPost: control.Causes(s, wantConsistency, setConsistency)},
		"/_twin/actions":         {http.MethodGet: control.Reads(c.actions), http.MethodPost: control.Causes(s, wantActions, setActions)},
		"/_twin/actions/dismiss": {http.MethodPost: control.Causes(s, wantDismissal, dismissRuns)},
		"/_twin/limits":          {http.MethodGet: control.Reads(c.limits), http.MethodPost: control.Causes(s, wantLimits, setLimits)},
	}
	out[control.RunnersPath] = c.runners
	out["/_twin/actions/token"] = map[string]http.HandlerFunc{http.MethodPost: c.jobToken}
	out["/_twin/actions/job"] = map[string]http.HandlerFunc{http.MethodGet: c.jobHandOff}
	out["/_twin/actions/artifacts"] = map[string]http.HandlerFunc{http.MethodPost: c.jobArtifact, http.MethodGet: c.runArtifacts}
	maps.Copy(out, c.webhooks())
	return out
}
