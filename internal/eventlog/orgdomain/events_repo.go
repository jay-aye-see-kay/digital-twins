package orgdomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for repositories and their collaborators.
const (
	TypeRepoCreated                   eventlog.Type = "repo_created"
	TypeRepoSettingsChanged           eventlog.Type = "repo_settings_changed"
	TypeRepoVisibilityChanged         eventlog.Type = "repo_visibility_changed"
	TypeRepoArchived                  eventlog.Type = "repo_archived"
	TypeRepoUnarchived                eventlog.Type = "repo_unarchived"
	TypeRepoForked                    eventlog.Type = "repo_forked"
	TypeRepoDeleted                   eventlog.Type = "repo_deleted"
	TypeRepoGenerated                 eventlog.Type = "repo_generated"
	TypeCollaboratorAdded             eventlog.Type = "collaborator_added"
	TypeCollaboratorPermissionChanged eventlog.Type = "collaborator_permission_changed"
	TypeCollaboratorRemoved           eventlog.Type = "collaborator_removed"
)

func repoPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		RepoCreated{}, RepoSettingsChanged{}, RepoVisibilityChanged{}, RepoArchived{}, RepoUnarchived{}, RepoForked{}, RepoDeleted{},
		RepoGenerated{}, CollaboratorAdded{}, CollaboratorPermissionChanged{}, CollaboratorRemoved{},
	}
}

// RepoCreated is a user creating a repository, in their own account or an
// organisation's. In an organisation the actor must be an owner, or a member
// if the organisation lets members create repositories. Commits pushed are a
// separate cause, so a repository starts empty unless AutoInit asks for the
// initial commit. GitHub finishes creating it SetupTime later (or as
// SetSetupDelay says): that is its updated_at and pushed_at, and the initial
// commit's date.
//
// A member who isn't an owner becomes the new repository's admin through a
// direct grant, whatever the base permission: the consequence of who created
// it, applied by the domain and the projection alike (CreatorGrant), never a
// field of the event (believed: GitHub lists the creator as a direct admin
// collaborator; captured for an owner, who gets no grant: org-reads 016).
type RepoCreated struct {
	Owner      string     `json:"owner"`
	Name       string     `json:"name"`
	Visibility Visibility `json:"visibility"`
	AutoInit   bool       `json:"auto_init,omitempty"`
	// DefaultBranch is the default branch's name; empty means the
	// organisation's default_repository_branch, or DefaultBranchName in a
	// user's account (Domain.NewRepoBranch).
	DefaultBranch string `json:"default_branch,omitempty"`
	Description   string `json:"description,omitempty"`

	// What the creator asked for besides (REST's create body, GraphQL's
	// CreateRepositoryInput, card 072): unset is GitHub's default (issues,
	// projects and the wiki on, discussions off, not a template). They are
	// the request, not the outcome: a private repository on GitHub Free
	// shows no wiki whatever was asked (orgproj's wikiShown, derived at
	// read time).
	Homepage       string `json:"homepage,omitempty"`
	HasIssues      *bool  `json:"has_issues,omitempty"`
	HasProjects    *bool  `json:"has_projects,omitempty"`
	HasWiki        *bool  `json:"has_wiki,omitempty"`
	HasDiscussions *bool  `json:"has_discussions,omitempty"`
	IsTemplate     bool   `json:"is_template,omitempty"`

	// NoWorkflowRuns is the harness's word, and no API's: the twin starts no workflow runs in
	// the repository, as if a WorkflowRunsSet said so right after. A log saved before the twin
	// started any is repaired by it, as it moves no other event's ID.
	NoWorkflowRuns bool `json:"no_workflow_runs,omitempty"`

	// The settings asked for at creation (REST's create body, card 073),
	// on top of DefaultRepoSettings: unset is GitHub's default.
	RepoSettingsChange
}

// CreatorGrant is the direct permission a member who isn't an owner gets
// on an organisation's repository they create (RepoCreated).
const CreatorGrant = Admin

// EventType implements eventlog.Payload.
func (RepoCreated) EventType() eventlog.Type { return TypeRepoCreated }

// NewRepoBranch is the default branch a repository the event creates starts
// with: the one it names, else its organisation's default_repository_branch
// (believed: GitHub's organisation setting, "main" by default), else
// DefaultBranchName. The projection applies the same rule in SQL
// (orgproj's applyRepoCreated); prproj reads the result.
func (d *Domain) NewRepoBranch(p RepoCreated) string {
	if p.DefaultBranch != "" {
		return p.DefaultBranch
	}
	if o := d.orgs[fold(p.Owner)]; o != nil {
		return o.DefaultRepositoryBranch
	}
	return DefaultBranchName
}

