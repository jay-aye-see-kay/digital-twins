package fidelity

// Card 096 implemented an issue's or pull request's assignees and its
// reactions, and who can be assigned, over REST and GraphQL: their steps in
// issues-rest and issues-graphql are left out of card 050's scenario-wide
// cause and compared, as are the assignee and reaction writes of pr-bumps,
// which the lab no longer tells (WriteEffects). What is left of them is
// declared below.

// peopleRESTSteps are issues-rest's assignee and reaction steps, in both
// versions: the lists and checks of who can be assigned, the adds and
// removes, the reactions on an issue and on a comment, and the reads of both.
var peopleRESTSteps = append(append(append( //nolint:gochecknoglobals // a constant list
	stepRange(168, 183), stepRange(185, 205)...), stepRange(508, 523)...), stepRange(525, 543)...)

// peopleRequests are the requests of card 096's operations, wherever a
// scenario sends them: who can be assigned, an issue's assignees, and the
// reactions on an issue and on a comment.
const peopleRequests = "* /repos/*/assignees*|* /repos/*/issues/*/assignees*|* /repos/*/issues/*/reactions*|* /repos/*/issues/comments/*/reactions*"

// causeHiddenReactions is GitHub hiding flagged accounts' reactions.
// causeStampSkew is the second between a comment's created_at and its
// issue's updated_at, which the replay's stamping loses.
const (
	causeHiddenReactions = "GitHub hides the reactions of the accounts it flagged from every reader, and leaves them out of counts"
	causeHiddenAssignee  = "GitHub hides the assignment of the account it looks to have flagged (admin) from every reader but itself"
	causeStampSkew       = "GitHub stamped a comment's created_at a second before its response's Date and its issue's updated_at at the Date, where the replay stamps both at the Date"
)

func peopleDeclarations() []Declared {
	const (
		hidden   = "GitHub left out the reactions of ghtwin-charlie, which is flagged (its issue was a 404 to others, issues-rest 020), and of ghtwin-admin, which looks flagged too (its comments were hidden the same way, card 094), from every list and count, admin's own included: after bravo's +1, charlie's heart and admin's rocket on an issue, the reactions list, its per_page=1 pages and the issue's rollup held bravo's alone (192 to 195, 532 to 534), as did the comment's after bravo's laugh and admin's hooray (203, 204, 542); a filter for the hidden heart listed nothing, so an anonymous read's ETag was the strong one of an empty list (194). In issues-graphql charlie's heart and the count it adds were left out of the payloads of 93, and of the count 96 left (admin saw its own rocket, 94). The twin lists and counts every reaction of a reader's repository. Nothing to fix: no account can be made to test it (docs/test-org.md names charlie only)"
		bravo    = "GitHub refused bravo, who has write, assigning admin (422, issues-rest 040 and 380) and answers its check of admin against an issue 404 \"User cannot be assigned to this issue.\" (174 and 514), where the twin assigns admin and answers 204. No capture shows why (admin's account looks flagged, card 094; a block, a hidden rule?); the issue reads after the assignment the twin made show admin as the assignee of bravo's issue 1 and 7 (192, 532), where GitHub's is bravo (backlog: issue-write-unknowns)"
		count    = "GitHub's comments count on an issue left out the comments of ghtwin-admin (card 094's cause): 1, where the twin counts both of bravo's and admin's, in the reads and the answers of the assignee writes"
		assigned = "bravo's updateIssue assigned admin to issue #1 (26, answered with admin as the assignee, and 27 and 28 after it), and admin's own read of the issue still lists admin (142), but bravo's and charlie's reads list no assignee (143, 144), as GitHub hides admin's comments and reactions from others (cards 094 and 096). The twin lists the assignee to every viewer who can read the issue"
		stamp    = "bravo's comment on issue 7 (474) was created at 15:23:21 by GitHub's own stamp, which is a second before its response's Date, 15:23:22; the issue's updated_at, read at 532, is 15:23:22. The replay stamps the comment at the Date, so the twin's created_at and updated_at are the same second, where GitHub's differ. Sub-second timing the captures don't pin down (as the milestone's, card 095)"
	)
	hiddenItems := WhereItems + "|header link|header etag|body.reactions*"
	return []Declared{
		{Cause: causeHiddenReactions, Reason: hidden, Scenario: scIssuesREST, Steps: []int{192, 193, 194, 195, 196, 203, 204, 532, 533, 534, 535, 542}, Where: hiddenItems},
		{Cause: causeHiddenReactions, Reason: hidden, Scenario: scIssuesGraphQL, Steps: []int{93, 96}, Where: "body.data.addReaction*|body.data.removeReaction*"},
		{Cause: causeBravoRefused, Reason: bravo, Scenario: scIssuesREST, Steps: []int{174, 514}},
		{Cause: causeBravoRefused, Reason: bravo, Scenario: scIssuesREST, Steps: []int{192, 532}, Where: whereAssignee},
		{Cause: causeHiddenAccounts, Reason: count, Scenario: scIssuesREST, Steps: []int{176, 177, 178, 179, 183, 516, 517, 518, 519, 523}, Where: "body.comments", Kind: DivValue},
		{Cause: causeHiddenAssignee, Reason: assigned, Scenario: scIssuesGraphQL, Steps: []int{143, 144}, Where: "body.data.repository.issue.assignees*"},
		{Cause: causeStampSkew, Reason: stamp, Scenario: scIssuesREST, Steps: []int{532}, Where: "body.updated_at", Kind: DivOrder},
		{Cause: causeNodeMessage, Reason: "a NOT_FOUND names the node, with the twin's own node ID (088: admin adding the flagged charlie), and a refused variable echoes the value it was given, subject ID included (095); the normaliser replaces node IDs under id keys, not inside messages or an error's value (backlog: normalise-ids-in-messages)", Scenario: scIssuesGraphQL, Steps: []int{88}, Where: whereFirstMessage, Kind: DivValue},
		{Cause: causeNodeMessage, Reason: "a refused variable echoes the value it was given, subject ID included (095); the normaliser replaces node IDs under id keys, not inside an error's value (backlog: normalise-ids-in-messages)", Scenario: scIssuesGraphQL, Steps: []int{95}, Where: "body.errors[0].extensions.value.subjectId", Kind: DivValue},
	}
}
