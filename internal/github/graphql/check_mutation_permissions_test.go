package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func TestCheckMutationsRespectInstallationReach(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const perms = `{"checks":"write","administration":"write","metadata":"read"}`
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "check-admin", Name: "Check Admin", Owner: "acme", URL: "https://example.test", Permissions: map[string]string{"administration": "write", "checks": "write", "metadata": "read"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "check-admin", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "checks": "write", "metadata": "read"}}))
	in := f.installationOn("check-admin")
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "check-api", Login: "check-admin[bot]", Installation: in, Repositories: []string{"api"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "check-ops", Login: "check-admin[bot]", Installation: in, Repositories: []string{"ops"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "check-all", Login: "check-admin[bot]", Installation: in}))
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
	f.append(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "check-admin", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ops"}, Permissions: map[string]string{"administration": "write", "checks": "write", "metadata": "read"}}))
	suiteInput := fmt.Sprintf(`repositoryId: %q, headSha: %q`, api, head)
	wantRefused(t, f, "token:check-all", "createCheckSuite", suiteInput, "FORBIDDEN", "Resource not accessible by integration")
	twintest.WantNothingAppended(t, f.tw, func() {
		mutate(f, "token:check-all", "updateCheckSuitePreferences", fmt.Sprintf(`repositoryId: %q, autoTriggerPreferences: []`, ops), `repository { id }`)
	})
	// Even an archived repository must not disclose its state to the token.
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}))
	wantRefused(t, f, "token:check-ops", "createCheckSuite", suiteInput, "FORBIDDEN", "Resource not accessible by integration")
}

func TestCheckMutationsPreflightAppMetadata(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		app  orgdomain.AppRegistered
	}{
		{"no-homepage", orgdomain.AppRegistered{Permissions: map[string]string{"checks": "write", "metadata": "read"}}},
		{"no-permissions", orgdomain.AppRegistered{URL: "https://example.test"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			slug := tc.name
			app := tc.app
			app.Slug, app.Name, app.Owner = slug, slug, world.Org
			f.append(eventlog.By("owen", app),
				eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": "write", "metadata": "read"}}),
				eventlog.By("twin", orgdomain.TokenIssued{Token: slug, Login: slug + "[bot]"}))
			repo, head, main := repoNodeID(f, "api"), shaOf(f, "head"), shaOf(f, "main")
			// Seeding can still describe a run for this App, to exercise update and an existing suite.
			events := f.append(eventlog.By(slug+"[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: head, Name: "seeded"}))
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
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}))
	wantRefused(t, f, world.Dana, "rerequestCheckSuite", input, "FORBIDDEN", "dana does not have the correct permissions to execute `RerequestCheckSuite`")
	wantRefused(t, f, world.Alice, "rerequestCheckSuite", input, "NOT_IMPLEMENTED", "not implemented: Mutation.rerequestCheckSuite in an archived repository")
}

func TestCheckSuitePreferencesRequireAppVisibility(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo := repoNodeID(f, "api")
	f.append(eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.CreatorGrant}),
		eventlog.By("frank", orgdomain.AppRegistered{Slug: "frank-private", Name: "Private App", Owner: "frank", URL: "https://example.test"}),
		eventlog.By("frank", orgdomain.AppRegistered{Slug: "frank-public", Name: "Public App", Owner: "frank", URL: "https://example.test", Public: true}))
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
