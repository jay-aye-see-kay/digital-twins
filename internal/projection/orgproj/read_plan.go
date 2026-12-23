package orgproj

import (
	"context"
	"database/sql"
	"fmt"
)

// OrgPlanName is the name of the plan an organisation is on, "" for one never
// set (org_plan_set) and for a login that isn't an organisation's. It is for
// asking what the plan allows, not for showing: who may see a plan is
// AccountDetails' to say.
func (r *Reader) OrgPlanName(ctx context.Context, login string) (string, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", fmt.Errorf("read plan: %w", err)
	}
	names, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var s string
		return s, scanErr(rows.Scan(&s))
	}, `SELECT COALESCE(o.plan_name, '') FROM orgs o JOIN actors a ON a.id = o.actor_id WHERE a.login_key = ?`, key(login))
	if err != nil || len(names) == 0 {
		return "", err
	}
	return names[0], nil
}
