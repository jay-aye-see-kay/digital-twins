package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ghRun is a run as gh's --json has it.
type ghRun struct {
	DatabaseID                                     int64
	Number, Attempt                                int
	Status, Conclusion, Event, HeadBranch, HeadSha string
	DisplayTitle, WorkflowName, URL, CreatedAt     string
	Jobs                                           []struct {
		DatabaseID       int64
		Name, Conclusion string
		Steps            []struct{ Name, Conclusion string }
	}
}

// runCases: run list, run view and workflow list of acme/api's two workflow runs, on
// #11's head, against REST (card 305).
func runCases(g *ghViewer) []ghCase { //nolint:funlen // a table
	in := func(args ...string) []string { return append(args, "-R", world.RepoAPI) }
	if g.login == world.AppBot { // it has no actions:read
		return []ghCase{{args: in("run", "list"), fails: byIntegration}, {args: in("workflow", "list"), fails: byIntegration}}
	}
	var rest struct {
		WorkflowRuns []struct {
			ID           int64
			DisplayTitle string `json:"display_title"`
			HeadBranch   string `json:"head_branch"`
			HTMLURL      string `json:"html_url"`
			Event        string
			Number       int `json:"run_number"`
		} `json:"workflow_runs"`
	}
	g.restJSON("/repos/"+world.RepoAPI+"/actions/runs", &rest)
	if len(rest.WorkflowRuns) != 2 {
		g.t.Fatalf("REST lists %d runs of %s, want 2", len(rest.WorkflowRuns), world.RepoAPI)
	}
	listed := func(events ...string) func(*ghViewer, string) {
		return func(g *ghViewer, out string) {
			g.t.Helper()
			got := decode[[]ghRun](g, out)
			seen := make([]string, 0, len(got))
			for _, r := range got {
				seen = append(seen, r.Event)
				for _, want := range rest.WorkflowRuns {
					if want.ID == r.DatabaseID {
						equal(g, "a listed run", fmt.Sprint(r.DisplayTitle, r.HeadBranch, r.URL, r.Event, r.Number), fmt.Sprint(want.DisplayTitle, want.HeadBranch, want.HTMLURL, want.Event, want.Number))
					}
				}
				equal(g, "a listed run's workflow and end", r.WorkflowName+" "+r.Status+" "+r.Conclusion, "CI completed success")
			}
			equal(g, "the listed runs", strings.Join(seen, " "), strings.Join(events, " "))
		}
	}
	const fields = "databaseId,number,attempt,status,conclusion,event,headBranch,headSha,displayTitle,workflowName,url,createdAt"
	latest := rest.WorkflowRuns[0]
	id := strconv.FormatInt(latest.ID, 10)
	return []ghCase{
		{args: in("run", "list", "--json", fields), check: listed("pull_request", "push")},
		{args: in("run", "list"), check: func(g *ghViewer, out string) {
			wantGhOutput(g, out, latest.DisplayTitle, latest.HeadBranch, id)
		}},
		{args: in("run", "list", "--workflow", "CI", "--branch", latest.HeadBranch, "--event", "push", "--status", "success", "--user", world.Alice, "--created", ">=2025-01-01", "--json", fields), check: listed("push")},
		{args: in("run", "list", "--status", "failure", "--json", fields), check: listed()},
		{args: in("run", "view", id), check: func(g *ghViewer, out string) {
			wantGhOutput(g, out, latest.HeadBranch, world.RepoAPI+"#11", "build in", "lint in", latest.HTMLURL)
		}},
		{args: in("run", "view", id, "--verbose"), check: func(g *ghViewer, out string) { wantGhOutput(g, out, "Run go test ./...", "Run golangci-lint") }},
		{args: in("run", "view", id, "--log"), check: func(g *ghViewer, out string) {
			wantGhOutput(g, out, "build\tSet up job\t", "build\tRun go test ./...\t", "Z ok", "lint\tRun golangci-lint\t", "Z ##[group]Run golangci-lint run")
		}},
		{args: in("run", "view", id, "--json", "databaseId,jobs"), check: func(g *ghViewer, out string) {
			got := decode[ghRun](g, out)
			names := make([]string, 0, len(got.Jobs))
			for _, j := range got.Jobs {
				names = append(names, fmt.Sprintf("%s %s %d", j.Name, j.Conclusion, len(j.Steps)))
			}
			equal(g, "the jobs", strings.Join(names, ", "), "build success 4, lint success 3")
		}},
		{args: in("workflow", "list"), check: func(g *ghViewer, out string) { wantGhOutput(g, out, "CI", "active") }},
	}
}
