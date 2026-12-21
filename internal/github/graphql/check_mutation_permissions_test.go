package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func TestCheckMutationsRespectInstallationReach(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const perms = `{"checks":"write","administration":"write","metadata":"read"}`
	f.append(`{"actor":"owen","type":"app_registered","payload":{"slug":"check-admin","name":"Check Admin","owner":"acme","url":"https://example.test","permissions":` + perms + `}}
{"actor":"owen","type":"app_installed","payload":{"app":"check-admin","org":"acme","repository_selection":"all","permissions":` + perms + `}}`)
	in := f.installationOn("check-admin")
	f.append(fmt.Sprintf(`{"actor":"twin","type":"token_issued","payload":{"token":"check-api","login":"check-admin[bot]","installation":%d,"repositories":["api"]}}
{"actor":"twin","type":"token_issued","payload":{"token":"check-ops","login":"check-admin[bot]","installation":%d,"repositories":["ops"]}}
{"actor":"twin","type":"token_issued","payload":{"token":"check-all","login":"check-admin[bot]","installation":%d}}`, in, in, in))
	api, ops, head := repoNodeID(f, "api"), repoNodeID(f, "ops"), shaOf(f, "head")
	create := fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "build", conclusion: SUCCESS`, api, head)
	run := obj(mutate(f, "token:check-api", "createCheckRun", create, `checkRun { id checkSuite { id } }`)["checkRun"])
	suite := obj(run["checkSuite"])
	appID := appDatabaseID(f, "check-admin")
	twintest.WantAppended(t, f.tw, func() {
		mutate(f, "token:check-api", "updateCheckSuitePreferences", fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: [{appId: %q, setting: false}]`, api, ids.Node(ids.App, appID)),
			`repository { id }`)
	}, twintest.Want{Actor: "check-admin[bot]", Payload: prdomain.CheckSuitePreferencesSet{
		Repo: world.RepoAPI, AutoTriggerChecks: []prdomain.AutoTrigger{{AppID: appID, Setting: false}},
	}})
	for _, tc := range []struct{ field, tail string }{
		{"createCheckRun", fmt.Sprintf(`headSha: %q, name: "other"`, head)},
		{"updateCheckRun", fmt.Sprintf(`checkRunId: %q, conclusion: FAILURE`, run["id"])},
		{"createCheckSuite", fmt.Sprintf(`headSha: %q`, head)}, // the App already owns this suite
		{"rerequestCheckSuite", fmt.Sprintf(`checkSuiteId: %q`, suite["id"])},
		{"updateCheckSuitePreferences", `autoTriggerPreferences: []`}, // the no-event shortcut still requires access
	} {
		wantRefused(t, f, "token:check-ops", tc.field, fmt.Sprintf(`repositoryId: %q, %s`, api, tc.tail),
			"FORBIDDEN", "Resource not accessible by integration")
		wantRefused(t, f, "token:check-api", tc.field, fmt.Sprintf(`repositoryId: %q, %s`, ops, tc.tail),
			"NOT_FOUND", fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", ops))
	}

	// The full token doesn't bypass a selected installation's repository list.
	f.append(`{"actor":"owen","type":"app_installation_changed","payload":{"app":"check-admin","org":"acme","repository_selection":"selected","repositories":["ops"],"permissions":` + perms + `}}`)
	suiteInput := fmt.Sprintf(`repositoryId: %q, headSha: %q`, api, head)
	wantRefused(t, f, "token:check-all", "createCheckSuite", suiteInput, "FORBIDDEN", "Resource not accessible by integration")
	twintest.WantNothingAppended(t, f.tw, func() {
		mutate(f, "token:check-all", "updateCheckSuitePreferences", fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: []`, ops), `repository { id }`)
	})
	// Even an archived repository must not disclose its state to the token.
	f.append(`{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`)
	wantRefused(t, f, "token:check-ops", "createCheckSuite", suiteInput, "FORBIDDEN", "Resource not accessible by integration")
}

func TestCheckMutationsPreflightAppMetadata(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, metadata string }{
		{"no-homepage", `"permissions":{"checks":"write","metadata":"read"}`},
		{"no-permissions", `"url":"https://example.test"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			slug := tc.name
			f.append(fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":%q,"name":%q,"owner":"acme",%s}}
{"actor":"owen","type":"app_installed","payload":{"app":%q,"org":"acme","repository_selection":"all","permissions":{"checks":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":%q,"login":%q}}`, slug, slug, tc.metadata, slug, slug, slug+"[bot]"))
			repo, head, main := repoNodeID(f, "api"), shaOf(f, "head"), shaOf(f, "main")
			// Seeding can still describe a run for this App, to exercise update and an existing suite.
			events, _, err := f.tw.Append(strings.NewReader(fmt.Sprintf(`{"actor":%q,"type":"check_run_created","payload":{"repo":"acme/api","head_sha":%q,"name":"seeded"}}`, slug+"[bot]", head)))
			if err != nil {
				t.Fatal(err)
			}
			run := ids.NodeInRepo(ids.CheckRun, repoDatabaseID(f, "api"), ids.Database(events[0].Seq))
			for _, check := range []struct{ field, tail string }{
				{"createCheckRun", fmt.Sprintf(`headSha: %q, name: "build"`, main)},
				{"updateCheckRun", fmt.Sprintf(`checkRunId: %q, status: IN_PROGRESS`, run)},
				{"createCheckSuite", fmt.Sprintf(`headSha: %q`, main)},
				{"createCheckSuite", fmt.Sprintf(`headSha: %q`, head)},
			} {
				wantRefused(t, f, "token:"+slug, check.field, fmt.Sprintf(`repositoryId: %q, %s`, repo, check.tail), "NOT_IMPLEMENTED",
					"not implemented: Mutation."+check.field+" with an App registered without its homepage or permissions")
			}
		})
	}
}

func TestRerequestCheckSuiteChecksWriteBeforeArchived(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo, head := repoNodeID(f, "api"), shaOf(f, "head")
	run := obj(mutate(f, ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "build", conclusion: SUCCESS`, repo, head),
		`checkRun { checkSuite { id } }`)["checkRun"])
	input := fmt.Sprintf(`repositoryId: %q, checkSuiteId: %q`, repo, obj(run["checkSuite"])["id"])
	f.append(`{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`)
	wantRefused(t, f, world.Dana, "rerequestCheckSuite", input, "FORBIDDEN", "dana does not have the correct permissions to execute `RerequestCheckSuite`")
	wantRefused(t, f, world.Alice, "rerequestCheckSuite", input, "NOT_IMPLEMENTED", "not implemented: Mutation.rerequestCheckSuite in an archived repository")
}

func TestCheckSuitePreferencesRequireAppVisibility(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo := repoNodeID(f, "api")
	f.append(`{"actor":"owen","type":"collaborator_added","payload":{"repo":"acme/api","user":"dave","permission":"admin"}}
{"actor":"frank","type":"app_registered","payload":{"slug":"frank-private","name":"Private App","owner":"frank","url":"https://example.test"}}
{"actor":"frank","type":"app_registered","payload":{"slug":"frank-public","name":"Public App","owner":"frank","url":"https://example.test","public":true}}`)
	installed, private, public := appDatabaseID(f, world.CIApp), appDatabaseID(f, "frank-private"), appDatabaseID(f, "frank-public")
	prefs := func(id int64) string {
		return fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: [{appId: %q, setting: false}]`, repo, ids.Node(ids.App, id))
	}
	const field = "updateCheckSuitePreferences"
	for _, tc := range []struct {
		viewer string
		id     int64
	}{{world.Dave, installed}, {world.Owner, private}} {
		wantRefused(t, f, tc.viewer, field, prefs(tc.id), "NOT_FOUND",
			fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", ids.Node(ids.App, tc.id)))
	}
	// Dave may administer the repository and refer to public Apps, but that
	// role alone doesn't let him refer to acme's installed private App.
	twintest.WantAppended(t, f.tw, func() {
		mutate(f, world.Dave, field, prefs(public), `repository { id }`)
	}, twintest.Want{Actor: world.Dave, Payload: prdomain.CheckSuitePreferencesSet{
		Repo: world.RepoAPI, AutoTriggerChecks: []prdomain.AutoTrigger{{AppID: public, Setting: false}},
	}})
}

func appDatabaseID(f *fixture, slug string) int64 {
	f.t.Helper()
	a, err := f.tw.Reader().AppBySlug(f.t.Context(), slug)
	if err != nil {
		f.t.Fatal(err)
	}
	return a.ID
}
