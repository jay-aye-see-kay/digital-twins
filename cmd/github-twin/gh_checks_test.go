package main

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func checkCases(g *ghViewer) []ghCase {
	status := ghCase{args: []string{"pr", "status", "-R", world.RepoAPI}, check: func(g *ghViewer, out string) {
		wantGhOutput(g, out, "Created by you", "Requesting a code review from you")
	}}
	if g.login == world.AppBot {
		status = ghCase{args: status.args, fails: byIntegration}
	}
	return []ghCase{
		// The base world has two statuses and no required checks on #3.
		{args: []string{"pr", "checks", "3", "-R", world.RepoAPI}, exitCode: 1, check: func(g *ghViewer, out string) {
			wantCheckRows(g, out, map[string]string{"ci/build": "pass", "ci/lint": "fail"})
		}},
		// #11 has Actions jobs with the same names on push and pull_request.
		{args: actionsCheckArgs(), check: func(g *ghViewer, out string) {
			wantActionsChecks(g, out, []string{"push", "pull_request"}, "build", "lint")
		}},
		status,
	}
}

// TestConsumerRunsGhPrChecks drives the real CLI against a local twin.
// An ordinary CI App and commit statuses report on #3; Actions reports on #11.
// Exit codes and --required come from https://cli.github.com/manual/gh_pr_checks.
func TestConsumerRunsGhPrChecks(t *testing.T) {
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "--example-world", "--clock-step", "0")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	g := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Bob})

	var pr struct {
		Title string
		Head  struct{ SHA string }
	}
	g.restJSON("/repos/acme/api/pulls/3", &pr)
	g.tell(
		eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: world.RepoAPI, Pattern: "main", Rule: prdomain.ProtectionRule{
			Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true},
			Checks:  &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/build"}, {Context: "tests"}}},
		}}),
		eventlog.By("alice", prdomain.PRReviewRequested{Repo: world.RepoAPI, Number: 3, Reviewer: "bob"}),
	)

	// #3 starts with a passing ci/build and a failing optional ci/lint.
	g.reportCheckRun(pr.Head.SHA, "failure")
	g.checks(true, 1, map[string]string{"ci/build": "pass", "tests": "fail"})
	g.checks(false, 1, map[string]string{"ci/build": "pass", "ci/lint": "fail", "tests": "fail"})
	ghCase{args: []string{"pr", "status", "-R", world.RepoAPI}, check: func(g *ghViewer, out string) {
		_, sections, hasCreated := strings.Cut(out, "Created by you")
		created, review, hasReview := strings.Cut(sections, "Requesting a code review from you")
		if !hasCreated || !hasReview || pr.Title == "" {
			g.t.Fatalf("gh pr status: missing section or empty PR title:\n%s", out)
		}
		wantGhOutput(g, created, "#4", "WIP: Add rate limiting") // Bob authored #4.
		wantGhOutput(g, review, "#3", pr.Title, "checks failing")
	}}.verify(g)

	g.reportCheckRun(pr.Head.SHA, "success")
	statusPath := "/repos/acme/api/statuses/" + pr.Head.SHA
	g.postFixture(statusPath, http.StatusCreated, `{"context":"ci/build","state":"pending"}`)
	g.checks(true, 8, map[string]string{"ci/build": "pending", "tests": "pass"})
	g.postFixture(statusPath, http.StatusCreated, `{"context":"ci/build","state":"success"}`)
	g.checks(true, 0, map[string]string{"ci/build": "pass", "tests": "pass"})
	g.checks(false, 1, map[string]string{"ci/build": "pass", "ci/lint": "fail", "tests": "pass"})
	g.postFixture(statusPath, http.StatusCreated, `{"context":"ci/lint","state":"success"}`)
	g.checks(false, 0, map[string]string{"ci/build": "pass", "ci/lint": "pass", "tests": "pass"})

	// Replace main's rule with an App-bound required check for #11. Both
	// workflow events have a build job, and of the two runs of the workflow only the newest
	// counts; its lint job isn't required.
	g.tell(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "build", AppID: new(orgdomain.ActionsAppID)}}}}}))
	ghCase{args: append(actionsCheckArgs(), "--required"), check: func(g *ghViewer, out string) {
		wantActionsChecks(g, out, []string{"pull_request"}, "build")
	}}.verify(g)
}

