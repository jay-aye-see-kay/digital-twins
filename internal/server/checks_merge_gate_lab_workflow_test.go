package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

const (
	labGateRepo    = "/repos/" + lab.SandboxA
	labGateContext = "local-ci/build"
)

// TestConsumerGatesMergeOnChecksLab exercises the status-driven merge workflow
// on the same seed as `fidelity lab-seed`. The seed includes lab teardown, so
// the branch, PR and checks rule are a throwaway overlay in this server only.
// This is an offline regression of the believed merge gate (docs/checks.md,
// card 145), not evidence of how GitHub or the real lab's protection behaves.
func TestConsumerGatesMergeOnChecksLab(t *testing.T) {
	t.Parallel()
	alpha := newLabGateClient(t)
	bravo := alpha
	bravo.token = lab.RefreshedToken(lab.Bravo)
	base := labGateMainSHA(alpha)
	pr := openLabGatePR(alpha, base)
	pull := fmt.Sprintf("%s/pulls/%d", labGateRepo, pr.Number)

	// The same head would be mergeable without the local checks rule.
	assertLabGatePoll(alpha, pr, "before rule", "CLEAN", "")
	rule := []eventlog.Draft{eventlog.By(lab.Admin, prdomain.BranchProtectionRuleCreated{Repo: lab.SandboxA, Pattern: "main", Rule: prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: labGateContext}}}}})}
	alpha.object(alpha.tell(rule...), http.StatusOK)

	for _, phase := range []struct{ status, refusal string }{
		{"", "is expected"}, {"pending", "is in progress"}, {"failure", "has failed"}, {"success", ""},
	} {
		if phase.status != "" {
			body := fmt.Sprintf(`{"context":%q,"state":%q}`, labGateContext, phase.status)
			bravo.object(bravo.do(http.MethodPost, labGateRepo+"/statuses/"+pr.Head.SHA, body), http.StatusCreated)
		}
		if phase.refusal != "" {
			assertLabGatePoll(alpha, pr, phase.refusal, "BLOCKED", phase.status)
			assertLabGateRefuses(alpha, pr, pull, base, phase.refusal)
		}
	}
	assertLabGatePoll(alpha, pr, "green", "CLEAN", "success")
	merged := alpha.object(alpha.do(http.MethodPut, pull+"/merge", fmt.Sprintf(`{"sha":%q}`, pr.Head.SHA)), http.StatusOK)
	if tip := labGateMainSHA(alpha); merged["merged"] != true || tip == base || merged["sha"] != tip {
		t.Fatalf("merge did not advance main from %s to the reported merge commit: main=%s, response=%v", base, tip, merged)
	}
	closed := readLabGatePR(alpha, pr.Number)
	if closed.State != "MERGED" || closed.MergeCommit.OID != merged["sha"] {
		t.Fatalf("GraphQL did not see the REST merge %v: %+v", merged, closed)
	}
}

func newLabGateClient(t *testing.T) lifecycleClient {
	t.Helper()
	seed := twintest.Of(t, lab)
	// Like the twin CLI, start at the seed's end. Keep the lab's consistency
	// settings; the step lets push and mergeability delays elapse after writes.
	lines := bytes.TrimSpace(seed)
	last := lines[bytes.LastIndexByte(lines, '\n')+1:]
	var end struct {
		At time.Time `json:"at"`
	}
	if err := json.Unmarshal(last, &end); err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(end.At, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	h, err := New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return lifecycleClient{t: t, srv: srv, token: lab.RefreshedToken(lab.Alpha)}
}

type labGatePull struct {
	Number int
	NodeID string `json:"node_id"`
	Head   struct{ SHA string }
}

func openLabGatePR(c lifecycleClient, base string) labGatePull {
	c.t.Helper()
	const branch = "local-ci-gate-148"
	c.object(c.do(http.MethodPost, labGateRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, branch, base)), http.StatusCreated)
	c.object(c.do(http.MethodPut, labGateRepo+"/contents/"+branch+".txt",
		fmt.Sprintf(`{"branch":%q,"message":"Add local CI gate fixture","content":"Y2kK"}`, branch)), http.StatusCreated)
	var pr labGatePull
	readerDecode(c.t, c.do(http.MethodPost, labGateRepo+"/pulls", fmt.Sprintf(`{"base":"main","head":%q,"title":"Offline CI gate"}`, branch)), http.StatusCreated, &pr)
	if pr.Number <= 0 || pr.NodeID == "" || len(pr.Head.SHA) != 40 || pr.Head.SHA == base {
		c.t.Fatalf("expected a new pull request with a distinct head: %+v", pr)
	}
	return pr
}

