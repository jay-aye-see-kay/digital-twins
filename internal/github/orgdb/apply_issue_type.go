package orgdb

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// issueTypeFeature is card 090's: an organisation's issue types.
func issueTypeFeature() feature {
	return feature{
		Name:   "issue types",
		Tables: issueTypeTables(),
		Writes: map[write.Type]statedb.Change{
			orgdomain.TypeIssueTypeCreated: statedb.Checked(checkIssueTypeCreated, applyIssueTypeCreated),
			orgdomain.TypeIssueTypeUpdated: statedb.Checked(checkIssueTypeUpdated, applyIssueTypeUpdated),
			orgdomain.TypeIssueTypeDeleted: statedb.Checked(checkIssueTypeDeleted, applyIssueTypeDeleted),
		},
		Bumps: issueTypeBumpRules(),
	}
}

// issueTypeBumpRules: card 090's. An organisation's issue types are rows of
// their own (believed: nothing captured read the organisation after one).
func issueTypeBumpRules() map[write.Type]rule {
	return map[write.Type]rule{
		orgdomain.TypeIssueTypeCreated: none("an issue type has its own updated_at, not the organisation's (card 090)"),
		orgdomain.TypeIssueTypeUpdated: none("an issue type has its own updated_at (card 090)"),
		orgdomain.TypeIssueTypeDeleted: none("an issue type is not the organisation's profile (card 090)"),
	}
}

// defaultIssueTypesAfter is how long after an organisation GitHub's default
// issue types are made (captured once: issues-rest, the lab organisation
// created at 11:31:45 and its types at 11:31:47). The twin's exist as soon
// as the organisation does, dated then until the clock reaches the two seconds
// (issueTypeColumns); GitHub likely makes them asynchronously, so a read in
// those two seconds may see none there (believed; not captured).
const defaultIssueTypesAfter = 2 * time.Second

// insertDefaultIssueTypes gives an organisation created by ev its default
// types (orgdomain.DefaultIssueTypes), with the domain's IDs.
func insertDefaultIssueTypes(ctx context.Context, tx statedb.Tx, w write.Write) error {
	made := statedb.FormatTime(w.At.Add(defaultIssueTypesAfter))
	for i, t := range orgdomain.DefaultIssueTypes() {
		if err := exec(ctx, tx, `INSERT INTO issue_types (id, org_id, name, name_key, description, color, enabled, created_at, updated_at, made_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`, orgdomain.DefaultIssueTypeID(w.Seq, i), w.Seq, t.Name, key(t.Name), t.Description, string(t.Color), ts(w), ts(w), made); err != nil {
			return err
		}
	}
	return nil
}

const orgIDOf = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'Organization')`

func checkIssueTypeCreated(db statedb.DB, w write.Write, p orgdomain.IssueTypeCreated) error {
	o, err := ownedOrg(db, w, p.Org)
	if err != nil {
		return err
	}
	if err := o.checkIssueTypeName(db, p.Name, 0); err != nil {
		return err
	}
	if !p.ColorOrDefault().Valid() {
		return fmt.Errorf("%w: issue type colour %q", write.ErrInvalid, p.Color)
	}
	return nil
}

// checkIssueTypeName refuses a name that no type can have, or that another of the organisation's
// has. self is the type that is renamed, 0 for a new one.
func (o OrgAccess) checkIssueTypeName(db statedb.DB, name string, self int64) error {
	if err := orgdomain.ValidIssueTypeName(name); err != nil {
		return err
	}
	var other string
	if db.Get(`SELECT name FROM issue_types WHERE org_id = ? AND name_key = ? AND id <> ?`, []any{o.ID, key(name), self}, &other) {
		return fmt.Errorf("%w: %s already has an issue type %q", write.ErrExists, o.Login, other)
	}
	return nil
}

// ownedIssueType is a write's actor at the organisation, for an owner, and that it has the type.
func ownedIssueType(db statedb.DB, w write.Write, org string, id int64) (OrgAccess, error) {
	o, err := ownedOrg(db, w, org)
	if err == nil && !db.Has(`SELECT 1 FROM issue_types WHERE id = ? AND org_id = ?`, id, o.ID) {
		err = fmt.Errorf("%w: %s has no issue type %d", write.ErrReference, o.Login, id)
	}
	return o, err
}

func checkIssueTypeUpdated(db statedb.DB, w write.Write, p orgdomain.IssueTypeUpdated) error {
	o, err := ownedIssueType(db, w, p.Org, p.ID)
	if err != nil {
		return err
	}
	if p.Name != nil {
		if err := o.checkIssueTypeName(db, *p.Name, p.ID); err != nil {
			return err
		}
	}
	if p.Color != nil && !p.Color.Valid() {
		return fmt.Errorf("%w: issue type colour %q", write.ErrInvalid, *p.Color)
	}
	return nil
}

func checkIssueTypeDeleted(db statedb.DB, w write.Write, p orgdomain.IssueTypeDeleted) error {
	_, err := ownedIssueType(db, w, p.Org, p.ID)
	return err
}

func applyIssueTypeCreated(ctx context.Context, tx statedb.Tx, w write.Write, p orgdomain.IssueTypeCreated) error {
	return exec(ctx, tx, `INSERT INTO issue_types (id, org_id, name, name_key, description, color, enabled, created_at, updated_at)
		VALUES (?, `+orgIDOf+`, ?, ?, ?, ?, ?, ?, ?)`, orgdomain.IssueTypeID(w.Seq), key(p.Org), p.Name, key(p.Name),
		null(p.Description), string(p.ColorOrDefault()), p.Enabled, ts(w), ts(w))
}

// applyIssueTypeUpdated changes the fields set of the type with the write's
// ID, and moves updated_at.
func applyIssueTypeUpdated(ctx context.Context, tx statedb.Tx, w write.Write, p orgdomain.IssueTypeUpdated) error {
	setName, name := opt(p.Name)
	var nameKey string
	if p.Name != nil {
		nameKey = key(*p.Name)
	}
	setDesc, desc := optStr(p.Description)
	var color any
	if p.Color != nil {
		color = string(*p.Color)
	}
	setEnabled, enabled := opt(p.Enabled)
	return execOne(ctx, tx, `UPDATE issue_types SET
		name = CASE WHEN ? THEN ? ELSE name END,
		name_key = CASE WHEN ? THEN ? ELSE name_key END,
		description = CASE WHEN ? THEN ? ELSE description END,
		color = COALESCE(?, color),
		enabled = CASE WHEN ? THEN ? ELSE enabled END,
		updated_at = ?
		WHERE id = ? AND org_id = `+orgIDOf,
		setName, name, setName, nameKey, setDesc, desc, color, setEnabled, enabled, ts(w), p.ID, key(p.Org))
}

func applyIssueTypeDeleted(ctx context.Context, tx statedb.Tx, _ write.Write, p orgdomain.IssueTypeDeleted) error {
	return execOne(ctx, tx, `DELETE FROM issue_types WHERE id = ? AND org_id = `+orgIDOf, p.ID, key(p.Org))
}
