package graphql

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 082: the rest of milestone 1's Repository fields
// (docs/graphql-organisation.md "The remaining repository fields").

// TestRepositoryRestFields pins what alice sees of acme/api: the derived
// fields, the documented constants and what its files (none of the
// community health files) decide.
func TestRepositoryRestFields(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { archivedAt isInOrganization hasVulnerabilityAlertsEnabled
		projectsUrl projectsResourcePath usesCustomOpenGraphImage hasSponsorshipsEnabled isLocked lockReason isMirror mirrorUrl
		isUserConfigurationRepository issueCreationPolicy viewerCanSeeIssueFields descriptionHTML shortDescriptionHTML
		contactLinks { name } fundingLinks { url } isBlankIssuesEnabled isSecurityPolicyEnabled securityPolicyUrl
		viewerCanCreateIssues viewerDefaultCommitEmail viewerPossibleCommitEmails viewerDefaultMergeMethod } }`).
		want(t, `{"repository":{"archivedAt":null,"isInOrganization":true,"hasVulnerabilityAlertsEnabled":false,
		"projectsUrl":"https://github.com/acme/api/projects","projectsResourcePath":"/acme/api/projects",
		"usesCustomOpenGraphImage":false,"hasSponsorshipsEnabled":false,"isLocked":false,"lockReason":null,"isMirror":false,"mirrorUrl":null,
		"isUserConfigurationRepository":false,"issueCreationPolicy":"ALL","viewerCanSeeIssueFields":false,
		"descriptionHTML":"<div>The public API</div>","shortDescriptionHTML":"The public API",
		"contactLinks":[],"fundingLinks":[],"isBlankIssuesEnabled":true,"isSecurityPolicyEnabled":false,"securityPolicyUrl":null,
		"viewerCanCreateIssues":true,"viewerDefaultCommitEmail":"alice@acme.test",
		"viewerPossibleCommitEmails":["alice@acme.test","alice@home.test","4+alice@users.noreply.github.com"],"viewerDefaultMergeMethod":"MERGE"}}`)
	// The Open Graph image is the repository's, stable across reads.
	r := f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { openGraphImageUrl } }`)
	url := str(lookup(r.Data, "repository", "openGraphImageUrl"))
	if !strings.HasPrefix(url, "https://opengraph.githubassets.com/") || !strings.HasSuffix(url, "/acme/api") || len(url) != len("https://opengraph.githubassets.com//acme/api")+64 {
		t.Errorf("openGraphImageUrl = %q", url)
	}
	if again := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { openGraphImageUrl } }`); !reflect.DeepEqual(again.Data, r.Data) {
		t.Errorf("openGraphImageUrl changed: %s then %s", r.Raw, again.Raw)
	}
}

// TestArchivedAt: when the repository was archived, and null again once it
// is unarchived.
func TestArchivedAt(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`)
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { isArchived archivedAt updatedAt viewerCanCreateIssues } }`)
	repo := obj(lookup(r.Data, "repository"))
	if repo["isArchived"] != true || str(repo["archivedAt"]) == "" || repo["archivedAt"] != repo["updatedAt"] || repo["viewerCanCreateIssues"] != false {
		t.Errorf("archived: %s", r.Raw)
	}
	f.append(`{"actor":"owen","type":"repo_unarchived","payload":{"repo":"acme/api"}}`)
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { isArchived archivedAt } }`).
		want(t, `{"repository":{"isArchived":false,"archivedAt":null}}`)
}

