package orgproj

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The configuration variables and the secrets of GitHub Actions (cards 379 and 381,
// docs/actions-config.md): one table for both, as they differ in what is shown of them and
// in nothing that is kept.

// ActionsKind is a variable or a secret.
type ActionsKind string

// The two kinds.
const (
	ActionsVariables ActionsKind = "variable"
	ActionsSecrets   ActionsKind = "secret"
)

func actionsValuesFeature() feature {
	return feature{
		Name: "actions variables and secrets",
		Tables: []string{
			// A repository's (repo_id) or an organisation's (org_id). name is as GitHub
			// keeps it, in upper case. sealed is of a secret that nobody can read.
			`CREATE TABLE actions_values (
			id INTEGER PRIMARY KEY,
			kind TEXT NOT NULL CHECK (kind IN ('variable', 'secret')),
			repo_id INTEGER REFERENCES repos (id) ON DELETE CASCADE,
			org_id INTEGER REFERENCES orgs (actor_id) ON DELETE NO ACTION,
			name TEXT NOT NULL,
			value TEXT NOT NULL,
			sealed INTEGER NOT NULL DEFAULT 0 CHECK (sealed IN (0, 1)),
			visibility TEXT CHECK (visibility IN ('all', 'private', 'selected')),
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			CHECK ((repo_id IS NULL) <> (org_id IS NULL)),
			CHECK ((org_id IS NULL) = (visibility IS NULL))
		) STRICT`,
			`CREATE UNIQUE INDEX actions_values_name ON actions_values (kind, COALESCE(repo_id, 0), COALESCE(org_id, 0), name)`,
			// The repositories selected for an organisation's.
			`CREATE TABLE actions_value_repos (
			value_id INTEGER NOT NULL REFERENCES actions_values (id) ON DELETE CASCADE,
			repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
			PRIMARY KEY (value_id, repo_id)
		) STRICT, WITHOUT ROWID`,
		},
		Writes: actionsValueWrites(),
		Bumps:  actionsValueBumps(),
	}
}

func actionsValueWrites() map[eventlog.Type]projection.Write {
	return map[eventlog.Type]projection.Write{
		orgdomain.TypeActionsVariableCreated: projection.Checked(checkActionsVariableCreated, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsVariableCreated) error {
			return insertActionsValue(ctx, tx, ev, ActionsVariables, actionsOf{p.Repo, p.Org}, p.Name, p.Value, false, p.Visibility, p.SelectedRepositories)
		}),
		orgdomain.TypeActionsVariableUpdated: projection.Checked(checkActionsVariableUpdated, applyActionsVariableUpdated),
		orgdomain.TypeActionsVariableDeleted: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsVariableDeleted) error {
			_, _, err := actionsValueAt(db, ev, ActionsVariables, actionsOf{p.Repo, p.Org}, p.Name)
			return err
		}, func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.ActionsVariableDeleted) error {
			return deleteActionsValue(ctx, tx, ActionsVariables, actionsOf{p.Repo, p.Org}, p.Name)
		}),
		orgdomain.TypeActionsVariableRepositoryAdded: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsVariableRepositoryAdded) error {
			return checkActionsSelect(db, ev, ActionsVariables, p.Org, p.Name, p.Repo, true)
		}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsVariableRepositoryAdded) error {
			return selectForActionsValue(ctx, tx, ev, ActionsVariables, p.Org, p.Name, p.Repo, true)
		}),
		orgdomain.TypeActionsVariableRepositoryRemoved: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsVariableRepositoryRemoved) error {
			return checkActionsSelect(db, ev, ActionsVariables, p.Org, p.Name, p.Repo, false)
		}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsVariableRepositoryRemoved) error {
			return selectForActionsValue(ctx, tx, ev, ActionsVariables, p.Org, p.Name, p.Repo, false)
		}),
		orgdomain.TypeActionsSecretSet: projection.Checked(checkActionsSecretSet, applyActionsSecretSet),
		orgdomain.TypeActionsSecretDeleted: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsSecretDeleted) error {
			_, _, err := actionsValueAt(db, ev, ActionsSecrets, actionsOf{p.Repo, p.Org}, p.Name)
			return err
		}, func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p orgdomain.ActionsSecretDeleted) error {
			return deleteActionsValue(ctx, tx, ActionsSecrets, actionsOf{p.Repo, p.Org}, p.Name)
		}),
		orgdomain.TypeActionsSecretRepositoriesSet: projection.Checked(checkActionsSecretRepositoriesSet, applyActionsSecretRepositoriesSet),
		orgdomain.TypeActionsSecretRepositoryAdded: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsSecretRepositoryAdded) error {
			return checkActionsSelect(db, ev, ActionsSecrets, p.Org, p.Name, p.Repo, true)
		}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsSecretRepositoryAdded) error {
			return selectForActionsValue(ctx, tx, ev, ActionsSecrets, p.Org, p.Name, p.Repo, true)
		}),
		orgdomain.TypeActionsSecretRepositoryRemoved: projection.Checked(func(db projection.DB, ev eventlog.Event, p orgdomain.ActionsSecretRepositoryRemoved) error {
			return checkActionsSelect(db, ev, ActionsSecrets, p.Org, p.Name, p.Repo, false)
		}, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsSecretRepositoryRemoved) error {
			return selectForActionsValue(ctx, tx, ev, ActionsSecrets, p.Org, p.Name, p.Repo, false)
		}),
	}
}

