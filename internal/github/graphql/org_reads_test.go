package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 065's Organization fields (docs/graphql-organisation.md).

func TestOrganizationProfileConstants(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// The same for every viewer: no event sets a website, a Twitter name,
	// verification or web commit sign-off; the paths are the organisation's.
	const q = `{ organization(login: "acme") { websiteUrl twitterUsername isVerified webCommitSignoffRequired
		newTeamUrl newTeamResourcePath teamsUrl teamsResourcePath projectsUrl projectsResourcePath descriptionHTML } }`
	want := `{"organization":{"websiteUrl":null,"twitterUsername":null,"isVerified":false,"webCommitSignoffRequired":false,` +
		`"newTeamUrl":"https://github.com/orgs/acme/new-team","newTeamResourcePath":"/orgs/acme/new-team",` +
		`"teamsUrl":"https://github.com/orgs/acme/teams","teamsResourcePath":"/orgs/acme/teams",` +
		`"projectsUrl":"https://github.com/orgs/acme/projects","projectsResourcePath":"/orgs/acme/projects",` +
		`"descriptionHTML":"<div>The base world&#39;s organisation</div>"}}`
	for _, v := range []string{"owen", "alice", "erin", world.AppBot} {
		f.ask(v, q).want(t, want)
	}
}

func TestOrganizationDescriptionHTML(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("twin", orgdomain.OrgCreated{Login: "plain"}),
		eventlog.By("twin", orgdomain.OrgCreated{Login: "linked", Description: new("see https://example.com")}),
		eventlog.By("twin", orgdomain.OrgCreated{Login: "tagged", Description: new("<b>bold</b> & co")}))
	// No description is null.
	f.ask("owen", `{ organization(login: "plain") { descriptionHTML } }`).want(t, `{"organization":{"descriptionHTML":null}}`)
	// A link, or markup, isn't rendered: said so, not guessed.
	for _, org := range []string{"linked", "tagged"} {
		r := f.ask("owen", `{ organization(login: "`+org+`") { descriptionHTML } }`)
		if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
			t.Errorf("%s: %s", org, r.Raw)
		}
	}
}

func TestOrganizationViewerCanCreate(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ organization(login: "acme") { viewerCanCreateRepositories viewerCanCreateTeams } }`
	// acme doesn't let members create repositories (base world): its owner can.
	for v, want := range map[string][2]bool{
		"owen": {true, true}, "alice": {false, true}, "dana": {false, true},
		"dave": {false, false}, "erin": {false, false}, "carol": {false, false}, world.AppBot: {false, false},
	} {
		f.ask(v, q).want(t, fmt.Sprintf(`{"organization":{"viewerCanCreateRepositories":%t,"viewerCanCreateTeams":%t}}`, want[0], want[1]))
	}
	// Members follow the setting.
	f.append(eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreateRepositories: new(true)}))
	f.ask("alice", q).want(t, `{"organization":{"viewerCanCreateRepositories":true,"viewerCanCreateTeams":true}}`)
	f.ask("erin", q).want(t, `{"organization":{"viewerCanCreateRepositories":false,"viewerCanCreateTeams":false}}`)
	// And members_can_create_teams, which an owner ignores.
	f.append(eventlog.By("owen", orgdomain.OrgSettingChanged{Org: "acme", MembersCanCreateTeams: new(false)}))
	f.ask("alice", q).want(t, `{"organization":{"viewerCanCreateRepositories":true,"viewerCanCreateTeams":false}}`)
	f.ask("owen", q).want(t, `{"organization":{"viewerCanCreateRepositories":true,"viewerCanCreateTeams":true}}`)
}

func TestOrganizationEnterpriseSettingsAreForTheOwner(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("owen", `{ organization(login: "acme") { ipAllowListEnabledSetting ipAllowListForInstalledAppsEnabledSetting notificationDeliveryRestrictionEnabledSetting } }`).
		want(t, `{"organization":{"ipAllowListEnabledSetting":"DISABLED","ipAllowListForInstalledAppsEnabledSetting":"DISABLED","notificationDeliveryRestrictionEnabledSetting":"DISABLED"}}`)
	r := f.ask("alice", `{ organization(login: "acme") { login ipAllowListEnabledSetting } }`)
	r.wantData(t, `{"organization":null}`)
	r.wantError(t, "FORBIDDEN", `["organization","ipAllowListEnabledSetting"]`,
		"alice does not have the right permission to view ipAllowListEnabledSetting.")
}

func TestOrganizationRepository(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask("alice", `{ organization(login: "acme") { repository(name: "ops") { nameWithOwner } } }`).
		want(t, `{"organization":{"repository":{"nameWithOwner":"acme/ops"}}}`)
	// One the viewer can't read, or that doesn't exist, is NOT_FOUND, as
	// Query.repository answers.
	for _, name := range []string{"ops", "nope"} {
		r := f.ask("erin", `{ organization(login: "acme") { login repository(name: "`+name+`") { name } } }`)
		r.wantData(t, `{"organization":{"login":"acme","repository":null}}`)
		r.wantError(t, "NOT_FOUND", `["organization","repository"]`, "Could not resolve to a Repository with the name 'acme/"+name+"'.")
	}
}

func TestMembersHaveTwoFactor(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("bob", orgdomain.UserTwoFactorSet{Login: "bob", Method: orgdomain.TwoFactorOff}))
	const q = `{ organization(login: "acme") { membersWithRole(first: 3) { edges { hasTwoFactorEnabled node { login } } } } }`
	// The owner sees it (SMS counts as enabled); anyone else gets null.
	f.ask("owen", q).want(t, `{"organization":{"membersWithRole":{"edges":[`+
		`{"hasTwoFactorEnabled":true,"node":{"login":"owen"}},{"hasTwoFactorEnabled":true,"node":{"login":"alice"}},`+
		`{"hasTwoFactorEnabled":false,"node":{"login":"bob"}}]}}}`)
	f.ask("alice", q).want(t, `{"organization":{"membersWithRole":{"edges":[`+
		`{"hasTwoFactorEnabled":null,"node":{"login":"owen"}},{"hasTwoFactorEnabled":null,"node":{"login":"alice"}},`+
		`{"hasTwoFactorEnabled":null,"node":{"login":"bob"}}]}}}`)
}
