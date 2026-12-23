package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ReviewTeam is the ID of the team of the repository's organisation with the
// slug, if the actor may ask it to review a pull request of the repository
// (milestone 4, prdomain.PRReviewRequested): the team is the organisation's,
// the actor may see it, and it, or a team above it, has a grant on the
// repository (believed: GitHub's docs ask a team with access to the
// repository, and a child team inherits its parent's; who may see a team as
// teamVisible's reads: an owner, any member for a closed team, the team's own
// members for a secret one). A repository a user owns has no teams. The
// refusals are ErrReference for no such team, or one the actor can't see,
// and ErrNotAllowed for a team without access.
func (d *Domain) ReviewTeam(actor, fullName, slug string) (int64, error) {
	r, ok := d.repos[fold(fullName)]
	if !ok {
		return 0, fmt.Errorf("%w: repository %q", eventlog.ErrReference, fullName)
	}
	o := d.orgs[fold(r.owner)]
	if !r.ownerIsOrg || o == nil {
		return 0, fmt.Errorf("%w: team %q: %s isn't an organisation's", eventlog.ErrReference, slug, fullName)
	}
	t, err := d.team(o.login, slug)
	if err != nil {
		return 0, err
	}
	if !d.seesTeam(o, t, actor) {
		return 0, fmt.Errorf("%w: team %q of %s, which %q can't see", eventlog.ErrReference, slug, o.login, actor)
	}
	for a := t; a != nil; a = a.parent {
		if p, ok := a.repos[r.id]; ok && p.AtLeast(Read) {
			return t.id, nil
		}
	}
	return 0, fmt.Errorf("%w: team %q has no access to %s", eventlog.ErrNotAllowed, t.slug, fullName)
}

// TeamID is the ID of the organisation's team with the slug, if there is one.
func (d *Domain) TeamID(orgLogin, slug string) (int64, bool) {
	t := d.teams[teamKey(orgLogin, slug)]
	if t == nil {
		return 0, false
	}
	return t.id, true
}

// AssignsReviews reports whether the organisation's team has review assignment
// on, which asks members in the team's place.
func (d *Domain) AssignsReviews(orgLogin, slug string) bool {
	t := d.teams[teamKey(orgLogin, slug)]
	return t != nil && t.assigns
}

// ReviewsFor reports whether a review by login is the team's with the ID: they
// are in the team itself. Review assignment, turned on since the team was asked,
// makes no difference ("once the individual completes their review, the team is
// removed", GitHub's docs).
func (d *Domain) ReviewsFor(team int64, login string) bool {
	for _, t := range d.teams {
		if t.id == team {
			_, in := t.members[fold(login)]
			return in
		}
	}
	return false
}

// seesTeam reports whether login may see the team: an owner of its
// organisation, an active member for a closed team, and the team's own
// members for a secret one.
func (d *Domain) seesTeam(o *org, t *team, login string) bool {
	if o.isOwner(login) {
		return true
	}
	if _, err := o.activeMember(login); err != nil {
		return false
	}
	_, in := t.members[fold(login)]
	return t.privacy == TeamClosed || in
}
