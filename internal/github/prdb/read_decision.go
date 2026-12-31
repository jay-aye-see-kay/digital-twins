package prdb

import (
	"context"
	"database/sql"
)

// ReviewDecision is the pull request's reviewDecision, as the reviews system
// (decision.go) last computed it: one of the Decision constants, or nil for
// GraphQL's null (no rule requiring reviews and no verdict yet).
// DecisionUnmodelled and DecisionUnmodelledUnmet are for the caller to refuse
// by name. Where the viewer is exempt, or may be, from a ruleset that makes the
// difference, whether they read another isn't known: prdomain.ErrRulesetUnmodelled
// (R161).
func (r *Reader) ReviewDecision(ctx context.Context, v Viewer, pullID int64) (*string, error) {
	e := r.env(ctx, v)
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	var (
		decision sql.NullString
		base     string
	)
	e.db.Row(`SELECT review_decision, base_branch FROM pulls WHERE id = ?`, []any{pullID}, &decision, &base)
	if err := e.exemptDecision(ctx, ref, base, decision.String); err != nil {
		return nil, err
	}
	if !decision.Valid {
		return nil, nil //nolint:nilnil // null is GraphQL's answer without a rule or a verdict
	}
	return &decision.String, nil
}