// TestIsInOrganization: a user's repository isn't, unless it is a private
// fork of an organisation's; a user's profile repository is a user
// configuration repository.
func TestIsInOrganization(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"dave","type":"repo_forked","payload":{"source":"acme/billing","owner":"dave","name":"billing"}}
{"actor":"frank","type":"repo_created","payload":{"owner":"frank","name":"Frank","visibility":"public"}}`)
	f.ask("dave", `{ repository(owner: "dave", name: "billing") { isPrivate isFork isInOrganization } }`).
		want(t, `{"repository":{"isPrivate":true,"isFork":true,"isInOrganization":true}}`)
	f.ask(world.Frank, `{ a: repository(owner: "frank", name: "dotfiles") { isInOrganization isUserConfigurationRepository }
		b: repository(owner: "frank", name: "frank") { isInOrganization isUserConfigurationRepository } }`).
		want(t, `{"a":{"isInOrganization":false,"isUserConfigurationRepository":false},"b":{"isInOrganization":false,"isUserConfigurationRepository":true}}`)
}

// TestVulnerabilityAlerts: an organisation's repository follows its
// organisation's setting for new repositories, read as it is now.
func TestVulnerabilityAlerts(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"owen","type":"org_setting_changed","payload":{"org":"acme","dependabot_alerts_enabled_for_new_repositories":true}}`)
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { hasVulnerabilityAlertsEnabled } }`).
		want(t, `{"repository":{"hasVulnerabilityAlertsEnabled":true}}`)
	f.ask(world.Frank, `{ repository(owner: "frank", name: "dotfiles") { hasVulnerabilityAlertsEnabled } }`).
		want(t, `{"repository":{"hasVulnerabilityAlertsEnabled":false}}`)
}

// TestCommunityFiles: a SECURITY.md turns the security policy on, its own
// or its owner's public .github's; an issue template config or a
// FUNDING.yml, which the twin doesn't read, makes what they decide not
// implemented.
func TestCommunityFiles(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ repository(owner: "acme", name: "api") { isSecurityPolicyEnabled securityPolicyUrl } }`
	// GitHub takes the policy from the owner's .github once that is set up
	// (orgdomain.SetupTime: another write first).
	f.append(`{"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":".github","visibility":"public","auto_init":true}}
{"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"later","visibility":"public"}}
{"actor":"owen","type":"commits_pushed","payload":{"repo":"acme/.github","branch":"main","commits":[{"message":"Policy","files":[{"path":"docs/Security.md","content":"Mail us\n"}]}]}}`)
	f.ask(world.Erin, q).want(t, `{"repository":{"isSecurityPolicyEnabled":true,"securityPolicyUrl":"https://github.com/acme/api/security/policy"}}`)
	f.ask(world.Frank, `{ repository(owner: "frank", name: "dotfiles") { isSecurityPolicyEnabled securityPolicyUrl } }`).
		want(t, `{"repository":{"isSecurityPolicyEnabled":false,"securityPolicyUrl":null}}`)

	f.append(`{"actor":"owen","type":"commits_pushed","payload":{"repo":"acme/api","branch":"main","commits":[{"message":"Community","files":[` +
		`{"path":".github/ISSUE_TEMPLATE/config.yml","content":"blank_issues_enabled: false\n"},{"path":".github/FUNDING.yml","content":"github: acme\n"}]}]}}`)
	for field, msg := range map[string]string{
		"contactLinks { name }": "Repository.contactLinks of a repository with an issue template config",
		"isBlankIssuesEnabled":  "Repository.isBlankIssuesEnabled of a repository with an issue template config",
		"fundingLinks { url }":  "Repository.fundingLinks of a repository with a FUNDING.yml",
	} {
		r := f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { `+field+` } }`)
		if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" || r.Errors[0]["message"] != "not implemented: "+msg {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
}

// TestRepositoryDescriptionHTML: escaped in a div, an empty div and "" with
// no description, and not implemented where GitHub would render more, or
// truncate.
func TestRepositoryDescriptionHTML(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"bare","visibility":"public"}}
{"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"linked","visibility":"public","description":"See https://acme.test"}}
{"actor":"owen","type":"repo_created","payload":{"owner":"acme","name":"quoted","visibility":"public","description":"Tom \"the\" tool's"}}`)
	f.ask(world.Owner, `{ a: repository(owner: "acme", name: "bare") { descriptionHTML shortDescriptionHTML }
		b: repository(owner: "acme", name: "quoted") { descriptionHTML shortDescriptionHTML short: shortDescriptionHTML(limit: 17) } }`).
		want(t, `{"a":{"descriptionHTML":"<div></div>","shortDescriptionHTML":""},`+
			`"b":{"descriptionHTML":"<div>Tom &#34;the&#34; tool&#39;s</div>","shortDescriptionHTML":"Tom &#34;the&#34; tool&#39;s","short":"Tom &#34;the&#34; tool&#39;s"}}`)
	r := f.ask(world.Owner, `{ repository(owner: "acme", name: "linked") { descriptionHTML } }`)
	r.wantError(t, "NOT_IMPLEMENTED", `["repository","descriptionHTML"]`,
		"not implemented: Repository.descriptionHTML (a description with mentions, links, references, emoji or markup, or an empty one)")
	r = f.ask(world.Owner, `{ repository(owner: "acme", name: "quoted") { shortDescriptionHTML(limit: 5) } }`)
	r.wantError(t, "NOT_IMPLEMENTED", `["repository","shortDescriptionHTML"]`,
		"not implemented: Repository.shortDescriptionHTML of a description longer than its limit")
}

