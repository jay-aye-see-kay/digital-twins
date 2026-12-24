package graphql

import (
	"fmt"
	"testing"
)

// GraphQL's teams (card 070) on the base world's: engineering (closed),
// platform (its child: mia) and security (secret: mia). The visibility rule
// and its REST side are in internal/github/rest's team_test.go; this is the
// GraphQL shape.

func TestOrganizationTeams(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ organization(login: "acme") { teams(first: 10) { totalCount nodes { slug } } } }`
	f.ask("owen", q).want(t, `{"organization":{"teams":{"totalCount":3,"nodes":[{"slug":"engineering"},{"slug":"platform"},{"slug":"security"}]}}}`)
	f.ask("dana", q).want(t, `{"organization":{"teams":{"totalCount":2,"nodes":[{"slug":"engineering"},{"slug":"platform"}]}}}`)
	// A non-member sees none, without an error (captured: org-users 1255).
	f.ask("erin", q).want(t, `{"organization":{"teams":{"totalCount":0,"nodes":[]}}}`)
	for args, want := range map[string]string{
		`rootTeamsOnly: true`:                         `[{"slug":"engineering"},{"slug":"security"}]`,
		`privacy: SECRET`:                             `[{"slug":"security"}]`,
		`notificationSetting: NOTIFICATIONS_DISABLED`: `[{"slug":"security"}]`,
		`query: "plat"`:                               `[{"slug":"platform"}]`,
		`userLogins: ["bob"]`:                         `[{"slug":"engineering"}]`,
		`orderBy: {field: NAME, direction: DESC}`:     `[{"slug":"security"},{"slug":"platform"},{"slug":"engineering"}]`,
	} {
		r := f.ask("owen", fmt.Sprintf(`{ organization(login: "acme") { teams(first: 10, %s) { nodes { slug } } } }`, args))
		r.want(t, `{"organization":{"teams":{"nodes":`+want+`}}}`)
	}
	r := f.ask("owen", `{ organization(login: "acme") { teams(first: 10, ldapMapped: true) { totalCount } } }`)
	if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("ldapMapped: %s", r.Raw)
	}
}

func TestTeam(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const q = `{ organization(login: "acme") { team(slug: "platform") { name slug combinedSlug description privacy notificationSetting
		url resourcePath editTeamUrl membersUrl repositoriesResourcePath teamsUrl viewerCanAdminister
		organization { login } parentTeam { slug } ancestors(first: 5) { nodes { slug } } } } }`
	f.ask("dana", q).want(t, `{"organization":{"team":{"name":"Platform","slug":"platform","combinedSlug":"acme/platform",
		"description":"The platform under engineering","privacy":"VISIBLE","notificationSetting":"NOTIFICATIONS_ENABLED",
		"url":"https://github.com/orgs/acme/teams/platform","resourcePath":"/orgs/acme/teams/platform",
		"editTeamUrl":"https://github.com/orgs/acme/teams/platform/edit","membersUrl":"https://github.com/orgs/acme/teams/platform/members",
		"repositoriesResourcePath":"/orgs/acme/teams/platform/repositories","teamsUrl":"https://github.com/orgs/acme/teams/platform/teams",
		"viewerCanAdminister":false,"organization":{"login":"acme"},"parentTeam":{"slug":"engineering"},
		"ancestors":{"nodes":[{"slug":"engineering"}]}}}}`)
	// An owner, and the team's maintainers, administer it.
	const admin = `{ organization(login: "acme") { team(slug: "engineering") { viewerCanAdminister } } }`
	f.ask("owen", admin).want(t, `{"organization":{"team":{"viewerCanAdminister":true}}}`)
	f.ask("alice", admin).want(t, `{"organization":{"team":{"viewerCanAdminister":true}}}`)
	f.ask("bob", admin).want(t, `{"organization":{"team":{"viewerCanAdminister":false}}}`)
	// A team the viewer can't see, or none, is null without an error.
	f.ask("dana", `{ organization(login: "acme") { team(slug: "security") { slug } } }`).want(t, `{"organization":{"team":null}}`)
	f.ask("owen", `{ organization(login: "acme") { team(slug: "nope") { slug } } }`).want(t, `{"organization":{"team":null}}`)
}

func TestTeamConnections(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const eng = `{ organization(login: "acme") { team(slug: "engineering") { %s } } }`
	for sel, want := range map[string]string{
		`members(first: 10) { edges { role node { login } } }`: `{"members":{"edges":[{"role":"MAINTAINER","node":{"login":"owen"}},` +
			`{"role":"MAINTAINER","node":{"login":"alice"}},{"role":"MEMBER","node":{"login":"bob"}},{"role":"MEMBER","node":{"login":"mia"}}]}}`,
		`members(first: 10, membership: IMMEDIATE) { nodes { login } }`:                      `{"members":{"nodes":[{"login":"owen"},{"login":"alice"},{"login":"bob"}]}}`,
		`members(first: 10, membership: CHILD_TEAM) { nodes { login } }`:                     `{"members":{"nodes":[{"login":"mia"}]}}`,
		`members(first: 10, role: MAINTAINER) { nodes { login } }`:                           `{"members":{"nodes":[{"login":"owen"},{"login":"alice"}]}}`,
		`members(first: 10, orderBy: {field: LOGIN, direction: ASC}) { nodes { login } }`:    `{"members":{"nodes":[{"login":"alice"},{"login":"bob"},{"login":"mia"},{"login":"owen"}]}}`,
		`repositories(first: 10) { totalCount edges { permission node { nameWithOwner } } }`: `{"repositories":{"totalCount":1,"edges":[{"permission":"WRITE","node":{"nameWithOwner":"acme/api"}}]}}`,
		`childTeams(first: 10) { nodes { slug } }`:                                           `{"childTeams":{"nodes":[{"slug":"platform"}]}}`,
		`parentTeam { slug }`: `{"parentTeam":null}`,
	} {
		f.ask("dana", fmt.Sprintf(eng, sel)).want(t, `{"organization":{"team":`+want+`}}`)
	}
	r := f.ask("dana", fmt.Sprintf(eng, `members(first: 10, orderBy: {field: CREATED_AT, direction: ASC}) { totalCount }`))
	if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("members by CREATED_AT: %s", r.Raw)
	}
}

func TestTeamNode(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	id := str(obj(obj(obj(f.ask("owen", `{ organization(login: "acme") { team(slug: "security") { id } } }`).Data)["organization"])["team"])["id"])
	if id == "" || id[:2] != "T_" {
		t.Fatalf("id %q", id)
	}
	q := fmt.Sprintf(`{ node(id: %q) { __typename ... on Team { slug } } }`, id)
	f.ask("mia", q).want(t, `{"node":{"__typename":"Team","slug":"security"}}`)
	// Not found for a viewer who can't see the secret team.
	f.ask("dana", q).wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of '"+id+"'.")
}
