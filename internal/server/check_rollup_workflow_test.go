package server

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReadsRollup reads the check summary of a pull request while CI
// reports through REST. The shape comes from GitHub's pinned GraphQL schema
// (StatusCheckRollup and its context connection); aggregate rules and latest
// attempts are believed, not captured (docs/domain-checks.md, C3/C5/C10).
func TestConsumerReadsRollup(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	ci := checkRunWriter(reader)
	_, branch := checkRunPRHead(reader)
	reader.object(reader.do(http.MethodPut, "/repos/"+world.RepoAPI+"/contents/rollup-workflow.txt",
		fmt.Sprintf(`{"branch":%q,"message":"Advance the PR head","content":"Y2kK"}`, branch)), http.StatusCreated)
	head, _ := checkRunPRHead(reader)
	assertWorkflowRollup(reader, head, "new head", "", nil, nil)

	postStatus := func(state string) {
		t.Helper()
		reader.object(reader.do(http.MethodPost, "/repos/"+world.RepoAPI+"/statuses/"+head,
			fmt.Sprintf(`{"state":%q,"context":"ci/deploy"}`, state)), http.StatusCreated)
	}
	postStatus("pending")
	pending := map[string]int{"PENDING": 1}
	assertWorkflowRollup(reader, head, "status only", "PENDING", nil, pending)

	createRun := func(name, result string) int64 {
		t.Helper()
		var run workflowCheckRun
		readerDecode(t, ci.do(http.MethodPost, checkRunsPath,
			fmt.Sprintf(`{"name":%q,"head_sha":%q,%s}`, name, head, result)), http.StatusCreated, &run)
		if run.ID <= 0 {
			t.Fatalf("REST did not return an ID for run %q: %+v", name, run)
		}
		return run.ID
	}
	lint := createRun("lint", `"status":"completed","conclusion":"success"`)
	build := createRun("build", `"status":"queued"`)
	assertWorkflowRollup(reader, head, "queued", "PENDING", map[string]int{"QUEUED": 1, "SUCCESS": 1}, pending)

	ci.object(ci.do(http.MethodPatch, checkRunPath(build), `{"status":"in_progress"}`), http.StatusOK)
	assertWorkflowRollup(reader, head, "running", "PENDING", map[string]int{"IN_PROGRESS": 1, "SUCCESS": 1}, pending)
	ci.object(ci.do(http.MethodPatch, checkRunPath(build), `{"status":"completed","conclusion":"failure"}`), http.StatusOK)
	assertWorkflowRollup(reader, head, "failed run beats pending status", "FAILURE", map[string]int{"FAILURE": 1, "SUCCESS": 1}, pending)

	retry := createRun("build", `"status":"queued"`)
	if retry == build {
		t.Fatal("retry did not create a new run")
	}
	assertWorkflowRollup(reader, head, "retry hides failure", "PENDING", map[string]int{"QUEUED": 1, "SUCCESS": 1}, pending,
		workflowRollupNode{Type: "StatusContext", Context: "ci/deploy", State: "PENDING"},
		workflowRollupNode{Type: "CheckRun", DatabaseID: lint, Name: "lint", Status: "COMPLETED", Conclusion: "SUCCESS"},
		workflowRollupNode{Type: "CheckRun", DatabaseID: retry, Name: "build", Status: "QUEUED"},
	)
	ci.object(ci.do(http.MethodPatch, checkRunPath(retry), `{"status":"completed","conclusion":"success"}`), http.StatusOK)
	assertWorkflowRollup(reader, head, "runs passed but status still pending", "PENDING", map[string]int{"SUCCESS": 2}, pending)
	postStatus("success")
	assertWorkflowRollup(reader, head, "all passed", "SUCCESS", map[string]int{"SUCCESS": 2}, map[string]int{"SUCCESS": 1})
}

