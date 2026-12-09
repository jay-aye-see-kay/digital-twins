package fidelity

// Card 090 implemented issue types: their steps in the issue scenarios are
// left out of card 050's scenario-wide cause and compared, and what is left
// of them is the normaliser's.

// issueTypeRequests are issues-rest's issue type requests: the
// organisation's list and writes, the repository's list and the viewer's.
const issueTypeRequests = "* /orgs/ghtwin-lab/issue-types|* /orgs/ghtwin-lab/issue-types/*|GET /repos/*/issue-types|GET /user/issue-types"

func issueTypeDeclarations() []Declared {
	const message = "the second deleteIssueType's NOT_FOUND names the deleted type, \"Could not resolve to a node with the global id of '<node ID>'.\", which the twin gives with its own node ID; the normaliser replaces node IDs under id keys, not inside messages (backlog: normalise-ids-in-messages)"
	return []Declared{
		{Cause: causeNodeMessage, Reason: message, Scenario: scIssuesGraphQL, Steps: []int{120}, Where: whereFirstMessage, Kind: DivValue},
	}
}