func actionsCheckArgs() []string {
	return []string{"pr", "checks", "11", "-R", world.RepoAPI, "--json", "name,workflow,event,state,bucket"}
}

// Unlike the non-TTY table, gh's JSON exposes workflow and event separately.
// Compare each job and its trigger together, without depending on row order.
func wantActionsChecks(g *ghViewer, out string, events []string, names ...string) {
	g.t.Helper()
	type row struct{ Name, Workflow, Event, State, Bucket string }
	want := make(map[row]bool, len(names)*len(events))
	for _, name := range names {
		for _, event := range events {
			want[row{Name: name, Workflow: "CI", Event: event, State: "SUCCESS", Bucket: "pass"}] = true
		}
	}
	for _, got := range decode[[]row](g, out) {
		if !want[got] {
			g.t.Errorf("gh pr checks 11: unexpected or duplicate row %+v", got)
		}
		delete(want, got)
	}
	if len(want) != 0 {
		g.t.Errorf("gh pr checks 11: missing rows %v\n%s", want, out)
	}
}

func (g *ghViewer) checks(required bool, exit int, want map[string]string) {
	g.t.Helper()
	args := []string{"pr", "checks", "3", "-R", world.RepoAPI}
	if required {
		args = append(args, "--required")
	}
	ghCase{args: args, exitCode: exit, check: func(g *ghViewer, out string) {
		wantCheckRows(g, out, want)
	}}.verify(g)
}

// In non-TTY output gh prints a tab-separated row per check. Compare name
// and state without depending on order, dates or the number of URL columns.
func wantCheckRows(g *ghViewer, out string, want map[string]string) {
	g.t.Helper()
	rows := strings.Split(strings.TrimSpace(out), "\n")
	if len(rows) != len(want) {
		g.t.Fatalf("gh pr checks: expected %d rows, got:\n%s", len(want), out)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		name, rest, _ := strings.Cut(row, "\t")
		state, _, _ := strings.Cut(rest, "\t")
		if expected, ok := want[name]; !ok || seen[name] || expected != state {
			g.t.Errorf("gh pr checks: unexpected row %q; want %v", row, want)
		}
		seen[name] = true
	}
}

func wantGhOutput(g *ghViewer, out string, snippets ...string) {
	g.t.Helper()
	for _, s := range snippets {
		if !strings.Contains(out, s) {
			g.t.Errorf("expected %q in gh output:\n%s", s, out)
		}
	}
}

func (g *ghViewer) reportCheckRun(sha, conclusion string) {
	g.t.Helper()
	g.tell(eventlog.By("acme-ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: sha, Name: "tests", Status: prdomain.CheckCompleted, Conclusion: prdomain.CheckConclusion(conclusion)}))
}

func (g *ghViewer) tell(drafts ...eventlog.Draft) {
	g.t.Helper()
	tell(g.t, "http://"+g.addr, drafts...)
}

// jobEnds has a job that failed or succeeded say so, with more members of the report as JSON.
func (g *ghViewer) jobEnds(id int64, conclusion prdomain.CheckConclusion, members string) {
	g.t.Helper()
	p := twintest.JSON[prdomain.CheckRunUpdated](g.t, "{"+members+"}")
	p.Repo, p.Run, p.Conclusion, p.Runner = world.RepoAPI, id, conclusion, &prdomain.JobRunner{ID: 1, Name: "GitHub Actions 1", GroupName: "GitHub Actions"}
	g.tell(eventlog.By("github-actions[bot]", p))
}

func (g *ghViewer) postFixture(path string, status int, body string) {
	g.t.Helper()
	req, err := http.NewRequestWithContext(g.t.Context(), http.MethodPost, "http://"+g.addr+path, strings.NewReader(body+"\n"))
	if err != nil {
		g.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	if res.StatusCode != status {
		b, _ := io.ReadAll(res.Body)
		g.t.Fatalf("POST %s = %d, want %d: %s", path, res.StatusCode, status, b)
	}
}
