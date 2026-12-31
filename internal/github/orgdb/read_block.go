package orgdb

import (
	"context"
	"fmt"
)

// Blocked lists the users an organisation or a user (by database ID) has
// blocked, in the order they were blocked (believed: GitHub's docs don't
// say, and every capture's list is empty).
func (r *Reader) Blocked(ctx context.Context, blockerID int64) ([]Account, error) {
	rows, err := queryAll(ctx, r.db, byRow(scanAccount),
		`SELECT `+accountColumns+` FROM blocks b JOIN actors a ON a.id = b.user_id WHERE b.blocker_id = ? ORDER BY b.seq`,
		blockerID)
	if err != nil {
		return nil, fmt.Errorf("list blocks: %w", err)
	}
	return rows, nil
}

// IsBlocked reports whether the organisation or user blockerID has blocked
// the user login.
func (r *Reader) IsBlocked(ctx context.Context, blockerID int64, login string) (bool, error) {
	return value[bool](ctx, r.db, `SELECT EXISTS (SELECT 1 FROM blocks b JOIN actors a ON a.id = b.user_id WHERE b.blocker_id = ? AND a.login_key = ?)`,
		blockerID, key(login))
}
