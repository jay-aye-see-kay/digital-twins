package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// checkMutationFile is the file the GraphQL check writes test pushes and
// annotates.
const checkMutationFile = "agreement-graphql-checks.txt"

// TestCheckMutationsReadBackAcrossAPIs (card 143): acme-ci reports through
// GraphQL's check mutations, and each write reads back through both APIs
// with the check entities' own comparisons. The owner turns the App's
// automatic suites off (so a push makes none) and on again, the App creates
// its suite and a run on the new head, updates the run with annotations,
// and a user rerequests the suite. The rules are believed (docs/checks.md);
// that the REST writes make the same events is
// TestCheckWritesAreTheSameOverBoth in internal/server.
func TestCheckMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	c := en.client(t, "2022-11-28", 1)
	f := checkMutations{t: t, en: en, c: c}
	f.repo = str(obj(c.graphql(viewerNamed(world.Owner), `{ repository(owner: "acme", name: "api") { id } }`).data["repository"])["id"])
	app := sendSuiteWrite(c, http.MethodGet, "/apps/"+world.CIApp, world.Token(world.Owner), "", http.StatusOK)
	f.app = ids.Node(ids.App, int64(num(app["id"])))

	f.prefs(false)
	head, suites := f.push("Y2kK")
	if suites != 0 {
		t.Fatalf("a push with acme-ci's suites off made %d suites", suites)
	}
	suite := obj(f.mutate(checkMutationsCI(), "createCheckSuite", fmt.Sprintf(`repositoryId: %q, headSha: %q`, f.repo, head), `checkSuite { id databaseId }`)["checkSuite"])
	suitePath := fmt.Sprintf("%s/check-suites/%.0f", checkSuiteRepoPath, num(suite["databaseId"]))
	f.readSuite("created over GraphQL", suitePath)

	f.reportRun(head, num(suite["databaseId"]))
	f.readSuite("run completed over GraphQL", suitePath)

	rerequested := obj(f.mutate(viewerNamed(world.Alice), "rerequestCheckSuite", fmt.Sprintf(`repositoryId: %q, checkSuiteId: %q`, f.repo, suite["id"]),
		`checkSuite { status }`)["checkSuite"])
	if rerequested["status"] != "QUEUED" {
		t.Errorf("rerequested suite %v", rerequested)
	}
	f.readSuite("rerequested over GraphQL", suitePath)

	f.prefs(true)
	if _, suites := f.push("Y2kgYWdhaW4K"); suites != 1 {
		t.Errorf("a push with acme-ci's suites back on made %d suites, want 1", suites)
	}
}

// checkMutationsCI is acme-ci's installation.
func checkMutationsCI() world.Viewer {
	return world.Viewer{Kind: "app", Login: world.CIAppBot, Token: world.CIAppToken}
}

// checkMutations is TestCheckMutationsReadBackAcrossAPIs's world: acme/api's
// node ID and acme-ci's.
type checkMutations struct {
	t         *testing.T
	en        *env
	c         *client
	repo, app string
}

// mutate runs a mutation as v and returns its payload, failing on an error.
func (f checkMutations) mutate(v world.Viewer, field, input, selection string) map[string]any {
	f.t.Helper()
	r := f.c.graphql(v, fmt.Sprintf(`mutation { %s(input: {%s}) { %s } }`, field, input, selection))
	if len(r.errors) != 0 {
		f.t.Fatalf("%s: %s", field, r.raw)
	}
	return obj(r.data[field])
}

