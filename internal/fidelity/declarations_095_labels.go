package fidelity

// Card 095 implemented a repository's labels and milestones and an issue's
// labels, over REST: their requests in issues-rest are left out of card 050's
// scenario-wide cause and compared. Their divergences, if any, are declared
// below, each with its cause.

// labelRequests are the requests of card 095's operations, in issues-rest:
// a repository's labels and milestones, an issue's labels, a milestone's
// labels, and the repository's labels by its ID (a list's next pages).
// whereFirstMessage is the first error's message, in a response with errors.
const whereFirstMessage = "body.errors[0].message"

const labelRequests = "* /repos/*/labels*|* /repos/*/milestones*|GET /repositories/*/labels*|GET /repositories/*/milestones*"

// causeMilestoneLeftLate is GitHub bumping the milestone an issue left a
// moment after the issue's own bump.
const (
	// causePrunedWrite is the replay reformatting a write's query.
	causePrunedWrite = "the replay sends a write in a reformatted query, so an error's location is the reformatted one's"
	// causeTransferLag is GitHub resolving a transferred issue's old number.
	causeTransferLag = "GitHub still resolved a transferred issue's old number two seconds after the transfer"
)

const causeMilestoneLeftLate = "GitHub bumped the milestone an issue left a second after the issue's own bump"

func labelDeclarations() []Declared {
	const (
		gqlNode = "a NOT_FOUND names the node, \"Could not resolve to a node with the global id of '<node ID>'.\", with the twin's own node ID; the normaliser replaces node IDs under id keys, not inside messages (backlog: normalise-ids-in-messages)"
		node    = "an anonymous GET of an issue's labels answers 422 \"Could not resolve to a node with the global id of '<node ID>'.\", which the twin gives with its own node ID; the normaliser replaces digits inside a node ID in a message with placeholders, so the recorded one can't match (backlog: normalise-ids-in-messages)"
		left    = "the milestone an issue left was bumped by GitHub a moment after the issue's own bump: issues-rest 042 moved the issue to milestone 2 (updated_at 15:14:50, the issue's), and milestone 1's updated_at, read at 267 and 270, is 15:14:51, a second later; the twin bumps both at the event's time, so they tie. The demilestoning (044), whose bump was at the event's second, shows it is sub-second timing (or a counter updated after the write) that no capture pins down"
	)
	const (
		flaggedWrites = "GitHub hides the flagged ghtwin-charlie's issue and its comment from everyone else, admin included: admin's closeIssue and unmarkIssueAsDuplicate of charlie's issue (39, 40, with 41, card 092) and admin's minimizeComment and unminimizeComment of charlie's comment (62, 63) answered NOT_FOUND, where the twin, which doesn't model a flagged account, does them (docs/test-org.md names charlie only)"
		flaggedLists  = "GitHub's Repository.issues left out charlie's issue (#2, flagged), for admin too: its lists held six issues where the twin's hold seven, so every item after it is another issue's, the totals are one fewer, and a page of two starts one later. What does compare is every other step of the list (status, filters that don't reach it)"
		pruned        = "the replay sends a write without the fields the twin doesn't implement (prunedWrite), reformatting its query, so an error's line and column are the reformatted query's (GitHub's are in the query as sent): 30 and 33 are charlie's refused and a blank-title updateIssue"
		transfer      = "GitHub still resolved a transferred issue's old number two seconds after the transfer, answering {number: 4}; the twin answers NOT_FOUND at once (docs/domain-issues.md believed it a transfer still under way). Whether the old number resolves for good, and what else it reads, isn't recorded"
	)
	return []Declared{
		{Cause: causeFlagged, Reason: flaggedWrites, Scenario: scIssuesGraphQL, Steps: []int{39, 40, 62, 63}},
		{Cause: causeFlagged, Reason: flaggedLists, Scenario: scIssuesGraphQL, Steps: []int{122, 123, 125, 126, 127, 128, 135, 136, 137}, Where: "body.data.repository.issues*"},
		{Cause: causePrunedWrite, Reason: pruned, Scenario: scIssuesGraphQL, Steps: []int{30, 33}, Where: "body.errors[*].locations[*]*", Kind: DivValue},
		{Cause: causeTransferLag, Reason: transfer, Scenario: scIssuesGraphQL, Steps: []int{165}, Where: "body.data.repository.issue|body.errors"},
		{Cause: causeNodeMessage, Reason: gqlNode, Scenario: scIssuesGraphQL, Steps: []int{69, 83}, Where: whereFirstMessage, Kind: DivValue},
		{Cause: causeNodeMessage, Reason: node, Scenario: scIssuesREST, Steps: []int{144, 484}, Where: whereFirstMessage, Kind: DivValue},
		{Cause: causeMilestoneLeftLate, Reason: left, Scenario: scIssuesREST, Where: "body.updated_at|body[*].updated_at|header last-modified", Kind: DivOrder, Request: "GET /repos/*/milestones*"},
	}
}
