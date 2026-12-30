package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// tokenGate is a pull request whose base requires the check "verify", and the workflow runs
// on its head, whose jobs report with their tokens.
type tokenGate struct {
	checksMergeGate
	t      *testing.T
	branch string
}

func newTokenGate(t *testing.T) tokenGate {
	t.Helper()
	alice := newLifecycleClient(t)
	bob := alice
	bob.token = world.Token(world.Bob)
	alice.tell(eventlog.By(world.Owner, prdomain.BranchProtectionRuleEdited{
		Repo: world.RepoAPI, Pattern: "main", Rule: prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "verify"}}}},
	}))
	id, number, head := openApproved(alice, bob, "checked")
	return tokenGate{checksMergeGate{client: alice, ci: bob, id: id, number: number, head: head}, t, "checked"}
}

type tokenRun struct {
	ID    int64 `json:"id"`
	Suite int64 `json:"check_suite_id"`
}

// runs tells a run of a workflow for an event, with these jobs, none needing another.
func (g tokenGate) runs(event string, jobs ...string) tokenRun {
	g.t.Helper()
	planned := make(prdomain.Plan, len(jobs))
	for i, name := range jobs {
		planned[i] = prdomain.PlannedJob{Key: name, Name: name, Labels: []string{"self-hosted"}, Permissions: map[string]string{"checks": "write", "statuses": "write"}}
	}
	g.client.tell(eventlog.By(world.Alice, prdomain.WorkflowRunRequested{
		Repo: world.RepoAPI, Path: world.CIWorkflow, Name: "CI", Event: event, SHA: g.head, Branch: g.branch, Title: "CI", Jobs: planned,
	}))
	var runs struct {
		Runs []tokenRun `json:"workflow_runs"`
	}
	readerDecode(g.t, g.client.do(http.MethodGet, "/repos/"+world.RepoAPI+"/actions/runs?head_sha="+g.head, ""), http.StatusOK, &runs)
	return runs.Runs[0]
}

func (g tokenGate) job(run tokenRun, name string) int64 {
	g.t.Helper()
	var list struct{ Jobs []ciTimes }
	readerDecode(g.t, g.client.do(http.MethodGet, fmt.Sprintf("/repos/%s/actions/runs/%d/jobs", world.RepoAPI, run.ID), ""), http.StatusOK, &list)
	for _, j := range list.Jobs {
		if j.Name == name {
			return j.ID
		}
	}
	g.t.Fatalf("no job %s in %+v", name, list)
	return 0
}

// with has a runner take a job of the run, do something with the job's token, and end the
// job.
func (g tokenGate) with(run tokenRun, job string, do func(c lifecycleClient)) {
	g.t.Helper()
	id := g.job(run, job)
	g.client.tell(eventlog.By(orgdomain.ActionsBot, prdomain.CheckRunUpdated{
		Repo: world.RepoAPI, Run: id, Status: "in_progress", Runner: &prdomain.JobRunner{ID: 1, Name: "runner-1", GroupID: 1, GroupName: "Default"},
	}))
	var issued issuedJobToken
	readerDecode(g.t, g.client.do(http.MethodPost, jobTokenPath, fmt.Sprintf(`{"job":%d}`, id)), http.StatusCreated, &issued)
	c := g.client
	c.token = issued.Token
	do(c)
	g.client.tell(eventlog.By(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: world.RepoAPI, Run: id, Conclusion: "success"}))
}

// verifies is a job that makes the required check with its token.
func (g tokenGate) verifies(conclusion string) func(lifecycleClient) {
	return func(c lifecycleClient) {
		g.t.Helper()
		c.object(c.do(http.MethodPost, checkRunsPath, fmt.Sprintf(`{"name":"verify","head_sha":%q,"conclusion":%q}`, g.head, conclusion)), http.StatusCreated)
	}
}