func actionsValueBumps() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeActionsSecretSet:                 none(actionsNoBump),
		orgdomain.TypeActionsSecretDeleted:             none(actionsNoBump),
		orgdomain.TypeActionsSecretRepositoriesSet:     none(actionsNoBump),
		orgdomain.TypeActionsSecretRepositoryAdded:     none(actionsNoBump),
		orgdomain.TypeActionsSecretRepositoryRemoved:   none(actionsNoBump),
		orgdomain.TypeActionsVariableCreated:           none(actionsNoBump),
		orgdomain.TypeActionsVariableUpdated:           none(actionsNoBump),
		orgdomain.TypeActionsVariableDeleted:           none(actionsNoBump),
		orgdomain.TypeActionsVariableRepositoryAdded:   none(actionsNoBump),
		orgdomain.TypeActionsVariableRepositoryRemoved: none(actionsNoBump),
	}
}

const actionsNoBump = "a variable or a secret of Actions has its own updated_at, and no read of the repository or the organisation shows it (believed)"

// actionsOf is whose a variable or a secret is: a repository's, or an organisation's.
type actionsOf struct{ repo, org string }

// where is the condition that finds one of them by name, and its arguments.
func (of actionsOf) where(kind ActionsKind, name string) (string, []any) {
	if of.org != "" {
		return `kind = ? AND org_id = ` + orgIDOf + ` AND name = ?`, []any{string(kind), key(of.org), orgdomain.ActionsName(name)}
	}
	return `kind = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?) AND name = ?`, []any{string(kind), key(of.repo), orgdomain.ActionsName(name)}
}

// actionsOwner is whose variables or secrets a write is about, by somebody who may write them.
type actionsOwner struct {
	actionsOf

	kind ActionsKind
	name string    // the repository's or the organisation's
	in   OrgAccess // of an organisation's
	id   int64     // of a repository's
	most int       // how many it may have
}

// actionsWriter refuses who may not write whoever's variables or secrets: a repository's take
// write access, or being a collaborator of a person's (documented: "To create secrets or
// variables on GitHub for an organization repository, you must have write access. For a personal
// account repository, you must be a repository collaborator"), an organisation's an owner
// ("Organization owners can create secrets or variables at the organization level"), and an App
// the permission of its kind at write (documented: "Permissions required for GitHub Apps"). An
// archived repository's are read-only (believed, as its other settings).
func actionsWriter(db projection.DB, ev eventlog.Event, kind ActionsKind, of actionsOf) (actionsOwner, error) {
	o := actionsOwner{actionsOf: of, kind: kind}
	if (of.repo == "") == (of.org == "") {
		return o, fmt.Errorf("%w: a %s is a repository's or an organisation's, not both or neither", eventlog.ErrInvalid, kind)
	}
	permission, ofRepo, ofOrg := "actions_variables", orgdomain.MaxRepoActionsVariables, orgdomain.MaxOrgActionsVariables
	if kind == ActionsSecrets {
		permission, ofRepo, ofOrg = "secrets", orgdomain.MaxRepoActionsSecrets, orgdomain.MaxOrgActionsSecrets
	}
	var err error
	if of.org != "" {
		o.in, err = orgSetting(db, ev, of.org, "organization_"+permission)
		o.name, o.most = o.in.Login, ofOrg
		return o, err
	}
	a, err := InRepo(db, ev, of.repo)
	o.name, o.id, o.most = a.FullName, a.ID, ofRepo
	switch {
	case err != nil:
		return o, err
	case a.By.Bot:
		err = a.holds(db, permission)
	case !a.Role.AtLeast(orgdomain.Write):
		err = fmt.Errorf("%w: %q can't write to %s", eventlog.ErrNotAllowed, ev.Actor, a.FullName)
	}
	if err != nil {
		return o, err
	}
	return o, a.RequireLive()
}

