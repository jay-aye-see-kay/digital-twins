package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Check the suite a REST client creates explicitly, then follow a push-triggered
// suite through reporting and both kinds of rerequest. The suite rules and the
// original push actor as creator are believed (docs/checks.md), not captured.
func TestCheckSuiteWritesReadBackOverGraphQL(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			en := newEnv(t)
			en.prepareRESTVersions()
			c := en.client(t, version, 1)
			viewer := viewerNamed(world.Owner)
			head, failed := restRev(c, viewer, world.RepoAPI, checkBuildRef)
			if failed != nil {
				t.Fatalf("resolve PR head: %s", trim(failed.detail))
			}
			created := sendSuiteWrite(c, http.MethodPost, checkSuiteRepoPath+"/check-suites", world.CIAppToken,
				fmt.Sprintf(`{"head_sha":%q}`, head), http.StatusCreated)
			// The twin refuses creator for an App-triggered suite. Read it on
			// the user-triggered suite below, where the trigger is known.
			compareWrittenCheckSuite(c, "explicit suite", created, "")
			checkPushedSuiteReadBack(c)
		})
	}
}

func checkPushedSuiteReadBack(c *client) {
	c.t.Helper()
	push := sendSuiteWrite(c, http.MethodPut, checkSuiteRepoPath+"/contents/agreement-suite-readback.txt", world.Token(world.Alice),
		fmt.Sprintf(`{"branch":%q,"message":"Advance the PR head","content":"Y2kK"}`, checkBuildRef), http.StatusCreated)
	head := str(obj(push["commit"])["sha"])
	if !fullSHARE.MatchString(head) {
		c.t.Fatalf("push returned no head SHA: %v", push)
	}
	viewer := viewerNamed(world.Owner)
	listing := restCheckSuitesForRef(c, viewer, world.RepoAPI+"@"+head, variant{})
	if listing.outcome != answered || len(listing.rows) != 1 {
		c.t.Fatalf("push should produce one suite: %s %s", listing.outcome, trim(listing.detail))
	}
	suite := listing.rows[0]
	path := checkSuitePath(suiteSubject(c.t, suite))
	compareWrittenCheckSuite(c, "push", suite, world.Alice)

	complete := func(conclusion string) string {
		c.t.Helper()
		run := sendSuiteWrite(c, http.MethodPost, checkSuiteRepoPath+"/check-runs", world.CIAppToken,
			fmt.Sprintf(`{"name":"build","head_sha":%q,"conclusion":%q}`, head, conclusion), http.StatusCreated)
		if obj(run["check_suite"])["id"] != suite["id"] || num(run["id"]) <= 0 {
			c.t.Fatalf("run did not join the pushed suite: %v", run)
		}
		return fmt.Sprintf("%s/check-runs/%.0f", checkSuiteRepoPath, num(run["id"]))
	}
	readBack := func(phase string) {
		c.t.Helper()
		r := c.get(viewer, path)
		if r.status != http.StatusOK {
			c.t.Fatalf("%s: REST suite read: %s", phase, trim(r.raw))
		}
		compareWrittenCheckSuite(c, phase, obj(r.body), world.Alice)
	}
	complete("failure")
	readBack("run completes")
	// Use a different user to ensure the rerequest does not replace creator.
	sendSuiteWrite(c, http.MethodPost, path+"/rerequest", world.Token(world.Bob), "", http.StatusCreated)
	readBack("suite rerequest")
	retry := complete("success")
	readBack("retry completes")
	sendSuiteWrite(c, http.MethodPost, retry+"/rerequest", world.CIAppToken, "", http.StatusCreated)
	readBack("run rerequest")
}

func compareWrittenCheckSuite(c *client, phase string, suite map[string]any, creator string) {
	c.t.Helper()
	nodeID := str(suite["node_id"])
	if nodeID == "" {
		c.t.Fatalf("%s: missing suite node ID: %v", phase, suite)
	}
	q := checkQuery{
		query: fmt.Sprintf(`{ node(id: %q) { ... on CheckSuite { %%s } } }`, nodeID),
		path:  []string{"node"},
	}
	sel := selection(checkSuiteAgreementCols, false)
	if creator != "" {
		sel += " creator { login }"
	}
	node, got := q.read(c, viewerNamed(world.Owner), sel, false)
	if got.outcome != answered {
		c.t.Fatalf("%s: GraphQL suite read: %s %s", phase, got.outcome, trim(got.detail))
	}
	if d := diffFacts(restFact(checkSuiteAgreementCols, suite), gqlFact(checkSuiteAgreementCols, node, nil)); d != "" {
		c.t.Errorf("%s: suite read-back disagrees: %s", phase, d)
	}
	if creator != "" && obj(node["creator"])["login"] != creator {
		c.t.Errorf("%s: creator = %v, want the original push actor %s", phase, node["creator"], creator)
	}
}