// required is each check run named verify on the head, by whether GraphQL says that it is
// required.
func (g tokenGate) required() (yes, no int) {
	g.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				StatusCheckRollup struct {
					Contexts struct {
						Nodes []struct {
							Name       string
							IsRequired bool
						}
					}
				}
			}
		}
	}
	g.client.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { pullRequest(number:%d) { statusCheckRollup { contexts(first:50) { nodes { ... on CheckRun { name isRequired(pullRequestNumber:%d) } } } } } } }`, g.number, g.number), &data)
	for _, n := range data.Repository.PullRequest.StatusCheckRollup.Contexts.Nodes {
		switch {
		case n.Name != "verify":
		case n.IsRequired:
			yes++
		default:
			no++
		}
	}
	return yes, no
}

const verifyIs = `Required status check "verify" is `

// TestTokenChecksOfAnOlderRun: which check runs that a job makes with its token, and which
// others, meet a required check. Documented, but for what a case says: "If the check run is
// attached to an older workflow run, and the same workflow has a newer run on the commit, the
// check run doesn't count toward the requirement", and "commit statuses aren't part of a check
// suite". Offline, not a recording.
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks
func TestTokenChecksOfAnOlderRun(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	const pull = "pull_request"
	for _, c := range []struct {
		name string
		play func(g tokenGate)
		// refused is what a merge is refused with, "" if it goes through.
		refused string
		// yes and no are the runs of the name that are required, and that aren't.
		yes, no int
	}{
		{"of the newest run", func(g tokenGate) {
			g.with(g.runs(pull, "report"), "report", g.verifies("success"))
		}, "", 1, 0},
		{"of an older run", func(g tokenGate) {
			g.with(g.runs(pull, "report"), "report", g.verifies("success"))
			g.runs(pull, "report")
		}, verifyIs + "expected.", 0, 1},
		{"of an older run, that failed", func(g tokenGate) {
			g.with(g.runs(pull, "report"), "report", g.verifies("failure"))
			g.with(g.runs(pull, "report"), "report", g.verifies("success"))
		}, "", 1, 1},
		{"of a dispatched run (believed)", func(g tokenGate) {
			g.with(g.runs("workflow_dispatch", "report"), "report", g.verifies("success"))
		}, verifyIs + "expected.", 0, 1},
		{"of a run before a dispatched one (believed)", func(g tokenGate) {
			g.with(g.runs(pull, "report"), "report", g.verifies("success"))
			g.runs("workflow_dispatch", "report")
		}, "", 1, 0},
		{"of a run that is deleted", func(g tokenGate) {
			run := g.runs(pull, "report")
			g.with(run, "report", g.verifies("success"))
			g.deletes(run)
		}, verifyIs + "expected.", 0, 0},
		{"of a run whose newer one is deleted (believed)", func(g tokenGate) {
			g.with(g.runs(pull, "report"), "report", g.verifies("success"))
			newer := g.runs(pull, "report")
			g.with(newer, "report", func(lifecycleClient) {})
			g.deletes(newer)
		}, "", 1, 0},
		{"of a job that is run again (believed)", func(g tokenGate) {
			run := g.runs(pull, "report", "other")
			g.with(run, "report", g.verifies("success"))
			g.with(run, "other", func(lifecycleClient) {})
			g.reruns(run, "report")
		}, verifyIs + "expected.", 0, 1},
		{"of a job that is run again, and makes it again (believed)", func(g tokenGate) {
			run := g.runs(pull, "report", "other")
			g.with(run, "report", g.verifies("failure"))
			g.with(run, "other", func(lifecycleClient) {})
			g.reruns(run, "report")
			g.with(run, "report", g.verifies("success"))
		}, "", 1, 0},
		{"of a job that is copied, as another is run again (believed)", func(g tokenGate) {
			run := g.runs(pull, "report", "other")
			g.with(run, "report", g.verifies("success"))
			g.with(run, "other", func(lifecycleClient) {})
			g.reruns(run, "other")
		}, "", 1, 0},
		{"of a job copied once, that is then run again (believed)", func(g tokenGate) {
			run := g.runs(pull, "report", "other")
			g.with(run, "report", g.verifies("success"))
			g.with(run, "other", func(lifecycleClient) {})
			g.reruns(run, "other")
			g.with(run, "other", func(lifecycleClient) {})
			g.reruns(run, "report")
		}, verifyIs + "expected.", 0, 1},
		{"beside a job of its name (believed)", func(g tokenGate) {
			g.with(g.runs(pull, "report", "verify"), "report", g.verifies("success"))
		}, verifyIs + "in progress.", 1, 0},
		{"a status of an older run", func(g tokenGate) {
			g.with(g.runs(pull, "report"), "report", func(c lifecycleClient) {
				c.object(c.do(http.MethodPost, "/repos/acme/api/statuses/"+g.head, `{"context":"verify","state":"success"}`), http.StatusCreated)
			})
			g.runs(pull, "report")
		}, "", 0, 0},
		{"another App's, before a newer run", func(g tokenGate) {
			g.with(g.runs(pull, "report"), "report", func(lifecycleClient) {})
			g.ci = checkRunWriter(g.client)
			g.ci.object(g.ci.do(http.MethodPost, checkRunsPath, fmt.Sprintf(`{"name":"verify","head_sha":%q,"conclusion":"success"}`, g.head)), http.StatusCreated)
			g.runs(pull, "report")
		}, "", 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g := newTokenGate(t)
			c.play(g)
			if yes, no := g.required(); yes != c.yes || no != c.no {
				t.Errorf("%d check runs of the name are required and %d aren't, want %d and %d", yes, no, c.yes, c.no)
			}
			if c.refused == "" {
				g.merge()
				return
			}
			g.wantGraphQLState(c.name, "BLOCKED")
			g.refusesMerge(c.refused)
		})
	}
}

func (g tokenGate) deletes(run tokenRun) {
	g.t.Helper()
	if r := g.client.do(http.MethodDelete, fmt.Sprintf("/repos/%s/actions/runs/%d", world.RepoAPI, run.ID), ""); r.status != http.StatusNoContent {
		g.t.Fatalf("deleting a run: %d %s", r.status, r.body)
	}
}

func (g tokenGate) reruns(run tokenRun, job string) {
	g.t.Helper()
	if r := g.client.do(http.MethodPost, fmt.Sprintf("/repos/%s/actions/jobs/%d/rerun", world.RepoAPI, g.job(run, job)), ""); r.status != http.StatusCreated {
		g.t.Fatalf("running %s again: %d %s", job, r.status, r.body)
	}
}
