package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// settingsWriter sends a writes test's settings writes as owen, the
// organisation's owner, and checks REST's read of what each changed.
type settingsWriter struct {
	t    *testing.T
	en   *env
	cl   *client
	owen world.Viewer
}

func newSettingsWriter(t *testing.T) settingsWriter {
	t.Helper()
	en := newEnv(t)
	return settingsWriter{t: t, en: en, cl: en.client(t, "", 100), owen: viewerNamed("owen")}
}

// want fails unless REST's read of path has each field as given.
func (w settingsWriter) want(step, path string, fields map[string]any) {
	w.t.Helper()
	r := w.cl.get(w.owen, path)
	for k, v := range fields {
		if got := obj(r.body)[k]; fmt.Sprint(got) != fmt.Sprint(v) {
			w.t.Errorf("after %s, REST's %s is %v, want %v", step, k, got, v)
		}
	}
}

func (w settingsWriter) patch(step, path, body string) {
	w.t.Helper()
	if r := w.cl.send(http.MethodPatch, path, w.owen.Token, "", body); r.status != http.StatusOK {
		w.t.Fatalf("%s: %d %s", step, r.status, r.raw)
	}
}

func (w settingsWriter) mutate(step, mutation, payload string) {
	w.t.Helper()
	if g := w.cl.graphql(w.owen, `mutation { `+mutation+` { `+payload+` { id } } }`); len(g.errors) > 0 {
		w.t.Fatalf("%s: %s", step, g.raw)
	}
}

// TestRepoSettingsWritesReadBackAcrossAPIs (card 073): each repository
// settings write, REST's PATCH and the four repository mutations, reads back
// the same through both APIs, as the repository entity compares it, and as
// the write meant.
func TestRepoSettingsWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newSettingsWriter(t)
	en, cl, owen := w.en, w.cl, w.owen
	want, patch, mutate := w.want, w.patch, w.mutate
	const repo = "acme/ops"
	viewers := []string{"owen", "alice", "tom", "erin", ""}

	// REST changes the repository's settings, then its visibility, then
	// archives it.
	for _, s := range []struct {
		step, body string
		want       map[string]any
	}{
		{"settings", `{"description":"Changed by REST","homepage":"https://ops.acme.example","has_wiki":false,"is_template":true,
			"allow_auto_merge":true,"delete_branch_on_merge":true,"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY",
			"allow_rebase_merge":false,"allow_squash_merge":false}`,
			map[string]any{"description": "Changed by REST", "is_template": true, "allow_auto_merge": true, "squash_merge_commit_title": "PR_TITLE",
				"allow_rebase_merge": false, "allow_squash_merge": false, "allow_merge_commit": true}},
		{"visibility", `{"visibility":"public"}`, map[string]any{"private": false}},
		{"archive", `{"archived":true}`, map[string]any{"archived": true}},
	} {
		patch(s.step, "/repos/"+repo, s.body)
		want(s.step, "/repos/"+repo, s.want)
		entityAgrees(t, en, repository(), repo, viewers...)
	}

	// GraphQL unarchives it and changes it.
	id := str(obj(cl.graphql(owen, `{ `+gqlRepoRoot(repo)+` { id } }`).data["repository"])["id"])
	for _, m := range []struct {
		step, mutation string
		want           map[string]any
	}{
		{"unarchive", fmt.Sprintf(`unarchiveRepository(input: {repositoryId: %q})`, id), map[string]any{"archived": false}},
		{"update", fmt.Sprintf(`updateRepository(input: {repositoryId: %q, description: "Changed by GraphQL", hasWikiEnabled: true, template: false})`, id),
			map[string]any{"description": "Changed by GraphQL", "has_wiki": true, "is_template": false}},
		{"sign-off", fmt.Sprintf(`updateRepositoryWebCommitSignoffSetting(input: {repositoryId: %q, webCommitSignoffRequired: true})`, id),
			map[string]any{"web_commit_signoff_required": true}},
		{"archive", fmt.Sprintf(`archiveRepository(input: {repositoryId: %q})`, id), map[string]any{"archived": true}},
	} {
		mutate(m.step, m.mutation, "repository")
		want(m.step, "/repos/"+repo, m.want)
		entityAgrees(t, en, repository(), repo, viewers...)
	}
}

// TestOrgSettingsWritesReadBackAcrossAPIs (card 073): REST's PATCH of an
// organisation and the two organisation mutations read back the same
// through both APIs, as the organisation entities compare them.
func TestOrgSettingsWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newSettingsWriter(t)
	en, cl, owen := w.en, w.cl, w.owen
	want, patch, mutate := w.want, w.patch, w.mutate

	// REST changes the profile and a setting, the mutations two more.
	orgViewers := []string{"owen", "alice", "erin", ""}
	patch("organisation profile", "/orgs/acme", `{"description":"Acme, changed","location":"Wellington"}`)
	want("organisation profile", "/orgs/acme", map[string]any{"description": "Acme, changed", "location": "Wellington"})
	entityAgrees(t, en, entityNamed(t, "organization"), "acme", orgViewers...)
	patch("organisation setting", "/orgs/acme", `{"members_can_fork_private_repositories":true}`)
	want("organisation setting", "/orgs/acme", map[string]any{"members_can_fork_private_repositories": true})
	entityAgrees(t, en, orgSettings(), "acme", orgViewers...)

	org := str(obj(cl.graphql(owen, `{ organization(login: "acme") { id } }`).data["organization"])["id"])
	for _, m := range []struct {
		step, mutation string
		want           map[string]any
	}{
		{"organisation sign-off", fmt.Sprintf(`updateOrganizationWebCommitSignoffSetting(input: {organizationId: %q, webCommitSignoffRequired: true})`, org),
			map[string]any{"web_commit_signoff_required": true}},
		{"organisation forking", fmt.Sprintf(`updateOrganizationAllowPrivateRepositoryForkingSetting(input: {organizationId: %q, forkingEnabled: false})`, org),
			map[string]any{"members_can_fork_private_repositories": false}},
	} {
		mutate(m.step, m.mutation, "organization")
		want(m.step, "/orgs/acme", m.want)
		entityAgrees(t, en, orgSettings(), "acme", orgViewers...)
		entityAgrees(t, en, orgPrivateRepos(), "acme", orgViewers...)
	}
}

// entityNamed is the registry's entity of that name.
func entityNamed(t *testing.T, name string) entity {
	t.Helper()
	for _, e := range allEntities() {
		if e.name == name {
			return e
		}
	}
	t.Fatalf("no entity %q", name)
	return entity{}
}
