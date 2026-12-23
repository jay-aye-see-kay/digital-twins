package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// The team events card 077's writes need beyond card 070's: a team's review
// assignment settings (GraphQL's updateTeamReviewAssignment), and several
// teams given one repository (updateTeamsRepository).

// TeamReviewAlgorithm is how review assignment picks a team's reviewers.
type TeamReviewAlgorithm string

// Review assignment algorithms, as GraphQL's TeamReviewAssignmentAlgorithm
// in lower case.
const (
	TeamReviewRoundRobin  TeamReviewAlgorithm = "round_robin"
	TeamReviewLoadBalance TeamReviewAlgorithm = "load_balance"
)

func (a TeamReviewAlgorithm) valid() bool {
	return a == TeamReviewRoundRobin || a == TeamReviewLoadBalance
}

// TeamReviewAssignmentChanged is an owner or the team's maintainer setting
// its review assignment (code review settings: "Only organization owners and
// team maintainers can change them", believed from GitHub's docs on managing
// code review settings for a team). Every field is set, an unset one to the
// input's default (UpdateTeamReviewAssignmentInput: round robin, one member,
// and every flag on). Excluded are members of the team or of its child
// teams who are never assigned. The settings are stored and read back; who
// is assigned a review isn't modelled, so asking a team that has it on, by hand
// or as a code owner, is refused by name (prdomain).
type TeamReviewAssignmentChanged struct {
	Org                          string              `json:"org"`
	Team                         string              `json:"team"`
	Enabled                      bool                `json:"enabled"`
	Algorithm                    TeamReviewAlgorithm `json:"algorithm,omitempty"`
	MemberCount                  *int                `json:"member_count,omitempty"`
	NotifyTeam                   *bool               `json:"notify_team,omitempty"`
	CountMembersAlreadyRequested *bool               `json:"count_members_already_requested,omitempty"`
	IncludeChildTeamMembers      *bool               `json:"include_child_team_members,omitempty"`
	RemoveTeamRequest            *bool               `json:"remove_team_request,omitempty"`
	Excluded                     []string            `json:"excluded,omitempty"`
}

// EventType implements eventlog.Payload.
func (TeamReviewAssignmentChanged) EventType() eventlog.Type { return TypeTeamReviewAssignmentChanged }

// TeamReviewSettings are a team's review assignment settings with every
// default filled in.
type TeamReviewSettings struct {
	Enabled                                                                              bool
	Algorithm                                                                            TeamReviewAlgorithm
	MemberCount                                                                          int
	NotifyTeam, CountMembersAlreadyRequested, IncludeChildTeamMembers, RemoveTeamRequest bool
}

// Settings are the payload's settings, the defaults filled in.
func (p TeamReviewAssignmentChanged) Settings() TeamReviewSettings {
	on := func(b *bool) bool { return b == nil || *b }
	s := TeamReviewSettings{
		Enabled: p.Enabled, Algorithm: p.Algorithm, MemberCount: 1,
		NotifyTeam: on(p.NotifyTeam), CountMembersAlreadyRequested: on(p.CountMembersAlreadyRequested),
		IncludeChildTeamMembers: on(p.IncludeChildTeamMembers), RemoveTeamRequest: on(p.RemoveTeamRequest),
	}
	if s.Algorithm == "" {
		s.Algorithm = TeamReviewRoundRobin
	}
	if p.MemberCount != nil {
		s.MemberCount = *p.MemberCount
	}
	return s
}

func (p TeamReviewAssignmentChanged) check(d *Domain, ev eventlog.Event) error {
	_, t, err := d.requireTeamAdmin(p.Org, p.Team, ev)
	if err != nil {
		return err
	}
	s := p.Settings()
	if !s.Algorithm.valid() {
		return fmt.Errorf("%w: review assignment algorithm %q", eventlog.ErrInvalid, s.Algorithm)
	}
	if s.MemberCount < 1 {
		return fmt.Errorf("%w: review assignment member count %d (want at least 1)", eventlog.ErrInvalid, s.MemberCount)
	}
	seen := map[string]bool{}
	for _, login := range p.Excluded {
		if seen[fold(login)] {
			return fmt.Errorf("%w: %q excluded twice", eventlog.ErrInvalid, login)
		}
		seen[fold(login)] = true
		if !d.inTeamOrChildren(p.Org, t, login) {
			return fmt.Errorf("%w: %q is not a member of %s or its child teams", eventlog.ErrReference, login, t.slug)
		}
	}
	return nil
}

// The domain keeps only whether it is on, which a code owner's check reads
// (OwnerTeam).
func (p TeamReviewAssignmentChanged) apply(d *Domain, _ eventlog.Event) {
	if t, err := d.team(p.Org, p.Team); err == nil {
		t.assigns = p.Enabled
	}
}

// inTeamOrChildren reports whether login is in t or a team under it.
func (d *Domain) inTeamOrChildren(orgLogin string, t *team, login string) bool {
	for _, c := range d.orgTeams(orgLogin) {
		for a := c; a != nil; a = a.parent {
			if a != t {
				continue
			}
			if _, in := c.members[fold(login)]; in {
				return true
			}
		}
	}
	return false
}

// MaxTeamsPerGrant is updateTeamsRepository's limit on its teams ("A list of
// teams being granted access. Limit: 10", the schema).
const MaxTeamsPerGrant = 10

// TeamsRepoGranted gives several teams of an organisation one permission on
// one of its repositories, as TeamRepoAdded does for each (GraphQL's
// updateTeamsRepository: one write, one event). The actor must be allowed
// TeamRepoAdded for every team. A team that already has the permission
// keeps it; the others get it or have theirs changed.
type TeamsRepoGranted struct {
	Org        string     `json:"org"`
	Teams      []string   `json:"teams"` // slugs
	Repo       string     `json:"repo"`  // owner/name
	Permission Permission `json:"permission"`
}

// EventType implements eventlog.Payload.
func (TeamsRepoGranted) EventType() eventlog.Type { return TypeTeamsRepoGranted }

func (p TeamsRepoGranted) check(d *Domain, ev eventlog.Event) error {
	if len(p.Teams) == 0 || len(p.Teams) > MaxTeamsPerGrant {
		return fmt.Errorf("%w: %d teams (want 1 to %d)", eventlog.ErrInvalid, len(p.Teams), MaxTeamsPerGrant)
	}
	seen := map[string]bool{}
	for _, slug := range p.Teams {
		if seen[fold(slug)] {
			return fmt.Errorf("%w: team %q named twice", eventlog.ErrInvalid, slug)
		}
		seen[fold(slug)] = true
		// TeamRepoAdded's rule for each team; one that has the permission
		// already keeps it.
		one := TeamRepoAdded{Org: p.Org, Team: slug, Repo: p.Repo, Permission: p.Permission}
		if err := one.check(d, ev); err != nil && !errors.Is(err, eventlog.ErrExists) {
			return err
		}
	}
	return nil
}

func (p TeamsRepoGranted) apply(d *Domain, _ eventlog.Event) {
	id := d.repos[fold(p.Repo)].id
	for _, slug := range p.Teams {
		d.teams[teamKey(p.Org, slug)].repos[id] = p.Permission
	}
}
