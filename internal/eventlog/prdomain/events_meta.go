package prdomain

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// PRReadyForReview is the author, or someone with write, marking a draft pull
// request ready.
type PRReadyForReview struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (PRReadyForReview) EventType() eventlog.Type { return TypePRReadyForReview }

func (p PRReadyForReview) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := a.authorOrWrite(pr.issue, ev, "mark it ready"); err != nil {
		return err
	}
	if !pr.draft {
		return fmt.Errorf("%w: #%d is not a draft", eventlog.ErrInvalid, p.Number)
	}
	owners, err := d.readyOwners(a.rs, pr)
	if err == nil && len(owners) > 0 && pr.state != Open {
		return unmodelledOwners("#%d marked ready for review while %s", p.Number, pr.state)
	}
	return err
}

func (p PRReadyForReview) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	pr.draft = false
	owners, _ := d.readyOwners(rs, pr) // Check passed, so they are known
	pr.ask(owners)
}

// PRConvertedToDraft is the author, or someone with write, converting a pull
// request back to a draft. A merged pull request can't be.
type PRConvertedToDraft struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (PRConvertedToDraft) EventType() eventlog.Type { return TypePRConvertedToDraft }

func (p PRConvertedToDraft) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := a.authorOrWrite(pr.issue, ev, "convert it to a draft"); err != nil {
		return err
	}
	switch {
	case pr.draft:
		return fmt.Errorf("%w: #%d is already a draft", eventlog.ErrInvalid, p.Number)
	case pr.state == Merged:
		return fmt.Errorf("%w: #%d is merged", eventlog.ErrNotAllowed, p.Number)
	}
	return pr.whileQueued("making it a draft")
}

func (p PRConvertedToDraft) apply(d *Domain, _ eventlog.Event) {
	d.state(p.Repo).prs[p.Number].draft = true
}

// checkPerson requires login to be a user who can see the repository, which
// is who can be assigned or asked to review (believed: GitHub's rule is read
// on a public repository and collaborator on a private one; the twin uses
// read on both, as an organisation member with the base permission can be
// assigned).
func (d *Domain) checkPerson(login, repo string) error {
	if !d.org.ActorExists(login) || login == orgdomain.HarnessActor || d.org.IsBot(login) {
		return fmt.Errorf("%w: user %q", eventlog.ErrReference, login)
	}
	if !d.org.CanRead(login, repo) {
		return fmt.Errorf("%w: %q can't see %s", eventlog.ErrNotAllowed, login, repo)
	}
	return nil
}

// PRReviewRequested is someone with write asking a user, or a team of the
// repository's organisation, to review: Reviewer names a user, Team a
// team's slug, and exactly one is set. The author can't be asked to review
// their own pull request. A team is asked by slug (orgdomain.ReviewTeam's
// rule: the actor sees it and it has access to the repository) and kept by
// its ID, so a team renamed is still asked and a team deleted is asked no
// longer.
type PRReviewRequested struct {
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Reviewer string `json:"reviewer,omitempty"`
	Team     string `json:"team,omitempty"`
}

// EventType implements eventlog.Payload.
func (PRReviewRequested) EventType() eventlog.Type { return TypePRReviewRequested }

func (p PRReviewRequested) check(d *Domain, ev eventlog.Event) error {
	_, pr, err := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if err := oneReviewer(p.Reviewer, p.Team); err != nil {
		return err
	}
	if p.Team != "" {
		id, err := d.org.ReviewTeam(ev.Actor, p.Repo, p.Team)
		if err != nil {
			return fmt.Errorf("review team: %w", err)
		}
		if pr.requestedTeams[id] {
			return fmt.Errorf("%w: team %q is already asked to review #%d", eventlog.ErrExists, p.Team, p.Number)
		}
		// GitHub asks members in the team's place, and which isn't modelled (P24).
		if org, _, _ := strings.Cut(p.Repo, "/"); d.org.AssignsReviews(org, p.Team) {
			return fmt.Errorf("%w: team %q has review assignment on", eventlog.ErrInvalid, p.Team)
		}
		return nil
	}
	if err := d.checkPerson(p.Reviewer, p.Repo); err != nil {
		return err
	}
	if pr.isAuthor(p.Reviewer) {
		return fmt.Errorf("%w: %q wrote #%d", eventlog.ErrInvalid, p.Reviewer, p.Number)
	}
	if pr.requested[fold(p.Reviewer)] {
		return fmt.Errorf("%w: %q is already asked to review #%d", eventlog.ErrExists, p.Reviewer, p.Number)
	}
	return nil
}

func (p PRReviewRequested) apply(d *Domain, _ eventlog.Event) {
	pr := d.state(p.Repo).prs[p.Number]
	if p.Team != "" {
		id, _ := d.teamOf(p.Repo, p.Team)
		pr.requestedTeams[id] = true
		pr.askedBySomeone(ownerKey{id, true})
		return
	}
	pr.requested[fold(p.Reviewer)] = true
	id, _ := d.org.UserID(p.Reviewer)
	pr.askedBySomeone(ownerKey{id, false})
}

// oneReviewer refuses a review request, or its removal, naming both a user
// and a team, or neither.
func oneReviewer(user, team string) error {
	if (user == "") == (team == "") {
		return fmt.Errorf("%w: a review request names a user or a team (reviewer %q, team %q)", eventlog.ErrInvalid, user, team)
	}
	return nil
}

