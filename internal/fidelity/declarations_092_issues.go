package fidelity

// Card 092 implemented the issue mutations and the Issue type's core fields:
// their steps in issues-graphql are left out of card 050's scenario-wide
// cause and compared. What is left of them is charlie's flagged account and
// the normaliser (the milestone the steps start from was a write card 095
// implemented).

func issueGraphQLDeclarations() []Declared {
	const (
		flagged = "GitHub hides the flagged ghtwin-charlie's issue from others (card 050): admin's reopenIssue of it (41) answered NOT_FOUND; the twin doesn't model a flagged account and reopens it"
		message = "deleteIssue's NOT_FOUND names the issue, \"Could not resolve to a node with the global id of '<node ID>'.\", which the twin gives with its own node ID; the normaliser replaces node IDs under id keys, not inside messages (backlog: normalise-ids-in-messages)"
	)
	return []Declared{
		{Cause: causeFlagged, Reason: flagged, Scenario: scIssuesGraphQL, Steps: []int{41}},
		{Cause: causeNodeMessage, Reason: message, Scenario: scIssuesGraphQL, Steps: []int{166, 167, 170}, Where: whereFirstMessage, Kind: DivValue},
	}
}
