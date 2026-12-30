package orgdb

import (
	"context"
	"database/sql"
	"fmt"
)

// Blocked lists the users an organisation or a user (by database ID) has
// blocked, in the order they were blocked (believed: GitHub's docs don't
// say, and every capture's list is empty).
func (r *Reader) Blocked(ctx context.Context, blockerID int64) ([]Account, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read blocks: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (Account, error) { return scanAccount(rows.Scan) },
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
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read block: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT b.user_id FROM blocks b JOIN actors a ON a.id = b.user_id WHERE b.blocker_id = ? AND a.login_key = ?`,
		blockerID, key(login))
	if err != nil {
		return false, fmt.Errorf("read block: %w", err)
	}
	return len(rows) > 0, nil
}