// actionsValue is a variable or a secret as a write finds it.
type actionsValue struct {
	id         int64
	visibility string // "" for a repository's
}

// value is one of the owner's by name, if it is there.
func (o actionsOwner) value(db projection.DB, name string) (v actionsValue, ok bool) {
	cond, args := o.where(o.kind, name)
	ok = db.Get(`SELECT id, COALESCE(visibility, '') FROM actions_values WHERE `+cond, args, &v.id, &v.visibility)
	return v, ok
}

// actionsValueAt is actionsWriter for one that is there.
func actionsValueAt(db projection.DB, ev eventlog.Event, kind ActionsKind, of actionsOf, name string) (actionsOwner, actionsValue, error) {
	o, err := actionsWriter(db, ev, kind, of)
	if err != nil {
		return o, actionsValue{}, err
	}
	v, ok := o.value(db, name)
	if !ok {
		return o, v, fmt.Errorf("%w: %s %q of %s", eventlog.ErrReference, kind, name, o.name)
	}
	return o, v, nil
}

// checkNew refuses a name that is no variable's or secret's, or is taken, and one more than
// GitHub keeps.
func (o actionsOwner) checkNew(db projection.DB, name string) error {
	if err := orgdomain.CheckActionsName(name); err != nil {
		return err
	}
	if _, taken := o.value(db, name); taken {
		return fmt.Errorf("%w: %s %q of %s", eventlog.ErrExists, o.kind, orgdomain.ActionsName(name), o.name)
	}
	var have int
	db.Get(`SELECT count(*) FROM actions_values WHERE kind = ? AND COALESCE(repo_id, 0) = ? AND COALESCE(org_id, 0) = ?`, []any{string(o.kind), o.id, o.in.ID}, &have)
	if have >= o.most {
		return fmt.Errorf("%w: %w: %s has %d %ss", eventlog.ErrInvalid, orgdomain.ErrActionsLimit, o.name, have, o.kind)
	}
	return nil
}

// checkVisibility refuses who is to read an organisation's (orgdomain.CheckActionsVisibility)
// and any that is said of a repository's.
func (o actionsOwner) checkVisibility(db projection.DB, visibility string, selected []string) error {
	if o.org == "" {
		if visibility != "" || selected != nil {
			return fmt.Errorf("%w: a repository's has no visibility", eventlog.ErrInvalid)
		}
		return nil
	}
	if err := orgdomain.CheckActionsVisibility(visibility, selected); err != nil {
		return err
	}
	_, err := orgRepos(db, o.in, selected)
	return err
}

type namedRepo struct {
	id       int64
	fullName string
}

// orgRepos are the repositories of an organisation that a write names, by "owner/name".
func orgRepos(db projection.DB, o OrgAccess, names []string) ([]namedRepo, error) {
	out := make([]namedRepo, len(names))
	for i, name := range names {
		var owner int64
		if !db.Get(`SELECT r.id, a.login || '/' || r.name, r.owner_id FROM repos r JOIN actors a ON a.id = r.owner_id WHERE r.full_name_key = ?`,
			[]any{key(name)}, &out[i].id, &out[i].fullName, &owner) {
			return nil, fmt.Errorf("%w: repository %q", eventlog.ErrReference, name)
		}
		if owner != o.ID {
			return nil, fmt.Errorf("%w: %w: %s is not a repository of %s", eventlog.ErrReference, orgdomain.ErrActionsSelection, out[i].fullName, o.Login)
		}
	}
	return out, nil
}

