package rest

import (
	"encoding/json"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
)

// TestConstantsNameTheirLimit fails on any event type that isn't in the table
// of reviewed ones (constants.go, internal/eventlog/typetable), so a cause
// added to a domain (commits pushed, a pull request opened, a comment posted,
// a review submitted) can't silently invalidate a constant: whoever adds it
// decides, and adds its row.
func TestConstantsNameTheirLimit(t *testing.T) {
	t.Parallel()
	for group, safe := range map[string][]string{"account": accountSafe(), "repository": repoSafe()} {
		seen := map[string]bool{}
		for _, d := range domains.All() {
			for _, p := range d.Payloads() {
				typ := string(p.EventType())
				seen[typ] = true
				if !slices.Contains(safe, typ) {
					t.Errorf("event %q has no row in the table of events reviewed against the %s constants (constants.go, internal/eventlog/typetable): decide whether it changes one, and add its row", typ, group)
				}
			}
		}
		for _, typ := range safe {
			if !seen[typ] {
				t.Errorf("the %s list names %q, which no domain has", group, typ)
			}
		}
	}
}

// The constants in a body, as the base world has them.
func TestConstantsInBodies(t *testing.T) {
	f := readBase(t)
	u := f.get(anon, "/users/alice").object(t)
	for k, want := range map[string]any{
		"gravatar_id": "", "site_admin": false, "user_view_type": "public", "public_gists": 0.0,
	} {
		if got, ok := u[k]; !ok || got != want {
			t.Errorf("user %s = %v (%t), want %v", k, got, ok, want)
		}
	}
	o := f.get(anon, "/orgs/acme").object(t)
	for k, want := range map[string]any{
		"is_verified": false, "public_gists": 0.0, "company": nil, "blog": nil, "twitter_username": nil,
	} {
		if got, ok := o[k]; !ok || got != want {
			t.Errorf("org %s = %v (%t), want %v", k, got, ok, want)
		}
	}
	r := f.get(anon, "/repos/acme/api").object(t)
	for k, want := range map[string]any{
		"forks": 0.0, "forks_count": 0.0,
		"language": nil, "mirror_url": nil, "has_pages": false, "has_downloads": false,
	} {
		if got, ok := r[k]; !ok || !equalJSON(got, want) {
			t.Errorf("repository %s = %v (%t), want %v", k, got, ok, want)
		}
	}
}

// open_issues is not a constant: GitHub counts open issues in it, plain issues
// and pull requests. In the base world acme/api has five open (pull requests
// #3, #4, #7 and #11, and plain issue #14), acme/ops two (its plain issue #4
// is closed), and so on, each read by someone who can see it.
func TestOpenIssuesCountOpenPullRequests(t *testing.T) {
	f := readBase(t)
	for _, c := range []struct {
		viewer, repo string
		want         float64
	}{
		{"owen", "acme/api", 5}, {"owen", "acme/ops", 2}, {"owen", "acme/billing", 1},
		{"frank", "frank/dotfiles", 0}, {"frank", "frank/notes", 1}, {anon, "acme/api", 5},
	} {
		r := f.get(c.viewer, "/repos/"+c.repo).object(t)
		if r["open_issues_count"] != c.want || r["open_issues"] != c.want {
			t.Errorf("%s: open_issues_count %v, open_issues %v, want %v", c.repo, r["open_issues_count"], r["open_issues"], c.want)
		}
	}
}

func equalJSON(a, b any) bool { return reflect.DeepEqual(a, b) }

func keysOf(m map[string]any) []string {
	k := slices.Sorted(maps.Keys(m))
	return k
}

