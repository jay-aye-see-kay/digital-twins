package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// IssueType is an organisation's issue type (card 090).
type IssueType struct {
	ID, OrgID            int64
	Name                 string
	Description          *string
	Color                orgdomain.IssueTypeColor
	Enabled              bool
	CreatedAt, UpdatedAt time.Time
}

// NodeID is the type's node ID: [0, organisation, type] (captured:
// issues-rest, "IT_kwDOFZhgG8441HcL" is type 953448203 of the test org,
// 362307611).
func (t IssueType) NodeID() string { return ids.IssueTypeNode(t.OrgID, t.ID) }

// The reads are keyed by the organisation's ID only: callers read the
// organisation as the viewer first (Org, OrgByID, or a repository's owner),
// and who among its viewers may list its types is theirs to decide (REST:
// members; a repository's: whoever reads it).
//
// A default type's times are when GitHub makes it (made_at), once a read's
// clock reaches that, and its organisation's creation before.
const issueTypeColumns = `id, org_id, name, description, color, enabled,
	CASE WHEN made_at <= ` + projection.ReadNow + ` THEN made_at ELSE created_at END,
	CASE WHEN made_at <= ` + projection.ReadNow + ` THEN max(updated_at, made_at) ELSE updated_at END`

// IssueTypes lists an organisation's types in creation order (ID order:
// orgdomain.IssueTypeID), the enabled ones only if enabledOnly.
func (r *Reader) IssueTypes(ctx context.Context, orgID int64, enabledOnly bool) ([]IssueType, error) {
	q := `SELECT ` + issueTypeColumns + ` FROM issue_types WHERE org_id = ?`
	if enabledOnly {
		q += ` AND enabled = 1`
	}
	return r.issueTypes(ctx, "issue types", q+` ORDER BY id`, orgID)
}

// IssueTypeByID is an organisation's type by database ID, or ErrNotFound.
func (r *Reader) IssueTypeByID(ctx context.Context, orgID, id int64) (IssueType, error) {
	return r.oneIssueType(ctx, fmt.Sprintf("issue type %d", id), `SELECT `+issueTypeColumns+` FROM issue_types WHERE org_id = ? AND id = ?`, orgID, id)
}

// IssueTypeByName is an organisation's type by name, in any case, or
// ErrNotFound.
func (r *Reader) IssueTypeByName(ctx context.Context, orgID int64, name string) (IssueType, error) {
	return r.oneIssueType(ctx, fmt.Sprintf("issue type %q", name), `SELECT `+issueTypeColumns+` FROM issue_types WHERE org_id = ? AND name_key = ?`, orgID, key(name))
}

func (r *Reader) oneIssueType(ctx context.Context, what, q string, args ...any) (IssueType, error) {
	got, err := r.issueTypes(ctx, what, q, args...)
	if err != nil {
		return IssueType{}, err
	}
	if len(got) == 0 {
		return IssueType{}, fmt.Errorf("%s: %w", what, ErrNotFound)
	}
	return got[0], nil
}

func (r *Reader) issueTypes(ctx context.Context, what, q string, args ...any) ([]IssueType, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	rows, err := queryAll(ctx, db, scanIssueType, q, args...)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	return rows, nil
}

func scanIssueType(rows *sql.Rows) (IssueType, error) {
	var t IssueType
	var desc sql.NullString
	var color, created, updated string
	if err := rows.Scan(&t.ID, &t.OrgID, &t.Name, &desc, &color, &t.Enabled, &created, &updated); err != nil {
		return t, scanErr(err)
	}
	t.Description, t.Color = nullable(desc), orgdomain.IssueTypeColor(color)
	var err error
	if t.CreatedAt, err = projection.ParseTime(created); err != nil {
		return t, fmt.Errorf("issue type created_at: %w", err)
	}
	if t.UpdatedAt, err = projection.ParseTime(updated); err != nil {
		return t, fmt.Errorf("issue type updated_at: %w", err)
	}
	return t, nil
}