func checkActionsVariableCreated(db projection.DB, ev eventlog.Event, p orgdomain.ActionsVariableCreated) error {
	o, err := actionsWriter(db, ev, ActionsVariables, actionsOf{p.Repo, p.Org})
	if err != nil {
		return err
	}
	if err := o.checkNew(db, p.Name); err != nil {
		return err
	}
	if err := orgdomain.CheckVariableValue(p.Value); err != nil {
		return err
	}
	return o.checkVisibility(db, p.Visibility, p.SelectedRepositories)
}

func checkActionsVariableUpdated(db projection.DB, ev eventlog.Event, p orgdomain.ActionsVariableUpdated) error {
	o, v, err := actionsValueAt(db, ev, ActionsVariables, actionsOf{p.Repo, p.Org}, p.Name)
	if err != nil {
		return err
	}
	if p.NewName == nil && p.Value == nil && p.Visibility == nil && p.SelectedRepositories == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.NewName != nil && orgdomain.ActionsName(*p.NewName) != orgdomain.ActionsName(p.Name) {
		if err := o.checkNew(db, *p.NewName); err != nil {
			return err
		}
	}
	if p.Value != nil {
		if err := orgdomain.CheckVariableValue(*p.Value); err != nil {
			return err
		}
	}
	if p.Visibility != nil {
		v.visibility = *p.Visibility
	}
	return o.checkVisibility(db, v.visibility, p.SelectedRepositories)
}

func checkActionsSecretSet(db projection.DB, ev eventlog.Event, p orgdomain.ActionsSecretSet) error {
	o, err := actionsWriter(db, ev, ActionsSecrets, actionsOf{p.Repo, p.Org})
	if err != nil {
		return err
	}
	if _, there := o.value(db, p.Name); !there {
		if err := o.checkNew(db, p.Name); err != nil {
			return err
		}
	}
	if err := p.CheckValue(); err != nil {
		return err
	}
	return o.checkVisibility(db, p.Visibility, p.SelectedRepositories)
}

// checkActionsSelection refuses repositories for an organisation's variable or secret whose
// visibility isn't "selected".
func checkActionsSelection(db projection.DB, ev eventlog.Event, kind ActionsKind, org, name string, repos []string) (actionsValue, []namedRepo, error) {
	o, v, err := actionsValueAt(db, ev, kind, actionsOf{org: org}, name)
	if err != nil {
		return v, nil, err
	}
	if v.visibility != orgdomain.ActionsVisibilitySelected {
		return v, nil, fmt.Errorf("%w: %w: %s %q of %s", eventlog.ErrInvalid, orgdomain.ErrActionsNotSelected, kind, name, o.name)
	}
	named, err := orgRepos(db, o.in, repos)
	return v, named, err
}

func checkActionsSecretRepositoriesSet(db projection.DB, ev eventlog.Event, p orgdomain.ActionsSecretRepositoriesSet) error {
	_, _, err := checkActionsSelection(db, ev, ActionsSecrets, p.Org, p.Name, p.Repositories)
	return err
}

// checkActionsSelect refuses selecting a repository that is selected, and the reverse: an API
// answers those without an event.
func checkActionsSelect(db projection.DB, ev eventlog.Event, kind ActionsKind, org, name, repo string, add bool) error {
	v, named, err := checkActionsSelection(db, ev, kind, org, name, []string{repo})
	if err != nil {
		return err
	}
	switch selected := db.Has(`SELECT 1 FROM actions_value_repos WHERE value_id = ? AND repo_id = ?`, v.id, named[0].id); {
	case add && selected:
		return fmt.Errorf("%w: %s is selected for %s %q", eventlog.ErrExists, named[0].fullName, kind, name)
	case !add && !selected:
		return fmt.Errorf("%w: %s is not selected for %s %q", eventlog.ErrReference, named[0].fullName, kind, name)
	}
	return nil
}

