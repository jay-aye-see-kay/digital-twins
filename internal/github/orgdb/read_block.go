package orgdb

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Blocked lists the users an organisation or a user (by database ID) has
// blocked, in the order they were blocked (believed: GitHub's docs don't
// say, and every capture's list is empty).
func (r *Reader) Blocked(ctx context.Context, blockerID int64) []Account {
	return statedb.All(r.db(ctx), byRow(scanAccount),
		`SELECT `+accountColumns+` FROM blocks b JOIN actors a ON a.id = b.user_id WHERE b.blocker_id = ? ORDER BY b.seq`,
		blockerID)
}

// IsBlocked reports whether the organisation or user blockerID has blocked
// the user login.
func (r *Reader) IsBlocked(ctx context.Context, blockerID int64, login string) bool {
	return r.db(ctx).Has(`SELECT 1 FROM blocks b JOIN actors a ON a.id = b.user_id WHERE b.blocker_id = ? AND a.login_key = ?`, blockerID, key(login))
}