func (p RepoCreated) check(d *Domain, ev eventlog.Event) error {
	if err := validRepoName(p.Name); err != nil {
		return err
	}
	if !p.Visibility.valid() {
		return fmt.Errorf("%w: visibility %q (want public or private)", eventlog.ErrInvalid, p.Visibility)
	}
	s := DefaultRepoSettings()
	p.Change(&s)
	if err := s.valid(); err != nil {
		return err
	}
	return d.checkCanCreateIn(p.Owner, p.Name, p.Visibility, ev)
}

func (p RepoCreated) apply(d *Domain, ev eventlog.Event) {
	branch := d.NewRepoBranch(p)
	r := d.addRepo(p.Owner, p.Name, p.Visibility, ev.Seq)
	r.defaultBranch = branch
	p.Change(&r.settings)
	r.isTemplate = p.IsTemplate
	r.setUpAt = ev.At.Add(d.setupDelay)
	r.runsUnless(p.NoWorkflowRuns)
	if r.ownerIsOrg && !d.orgs[fold(p.Owner)].isOwner(ev.Actor) {
		r.collaborators[fold(ev.Actor)] = CreatorGrant
	}
	if p.AutoInit {
		r.origin = &Origin{Name: p.Name, Description: p.Description, Creator: ev.Actor, CommittedAt: r.setUpAt, Branch: branch}
	}
}

// checkCanCreateIn checks that ev's actor may create a repository called name
// with the visibility in an account, and that the name is free. In an
// organisation a member needs the members_can_create_* flag for the
// visibility.
func (d *Domain) checkCanCreateIn(ownerLogin, name string, vis Visibility, ev eventlog.Event) error {
	if err := d.requireUserActor(ev); err != nil {
		return err
	}
	if u := d.users[fold(ownerLogin)]; u != nil {
		if fold(ev.Actor) != fold(ownerLogin) {
			return fmt.Errorf("%w: %q can't create a repository in %q's account", eventlog.ErrNotAllowed, ev.Actor, ownerLogin)
		}
	} else {
		o, err := d.org(ownerLogin)
		if err != nil {
			return fmt.Errorf("owner of the repository: %w", err)
		}
		if !o.mayCreateRepos(ev.Actor, vis) {
			return fmt.Errorf("%w: %q can't create %s repositories in %s", eventlog.ErrNotAllowed, ev.Actor, vis, o.login)
		}
	}
	if d.RepoExists(ownerLogin + "/" + name) {
		return fmt.Errorf("%w: repository %s/%s", eventlog.ErrExists, ownerLogin, name)
	}
	return nil
}

func (d *Domain) addRepo(ownerLogin, name string, vis Visibility, id int64) *repo {
	owner, isOrg := ownerLogin, false
	if o := d.orgs[fold(ownerLogin)]; o != nil {
		owner, isOrg = o.login, true
	} else if u := d.users[fold(ownerLogin)]; u != nil {
		owner = u.login
	}
	r := &repo{id: id, owner: owner, ownerIsOrg: isOrg, name: name, visibility: vis, collaborators: map[string]Permission{}, settings: DefaultRepoSettings()}
	d.repos[fold(r.fullName())] = r
	return r
}

// RepoSettingsChanged is a repository admin changing settings. Only set
// fields change. An archived repository is read-only.
type RepoSettingsChanged struct {
	Repo            string  `json:"repo"`
	Description     *string `json:"description,omitempty"`
	Homepage        *string `json:"homepage,omitempty"`
	DefaultBranch   *string `json:"default_branch,omitempty"`
	HasIssues       *bool   `json:"has_issues,omitempty"`
	HasWiki         *bool   `json:"has_wiki,omitempty"`
	HasProjects     *bool   `json:"has_projects,omitempty"`
	HasDiscussions  *bool   `json:"has_discussions,omitempty"`
	HasPullRequests *bool   `json:"has_pull_requests,omitempty"`
	IsTemplate      *bool   `json:"is_template,omitempty"`

	// The settings in RepoSettings (RepoSettingsChange.Change applies them).
	RepoSettingsChange
}