// TestAssignableAndMentionableUsers: the assignable are those with write
// and the organisation's members who can read; the mentionable add
// everyone else with access and the pull requests' participants. Both are
// in user ID order, filtered by query, and suggestedActors(CAN_BE_ASSIGNED)
// is the assignable, narrowed by loginNames.
func TestAssignableAndMentionableUsers(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	logins := func(r reply, path ...any) []string {
		nodes := arr(lookup(r.Data, path...))
		out := make([]string, 0, len(nodes))
		for _, n := range nodes {
			out = append(out, str(obj(n)["login"]))
		}
		return out
	}
	// Dana, a member with read, sees every member (concealed ones too).
	const lists = `{ repository(owner: "acme", name: "api") { assignableUsers(first: 50) { totalCount nodes { login } }
		mentionableUsers(first: 50) { totalCount nodes { login } } } }`
	r := f.ask(world.Dana, lists)
	if got, want := logins(r, "repository", "assignableUsers", "nodes"), []string{"owen", "alice", "bob", "dana", "mia", "tom"}; !slices.Equal(got, want) {
		t.Errorf("assignable = %v, want %v: %s", got, want, r.Raw)
	}
	allUsers := []string{"frank", "owen", "alice", "bob", "dana", "carol", "dave", "erin", "mia", "tom"}
	if got := logins(r, "repository", "mentionableUsers", "nodes"); !slices.Equal(got, allUsers) {
		t.Errorf("mentionable = %v, want %v: %s", got, allUsers, r.Raw)
	}
	// Erin, outside acme, sees among the assignable its public members
	// (alice) and the direct collaborators with write or more, whom every
	// reader sees (card 096, captured on REST: issues-rest 168 to 170), bob
	// and mia, but not owen, dana and tom, whose membership is concealed
	// (believed, repoUserVisible). A public repository's mentionable are
	// everyone, for her too.
	r = f.ask(world.Erin, lists)
	if got, want := logins(r, "repository", "assignableUsers", "nodes"), []string{"alice", "bob", "mia"}; !slices.Equal(got, want) {
		t.Errorf("assignable to an outsider = %v, want %v: %s", got, want, r.Raw)
	}
	if got := logins(r, "repository", "mentionableUsers", "nodes"); !slices.Equal(got, allUsers) {
		t.Errorf("mentionable to an outsider = %v, want %v: %s", got, allUsers, r.Raw)
	}
	// An outside collaborator with read isn't assignable on acme/billing,
	// one with write is: dave, a direct collaborator, is seen by the owner,
	// who may list its collaborators, and by alice, a member with read.
	const billing = `{ repository(owner: "acme", name: "billing") { assignableUsers(first: 50) { nodes { login } } } }`
	r = f.ask(world.Owner, billing)
	if got := logins(r, "repository", "assignableUsers", "nodes"); !slices.Contains(got, "dave") || len(got) != 7 {
		t.Errorf("billing's assignable = %v: %s", got, r.Raw)
	}
	r = f.ask(world.Alice, billing)
	if got := logins(r, "repository", "assignableUsers", "nodes"); !slices.Contains(got, "dave") || !slices.Contains(got, "bob") || len(got) != 7 {
		t.Errorf("billing's assignable to a reader = %v: %s", got, r.Raw)
	}
	f.ask(world.Dana, `{ repository(owner: "acme", name: "api") { assignableUsers(first: 1, query: "A") { totalCount nodes { login } pageInfo { hasNextPage } }
		suggestedActors(first: 5, capabilities: [CAN_BE_ASSIGNED], loginNames: "alice, BOB,erin") { totalCount nodes { __typename ... on User { login } } } } }`).
		want(t, `{"repository":{"assignableUsers":{"totalCount":4,"nodes":[{"login":"alice"}],"pageInfo":{"hasNextPage":true}},`+
			`"suggestedActors":{"totalCount":2,"nodes":[{"__typename":"User","login":"alice"},{"__typename":"User","login":"bob"}]}}}`)
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { suggestedActors(first: 5, capabilities: [CAN_BE_AUTHOR]) { totalCount } } }`).
		wantError(t, "NOT_IMPLEMENTED", `["repository","suggestedActors"]`, "not implemented: Repository.suggestedActors(capabilities:) other than [CAN_BE_ASSIGNED]")
	// A private repository's lists are NOT_FOUND with it to who can't read it.
	f.ask(world.Erin, `{ repository(owner: "acme", name: "ops") { name } }`).
		wantError(t, "NOT_FOUND", `["repository"]`, "Could not resolve to a Repository with the name 'acme/ops'.")
}

// TestRepositoryFieldsAsAnApp: an installation without issues or pull
// requests read may not list who can be assigned or mentioned; one with
// issues write may create issues; a bot has no commit addresses.
func TestRepositoryFieldsAsAnApp(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"owen","type":"app_registered","payload":{"slug":"meta","name":"Meta","owner":"acme"}}
{"actor":"owen","type":"app_installed","payload":{"app":"meta","org":"acme","repository_selection":"all","permissions":{"metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"meta-token","login":"meta[bot]"}}
{"actor":"owen","type":"app_registered","payload":{"slug":"filer","name":"Filer","owner":"acme"}}
{"actor":"owen","type":"app_installed","payload":{"app":"filer","org":"acme","repository_selection":"all","permissions":{"issues":"write","metadata":"read"}}}
{"actor":"twin","type":"token_issued","payload":{"token":"filer-token","login":"filer[bot]"}}`)
	for _, field := range []string{"assignableUsers(first: 1)", "mentionableUsers(first: 1)", "suggestedActors(first: 1, capabilities: [CAN_BE_ASSIGNED])"} {
		name, _, _ := strings.Cut(field, "(")
		f.ask("token:meta-token", `{ repository(owner: "acme", name: "api") { `+field+` { totalCount } } }`).
			wantError(t, "FORBIDDEN", `["repository","`+name+`"]`, "Resource not accessible by integration")
	}
	const q = `{ repository(owner: "acme", name: "api") { viewerCanCreateIssues viewerDefaultCommitEmail viewerPossibleCommitEmails viewerDefaultMergeMethod assignableUsers(first: 1) { totalCount } } }`
	// Without the members permission it sees only acme's public members and
	// the direct collaborators with write (believed, repoUserVisible).
	f.ask("token:filer-token", q).want(t, `{"repository":{"viewerCanCreateIssues":true,"viewerDefaultCommitEmail":null,"viewerPossibleCommitEmails":null,"viewerDefaultMergeMethod":"MERGE","assignableUsers":{"totalCount":3}}}`)
	f.ask(world.AppBot, q).want(t, `{"repository":{"viewerCanCreateIssues":false,"viewerDefaultCommitEmail":null,"viewerPossibleCommitEmails":null,"viewerDefaultMergeMethod":"MERGE","assignableUsers":{"totalCount":6}}}`)
}

