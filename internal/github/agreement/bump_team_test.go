package agreement

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// readTeam reads a team's updatedAt, "org/slug", over both APIs, or nothing
// while it doesn't exist.
func (b *bumpRun) readTeam(out map[string]string, s, name string) {
	org, slug, _ := strings.Cut(name, "/")
	r := b.cl.get(b.owner, "/orgs/"+org+"/teams/"+slug)
	if r.status == http.StatusNotFound {
		return // not created yet, or deleted
	}
	out[s+" (REST)"] = str(obj(r.body)["updated_at"])
	team := obj(obj(b.gql(fmt.Sprintf(`{ %s { team(slug: %q) { updatedAt } } }`, gqlOrg(org), slug))["organization"])["team"])
	out[s+" (GraphQL)"] = str(team["updatedAt"])
}

// teamCases are the team events (card 070, believed: docs/domain.md
// "Teams"). Creating a team sets its updatedAt and editing it bumps it; its
// members and repositories don't, and nothing else moves (engineering, the
// base world's team, is watched for that).
func teamCases() []bumpCase {
	const qa = `"org":"acme","team":"qa"`
	return []bumpCase{
		{name: "team created", typ: "team_created", watch: []string{"team acme/engineering", "team acme/qa"},
			event: fixed(eventlog.By("owen", orgdomain.TeamCreated{Org: "acme", Name: "QA", Privacy: orgdomain.TeamClosed})), want: subjects("team acme/qa")},
		{name: "team changed", typ: "team_changed", event: fixed(eventlog.By("owen", orgdomain.TeamChanged{Org: "acme", Team: "qa", Description: new("Testing")})), want: subjects("team acme/qa")},
		{name: "team member added", typ: "team_member_added", event: fixed(eventlog.By("owen", orgdomain.TeamMemberAdded{Org: "acme", Team: "qa", Member: "alice", Role: orgdomain.TeamMember})), want: nothing},
		{name: "team member removed", typ: "team_member_removed", event: fixed(eventlog.By("owen", orgdomain.TeamMemberRemoved{Org: "acme", Team: "qa", Member: "alice"})), want: nothing},
		{name: "team repository added", typ: "team_repo_added", event: fixed(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "qa", Repo: "acme/api", Permission: orgdomain.CreatorGrant})), want: nothing},
		{name: "team repository removed", typ: "team_repo_removed", event: fixed(eventlog.By("owen", orgdomain.TeamRepoRemoved{Org: "acme", Team: "qa", Repo: "acme/api"})), want: nothing},
		// Card 077 (believed): neither bumps the team.
		{name: "teams given a repository", typ: "teams_repo_granted", event: fixed(eventlog.By("owen", orgdomain.TeamsRepoGranted{Org: "acme", Teams: []string{"qa", "engineering"}, Repo: "acme/ops", Permission: orgdomain.Triage})), want: nothing},
		{name: "team review assignment changed", typ: "team_review_assignment_changed", event: fixed(eventlog.By("owen", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "qa", Enabled: true, Algorithm: orgdomain.TeamReviewLoadBalance})), want: nothing},
		{name: "team deleted", typ: "team_deleted", event: fixed(eventlog.By("owen", orgdomain.TeamDeleted{Org: "acme", Team: "qa"})), want: nothing},
	}
}