func insertActionsValue(ctx context.Context, tx projection.Tx, ev eventlog.Event, kind ActionsKind, of actionsOf, name, value string, sealed bool, visibility string, selected []string) error {
	if err := exec(ctx, tx, `INSERT INTO actions_values (id, kind, repo_id, org_id, name, value, sealed, visibility, created_at, updated_at)
		VALUES (?1, ?2, (SELECT id FROM repos WHERE full_name_key = ?3 AND ?3 <> ''), (SELECT id FROM actors WHERE login_key = ?4 AND kind = 'Organization' AND ?4 <> ''), ?5, ?6, ?7, ?8, ?9, ?9)`,
		ev.Seq, string(kind), key(of.repo), key(of.org), orgdomain.ActionsName(name), value, b2i(sealed), null(visibility), ts(ev)); err != nil {
		return err
	}
	return selectActionsRepos(ctx, tx, ev.Seq, selected)
}

// selectActionsRepos has the repositories named be those selected for a variable or a
// secret.
func selectActionsRepos(ctx context.Context, tx projection.Tx, id int64, selected []string) error {
	if err := exec(ctx, tx, `DELETE FROM actions_value_repos WHERE value_id = ?`, id); err != nil {
		return err
	}
	for _, name := range selected {
		if err := exec(ctx, tx, `INSERT INTO actions_value_repos (value_id, repo_id) SELECT ?, id FROM repos WHERE full_name_key = ? ON CONFLICT DO NOTHING`, id, key(name)); err != nil {
			return err
		}
	}
	return nil
}

func actionsValueID(ctx context.Context, tx projection.Tx, kind ActionsKind, of actionsOf, name string) (int64, string, error) {
	cond, args := of.where(kind, name)
	var id int64
	var visibility sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT id, visibility FROM actions_values WHERE `+cond, args...).Scan(&id, &visibility); err != nil {
		return 0, "", notFoundErr(err)
	}
	return id, visibility.String, nil
}

func applyActionsVariableUpdated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsVariableUpdated) error {
	of := actionsOf{p.Repo, p.Org}
	id, was, err := actionsValueID(ctx, tx, ActionsVariables, of, p.Name)
	if err != nil {
		return err
	}
	setName, name := false, any(nil)
	if p.NewName != nil {
		setName, name = true, orgdomain.ActionsName(*p.NewName)
	}
	setValue, value := opt(p.Value)
	setVisibility, visibility := opt(p.Visibility)
	if err := execOne(ctx, tx, `UPDATE actions_values SET
		name = CASE WHEN ?1 THEN ?2 ELSE name END,
		value = CASE WHEN ?3 THEN ?4 ELSE value END,
		visibility = CASE WHEN ?5 THEN ?6 ELSE visibility END,
		updated_at = ?7 WHERE id = ?8`, setName, name, setValue, value, setVisibility, visibility, ts(ev), id); err != nil {
		return err
	}
	return reselectActionsRepos(ctx, tx, id, was, p.Visibility, p.SelectedRepositories)
}

// applyActionsSecretSet makes a secret, or gives one that is there its new value and
// visibility: created_at stays, and updated_at moves.
func applyActionsSecretSet(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsSecretSet) error {
	of := actionsOf{p.Repo, p.Org}
	cond, args := of.where(ActionsSecrets, p.Name)
	var id int64
	var was sql.NullString
	switch err := tx.QueryRowContext(ctx, `SELECT id, visibility FROM actions_values WHERE `+cond, args...).Scan(&id, &was); {
	case errors.Is(err, sql.ErrNoRows):
		return insertActionsValue(ctx, tx, ev, ActionsSecrets, of, p.Name, p.Value, p.Sealed, p.Visibility, p.SelectedRepositories)
	case err != nil:
		return queryErr(err)
	}
	if err := execOne(ctx, tx, `UPDATE actions_values SET value = ?, sealed = ?, visibility = ?, updated_at = ? WHERE id = ?`,
		p.Value, b2i(p.Sealed), null(p.Visibility), ts(ev), id); err != nil {
		return err
	}
	return reselectActionsRepos(ctx, tx, id, was.String, &p.Visibility, p.SelectedRepositories)
}

func applyActionsSecretRepositoriesSet(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.ActionsSecretRepositoriesSet) error {
	id, _, err := actionsValueID(ctx, tx, ActionsSecrets, actionsOf{org: p.Org}, p.Name)
	if err != nil {
		return err
	}
	if err := selectActionsRepos(ctx, tx, id, p.Repositories); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE actions_values SET updated_at = ? WHERE id = ?`, ts(ev), id)
}

