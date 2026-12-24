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
// by name. Where the viewer is exempt, or may be, from a ruleset that makes the
// difference, whether they read another isn't known: prdomain.ErrRulesetUnmodelled
// (R161).
func (r *Reader) ReviewDecision(ctx context.Context, v Viewer, pullID int64) (*string, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	var (
		decision sql.NullString
		base     string
	)
	if err := e.db.QueryRowContext(ctx, `SELECT review_decision, base_branch FROM pulls WHERE id = ?`, pullID).Scan(&decision, &base); err != nil {
		return nil, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if err := e.exemptDecision(ctx, ref, base, decision.String); err != nil {
		return nil, err
	}
	if !decision.Valid {
		return nil, nil //nolint:nilnil // null is GraphQL's answer without a rule or a verdict
	}
	return &decision.String, nil
}