// The fields of each representation, per kind of viewer: GitHub's observed
// keys (2026-11-29, ghtwin-lab) less the ones the twin doesn't model, which
// docs/rest-organisation.md lists. A new field must be a decision.
func TestRepresentationFields(t *testing.T) {
	f := readBase(t)
	words := strings.Fields
	simpleUser := words("login id node_id avatar_url gravatar_id url html_url followers_url following_url gists_url starred_url subscriptions_url organizations_url repos_url events_url received_events_url type user_view_type site_admin")
	publicUser := slices.Concat(simpleUser, words("name company blog location email hireable bio twitter_username public_repos public_gists followers following created_at updated_at"))
	orgSimple := words("login id node_id url repos_url events_url hooks_url issues_url members_url public_members_url avatar_url description")
	orgPublic := slices.Concat(orgSimple, words("name company blog location email twitter_username is_verified has_organization_projects has_repository_projects public_repos public_gists followers following html_url created_at updated_at archived_at type"))
	orgMember := slices.Concat(orgPublic, words("total_private_repos owned_private_repos plan default_repository_permission two_factor_requirement_enabled members_can_create_repositories members_can_change_repo_visibility members_can_fork_private_repositories"),
		// Card 066: the settings a member sees, and the owner's values as null.
		words("default_repository_branch members_allowed_repository_creation_type members_can_create_public_repositories members_can_create_private_repositories members_can_create_internal_repositories members_can_create_pages members_can_create_public_pages members_can_create_private_pages members_can_delete_repositories members_can_delete_issues members_can_invite_outside_collaborators members_can_create_teams members_can_view_dependency_insights readers_can_create_discussions display_commenter_full_name_setting_enabled deploy_keys_enabled_for_repositories web_commit_signoff_required billing_email collaborators disk_usage private_gists"))
	// Only an owner gets the validity checks flag and the settings for new
	// repositories (captured: org-users).
	orgOwner := slices.Concat(orgMember, words("secret_scanning_validity_checks_enabled advanced_security_enabled_for_new_repositories dependabot_alerts_enabled_for_new_repositories dependabot_security_updates_enabled_for_new_repositories dependency_graph_enabled_for_new_repositories secret_scanning_enabled_for_new_repositories secret_scanning_push_protection_enabled_for_new_repositories secret_scanning_push_protection_custom_link_enabled secret_scanning_push_protection_custom_link"))
	repo := words("id node_id name full_name owner private html_url description fork url archive_url assignees_url blobs_url branches_url collaborators_url comments_url commits_url compare_url contents_url contributors_url deployments_url downloads_url events_url forks_url git_commits_url git_refs_url git_tags_url git_url issue_comment_url issue_events_url issues_url keys_url labels_url languages_url merges_url milestones_url notifications_url pulls_url releases_url ssh_url stargazers_url statuses_url subscribers_url subscription_url tags_url teams_url trees_url clone_url mirror_url hooks_url svn_url homepage language forks_count stargazers_count watchers_count default_branch open_issues_count is_template topics has_issues has_projects has_wiki has_pages has_downloads has_discussions has_pull_requests archived disabled visibility pushed_at created_at updated_at forks open_issues watchers allow_forking license pull_request_creation_policy size web_commit_signoff_required")
	withPerms := append(slices.Clone(repo), "permissions")
	// A viewer with push also gets the merge settings (captured: alpha and
	// admin, not charlie with read or anonymous).
	merges := words("allow_merge_commit allow_squash_merge allow_rebase_merge allow_auto_merge delete_branch_on_merge allow_update_branch use_squash_pr_title_as_default squash_merge_commit_title squash_merge_commit_message merge_commit_title merge_commit_message")
	// Every viewer of a repository's own page gets these, and of an
	// organisation's, its custom properties; an admin security_and_analysis.
	page := words("network_count temp_clone_token")
	orgPage := append(slices.Clone(page), "organization", "custom_properties")
	// Only the full representation has the watchers proper, subscribers_count
	// (card 069).
	full := slices.Concat(withPerms, orgPage, merges, []string{"security_and_analysis", "subscribers_count"})
	collaborator := append(slices.Clone(simpleUser), "permissions", "role_name")
	membership := words("url state role direct_membership enterprise_teams_providing_indirect_membership organization_url organization user")

	check := func(name string, got map[string]any, want []string) {
		t.Helper()
		if g, w := keysOf(got), slices.Sorted(slices.Values(want)); !slices.Equal(g, w) {
			t.Errorf("%s: fields differ\n only served: %v\n only expected: %v", name, diff(g, w), diff(w, g))
		}
	}
	check("simple-user", f.get(owen, "/orgs/acme/members").list(t)[0], simpleUser)
	check("public-user", f.get(anon, "/users/alice").object(t), publicUser)
	// GET /user is the private-user: the public-user's fields, the
	// notification address and the account's own (captured: org-writes
	// profile-1 003).
	check("GET /user", f.get(alice, "/user").object(t), slices.Concat(publicUser,
		words("notification_email private_gists total_private_repos owned_private_repos disk_usage collaborators two_factor_authentication plan")))
	check("organization-simple", f.get(alice, "/user/orgs").list(t)[0], orgSimple)
	check("organization-full, anonymous", f.get(anon, "/orgs/acme").object(t), orgPublic)
	check("organization-full, non-member", f.get(erin, "/orgs/acme").object(t), orgPublic)
	check("organization-full, member", f.get(alice, "/orgs/acme").object(t), orgMember)
	check("organization-full, owner", f.get(owen, "/orgs/acme").object(t), orgOwner)
	check("minimal-repository", f.get(owen, "/orgs/acme/repos").list(t)[0], append(slices.Clone(withPerms), "custom_properties", "security_and_analysis"))
	check("minimal-repository, anonymous", f.get(anon, "/orgs/acme/repos").list(t)[0], append(slices.Clone(withPerms), "custom_properties"))
	check("repository", f.get(alice, "/user/repos").list(t)[0], withPerms)
	check("full-repository", f.get(owen, "/repos/acme/api").object(t), full)
	check("full-repository, reader", f.get(erin, "/repos/acme/api").object(t), slices.Concat(withPerms, orgPage, []string{"subscribers_count"}))
	check("full-repository, anonymous", f.get(anon, "/repos/acme/api").object(t), slices.Concat(repo, orgPage, []string{"subscribers_count"}))
	check("full-repository, user-owned", f.get(frankToken(), "/repos/frank/dotfiles").object(t), slices.Concat(withPerms, page, merges, []string{"security_and_analysis", "subscribers_count"}))
	check("collaborator", f.get(owen, "/repos/acme/api/collaborators").list(t)[0], collaborator)
	check("repository-collaborator-permission", f.get(owen, "/repos/acme/api/collaborators/alice/permission").object(t), []string{"permission", "role_name", "user"})
	check("org-membership", f.get(alice, "/orgs/acme/memberships/bob").object(t), membership)
	check("organization-invitation", f.get(owen, "/orgs/acme/invitations").list(t)[0],
		words("id login email role created_at failed_at failed_reason inviter team_count node_id invitation_teams_url invitation_source"))
	check("installation repositories", f.get(appBot, "/installation/repositories").object(t), []string{"total_count", "repository_selection", "repositories"})
}

