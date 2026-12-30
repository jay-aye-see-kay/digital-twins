package orgproj

import (
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What repositories, their collaborators, stars and topics are held to. What a repository's
// branches, rules and pull requests have against a change to it is prproj's to say, whose rows
// they are (prproj's Objects).

// userAt is a person at a repository, whether they can read it or not.
func userAt(db projection.DB, ev eventlog.Event, repo string) (RepoAccess, error) {
	if _, err := UserOf(db, ev); err != nil {
		return RepoAccess{}, err
	}
	return InRepo(db, ev, repo)
}

// copyable is userAt for who can read the repository, to copy it.
func copyable(db projection.DB, ev eventlog.Event, repo string) (RepoAccess, error) {
	a, err := userAt(db, ev, repo)
	if err == nil {
		err = a.requireSeen()
	}
	return a, err
}

// followable is userAt for who can star or watch the repository: who can read it, and whom its
// owner hasn't blocked.
func followable(db projection.DB, ev eventlog.Event, repo string) (RepoAccess, error) {
	a, err := userAt(db, ev, repo)
	if err != nil {
		return a, err
	}
	if !a.Role.AtLeast(orgdomain.Read) {
		return a, fmt.Errorf("%w: %q can't read %s", eventlog.ErrReference, ev.Actor, a.FullName)
	}
	return a, a.checkNotBlocked(db)
}

// adminOf is somebody who administers a repository, archived or not.
func adminOf(db projection.DB, ev eventlog.Event, repo string) (RepoAccess, error) {
	a, err := InRepo(db, ev, repo)
	if err == nil {
		err = a.RequireAdmin()
	}
	return a, err
}

// checkNewRepo refuses who may not create a repository in an account, by its visibility, and a
// name that is taken there.
func checkNewRepo(db projection.DB, ev eventlog.Event, owner, name string, v orgdomain.Visibility) error {
	by, err := UserOf(db, ev)
	if err != nil {
		return err
	}
	if id, _, err := userNamed(db, owner); err == nil {
		if id != by.ID {
			return fmt.Errorf("%w: %q can't create a repository in %q's account", eventlog.ErrNotAllowed, ev.Actor, owner)
		}
	} else if o, err := InOrg(db, ev, owner); err != nil {
		return fmt.Errorf("owner of the repository: %w", err)
	} else if o.Role != orgdomain.RoleAdmin && (o.Role == "" || !o.Settings.MembersCanCreate(v)) {
		return fmt.Errorf("%w: %q can't create %s repositories in %s", eventlog.ErrNotAllowed, ev.Actor, v, o.Login)
	}
	if db.Has(`SELECT 1 FROM repos WHERE full_name_key = ?`, key(owner+"/"+name)) {
		return fmt.Errorf("%w: repository %s/%s", eventlog.ErrExists, owner, name)
	}
	return nil
}

func checkRepoCreated(db projection.DB, ev eventlog.Event, p orgdomain.RepoCreated) error {
	if err := p.Valid(); err != nil {
		return err
	}
	return checkNewRepo(db, ev, p.Owner, p.Name, p.Visibility)
}

func checkRepoForked(db projection.DB, ev eventlog.Event, p orgdomain.RepoForked) error {
	if err := orgdomain.ValidRepo(p.Name, orgdomain.Public); err != nil {
		return err
	}
	src, err := copyable(db, ev, p.Source)
	if err != nil {
		return err
	}
	if err := src.checkNotBlocked(db); err != nil {
		return err
	}
	v := orgdomain.Public
	if src.Private {
		v = orgdomain.Private
	}
	if err := checkNewRepo(db, ev, p.Owner, p.Name, v); err != nil {
		return err
	}
	if key(src.Owner) == key(p.Owner) {
		return fmt.Errorf("%w: can't fork %s into its own owner", eventlog.ErrInvalid, p.Source)
	}
	return nil
}

func checkRepoGenerated(db projection.DB, ev eventlog.Event, p orgdomain.RepoGenerated) error {
	if err := orgdomain.ValidRepo(p.Name, p.Visibility); err != nil {
		return err
	}
	t, err := copyable(db, ev, p.Template)
	if err != nil {
		return err
	}
	if !db.Has(`SELECT 1 FROM repos WHERE id = ? AND is_template`, t.ID) {
		return fmt.Errorf("%w: %s is not a template repository", eventlog.ErrInvalid, t.FullName)
	}
	return checkNewRepo(db, ev, p.Owner, p.Name, p.Visibility)
}

// checkRepoSettingsChanged is all but what the change comes to, which prproj says.
func checkRepoSettingsChanged(db projection.DB, ev eventlog.Event, p orgdomain.RepoSettingsChanged) error {
	a, err := adminOf(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := a.RequireLive(); err != nil {
		return err
	}
	if !orgdomain.AnySet(p) {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.DefaultBranch != nil && *p.DefaultBranch == "" {
		return fmt.Errorf("%w: empty default branch", eventlog.ErrInvalid)
	}
	return nil
}

func checkRepoVisibilityChanged(db projection.DB, ev eventlog.Event, p orgdomain.RepoVisibilityChanged) error {
	a, err := adminOf(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := p.Visibility.Valid(); err != nil {
		return err
	}
	if err := a.RequireLive(); err != nil {
		return err
	}
	if a.Private == (p.Visibility == orgdomain.Private) {
		return fmt.Errorf("%w: %s is already %s", eventlog.ErrInvalid, a.FullName, p.Visibility)
	}
	if !a.OwnerIsOrg {
		return nil
	}
	o, err := InOrg(db, ev, a.Owner)
	if err == nil && o.Role != orgdomain.RoleAdmin && !o.Settings.MembersCanChangeRepoVisibility {
		err = fmt.Errorf("%w: %s doesn't let repository admins change visibility", eventlog.ErrNotAllowed, o.Login)
	}
	return err
}

func checkRepoArchived(db projection.DB, ev eventlog.Event, p orgdomain.RepoArchived) error {
	a, err := adminOf(db, ev, p.Repo)
	if err == nil && a.Archived {
		err = fmt.Errorf("%w: %s is already archived", eventlog.ErrInvalid, a.FullName)
	}
	return err
}

func checkRepoUnarchived(db projection.DB, ev eventlog.Event, p orgdomain.RepoUnarchived) error {
	a, err := adminOf(db, ev, p.Repo)
	if err == nil && !a.Archived {
		err = fmt.Errorf("%w: %s is not archived", eventlog.ErrInvalid, a.FullName)
	}
	return err
}

func checkRepoDeleted(db projection.DB, ev eventlog.Event, p orgdomain.RepoDeleted) error {
	a, err := adminOf(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if a.OwnerIsOrg {
		o, err := InOrg(db, ev, a.Owner)
		if err != nil {
			return err
		}
		if o.Role != orgdomain.RoleAdmin && !o.Settings.MembersCanDeleteRepos {
			return fmt.Errorf("%w: only an owner of %s can delete its repositories", eventlog.ErrNotAllowed, o.Login)
		}
	}
	forks := projection.All(db, scanOne[string], `SELECT o.login || '/' || r.name FROM repos r JOIN actors o ON o.id = r.owner_id
		WHERE r.network_id = (SELECT network_id FROM repos WHERE id = ?1) AND r.parent_id = ?1 ORDER BY 1`, a.ID)
	if len(forks) > 0 {
		return fmt.Errorf("%w: %s has forks (%s); deleting a repository with forks is not modelled", eventlog.ErrInvalid, a.FullName, strings.Join(forks, ", "))
	}
	return nil
}

// collaborator is a user whom a write gives a role on a repository, now or by an invitation.
type collaborator struct {
	RepoAccess
	Standing

	user  int64
	login string
	role  orgdomain.Permission
}

// checkCollaboration is the shared rule for granting, inviting or changing either: who, whom and
// at what.
func checkCollaboration(db projection.DB, ev eventlog.Event, repo, login string, role orgdomain.Permission) (collaborator, error) {
	c := collaborator{login: login, role: role}
	var err error
	if c.RepoAccess, err = adminOf(db, ev, repo); err != nil {
		return c, err
	}
	if c.user, _, err = userNamed(db, login); err != nil {
		return c, err
	}
	if err := role.ValidCollaborator(); err != nil {
		return c, err
	}
	switch {
	case !c.OwnerIsOrg && role != orgdomain.Write: // believed: see orgdomain.CollaboratorAdded
		return c, fmt.Errorf("%w: collaborators on a user's repository can only have write, not %q", eventlog.ErrNotAllowed, role)
	case c.user == c.OwnerID:
		return c, fmt.Errorf("%w: %q owns %s", eventlog.ErrInvalid, login, c.FullName)
	}
	c.Standing, err = standingOf(db.Context(), db, c.ID, c.user)
	return c, err
}

// checkUnblocked refuses a grant or an invitation to one with whom the owner or who does it has
// a block (believed, docs/domain.md Blocks).
func (c collaborator) checkUnblocked(db projection.DB) error {
	switch {
	case blocked(db, c.OwnerID, c.user):
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, orgdomain.ErrBlocked, c.Owner, c.login)
	case blocked(db, c.By.ID, c.user), blocked(db, c.user, c.By.ID):
		return fmt.Errorf("%w: %w: %q and %q have blocked one another", eventlog.ErrInvalid, orgdomain.ErrBlocked, c.By.Login, c.login)
	}
	return nil
}

// checkBase refuses an active member of the organisation a role below its base permission. An
// invitation is a non-member's, so it isn't asked.
func (c collaborator) checkBase() error {
	if !c.Member || !orgdomain.BelowBase(c.role, c.Base) {
		return nil
	}
	return fmt.Errorf("%w: %q is a member of %s, whose base permission %s is more than %s", eventlog.ErrInvalid, c.login, c.Owner, c.Base, c.role)
}

// checkNotBlocked refuses a star, a watch or a fork by one whom the repository's owner, an organisation
// or a user, has blocked (believed, from GitHub's docs on blocking: they can't "Fork, watch,
// pin, or star" the blocker's repositories). Taking a star back or removing a subscription
// stays allowed (the block took them anyway).
func (a RepoAccess) checkNotBlocked(db projection.DB) error {
	if blocked(db, a.OwnerID, a.By.ID) {
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, orgdomain.ErrBlocked, a.Owner, a.By.Login)
	}
	return nil
}

func blocked(db projection.DB, by, user int64) bool {
	return db.Has(`SELECT 1 FROM blocks WHERE blocker_id = ? AND user_id = ?`, by, user)
}

func checkCollaboratorAdded(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorAdded) error {
	c, err := checkCollaboration(db, ev, p.Repo, p.User, p.Permission)
	if err != nil {
		return err
	}
	if err := c.checkUnblocked(db); err != nil {
		return err
	}
	if err := c.checkBase(); err != nil {
		return err
	}
	switch {
	case c.Direct != orgdomain.None:
		return fmt.Errorf("%w: %q is already a collaborator on %s", eventlog.ErrExists, p.User, c.FullName)
	case c.Invitation != 0:
		// believed: a user is never both a collaborator and invited to the same
		// repository on GitHub, so a direct grant beside a pending invitation is
		// refused (accepting it later would grant twice); remove the invitation
		// first.
		return fmt.Errorf("%w: %q has a pending invitation to %s", eventlog.ErrExists, p.User, c.FullName)
	}
	return nil
}

func checkCollaboratorPermissionChanged(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorPermissionChanged) error {
	c, err := checkCollaboration(db, ev, p.Repo, p.User, p.Permission)
	if err != nil {
		return err
	}
	if c.Direct == orgdomain.None {
		return fmt.Errorf("%w: %q is not a collaborator on %s", eventlog.ErrReference, p.User, c.FullName)
	}
	return c.checkBase()
}

func checkCollaboratorRemoved(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorRemoved) error {
	a, err := InRepo(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if key(ev.Actor) != key(p.User) {
		if err := a.RequireAdmin(); err != nil {
			return err
		}
	}
	if !db.Has(`SELECT 1 FROM collaborations c JOIN actors u ON u.id = c.user_id WHERE c.repo_id = ? AND u.login_key = ?`, a.ID, key(p.User)) {
		return fmt.Errorf("%w: %q is not a collaborator on %s", eventlog.ErrReference, p.User, a.FullName)
	}
	return nil
}

func checkCollaboratorInvited(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorInvited) error {
	c, err := checkCollaboration(db, ev, p.Repo, p.User, p.Permission)
	if err != nil {
		return err
	}
	if err := c.checkUnblocked(db); err != nil {
		return err
	}
	switch {
	case c.Direct != orgdomain.None:
		return fmt.Errorf("%w: %q is already a collaborator on %s", eventlog.ErrExists, p.User, c.FullName)
	case c.Invitation != 0:
		return fmt.Errorf("%w: %q is already invited to %s", eventlog.ErrExists, p.User, c.FullName)
	case c.Member:
		return fmt.Errorf("%w: %q is a member of %s, so GitHub adds them directly: tell it as collaborator_added", eventlog.ErrInvalid, p.User, c.Owner)
	}
	return nil
}

// invitedTo is a write's actor at a repository to which a user has a pending invitation, sent
// at a time and maybe expired, or a refusal if there is none.
func invitedTo(db projection.DB, ev eventlog.Event, repo, login string) (a RepoAccess, sent time.Time, err error) {
	a, err = InRepo(db, ev, repo)
	if err == nil && !db.Get(`SELECT i.created_at FROM repo_invitations i JOIN actors u ON u.id = i.invitee_id WHERE i.repo_id = ? AND u.login_key = ?`,
		[]any{a.ID, key(login)}, projection.ScanTime(&sent)) {
		err = fmt.Errorf("%w: no invitation for %q to %s", eventlog.ErrReference, login, a.FullName)
	}
	return a, sent, err
}

func checkCollaboratorInvitationAccepted(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorInvitationAccepted) error {
	a, sent, err := invitedTo(db, ev, p.Repo, p.User)
	if err != nil {
		return err
	}
	if key(ev.Actor) != key(p.User) {
		return fmt.Errorf("%w: only %q can accept their invitation, not %q", eventlog.ErrNotAllowed, p.User, ev.Actor)
	}
	if !ev.At.Before(sent.Add(orgdomain.InvitationLifetime)) {
		return fmt.Errorf("%w: %q's invitation to %s has expired", eventlog.ErrNotAllowed, p.User, a.FullName)
	}
	return nil
}

func checkCollaboratorInvitationRemoved(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorInvitationRemoved) error {
	a, _, err := invitedTo(db, ev, p.Repo, p.User)
	if err == nil && !a.Role.AtLeast(orgdomain.Admin) {
		err = fmt.Errorf("%w: %q can't cancel %q's invitation to %s", eventlog.ErrNotAllowed, ev.Actor, p.User, a.FullName)
	}
	return err
}

func checkCollaboratorInvitationDeclined(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorInvitationDeclined) error {
	a, _, err := invitedTo(db, ev, p.Repo, p.User)
	if err == nil && key(ev.Actor) != key(p.User) {
		err = fmt.Errorf("%w: only %q can decline their invitation to %s, not %q", eventlog.ErrNotAllowed, p.User, a.FullName, ev.Actor)
	}
	return err
}

func checkCollaboratorInvitationChanged(db projection.DB, ev eventlog.Event, p orgdomain.CollaboratorInvitationChanged) error {
	if _, _, err := invitedTo(db, ev, p.Repo, p.User); err != nil {
		return err
	}
	_, err := checkCollaboration(db, ev, p.Repo, p.User, p.Permission)
	return err
}

func checkRepoStarred(db projection.DB, ev eventlog.Event, p orgdomain.RepoStarred) error {
	a, err := followable(db, ev, p.Repo)
	if err == nil && a.starred(db) {
		err = fmt.Errorf("%w: %q has already starred %s", eventlog.ErrExists, ev.Actor, a.FullName)
	}
	return err
}

func (a RepoAccess) starred(db projection.DB) bool {
	return db.Has(`SELECT 1 FROM stars WHERE repo_id = ? AND user_id = ?`, a.ID, a.By.ID)
}

func checkRepoUnstarred(db projection.DB, ev eventlog.Event, p orgdomain.RepoUnstarred) error {
	a, err := userAt(db, ev, p.Repo)
	if err == nil && !a.starred(db) {
		err = fmt.Errorf("%w: %q has not starred %s", eventlog.ErrReference, ev.Actor, a.FullName)
	}
	return err
}

func checkRepoSubscriptionSet(db projection.DB, ev eventlog.Event, p orgdomain.RepoSubscriptionSet) error {
	if err := p.Valid(); err != nil {
		return err
	}
	at := followable
	if p.State == orgdomain.Unsubscribed { // which needs no access: a user who lost it can still drop it
		at = userAt
	}
	a, err := at(db, ev, p.Repo)
	if err != nil {
		return err
	}
	now := orgdomain.Unsubscribed
	db.Get(`SELECT state FROM subscriptions WHERE repo_id = ? AND user_id = ?`, []any{a.ID, a.By.ID}, &now)
	if now == p.State {
		return fmt.Errorf("%w: %q's subscription to %s is already %s", eventlog.ErrInvalid, ev.Actor, a.FullName, p.State)
	}
	return nil
}

func checkRepoTopicsReplaced(db projection.DB, ev eventlog.Event, p orgdomain.RepoTopicsReplaced) error {
	a, err := InRepo(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if !a.Role.AtLeast(orgdomain.Maintain) {
		return fmt.Errorf("%w: %q can't manage %s's topics", eventlog.ErrNotAllowed, ev.Actor, a.FullName)
	}
	if err := a.RequireLive(); err != nil {
		return err
	}
	return p.Valid()
}