// EventType implements eventlog.Payload.
func (RepoSettingsChanged) EventType() eventlog.Type { return TypeRepoSettingsChanged }

func (p RepoSettingsChanged) check(d *Domain, ev eventlog.Event) error {
	r, err := d.requireRepoAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	if r.archived {
		return fmt.Errorf("%w: %s is archived", eventlog.ErrNotAllowed, r.fullName())
	}
	if !anySet(p) {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.DefaultBranch != nil && *p.DefaultBranch == "" {
		return fmt.Errorf("%w: empty default branch", eventlog.ErrInvalid)
	}
	if b := p.DefaultBranch; b != nil && d.hasBranch != nil && !d.hasBranch(r.fullName(), *b) {
		return fmt.Errorf("%w: %s has no branch %q", eventlog.ErrReference, r.fullName(), *b)
	}
	if b := p.DefaultBranch; b != nil && *b != r.defaultBranch && d.queueWaiting != nil && d.queueWaiting(r.fullName(), *b) {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrQueueStranded, r.fullName())
	}
	s := r.settings
	p.Change(&s)
	if err := s.valid(); err != nil {
		return err
	}
	return d.checkMethodsKeepRules(r, s)
}

func (p RepoSettingsChanged) apply(d *Domain, _ eventlog.Event) {
	r := d.repos[fold(p.Repo)]
	if p.DefaultBranch != nil {
		r.defaultBranch = *p.DefaultBranch
	}
	if p.IsTemplate != nil {
		r.isTemplate = *p.IsTemplate
	}
	p.Change(&r.settings)
}

// RepoVisibilityChanged is the repository going public or private. The actor
// is the organisation's owner, or a repository admin if the organisation
// allows members to change visibility (believed: the org setting
// MembersCanChangeRepoVisibility, domain.md "Visibility changed"), or the
// owner of a user's repository.
type RepoVisibilityChanged struct {
	Repo       string     `json:"repo"`
	Visibility Visibility `json:"visibility"`
}

// EventType implements eventlog.Payload.
func (RepoVisibilityChanged) EventType() eventlog.Type { return TypeRepoVisibilityChanged }

func (p RepoVisibilityChanged) check(d *Domain, ev eventlog.Event) error {
	r, err := d.requireRepoAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	if !p.Visibility.valid() {
		return fmt.Errorf("%w: visibility %q (want public or private)", eventlog.ErrInvalid, p.Visibility)
	}
	if r.archived {
		return fmt.Errorf("%w: %s is archived", eventlog.ErrNotAllowed, r.fullName())
	}
	if p.Visibility == r.visibility {
		return fmt.Errorf("%w: %s is already %s", eventlog.ErrInvalid, r.fullName(), r.visibility)
	}
	if r.ownerIsOrg {
		o := d.orgs[fold(r.owner)]
		if !o.isOwner(ev.Actor) && !o.MembersCanChangeRepoVisibility {
			return fmt.Errorf("%w: %s doesn't let repository admins change visibility", eventlog.ErrNotAllowed, o.login)
		}
	}
	return d.checkVisibilityKeepsRules(r, p.Visibility)
}

func (p RepoVisibilityChanged) apply(d *Domain, _ eventlog.Event) {
	r := d.repos[fold(p.Repo)]
	r.visibility = p.Visibility
	if p.Visibility == Private {
		d.eraseStars(r)
	}
}