func frankToken() string { return "frank" }

func diff(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// pinnedSchemas reads the properties of the components a version's pinned
// description (specs/github) defines, and the ones overlay.txt adds to a
// component (a property GitHub sends that its description lacks).
func pinnedSchemas(t *testing.T, version string) map[string]map[string]bool {
	t.Helper()
	data, err := os.ReadFile("../../../specs/github/api.github.com." + version + ".json") //nolint:gosec // G304: a fixed path under specs/github, the version is a constant of this test
	if err != nil {
		t.Skipf("the pinned description isn't here (run specs/github/refresh.sh): %v", err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]bool{}
	for name, s := range doc.Components.Schemas {
		props := map[string]bool{}
		for p := range s.Properties {
			props[p] = true
		}
		out[name] = props
	}
	overlay, err := os.ReadFile("overlay.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(overlay)) {
		if w := strings.Fields(line); len(w) >= 2 && !strings.HasPrefix(w[0], "#") && out[w[0]] != nil {
			out[w[0]][w[1]] = true
		}
	}
	return out
}

// TestFieldsFollowTheVersion: both versions serve one projection, so the
// fields the twin serves must exist in each version's schema (has_downloads is
// in 2022-11-28 and gone from 2026-03-10, and the twin leaves it out there),
// and the version header chooses.
func TestFieldsFollowTheVersion(t *testing.T) {
	f := readBase(t)
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		schemas := pinnedSchemas(t, version)
		for _, c := range []struct{ schema, path string }{
			{"organization-full", "/orgs/acme"}, {"full-repository", "/repos/acme/api"}, {"minimal-repository", "/orgs/acme/repos"},
			{"repository", "/user/repos"}, {"public-user", "/users/alice"}, {"simple-user", "/orgs/acme/members"},
			{"org-membership", "/orgs/acme/memberships/bob"}, {"organization-invitation", "/orgs/acme/invitations"},
			{"collaborator", "/repos/acme/api/collaborators"}, {"repository-collaborator-permission", "/repos/acme/api/collaborators/alice/permission"},
			{"organization-simple", "/user/orgs"},
		} {
			r := f.get(owen, c.path, "X-GitHub-Api-Version", version)
			if r.Status != 200 || r.Header.Get("X-Github-Api-Version-Selected") != version {
				t.Errorf("%s %s: %d, selected %q", version, c.path, r.Status, r.Header.Get("X-Github-Api-Version-Selected"))
				continue
			}
			var obj map[string]any
			if list, ok := r.json(t).([]any); ok {
				obj, _ = list[0].(map[string]any)
			} else {
				obj = r.object(t)
			}
			for k := range obj {
				if !schemas[c.schema][k] {
					t.Errorf("%s %s: %q is not a property of %s in %s", version, c.path, k, c.schema, version)
				}
			}
		}
		_, has := f.get(owen, "/repos/acme/api", "X-GitHub-Api-Version", version).object(t)["has_downloads"]
		if has != (version == "2022-11-28") {
			t.Errorf("%s: has_downloads present = %t", version, has)
		}
	}
	// The two versions otherwise render the same projection
	// (use_squash_pr_title_as_default is 2022-11-28's too).
	a := f.get(owen, "/repos/acme/api", "X-GitHub-Api-Version", "2022-11-28").object(t)
	b := f.get(owen, "/repos/acme/api", "X-GitHub-Api-Version", "2026-03-10").object(t)
	delete(a, "has_downloads")
	delete(a, "use_squash_pr_title_as_default")
	if !equalJSON(a, b) {
		t.Errorf("the versions differ beyond has_downloads and use_squash_pr_title_as_default")
	}
}

// URLs: API URLs are rooted where the twin was reached (so a Link or a url
// can be followed), web and avatar URLs are GitHub's.
func TestURLs(t *testing.T) {
	f := readBase(t)
	r := f.get(owen, "/repos/acme/api").object(t)
	for k, want := range map[string]string{
		"url": "http://twin.test/repos/acme/api", "html_url": "https://github.com/acme/api", "git_url": "git://github.com/acme/api.git",
		"ssh_url": "git@github.com:acme/api.git", "clone_url": "https://github.com/acme/api.git", "svn_url": "https://github.com/acme/api",
		"forks_url": "http://twin.test/repos/acme/api/forks", "keys_url": "http://twin.test/repos/acme/api/keys{/key_id}",
		"contents_url": "http://twin.test/repos/acme/api/contents/{+path}", "compare_url": "http://twin.test/repos/acme/api/compare/{base}...{head}",
		"notifications_url": "http://twin.test/repos/acme/api/notifications{?since,all,participating}",
		"archive_url":       "http://twin.test/repos/acme/api/{archive_format}{/ref}",
	} {
		if r[k] != want {
			t.Errorf("%s = %v, want %v", k, r[k], want)
		}
	}
	owner := sub(t, r, "owner")
	if owner["avatar_url"] != "https://avatars.githubusercontent.com/u/14?v=4" || owner["url"] != "http://twin.test/users/acme" ||
		owner["type"] != "Organization" || owner["node_id"] != "O_kgAO" {
		t.Errorf("owner: %v", owner)
	}
	// The forwarded protocol is honoured.
	if got := f.get(owen, "/orgs/acme", "X-Forwarded-Proto", "https").object(t)["url"]; got != "https://twin.test/orgs/acme" {
		t.Errorf("url behind a TLS proxy: %v", got)
	}
}

// IDs agree with GraphQL's: the same database ID and node ID for the same
// repository and account.
func TestIDsAreDerivedFromTheProjection(t *testing.T) {
	f := readBase(t)
	r := f.get(owen, "/repos/acme/api").object(t)
	if r["id"] != 29.0 || r["node_id"] != "R_kgAd" {
		t.Errorf("repository ids: %v %v", r["id"], r["node_id"])
	}
	u := f.get(owen, "/users/alice").object(t)
	if u["id"] != 4.0 || u["node_id"] != "U_kgAE" {
		t.Errorf("user ids: %v %v", u["id"], u["node_id"])
	}
}

// X-Twin-Omitted-Fields names the representation's top-level fields the twin
// doesn't serve, from fields.txt and the pinned description.
func TestOmittedFieldsHeader(t *testing.T) {
	f := readBase(t)
	fields := func(r reply) []string {
		t.Helper()
		if r.Status != 200 {
			t.Fatalf("status %d", r.Status)
		}
		v := r.Header.Get("X-Twin-Omitted-Fields")
		if v == "" {
			return nil
		}
		return strings.Split(v, ",")
	}
	got := fields(f.get(owen, "/repos/acme/api"))
	for _, want := range []string{"code_of_conduct", "template_repository"} {
		if !slices.Contains(got, want) {
			t.Errorf("repos/get omitted %v, missing %q", got, want)
		}
	}
	for _, served := range []string{"id", "permissions", "has_downloads", "forks", "size", "license", "allow_forking", "temp_clone_token", "subscribers_count"} {
		if slices.Contains(got, served) {
			t.Errorf("a served field %q is listed as omitted", served)
		}
	}
	if !slices.IsSorted(got) {
		t.Errorf("not sorted: %v", got)
	}
	// Absent, never null.
	body := f.get(owen, "/repos/acme/api").object(t)
	for _, k := range got {
		if _, ok := body[k]; ok {
			t.Errorf("omitted %q is in the body", k)
		}
	}
	// 2026-03-10 has no has_downloads to omit or serve; the list follows the version.
	if v := fields(f.get(owen, "/repos/acme/api", "X-GitHub-Api-Version", "2026-03-10")); slices.Contains(v, "has_downloads") || len(v) == 0 {
		t.Errorf("2026-03-10: %v", v)
	}
	// An organisation, a list (the item schema), a user (not private-user's extras), and nothing
	// where the whole representation is served.
	if o := fields(f.get(owen, "/orgs/acme")); len(o) != 0 {
		t.Errorf("orgs/get omits %v", o)
	}
	// (role_name is minimal-repository's since card 070, which serves it on a
	// team's repositories; the organisation's list leaves it out, as GitHub's
	// recordings do.)
	if !slices.Contains(fields(f.get(owen, "/orgs/acme/repos")), "subscribers_count") {
		t.Error("repos/list-for-org omits subscribers_count")
	}
	if u := fields(f.get(anon, "/users/alice")); !slices.Contains(u, "plan") || slices.Contains(u, "two_factor_authentication") {
		t.Errorf("users/get-by-username: %v", u)
	}
	for _, p := range []string{"/user/orgs", "/orgs/acme/invitations", "/repos/acme/api/collaborators/alice/permission"} {
		if r := f.get(owen, p); r.Header.Get("X-Twin-Omitted-Fields") != "" {
			t.Errorf("%s: %q", p, r.Header.Get("X-Twin-Omitted-Fields"))
		}
	}
	// Not on an error.
	if r := f.get(owen, "/repos/acme/nosuch"); r.Header.Get("X-Twin-Omitted-Fields") != "" {
		t.Error("header on a 404")
	}
}

func TestAPIURLOverride(t *testing.T) {
	f := newBase(t)
	h, err := New(f.tw.Clock(), f.tw.Draws(), auth.New(f.tw.Reader(), f.tw.Clock()), budget.New(f.tw.Reader(), ratelimit.New(ratelimit.Raised(1<<30)...).On(f.tw.Clock()), f.tw.Clock()), f.tw.Reader(), f.tw.Pulls(), f.tw.Writer(), "https://twin.example/")
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	r := f.get(owen, "/orgs/acme/members?per_page=1")
	if want := `<https://twin.example/organizations/14/members?per_page=1&page=2>; rel="next", <https://twin.example/organizations/14/members?per_page=1&page=6>; rel="last"`; r.Header.Get("Link") != want {
		t.Errorf("Link = %q", r.Header.Get("Link"))
	}
	if u := r.list(t)[0]["url"]; u != "https://twin.example/users/owen" {
		t.Errorf("url = %v", u)
	}
}
