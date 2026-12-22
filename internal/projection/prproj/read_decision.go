package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// ReviewDecision is the pull request's reviewDecision, as the reviews system
// (decision.go) last computed it: one of the Decision constants, or nil for
// GraphQL's null (no rule requiring reviews and no verdict yet).
// DecisionUnmodelled and DecisionUnmodelledUnmet are for the caller to refuse
// by name.
func (r *Reader) ReviewDecision(ctx context.Context, v Viewer, pullID int64) (*string, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	if _, err := e.requirePull(ctx, pullID); err != nil {
		return nil, err
	}
	var decision sql.NullString
	if err := e.db.QueryRowContext(ctx, `SELECT review_decision FROM pulls WHERE id = ?`, pullID).Scan(&decision); err != nil {
		return nil, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if !decision.Valid {
		return nil, nil //nolint:nilnil // null is GraphQL's answer without a rule or a verdict
	}
	return &decision.String, nil
}