// TestViewerRepositoryDefaults: the commit address is the primary unless
// kept private, the possible ones the verified addresses and the noreply
// one, and the merge method the viewer's last while the repository allows
// it. Whether a blocked user can create issues is not implemented, as their
// createIssue is (TestBlockedViewerFields in internal/server has both).
func TestViewerRepositoryDefaults(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ repository(owner: "acme", name: "api") { viewerDefaultCommitEmail viewerPossibleCommitEmails viewerDefaultMergeMethod viewerCanCreateIssues } }`
	f.ask(world.Bob, q).want(t, `{"repository":{"viewerDefaultCommitEmail":"7+bob@users.noreply.github.com",`+
		`"viewerPossibleCommitEmails":["bob@acme.test","7+bob@users.noreply.github.com"],"viewerDefaultMergeMethod":"SQUASH","viewerCanCreateIssues":true}}`)
	f.ask(world.Frank, `{ repository(owner: "frank", name: "dotfiles") { viewerDefaultCommitEmail viewerPossibleCommitEmails } }`).
		want(t, `{"repository":{"viewerDefaultCommitEmail":"1+frank@users.noreply.github.com","viewerPossibleCommitEmails":["frank@fork.test","1+frank@users.noreply.github.com"]}}`)
	f.append(`{"actor":"owen","type":"user_blocked","payload":{"blocker":"acme","user":"erin"}}`)
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { viewerCanCreateIssues } }`).
		wantError(t, "NOT_IMPLEMENTED", `["repository","viewerCanCreateIssues"]`, "not implemented: Repository.viewerCanCreateIssues for a viewer blocked by the repository owner")
}

// TestNoRepositoryFieldCause names the limit of card 082's constants
// (convert.go, repoConstants): when an event can lock a repository, mirror
// one, give it a social preview, turn sponsorships on, set its issue
// creation policy or define issue fields, it fails, and the constant must
// read the projection.
func TestNoRepositoryFieldCause(t *testing.T) {
	t.Parallel()
	for _, p := range orgdomain.New().Payloads() {
		typ := string(p.EventType())
		for _, word := range []string{"repo_lock", "mirror", "social_preview", "open_graph", "sponsor", "issue_creation", "issue_field"} {
			if strings.Contains(typ, word) {
				t.Errorf("event %q may change a repository constant: make it read the projection (convert.go repoConstants)", typ)
			}
		}
	}
	settings := reflect.TypeFor[orgdomain.RepoSettingsChanged]()
	for field := range settings.Fields() {
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		for _, word := range []string{"issue_creation", "sponsorship", "lock", "mirror"} {
			if strings.Contains(tag, word) {
				t.Errorf("repo_settings_changed has %q: make convert.go's repoConstants read the projection", tag)
			}
		}
	}
}