// prefs sets acme-ci's automatic suites on acme/api as the owner.
func (f checkMutations) prefs(on bool) {
	f.t.Helper()
	out := f.mutate(viewerNamed(world.Owner), "updateCheckSuitePreferences",
		fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: [{appId: %q, setting: %t}]`, f.repo, f.app, on), `repository { nameWithOwner }`)
	if obj(out["repository"])["nameWithOwner"] != world.RepoAPI {
		f.t.Fatalf("preferences payload %v", out)
	}
}

// push commits content to the build branch as alice and returns the new
// head and how many suites it has.
func (f checkMutations) push(content string) (string, int) {
	f.t.Helper()
	replace, status := fileSHA(f.c, checkMutationFile)
	pushed := sendSuiteWrite(f.c, http.MethodPut, checkSuiteRepoPath+"/contents/"+checkMutationFile, world.Token(world.Alice),
		fmt.Sprintf(`{"branch":%q,"message":"Advance the PR head","content":%q%s}`, checkBuildRef, content, replace), status)
	head := str(obj(pushed["commit"])["sha"])
	if !fullSHARE.MatchString(head) {
		f.t.Fatalf("push returned no head SHA: %v", pushed)
	}
	listing := restCheckSuitesForRef(f.c, viewerNamed(world.Owner), world.RepoAPI+"@"+head, variant{})
	if listing.outcome != answered {
		f.t.Fatalf("suites for %s: %s", head, trim(listing.detail))
	}
	return head, len(listing.rows)
}

// readSuite compares the suite's REST and GraphQL reads.
func (f checkMutations) readSuite(phase, path string) {
	f.t.Helper()
	compareWrittenCheckSuite(f.c, phase, sendSuiteWrite(f.c, http.MethodGet, path, world.Token(world.Owner), "", http.StatusOK), "")
}

// reportRun creates a run in the suite and completes it, both over
// GraphQL, comparing the run and its annotations after each.
func (f checkMutations) reportRun(head string, suite float64) {
	f.t.Helper()
	annotation := `{path: %q, location: {startLine: 1, endLine: 1, startColumn: 1, endColumn: 2}, annotationLevel: %s, message: %q, title: "t", rawDetails: "r"}`
	run := obj(f.mutate(checkMutationsCI(), "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "graphql-build", status: IN_PROGRESS,
		startedAt: "2026-01-01T00:00:00Z", detailsUrl: "https://ci.example.test/run", externalId: "ext",
		output: {title: "Build", summary: "Running", text: "Details", annotations: [%s]}`, f.repo, head, fmt.Sprintf(annotation, checkMutationFile, "WARNING", "Started")),
		`checkRun { id databaseId checkSuite { databaseId } }`)["checkRun"])
	if obj(run["checkSuite"])["databaseId"] != suite {
		f.t.Fatalf("the run joined suite %v, want %v", run["checkSuite"], suite)
	}
	subject := fmt.Sprintf("%s#%.0f", world.RepoAPI, num(run["databaseId"]))
	agrees := func() {
		f.t.Helper()
		for _, e := range []string{"check run", "check run annotations"} {
			entityAgrees(f.t, f.en, entityNamed(f.t, e), subject, world.Owner, world.Alice, world.Erin, world.AppBot, "")
		}
	}
	agrees()
	f.mutate(checkMutationsCI(), "updateCheckRun", fmt.Sprintf(`repositoryId: %q, checkRunId: %q, conclusion: FAILURE, completedAt: "2026-01-01T00:10:00Z",
		output: {title: "Build", summary: "Failed", annotations: [%s]}`, f.repo, run["id"], fmt.Sprintf(annotation, checkMutationFile, "FAILURE", "Broken")), `checkRun { id }`)
	agrees()
}

// fileSHA is `,"sha":"<blob>"` for a file already on the build branch, to
// replace it (200), or nothing for a new one (201).
func fileSHA(c *client, file string) (string, int) {
	c.t.Helper()
	r := c.get(viewerNamed(world.Owner), checkSuiteRepoPath+"/contents/"+file+"?ref="+checkBuildRef)
	if r.status != http.StatusOK {
		return "", http.StatusCreated
	}
	return fmt.Sprintf(`,"sha":%q`, str(obj(r.body)["sha"])), http.StatusOK
}
