package orgdb

import (
	"context"
)

// OrgPlanName is the name of the plan an organisation is on, "" for one never
// set (org_plan_set) and for a login that isn't an organisation's. It is for
// asking what the plan allows, not for showing: who may see a plan is
// AccountDetails' to say.
func (r *Reader) OrgPlanName(ctx context.Context, login string) (string, error) {
	return value[string](ctx, r.db, `SELECT COALESCE((SELECT o.plan_name FROM orgs o JOIN actors a ON a.id = o.actor_id WHERE a.login_key = ?), '')`, key(login))
}