// reselectActionsRepos is what a change does to the selected repositories: those it
// names, or none if it changes the visibility without naming any.
func reselectActionsRepos(ctx context.Context, tx projection.Tx, id int64, was string, visibility *string, selected []string) error {
	if selected == nil && (visibility == nil || *visibility == was) {
		return nil
	}
	return selectActionsRepos(ctx, tx, id, selected)
}

func deleteActionsValue(ctx context.Context, tx projection.Tx, kind ActionsKind, of actionsOf, name string) error {
	cond, args := of.where(kind, name)
	return execOne(ctx, tx, `DELETE FROM actions_values WHERE `+cond, args...)
}

// selectForActionsValue selects one repository more, or one fewer. It moves updated_at
// (believed: V3).
func selectForActionsValue(ctx context.Context, tx projection.Tx, ev eventlog.Event, kind ActionsKind, org, name, repo string, add bool) error {
	id, _, err := actionsValueID(ctx, tx, kind, actionsOf{org: org}, name)
	if err != nil {
		return err
	}
	q := `DELETE FROM actions_value_repos WHERE value_id = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	if add {
		q = `INSERT INTO actions_value_repos (value_id, repo_id) SELECT ?, id FROM repos WHERE full_name_key = ?`
	}
	if err := execOne(ctx, tx, q, id, key(repo)); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE actions_values SET updated_at = ? WHERE id = ?`, ts(ev), id)
}

// ActionsEntry is a variable or a secret as it is kept.
type ActionsEntry struct {
	ID          int64
	Name, Value string
	// Sealed is of a secret that nobody can read: its Value is empty.
	Sealed bool
	// Visibility is an organisation's: "all", "private" or "selected".
	Visibility           string
	CreatedAt, UpdatedAt time.Time
}

const actionsColumns = `av.id, av.name, av.value, av.sealed, COALESCE(av.visibility, ''), av.created_at, av.updated_at`

func scanActionsEntry(rows *sql.Rows) (ActionsEntry, error) {
	var e ActionsEntry
	var created, updated string
	if err := rows.Scan(&e.ID, &e.Name, &e.Value, &e.Sealed, &e.Visibility, &created, &updated); err != nil {
		return e, scanErr(err)
	}
	var err error
	if e.CreatedAt, err = projection.ParseTime(created); err != nil {
		return e, fmt.Errorf("actions value created_at: %w", err)
	}
	if e.UpdatedAt, err = projection.ParseTime(updated); err != nil {
		return e, fmt.Errorf("actions value updated_at: %w", err)
	}
	return e, nil
}

func (r *Reader) actionsEntries(ctx context.Context, q string, args ...any) ([]ActionsEntry, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read actions values: %w", err)
	}
	return actionsEntriesOf(ctx, db, q, args...)
}

func actionsEntriesOf(ctx context.Context, db projection.Querier, q string, args ...any) ([]ActionsEntry, error) {
	rows, err := queryAll(ctx, db, scanActionsEntry, q, args...)
	if err != nil {
		return nil, fmt.Errorf("read actions values: %w", err)
	}
	return rows, nil
}

// The reads are keyed by the repository's or the organisation's ID: callers read that as
// the viewer first, and who may read its variables or secrets is theirs to decide.

// RepoActionsValues are a repository's own, by name (believed: V4).
func (r *Reader) RepoActionsValues(ctx context.Context, kind ActionsKind, repoID int64) ([]ActionsEntry, error) {
	return r.actionsEntries(ctx, ownActionsValues, string(kind), repoID)
}

const ownActionsValues = `SELECT ` + actionsColumns + ` FROM actions_values av WHERE av.kind = ? AND av.repo_id = ? ORDER BY av.name`

// OrgActionsValues are an organisation's own, by name.
func (r *Reader) OrgActionsValues(ctx context.Context, kind ActionsKind, orgID int64) ([]ActionsEntry, error) {
	return r.actionsEntries(ctx, `SELECT `+actionsColumns+` FROM actions_values av WHERE av.kind = ? AND av.org_id = ? ORDER BY av.name`, string(kind), orgID)
}

