package orgdb

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// OrgPlanName is the name of the plan an organisation is on, "" for one never
// set (org_plan_set) and for a login that isn't an organisation's. It is for
// asking what the plan allows, not for showing: who may see a plan is
// AccountDetails' to say.
func (r *Reader) OrgPlanName(ctx context.Context, login string) string {
	return statedb.One[string](r.db(ctx), `SELECT COALESCE((SELECT o.plan_name FROM orgs o JOIN actors a ON a.id = o.actor_id WHERE a.login_key = ?), '')`, key(login))
}