// PRReviewRequestRemoved is someone with write withdrawing a review request:
// a user's (Reviewer) or a team's (Team, by slug), exactly one.
type PRReviewRequestRemoved struct {
	Repo     string `json:"repo"`
	Number   int    `json:"number"`
	Reviewer string `json:"reviewer,omitempty"`
	Team     string `json:"team,omitempty"`
}

// EventType implements eventlog.Payload.
func (PRReviewRequestRemoved) EventType() eventlog.Type { return TypePRReviewRequestRemoved }

func (p PRReviewRequestRemoved) check(d *Domain, ev eventlog.Event) error {
	_, pr, err := d.pullAccess(ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if err := oneReviewer(p.Reviewer, p.Team); err != nil {
		return err
	}
	if p.Team != "" {
		if id, ok := d.teamOf(p.Repo, p.Team); !ok || !pr.requestedTeams[id] {
			return fmt.Errorf("%w: team %q is not asked to review #%d", eventlog.ErrReference, p.Team, p.Number)
		}
		return nil
	}
	if !pr.requested[fold(p.Reviewer)] {
		return fmt.Errorf("%w: %q is not asked to review #%d", eventlog.ErrReference, p.Reviewer, p.Number)
	}
	return nil
}

func (p PRReviewRequestRemoved) apply(d *Domain, _ eventlog.Event) {
	pr := d.state(p.Repo).prs[p.Number]
	if p.Team != "" {
		id, _ := d.teamOf(p.Repo, p.Team)
		delete(pr.requestedTeams, id)
		pr.withdrawn[ownerKey{id, true}] = true
		return
	}
	delete(pr.requested, fold(p.Reviewer))
	id, _ := d.org.UserID(p.Reviewer)
	pr.withdrawn[ownerKey{id, false}] = true
}

// teamOf is the ID of the team with the slug in the organisation that owns
// the repository.
func (d *Domain) teamOf(repo, slug string) (int64, bool) {
	owner, _, _ := strings.Cut(repo, "/")
	return d.org.TeamID(owner, slug)
}

// HeadRefDeleted is someone with write deleting a pull request's head branch,
// as the "delete branch" button does after a merge. The pull request keeps
// the head commit. It is not a core field but a timeline event that bumps
// updatedAt (observed), so it is a cause. Every other open pull request from
// the same branch is frozen too, as it would lose its head: in this
// repository and, when it is a fork, upstream in its network (believed:
// GitHub's upstream pull request shows its head deleted). Deleting a head
// branch in a fork (which needs write on the fork) through the upstream pull
// request is not modelled, so it is refused. A merged pull request's head
// deleted retargets the open pull requests based on it onto its base (card
// 133c, retarget.go), as GitHub's automatic base change does; deleting any
// other pull request's head while an open one is based on it is refused.
type HeadRefDeleted struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (HeadRefDeleted) EventType() eventlog.Type { return TypeHeadRefDeleted }

func (p HeadRefDeleted) check(d *Domain, ev eventlog.Event) error {
	a, pr, err := d.pullPushAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if pr.cross() {
		return fmt.Errorf("%w: #%d's head is in the fork %s; deleting it is not modelled", eventlog.ErrInvalid, p.Number, pr.headRepo)
	}
	if _, ok := d.git(a.rs).Tip(pr.head); !ok {
		return fmt.Errorf("%w: head branch %q of #%d is already gone", eventlog.ErrInvalid, pr.head, p.Number)
	}
	if pr.head == a.info.DefaultBranch {
		return fmt.Errorf("%w: %q is the default branch", eventlog.ErrNotAllowed, pr.head)
	}
	if err := d.checkDeletion(ev, a, pr.head); err != nil {
		return err
	}
	// The head branch of a merged pull request deleted moves every open
	// pull request based on it onto the merged one's base (card 133c,
	// believed: GitHub's docs, "Managing the automatic deletion of
	// branches"). Of any other pull request's head, what GitHub does to an
	// open pull request based on it (closing it, base_ref_deleted) isn't
	// modelled. A closed or merged pull request based on it keeps the name
	// (believed).
	if pr.state == Merged {
		return d.checkRetarget(a, pr.head, pr.base)
	}
	for _, n := range slices.Sorted(maps.Keys(a.rs.prs)) {
		if other := a.rs.prs[n]; other.state == Open && other.base == pr.head {
			return fmt.Errorf("%w: %w: branch %q is #%d's base", eventlog.ErrInvalid, ErrRefUnmodelled, pr.head, n)
		}
	}
	return nil
}

func (p HeadRefDeleted) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	// Every pull request from the branch, here or upstream of this fork, as
	// the projection does.
	for base, other := range d.branchPulls(p.Repo, pr.head) {
		if other.headDeleted {
			continue
		}
		if other.state == Open {
			d.freezeHead(base, other)
		}
		other.headDeleted = true
	}
	if pr.state == Merged {
		rs.retarget(pr.head, pr.base)
	}
	d.git(rs).DeleteBranch(pr.head)
	delete(rs.movers, pr.head)
}

// freezeHead pins an open pull request's head commit, leaving its merge base to
// follow the base branch.
func (d *Domain) freezeHead(rs *repoState, pr *pull) {
	if head, _, ok := d.span(rs, pr); ok {
		pr.frozenHead = head
	}
}
