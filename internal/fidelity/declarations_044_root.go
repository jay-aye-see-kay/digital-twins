package fidelity

// Card 044's divergences (the root capture), by root cause. Everything the
// capture settled about GET / is modelled; what is left is already a known
// cause, in this scenario's steps.

func rootDeclarations() []Declared {
	const (
		ct304   = "GitHub's cache keeps Content-Type on an anonymous 304; Go's net/http server deletes it from every 304, so the twin can't send it (docs/rate-limits.md)"
		budgets = "the lab's personas spend GitHub's budgets outside the capture (docs/rate-limits.md)"
		flagged = "GitHub flagged ghtwin-charlie at sign-up (docs/test-org.md): its limit is lower than a normal account's on every resource but core and graphql, as scopes 140 and org-users 355 show too; the twin has no flagged accounts, and charlie can't be replaced (no new accounts). Card 285 found these under the budgets' declaration, which then took a limit for a count"
	)
	return []Declared{
		{Cause: cause304Type, Reason: ct304, Scenario: scRoot, Steps: []int{6}, Where: "header content-type", Kind: DivMissing},
		// charlie's two reads of /rate_limit: the limits only, as what is left
		// of each is a count.
		{Cause: causeFlagged, Reason: flagged, Scenario: scRoot, Steps: []int{23, 25}, Where: whereFlaggedLimits("limit"), Kind: DivValue},
		{Cause: causeBudgets, Reason: budgets, Scenario: scRoot, Where: whereBudgets, Kind: DivValue, AnyStep: anyBudget},
	}
}
