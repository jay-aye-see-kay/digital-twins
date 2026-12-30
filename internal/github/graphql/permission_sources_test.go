package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

const sourcesQuery = `{ repository(owner: "%s", name: "%s") { collaborators(first: 10) { edges { node { login }
	permissionSources { permission source { __typename ... on Organization { login } ... on Repository { nameWithOwner } ... on Team { slug } } } } } } }`

// Captured (org-reads) on the lab's organisation repositories: an owner has
// the organisation's admin and the repository's, a member the base
// permission and then any direct grant, an outside collaborator their grant.
func TestPermissionSources(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const (
		org  = `{"__typename":"Organization","login":"acme"}`
		api  = `{"__typename":"Repository","nameWithOwner":"acme/api"}`
		bill = `{"__typename":"Repository","nameWithOwner":"acme/billing"}`
		// Teams (card 070, believed): each team whose grant reaches the
		// user, after the other sources. mia's engineering grant on api comes
		// through her platform team, its child; owen created both teams.
		eng      = `{"permission":"WRITE","source":{"__typename":"Team","slug":"engineering"}}`
		platform = `{"permission":"READ","source":{"__typename":"Team","slug":"platform"}}`
	)
	f.ask("owen", fmt.Sprintf(sourcesQuery, "acme", "api")).want(t, `{"repository":{"collaborators":{"edges":[
		{"node":{"login":"owen"},"permissionSources":[{"permission":"ADMIN","source":`+org+`},{"permission":"ADMIN","source":`+api+`},`+eng+`]},
		{"node":{"login":"alice"},"permissionSources":[{"permission":"READ","source":`+org+`},{"permission":"WRITE","source":`+api+`},`+eng+`]},
		{"node":{"login":"bob"},"permissionSources":[{"permission":"READ","source":`+org+`},{"permission":"WRITE","source":`+api+`},`+eng+`]},
		{"node":{"login":"dana"},"permissionSources":[{"permission":"READ","source":`+org+`}]},
		{"node":{"login":"mia"},"permissionSources":[{"permission":"READ","source":`+org+`},{"permission":"WRITE","source":`+api+`},`+eng+`]},
		{"node":{"login":"tom"},"permissionSources":[{"permission":"READ","source":`+org+`}]}]}}}`)
	f.ask("owen", fmt.Sprintf(sourcesQuery, "acme", "billing")).want(t, `{"repository":{"collaborators":{"edges":[
		{"node":{"login":"owen"},"permissionSources":[{"permission":"ADMIN","source":`+org+`},{"permission":"ADMIN","source":`+bill+`},`+platform+`]},
		{"node":{"login":"alice"},"permissionSources":[{"permission":"READ","source":`+org+`}]},
		{"node":{"login":"bob"},"permissionSources":[{"permission":"READ","source":`+org+`}]},
		{"node":{"login":"dana"},"permissionSources":[{"permission":"READ","source":`+org+`}]},
		{"node":{"login":"dave"},"permissionSources":[{"permission":"WRITE","source":`+bill+`}]},
		{"node":{"login":"mia"},"permissionSources":[{"permission":"READ","source":`+org+`},`+platform+`]},
		{"node":{"login":"tom"},"permissionSources":[{"permission":"READ","source":`+org+`}]}]}}}`)

	// A user's repository (believed): its owner holds the repository's admin.
	f.append(eventlog.By("frank", orgdomain.TokenIssued{Token: "frank-admin", Login: "frank", Scopes: []string{"admin:org", "repo"}}))
	notes := `{"__typename":"Repository","nameWithOwner":"frank/notes"}`
	f.ask("token:frank-admin", fmt.Sprintf(sourcesQuery, "frank", "notes")).want(t, `{"repository":{"collaborators":{"edges":[
		{"node":{"login":"frank"},"permissionSources":[{"permission":"ADMIN","source":`+notes+`}]},
		{"node":{"login":"alice"},"permissionSources":[{"permission":"WRITE","source":`+notes+`}]}]}}}`)
}

// Captured (org-reads): permissionSources and its permission need admin:org,
// so a token without it gets one INSUFFICIENT_SCOPES for each and no data.
func TestPermissionSourcesNeedAdminOrg(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("alice", fmt.Sprintf(sourcesQuery, "acme", "api"))
	r.wantData(t, `null`)
	if len(r.Errors) != 2 ||
		r.Errors[0]["message"] != scopeMessage("permissionSources", "['admin:org']", "['gist', 'read:org', 'repo', 'user']") ||
		r.Errors[1]["message"] != scopeMessage("permission", "['admin:org']", "['gist', 'read:org', 'repo', 'user']") {
		t.Errorf("errors: %s", r.Raw)
	}
}