// gh pr view reads the last commit of the PR. A direct reader can read the
// same summary via PullRequest.statusCheckRollup; both must describe the head.
const workflowRollupQuery = `{
  repository(owner: "acme", name: "api") {
    pullRequest(number: 3) {
      statusCheckRollup { ...Summary }
      commits(last: 1) { nodes { commit { oid statusCheckRollup { ...Summary } } } }
    }
  }
}
fragment Summary on StatusCheckRollup {
  state
  contexts(first: 100) {
    totalCount
    checkRunCount checkRunCountsByState { state count }
    statusContextCount statusContextCountsByState { state count }
    nodes {
      __typename
      ... on StatusContext { context state }
      ... on CheckRun { databaseId name status conclusion }
    }
  }
}`

type workflowRollupCount struct {
	State string
	Count int
}

type workflowRollupNode struct {
	Type                                     string `json:"__typename"`
	DatabaseID                               int64  `json:"databaseId"`
	Context, State, Name, Status, Conclusion string
}

type workflowRollup struct {
	State    string
	Contexts struct {
		TotalCount, CheckRunCount, StatusContextCount     int
		CheckRunCountsByState, StatusContextCountsByState []workflowRollupCount
		Nodes                                             []workflowRollupNode
	}
}

func assertWorkflowRollup(reader lifecycleClient, head, phase, state string, runs, statuses map[string]int, wantNodes ...workflowRollupNode) {
	t := reader.t
	t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				StatusCheckRollup *workflowRollup
				Commits           struct {
					Nodes []struct {
						Commit struct {
							OID               string
							StatusCheckRollup *workflowRollup
						}
					}
				}
			}
		}
	}
	reader.graphql(workflowRollupQuery, &data)
	pr := data.Repository.PullRequest
	nodes := pr.Commits.Nodes
	if len(nodes) != 1 || nodes[0].Commit.OID != head {
		t.Fatalf("%s: PR's last commit %+v, want head %s", phase, nodes, head)
	}
	for _, v := range []struct {
		path string
		got  *workflowRollup
	}{
		{"PullRequest", pr.StatusCheckRollup},
		{"Commit", nodes[0].Commit.StatusCheckRollup},
	} {
		label := phase + " " + v.path
		if state == "" {
			if v.got != nil {
				t.Errorf("%s: got %+v, want null", label, v.got)
			}
			continue
		}
		if v.got == nil || v.got.State != state {
			t.Fatalf("%s: rollup %+v, want state %s", label, v.got, state)
		}
		c := v.got.Contexts
		runCount := assertWorkflowRollupCounts(t, label+" runs", c.CheckRunCount, c.CheckRunCountsByState, runs)
		statusCount := assertWorkflowRollupCounts(t, label+" statuses", c.StatusContextCount, c.StatusContextCountsByState, statuses)
		if want := runCount + statusCount; c.TotalCount != want || len(c.Nodes) != want {
			t.Errorf("%s: totalCount %d, got %d nodes, want %d", label, c.TotalCount, len(c.Nodes), want)
		}
		for _, want := range wantNodes {
			if !slices.Contains(c.Nodes, want) {
				t.Errorf("%s: missing node %+v in %+v", label, want, c.Nodes)
			}
		}
	}
}

func assertWorkflowRollupCounts(t *testing.T, label string, total int, got []workflowRollupCount, want map[string]int) int {
	t.Helper()
	seen := make(map[string]bool, len(got))
	for _, c := range got {
		if count, ok := want[c.State]; seen[c.State] || !ok || c.Count != count {
			t.Errorf("%s: unexpected count %+v in %v, want %v", label, c, got, want)
		}
		seen[c.State] = true
	}
	wantTotal := 0
	for _, n := range want {
		wantTotal += n
	}
	if total != wantTotal || len(seen) != len(want) {
		t.Errorf("%s: count %d with buckets %v, want %d with buckets %v", label, total, got, wantTotal, want)
	}
	return wantTotal
}
