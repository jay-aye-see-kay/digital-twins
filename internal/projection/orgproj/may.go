package orgproj

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Who may do what, as every check asks it (docs/projection.md#who-may-do-what). A write is by a
// person, by an App's bot, by a bot through one of its installations (Event.Installation), or by
// a job of a workflow run with its token (Event.Job). InRepo and InOrg find what the write is on
// and what its actor may do there, whichever they are, and the Require… refuse.
//
// A repository's roles are repo_permissions', which the permissions system keeps; what
// GitHub calls an App's permission ("checks: write") is a Grant.

// Writer is who does a write.
type Writer struct {
	// ID is 0 for the harness, which is no account.
	ID    int64
	Login string // as the write spells it
	// Bot says it is an App's.
	Bot bool

	installation, job int64
}

// CheckActing refuses a write that can't be made as it says: through an installation that isn't
// the bot's, or is suspended, or with the token of a job that has none now. A module asks it of
// every write, before the write's own check.
func CheckActing(db projection.DB, ev eventlog.Event) error {
	if ev.Job != 0 {
		return checkJob(db, ev)
	}
	if ev.Installation == 0 {
		return nil
	}
	var slug string
	var suspended bool
	if !db.Get(`SELECT a.slug, i.suspended_at IS NOT NULL FROM installations i JOIN apps a ON a.id = i.app_id WHERE i.id = ?`, []any{ev.Installation}, &slug, &suspended) {
		return fmt.Errorf("%w: installation %d", eventlog.ErrReference, ev.Installation)
	}
	if key(slug+orgdomain.BotSuffix) != key(ev.Actor) {
		return fmt.Errorf("%w: %q can't act through installation %d, which is %s's", eventlog.ErrInvalid, ev.Actor, ev.Installation, slug)
	}
	if suspended {
		return fmt.Errorf("%w: %q can't act through installation %d, which is suspended", eventlog.ErrNotAllowed, ev.Actor, ev.Installation)
	}
	return nil
}

func checkJob(db projection.DB, ev eventlog.Event) error {
	if !orgdomain.IsActions(ev.Actor) || ev.Installation != 0 {
		return fmt.Errorf("%w: only %s, and through no installation, acts with the token of job %d", eventlog.ErrInvalid, orgdomain.ActionsBot, ev.Job)
	}
	var expires time.Time
	if !db.Get(`SELECT expires_at FROM installation_tokens WHERE job_id = ? AND NOT ended`, []any{ev.Job}, projection.ScanTime(&expires)) || !ev.At.Before(expires) {
		return fmt.Errorf("%w: job %d", orgdomain.ErrJobTokenOver, ev.Job)
	}
	return nil
}

// WriterOf is who does a write, or a refusal if there is no such account.
func WriterOf(db projection.DB, ev eventlog.Event) (Writer, error) {
	a := Writer{Login: ev.Actor, installation: ev.Installation, job: ev.Job}
	if ev.Actor == orgdomain.HarnessActor || db.Get(`SELECT id, kind = 'Bot' FROM actors WHERE login_key = ? AND kind <> 'Organization'`, []any{key(ev.Actor)}, &a.ID, &a.Bot) {
		return a, nil
	}
	return a, fmt.Errorf("%w: actor %q", eventlog.ErrReference, ev.Actor)
}

// UserOf is WriterOf for what only a person does: not an App's bot, nor the harness.
func UserOf(db projection.DB, ev eventlog.Event) (Writer, error) {
	a, err := WriterOf(db, ev)
	if err != nil || a.Bot || a.ID == 0 {
		return a, fmt.Errorf("%w: user actor %q", eventlog.ErrReference, ev.Actor)
	}
	return a, nil
}

// userNamed is the user that a write names, or a refusal if there is none.
func userNamed(db projection.DB, name string) (id int64, login string, err error) {
	if !db.Get(`SELECT id, login FROM actors WHERE login_key = ? AND kind = 'User'`, []any{key(name)}, &id, &login) {
		return 0, "", fmt.Errorf("%w: user %q", eventlog.ErrReference, name)
	}
	return id, login, nil
}

// RepoAccess is somebody at a repository.
type RepoAccess struct {
	orgdomain.RepoInfo // but for its Origin

	Owner   string
	OwnerID int64
	By      Writer
	// Role is what the writer has there by everything that gives it: a person's own, an App's by
	// what its installation or its job's token may do (orgdomain.BotLevel). It is None for one
	// who can't see it.
	Role orgdomain.Permission

	named string // as the write spells it
}

// InRepo is a write's actor at the repository "owner/name", or a refusal if there is no such
// account or repository. Require says more: one that the actor can't see is here.
func InRepo(db projection.DB, ev eventlog.Event, fullName string) (RepoAccess, error) {
	by, err := WriterOf(db, ev)
	if err != nil {
		return RepoAccess{}, err
	}
	// Whose rows of repo_permissions theirs are.
	holder := by.ID
	if by.job != 0 {
		db.Get(`SELECT -id FROM installation_tokens WHERE job_id = ?`, []any{by.job}, &holder)
	}
	a, ok := repoWhere(db, `r.full_name_key = ?3`, holder, by.installation, key(fullName))
	if a.By, a.named = by, fullName; !ok {
		return a, fmt.Errorf("%w: repository %q", eventlog.ErrReference, fullName)
	}
	return a, nil
}

// RepoAt is a repository by its ID, to nobody in particular. ok is false for one that is gone.
func RepoAt(db projection.DB, id int64) (a RepoAccess, ok bool) {
	a, ok = repoWhere(db, `r.id = ?3`, 0, 0, id)
	a.named = a.FullName
	return a, ok
}

func repoWhere(db projection.DB, where string, holder, installation int64, is any) (a RepoAccess, ok bool) {
	var name string
	// A bot has a row for every organisation that its App is in, and through an installation
	// it reaches that one's alone. Not a LEFT JOIN, which SQLite plans again for every
	// other actor.
	ok = db.Get(`SELECT r.id, o.login, r.name, r.owner_id, o.kind = 'Organization', r.visibility = 'private', COALESCE(g.plan_name, ''), r.fork, r.default_branch, r.archived, COALESCE(r.set_up_at, r.created_at), r.settings,
			COALESCE((SELECT p.permission FROM repo_permissions p WHERE p.repo_id = r.id AND p.actor_id = ?1 AND (?2 = 0 OR r.owner_id = (SELECT org_id FROM installations WHERE id = ?2))),
				IIF(r.visibility = 'public', 'read', 'none'))
		FROM repos r JOIN actors o ON o.id = r.owner_id LEFT JOIN orgs g ON g.actor_id = r.owner_id
		WHERE `+where, []any{holder, installation, is},
		&a.ID, &a.Owner, &name, &a.OwnerID, &a.OwnerIsOrg, &a.Private, &a.Plan, &a.Fork, &a.DefaultBranch, &a.Archived, projection.ScanTime(&a.SetUpAt), projection.ScanJSON(&a.Settings), &a.Role)
	a.FullName = a.Owner + "/" + name
	return a, ok
}

// Require refuses an actor who has less than a role there, and anybody where the repository is
// archived. One who can't see it is told that there is none, as GitHub does.
func (a RepoAccess) Require(need orgdomain.Permission) error {
	if err := a.requireSeen(); err != nil {
		return err
	}
	if !a.Role.AtLeast(need) {
		return fmt.Errorf("%w: %q has %s on %s, which is less than the %s this needs", eventlog.ErrNotAllowed, a.By.Login, a.Role, a.named, need)
	}
	return a.RequireLive()
}

func (a RepoAccess) requireSeen() error {
	if !a.Role.AtLeast(orgdomain.Read) {
		return fmt.Errorf("%w: repository %q", eventlog.ErrReference, a.named)
	}
	return nil
}

// RequireLive refuses a write to an archived repository, which is read-only.
func (a RepoAccess) RequireLive() error {
	if a.Archived {
		return fmt.Errorf("%w: %s is archived", eventlog.ErrNotAllowed, a.named)
	}
	return nil
}

// RequireAdmin refuses an actor who doesn't administer the repository, for a write about its
// settings, which an archived one takes some of.
func (a RepoAccess) RequireAdmin() error {
	if !a.Role.AtLeast(orgdomain.Admin) {
		return fmt.Errorf("%w: %q is not an admin of %s", eventlog.ErrNotAllowed, a.By.Login, a.FullName)
	}
	return nil
}

// Grant is the level ("read", "write" or "admin") at which an App holds one of its permissions
// (such as "statuses") on the repository, through an installation or as a job's token has it: ""
// for none, and for a person. What a request's own token was narrowed to is the API's to ask.
func (a RepoAccess) Grant(db projection.DB, permission string) (level string) {
	switch {
	case a.By.job != 0:
		db.Get(`SELECT p.level FROM installation_tokens t JOIN installation_token_repos r ON r.token = t.token JOIN installation_token_permissions p ON p.token = t.token
			WHERE t.job_id = ? AND r.repo_id = ? AND p.name = ?`, []any{a.By.job, a.ID, permission}, &level)
	case a.By.Bot:
		db.Get(`SELECT p.level FROM installations i JOIN installation_permissions p ON p.installation_id = i.id
			WHERE i.app_id = ?1 AND i.org_id = ?2 AND (?3 = 0 OR i.id = ?3) AND p.name = ?4
				AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos r WHERE r.installation_id = i.id AND r.repo_id = ?5))`,
			[]any{a.By.ID, a.OwnerID, a.By.installation, permission, a.ID}, &level)
	}
	return level
}

// RequireGrant refuses an App that holds none of these permissions at write. A person passes, as
// their role says it all, and so does GitHub Actions' bot with no job to say whose token it was.
func (a RepoAccess) RequireGrant(db projection.DB, anyOf ...string) error {
	if !a.By.Bot || orgdomain.IsActions(a.By.Login) && a.By.job == 0 {
		return nil
	}
	for _, permission := range anyOf {
		if orgdomain.LevelRank(a.Grant(db, permission)) >= orgdomain.LevelRank("write") {
			return nil
		}
	}
	return fmt.Errorf("%w: %q needs write on %v on %s", orgdomain.ErrAppPermission, a.By.Login, anyOf, a.named)
}

// holds refuses an App that doesn't hold the permission of a setting at write: RequireGrant is
// for what lies in the repository.
func (a RepoAccess) holds(db projection.DB, permission string) error {
	return atWrite(a.By, a.Grant(db, permission), permission, a.FullName)
}

func atWrite(by Writer, level, permission, on string) error {
	if orgdomain.LevelRank(level) < orgdomain.LevelRank("write") {
		return fmt.Errorf("%w: %q has no %s: write on %s", eventlog.ErrNotAllowed, by.Login, permission, on)
	}
	return nil
}

// OrgAccess is somebody at an organisation.
type OrgAccess struct {
	ID          int64
	Login, Plan string
	Settings    orgdomain.Settings
	By          Writer
	// Role is a person's there, "" for who is no active member.
	Role orgdomain.Role
}

// InOrg is a write's actor at an organisation, or a refusal if there is no such account or
// organisation.
func InOrg(db projection.DB, ev eventlog.Event, login string) (OrgAccess, error) {
	by, err := WriterOf(db, ev)
	if err != nil {
		return OrgAccess{}, err
	}
	a := OrgAccess{By: by}
	if !db.Get(`SELECT o.id, o.login, COALESCE(g.plan_name, ''), g.settings, COALESCE((SELECT m.role FROM memberships m WHERE m.org_id = o.id AND m.user_id = ? AND m.state = 'active'), '')
		FROM actors o JOIN orgs g ON g.actor_id = o.id WHERE o.login_key = ?`, []any{by.ID, key(login)}, &a.ID, &a.Login, &a.Plan, projection.ScanJSON(&a.Settings), &a.Role) {
		return a, fmt.Errorf("%w: organisation %q", eventlog.ErrReference, login)
	}
	return a, nil
}

// ownedOrg is InOrg for an owner.
func ownedOrg(db projection.DB, ev eventlog.Event, login string) (OrgAccess, error) {
	a, err := InOrg(db, ev, login)
	if err == nil {
		err = a.RequireOwner()
	}
	return a, err
}

// orgSetting is InOrg for a change to a setting of the organisation's: by an owner, or an App
// that holds the setting's permission there at write.
func orgSetting(db projection.DB, ev eventlog.Event, login, permission string) (OrgAccess, error) {
	a, err := InOrg(db, ev, login)
	if err != nil {
		return a, err
	}
	if a.By.Bot {
		return a, atWrite(a.By, a.Grant(db, permission), permission, a.Login)
	}
	return a, a.RequireOwner()
}

// RequireOwner refuses an actor who doesn't own the organisation.
func (a OrgAccess) RequireOwner() error {
	if a.Role != orgdomain.RoleAdmin {
		return fmt.Errorf("%w: %q is not an owner of %s", eventlog.ErrNotAllowed, a.By.Login, a.Login)
	}
	return nil
}

// Grant is RepoAccess.Grant for a permission of the organisation's, such as "members". No
// job's token has one.
func (a OrgAccess) Grant(db projection.DB, permission string) (level string) {
	if a.By.Bot && a.By.job == 0 {
		db.Get(`SELECT p.level FROM installations i JOIN installation_permissions p ON p.installation_id = i.id
			WHERE i.app_id = ?1 AND i.org_id = ?2 AND (?3 = 0 OR i.id = ?3) AND p.name = ?4`, []any{a.By.ID, a.ID, a.By.installation, permission}, &level)
	}
	return level
}

// OwnerOf is who speaks for an account where a write needs somebody and nobody is named: the
// user, or an organisation's first owner, or a refusal if there is nobody.
func OwnerOf(db projection.DB, login string) (owner string, err error) {
	if !db.Get(`SELECT u.login FROM actors a LEFT JOIN memberships m ON m.org_id = a.id AND m.role = 'admin' AND m.state = 'active'
			JOIN actors u ON u.id = IIF(a.kind = 'User', a.id, m.user_id)
		WHERE a.login_key = ? ORDER BY u.id LIMIT 1`, []any{key(login)}, &owner) {
		return "", fmt.Errorf("%w: no user %q, nor an organisation that somebody owns", eventlog.ErrReference, login)
	}
	return owner, nil
}

// IsOwner says whether somebody owns an organisation, both by their IDs.
func IsOwner(db projection.DB, org, user int64) bool {
	return db.Has(`SELECT 1 FROM memberships WHERE org_id = ? AND user_id = ? AND state = 'active' AND role = 'admin'`, org, user)
}