func labGateMainSHA(c lifecycleClient) string {
	c.t.Helper()
	ref := c.object(c.do(http.MethodGet, labGateRepo+"/git/ref/heads/main", ""), http.StatusOK)
	sha, _ := asObject(ref["object"])["sha"].(string)
	if len(sha) != 40 {
		c.t.Fatalf("main ref has no SHA: %v", ref)
	}
	return sha
}

type labGateGraphQLPR struct {
	State, HeadRefOid, MergeStateStatus string
	StatusCheckRollup                   *struct{ State string }
	MergeCommit                         struct{ OID string }
}

func readLabGatePR(c lifecycleClient, number int) labGateGraphQLPR {
	c.t.Helper()
	var data struct {
		Repository struct{ PullRequest labGateGraphQLPR }
	}
	c.graphql(fmt.Sprintf(`{ repository(owner:%q,name:"sandbox-a") { pullRequest(number:%d) {
		state headRefOid mergeStateStatus statusCheckRollup { state } mergeCommit { oid }
	} } }`, lab.Org, number), &data)
	return data.Repository.PullRequest
}

func assertLabGatePoll(c lifecycleClient, pr labGatePull, phase, mergeState, status string) {
	c.t.Helper()
	pull := fmt.Sprintf("%s/pulls/%d", labGateRepo, pr.Number)
	rest := c.object(c.do(http.MethodGet, pull, ""), http.StatusOK)
	if rest["state"] != "open" || rest["merged"] != false || rest["mergeable_state"] != strings.ToLower(mergeState) ||
		asObject(rest["head"])["sha"] != pr.Head.SHA {
		c.t.Fatalf("%s: REST pull request is not open and %s at %s: %v", phase, mergeState, pr.Head.SHA, rest)
	}
	combined := c.object(c.do(http.MethodGet, labGateRepo+"/commits/"+pr.Head.SHA+"/status", ""), http.StatusOK)
	wantState, wantCount := status, 1.0
	if status == "" {
		wantState, wantCount = "pending", 0
	}
	if combined["state"] != wantState || combined["sha"] != pr.Head.SHA || combined["total_count"] != wantCount {
		c.t.Fatalf("%s: combined status = %v, want %s with %g reports on %s", phase, combined, wantState, wantCount, pr.Head.SHA)
	}
	gql := readLabGatePR(c, pr.Number)
	if gql.State != "OPEN" || gql.HeadRefOid != pr.Head.SHA || gql.MergeStateStatus != mergeState {
		c.t.Fatalf("%s: GraphQL pull request = %+v, want OPEN and %s at %s", phase, gql, mergeState, pr.Head.SHA)
	}
	if rollup := gql.StatusCheckRollup; (status == "" && rollup != nil) ||
		(status != "" && (rollup == nil || rollup.State != strings.ToUpper(status))) {
		c.t.Fatalf("%s: GraphQL rollup = %+v, want %q (empty means null)", phase, rollup, strings.ToUpper(status))
	}
}

func assertLabGateRefuses(c lifecycleClient, pr labGatePull, pull, base, reason string) {
	c.t.Helper()
	want := fmt.Sprintf("Required status check %q %s.", labGateContext, reason)
	rest := c.object(c.do(http.MethodPut, pull+"/merge", fmt.Sprintf(`{"sha":%q}`, pr.Head.SHA)), http.StatusMethodNotAllowed)
	if rest["message"] != want {
		c.t.Fatalf("REST merge refusal = %v, want %q", rest, want)
	}
	query := fmt.Sprintf(`mutation { mergePullRequest(input:{pullRequestId:%q,expectedHeadOid:%q}) { pullRequest { merged } } }`, pr.NodeID, pr.Head.SHA)
	if errs := graphqlErrors(c, query); len(errs) != 1 || errs[0].Type != "UNPROCESSABLE" || !strings.Contains(errs[0].Message, want) {
		c.t.Fatalf("GraphQL merge refusal = %+v, want UNPROCESSABLE with %q", errs, want)
	}
	if tip, r := labGateMainSHA(c), c.do(http.MethodGet, pull+"/merge", ""); tip != base || r.status != http.StatusNotFound {
		c.t.Fatalf("refused merges changed main or the PR: main=%s (was %s), merge status=%d", tip, base, r.status)
	}
}