// RepoArchived is a repository admin archiving a repository.
type RepoArchived struct {
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (RepoArchived) EventType() eventlog.Type { return TypeRepoArchived }

func (p RepoArchived) check(d *Domain, ev eventlog.Event) error {
	r, err := d.requireRepoAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	if r.archived {
		return fmt.Errorf("%w: %s is already archived", eventlog.ErrInvalid, r.fullName())
	}
	return nil
}

func (p RepoArchived) apply(d *Domain, _ eventlog.Event) { d.repos[fold(p.Repo)].archived = true }

// RepoUnarchived is a repository admin unarchiving a repository.
type RepoUnarchived struct {
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (RepoUnarchived) EventType() eventlog.Type { return TypeRepoUnarchived }

func (p RepoUnarchived) check(d *Domain, ev eventlog.Event) error {
	r, err := d.requireRepoAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	if !r.archived {
		return fmt.Errorf("%w: %s is not archived", eventlog.ErrInvalid, r.fullName())
	}
	return nil
}

func (p RepoUnarchived) apply(d *Domain, _ eventlog.Event) { d.repos[fold(p.Repo)].archived = false }

// RepoForked is a user forking a repository they can read into an account
// they can create repositories in, other than the source's own owner. One whom
// that owner has blocked is refused (blockedFromRepoOf). The
// fork has the source's visibility at that moment (believed: GitHub forks of
// private repositories are private, and public ones public) and records its
// parent. The projection sets `fork` and `parent`.
//
// The fork starts with the source's branches and their history as they are
// now, or only its default branch with DefaultBranchOnly (REST's
// default_branch_only; captured 2026-12-02, forks: the fork's main was the
// source's tip). The pull request domain copies them (OnForked).
type RepoForked struct {
	Source            string `json:"source"`
	Owner             string `json:"owner"`
	Name              string `json:"name"`
	DefaultBranchOnly bool   `json:"default_branch_only,omitempty"`
}

// EventType implements eventlog.Payload.
func (RepoForked) EventType() eventlog.Type { return TypeRepoForked }

func (p RepoForked) check(d *Domain, ev eventlog.Event) error {
	if err := validRepoName(p.Name); err != nil {
		return err
	}
	if err := d.requireUserActor(ev); err != nil {
		return err
	}
	if _, err := d.repo(p.Source); err != nil {
		return err
	}
	if !d.CanReadOf(ev, p.Source) {
		// Indistinguishable from a repository that doesn't exist.
		return fmt.Errorf("%w: repository %q", eventlog.ErrReference, p.Source)
	}
	if err := d.blockedFromRepoOf(d.repos[fold(p.Source)], ev.Actor); err != nil {
		return err
	}
	if err := d.checkCanCreateIn(p.Owner, p.Name, d.repos[fold(p.Source)].visibility, ev); err != nil {
		return err
	}
	if sourceOwner, _, _ := strings.Cut(p.Source, "/"); fold(sourceOwner) == fold(p.Owner) {
		return fmt.Errorf("%w: can't fork %s into its own owner", eventlog.ErrInvalid, p.Source)
	}
	return nil
}

func (p RepoForked) apply(d *Domain, ev eventlog.Event) {
	src := d.repos[fold(p.Source)]
	r := d.addRepo(p.Owner, p.Name, src.visibility, ev.Seq)
	r.parent = src.fullName()
	r.defaultBranch = src.defaultBranch
	r.origin = src.origin // a fork has its source's initial commit
	for _, f := range d.forked {
		f(p)
	}
}

// KnowBranches registers has, which says whether a repository has a branch,
// so a settings change can refuse a default branch that doesn't exist
// (believed: GitHub's 422 on PATCH /repos/{owner}/{repo}). Branches are the
// pull request domain's (prdomain.New registers it); without it any name is
// taken.
func (d *Domain) KnowBranches(has func(repo, branch string) bool) { d.hasBranch = has }

// BranchRenamed tells the organisation domain that a branch of a repository
// was renamed (the pull request domain's branch_renamed, card 135): its
// default branch follows the rename, as GitHub's docs say ("Renaming a
// branch"). It is a rule the cause applies, not a cause of its own, so a
// seed never states it; it is for domains built on this one, which call it
// from their apply.
func (d *Domain) BranchRenamed(repo, from, to string) {
	if r := d.repos[fold(repo)]; r != nil && r.defaultBranch == from {
		r.defaultBranch = to
	}
}

// OnForked registers f to run when a fork is applied, after the fork exists:
// how the pull request domain copies the source's branches at that moment,
// which its own events can't tell it later. It is for domains built on this
// one (prdomain.New), not for observers of the log.
func (d *Domain) OnForked(f func(RepoForked)) { d.forked = append(d.forked, f) }

// RepoDeleted is a repository admin deleting a repository: it is gone, with
// everything in it (its collaborators, pull requests, labels and commits),
// and its name is free again. believed: GitHub lets repository admins delete
// unless the organisation turns that off (its "members can delete
// repositories" setting, Settings.MembersCanDeleteRepos, on by default), when
// only an owner may. GitHub keeps a deleted
// repository restorable for 90 days, which the twin doesn't model.
//
// A repository with forks can't be deleted yet: what becomes of the forks
// (GitHub deletes a private repository's and keeps a public one's, one of
// them becoming the new parent) is not modelled, so it is refused rather than
// guessed. Deleting a fork is fine.
type RepoDeleted struct {
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (RepoDeleted) EventType() eventlog.Type { return TypeRepoDeleted }

func (p RepoDeleted) check(d *Domain, ev eventlog.Event) error {
	r, err := d.requireRepoAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	if o := d.orgs[fold(r.owner)]; r.ownerIsOrg && !o.MembersCanDeleteRepos && !o.isOwner(ev.Actor) {
		return fmt.Errorf("%w: only an owner of %s can delete its repositories", eventlog.ErrNotAllowed, o.login)
	}
	var forks []string
	for _, other := range d.repos {
		if fold(other.parent) == fold(r.fullName()) {
			forks = append(forks, other.fullName())
		}
	}
	if len(forks) > 0 {
		slices.Sort(forks) // not map order: the error is the same on every run
		return fmt.Errorf("%w: %s has forks (%s); deleting a repository with forks is not modelled", eventlog.ErrInvalid, r.fullName(), strings.Join(forks, ", "))
	}
	return nil
}

func (p RepoDeleted) apply(d *Domain, _ eventlog.Event) {
	for _, f := range d.deleted {
		f(p.Repo)
	}
	r := d.repos[fold(p.Repo)]
	delete(d.repos, fold(p.Repo))
	d.forgetSelected(r)
	if r.ownerIsOrg {
		for k, inst := range d.installations {
			if strings.HasPrefix(k, fold(r.owner)+"/") {
				delete(inst.repos, r.id)
			}
		}
	}
}

// OnRepoDeleted registers f to run as a repository is deleted, while it is still there: a later
// domain forgets what it told others of it.
func (d *Domain) OnRepoDeleted(f func(repo string)) { d.deleted = append(d.deleted, f) }

// CollaboratorAdded is a repository admin granting a user a direct
// permission. For a user who isn't a member of the organisation this makes
// them an outside collaborator. The twin seeds the grant directly, without a
// pending invitation. believed: a user's own repository only has write
// collaborators (GitHub's docs on permission levels for a personal account).
type CollaboratorAdded struct {
	Repo       string     `json:"repo"`
	User       string     `json:"user"`
	Permission Permission `json:"permission"`
}

// EventType implements eventlog.Payload.
func (CollaboratorAdded) EventType() eventlog.Type { return TypeCollaboratorAdded }

func (p CollaboratorAdded) check(d *Domain, ev eventlog.Event) error {
	r, err := d.checkCollaboration(p.Repo, p.User, p.Permission, ev)
	if err != nil {
		return err
	}
	if err := d.blockedFromRepo(r, p.User, ev.Actor); err != nil { // card 078
		return err
	}
	if err := d.checkBase(r, p.User, p.Permission); err != nil {
		return err
	}
	if _, ok := r.collaborators[fold(p.User)]; ok {
		return fmt.Errorf("%w: %q is already a collaborator on %s", eventlog.ErrExists, p.User, r.fullName())
	}
	// believed: a user is never both a collaborator and invited to the same
	// repository on GitHub, so a direct grant beside a pending invitation is
	// refused (accepting it later would grant twice); remove the invitation
	// first.
	if _, ok := r.invitations[fold(p.User)]; ok {
		return fmt.Errorf("%w: %q has a pending invitation to %s", eventlog.ErrExists, p.User, r.fullName())
	}
	return nil
}

func (p CollaboratorAdded) apply(d *Domain, _ eventlog.Event) {
	d.repos[fold(p.Repo)].collaborators[fold(p.User)] = p.Permission
}

// CollaboratorPermissionChanged is a repository admin changing a
// collaborator's level.
type CollaboratorPermissionChanged struct {
	Repo       string     `json:"repo"`
	User       string     `json:"user"`
	Permission Permission `json:"permission"`
}

// EventType implements eventlog.Payload.
func (CollaboratorPermissionChanged) EventType() eventlog.Type {
	return TypeCollaboratorPermissionChanged
}

func (p CollaboratorPermissionChanged) check(d *Domain, ev eventlog.Event) error {
	r, err := d.checkCollaboration(p.Repo, p.User, p.Permission, ev)
	if err != nil {
		return err
	}
	if _, ok := r.collaborators[fold(p.User)]; !ok {
		return fmt.Errorf("%w: %q is not a collaborator on %s", eventlog.ErrReference, p.User, r.fullName())
	}
	return d.checkBase(r, p.User, p.Permission)
}

func (p CollaboratorPermissionChanged) apply(d *Domain, _ eventlog.Event) {
	d.repos[fold(p.Repo)].collaborators[fold(p.User)] = p.Permission
}

// CollaboratorRemoved is a repository admin removing a direct grant, or the
// collaborator removing themselves (GitHub's description of DELETE
// /repos/{o}/{r}/collaborators/{u}: "an administrator of the repository or
// target themselves"). It also cancels the pending invitations to the
// repository that the collaborator sent, takes back their star on it and
// takes them off the assignees of its issues, which the pull request domain
// does (OnUnassigned; the same description: "Unstars the
// repository", "Unassigns the user from any issues"; all believed, not
// captured). Their subscription stays (the description doesn't say). What
// else it lists (forks, packages) the twin doesn't model.
type CollaboratorRemoved struct {
	Repo string `json:"repo"`
	User string `json:"user"`
}

// EventType implements eventlog.Payload.
func (CollaboratorRemoved) EventType() eventlog.Type { return TypeCollaboratorRemoved }

func (p CollaboratorRemoved) check(d *Domain, ev eventlog.Event) error {
	if err := d.requireActor(ev); err != nil {
		return err
	}
	r, err := d.repo(p.Repo)
	if err != nil {
		return err
	}
	if fold(ev.Actor) != fold(p.User) && !d.acting(ev, r).AtLeast(Admin) {
		return fmt.Errorf("%w: %q is not an admin of %s/%s", eventlog.ErrNotAllowed, ev.Actor, r.owner, r.name)
	}
	if _, ok := r.collaborators[fold(p.User)]; !ok {
		return fmt.Errorf("%w: %q is not a collaborator on %s", eventlog.ErrReference, p.User, r.fullName())
	}
	return nil
}

func (p CollaboratorRemoved) apply(d *Domain, _ eventlog.Event) {
	r := d.repos[fold(p.Repo)]
	delete(r.collaborators, fold(p.User))
	for invitee, in := range r.invitations {
		if in.inviter == fold(p.User) {
			delete(r.invitations, invitee)
		}
	}
	delete(d.stars, starKey{r.id, fold(p.User)})
	d.unassigned(p.Repo, p.User)
}

// OnUnassigned registers f to run when a user is no longer to be assigned to
// anything in a repository, as a removed collaborator or because its owner
// blocked them (UserBlocked): how the pull request domain unassigns them. It is
// for domains built on this one (prdomain.New), not for observers of the log.
func (d *Domain) OnUnassigned(f func(repo, user string)) { d.unassign = append(d.unassign, f) }

func (d *Domain) unassigned(repo, user string) {
	for _, f := range d.unassign {
		f(repo, user)
	}
}

// BelowBase reports whether a permission is less than an organisation's base
// one, which its members can't be given: "the role being given must be equal
// to or higher than the org base permission" (add-collaborator's
// description, card 272).
func BelowBase(p, base Permission) bool { return p.Rank() < base.Rank() }

// checkBase refuses an active member a permission BelowBase. An invitation is
// a non-member's, so it isn't asked.
func (d *Domain) checkBase(r *repo, login string, perm Permission) error {
	if !r.ownerIsOrg {
		return nil
	}
	o := d.orgs[fold(r.owner)]
	if m := o.members[fold(login)]; m == nil || m.pending || !BelowBase(perm, o.BasePermission) {
		return nil
	}
	return fmt.Errorf("%w: %q is a member of %s, whose base permission %s is more than %s", eventlog.ErrInvalid, login, r.owner, o.BasePermission, perm)
}

// checkCollaboration is the shared rule for granting or changing a grant.
func (d *Domain) checkCollaboration(repoName, login string, perm Permission, ev eventlog.Event) (*repo, error) {
	r, err := d.requireRepoAdmin(repoName, ev)
	if err != nil {
		return nil, err
	}
	if _, err := d.user(login); err != nil {
		return nil, err
	}
	if !perm.validCollaborator() {
		return nil, fmt.Errorf("%w: permission %q (want read, triage, write, maintain or admin)", eventlog.ErrInvalid, perm)
	}
	if !r.ownerIsOrg && perm != Write { // believed: see CollaboratorAdded
		return nil, fmt.Errorf("%w: collaborators on a user's repository can only have write, not %q", eventlog.ErrNotAllowed, perm)
	}
	if !r.ownerIsOrg && fold(login) == fold(r.owner) {
		return nil, fmt.Errorf("%w: %q owns %s", eventlog.ErrInvalid, login, r.fullName())
	}
	return r, nil
}