// RepoActionsValue is a repository's by its name, in any case, or ErrNotFound.
func (r *Reader) RepoActionsValue(ctx context.Context, kind ActionsKind, repoID int64, name string) (ActionsEntry, error) {
	return r.oneActionsEntry(ctx, name, `SELECT `+actionsColumns+` FROM actions_values av WHERE av.kind = ? AND av.repo_id = ? AND av.name = ?`, string(kind), repoID, orgdomain.ActionsName(name))
}

// OrgActionsValue is an organisation's by its name, in any case, or ErrNotFound.
func (r *Reader) OrgActionsValue(ctx context.Context, kind ActionsKind, orgID int64, name string) (ActionsEntry, error) {
	return r.oneActionsEntry(ctx, name, `SELECT `+actionsColumns+` FROM actions_values av WHERE av.kind = ? AND av.org_id = ? AND av.name = ?`, string(kind), orgID, orgdomain.ActionsName(name))
}

func (r *Reader) oneActionsEntry(ctx context.Context, name, q string, args ...any) (ActionsEntry, error) {
	got, err := r.actionsEntries(ctx, q, args...)
	if err != nil {
		return ActionsEntry{}, err
	}
	if len(got) == 0 {
		return ActionsEntry{}, fmt.Errorf("actions value %q: %w", name, ErrNotFound)
	}
	return got[0], nil
}

// ActionsSelectedRepos are the IDs of the repositories selected for an organisation's
// variable or secret, in the order of their IDs (believed: V4).
func (r *Reader) ActionsSelectedRepos(ctx context.Context, valueID int64) ([]int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read selected repositories: %w", err)
	}
	ids, err := queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT repo_id FROM actions_value_repos WHERE value_id = ? ORDER BY repo_id`, valueID)
	if err != nil {
		return nil, fmt.Errorf("read selected repositories: %w", err)
	}
	return ids, nil
}

// OrgActionsValuesFor are an organisation's that a repository of its may read, by name:
// by their visibility (documented: all, "private" for "only private repositories", or the
// selected ones), and none for a private repository of an organisation on the Free plan
// (documented: "Organization-level secrets and variables are not accessible by private
// repositories for GitHub Free"). A person's repository has
// none.
func (r *Reader) OrgActionsValuesFor(ctx context.Context, kind ActionsKind, repoID int64) ([]ActionsEntry, error) {
	return r.actionsEntries(ctx, heldActionsValues, string(kind), repoID, orgdomain.PlanFree)
}

const heldActionsValues = `SELECT ` + actionsColumns + ` FROM repos r JOIN orgs o ON o.actor_id = r.owner_id
		JOIN actions_values av ON av.org_id = o.actor_id AND av.kind = ?1
		WHERE r.id = ?2 AND (r.visibility = 'public' OR COALESCE(o.plan_name, '') <> ?3)
		AND (av.visibility = 'all' OR av.visibility = 'private' AND r.visibility <> 'public'
			OR av.visibility = 'selected' AND EXISTS (SELECT 1 FROM actions_value_repos s WHERE s.value_id = av.id AND s.repo_id = r.id))
		ORDER BY av.name`

// ActionsFor is what a repository's workflows have: its organisation's that it may read,
// under its own (documented: "the variable at the lowest level takes precedence", and the same
// of secrets), by name. For ActionsVariables it is the `vars` context, and for
// ActionsSecrets `secrets`, without GITHUB_TOKEN.
func (r *Reader) ActionsFor(ctx context.Context, kind ActionsKind, repoID int64) ([]ActionsEntry, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read actions values: %w", err)
	}
	return ActionsFor(ctx, db, kind, repoID)
}

// ActionsFor is that for a check, or a run that starts.
func ActionsFor(ctx context.Context, db projection.Querier, kind ActionsKind, repoID int64) ([]ActionsEntry, error) {
	held, err := actionsEntriesOf(ctx, db, heldActionsValues, string(kind), repoID, orgdomain.PlanFree)
	if err != nil {
		return nil, err
	}
	own, err := actionsEntriesOf(ctx, db, ownActionsValues, string(kind), repoID)
	if err != nil {
		return nil, err
	}
	out := own
	for _, e := range held {
		if !slices.ContainsFunc(own, func(o ActionsEntry) bool { return o.Name == e.Name }) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b ActionsEntry) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}
