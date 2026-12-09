package fidelity

import "slices"

// Card 094 implemented issue comments: posted, edited, deleted, pinned and
// minimized, over REST and GraphQL. Their steps in issues-rest and
// issues-graphql are left out of card 050's scenario-wide cause and
// compared, as are the comment creates, edits and deletes of ties, pr-bumps
// and edges, which the lab no longer tells (WriteEffects).

// issueCommentRESTSteps are issues-rest's comment steps, in both versions:
// the creates (on a locked issue as a collaborator and a non-collaborator),
// the reads, edits, pins and deletes, the lists, and the issue reads that
// count them. Reactions on a comment (201 to 205, 540 to 543) are card 096's.
var issueCommentRESTSteps = slices.Concat( //nolint:gochecknoglobals // a constant list
	stepRange(77, 78), stepRange(92, 134), stepRange(417, 418), stepRange(432, 474),
)

const wherePin = "body[*].pin|body.pin"

const (
	// causePinRollout is GitHub starting to send pin on issue comment reads
	// between the captures.
	causePinRollout = "GitHub sent pin on an issue comment's create answers only, until 2026-12-03"
	// causeParallelArrival is the order GitHub numbered requests sent in
	// parallel.
	causeParallelArrival = "GitHub numbered comments sent in parallel in an arrival order the capture doesn't record"
	// causeHiddenAccounts is GitHub showing the content of accounts it
	// flagged to nobody but themselves.
	causeHiddenAccounts = "GitHub hides the comments of the accounts it flagged from everyone else, and leaves them out of counts"
	// causeCommentBump is what moved a plain issue's updated_at.
	causeCommentBump = "GitHub's plain issue updated_at didn't move for a comment's edit or delete where the twin's did"
)

func issueCommentDeclarations() []Declared {
	const (
		pin  = "GitHub's issue comments carried pin (null, or the pin's pinned_at and pinned_by) on a create's answer in every capture, but on a read, an edit or a list only from the captures of 2026-12-03 (media-types' lists have none, issues-rest's every one has): GitHub rolled it out to the default representation in between. The twin sends it always, as the newest captures show; the older captures' reads and edits lack it (card 094)"
		race = "the captures' comments were sent in parallel (ties: five at once, edges: 101 in batches of ten) and GitHub numbered them in the order they arrived, which a capture records only through the later lists. The replay sends each in step order, so the twin's IDs, and the order of its same-second comments, follow the steps: every later list holds the same comments in another order, and each create's created_at lands in another second than GitHub's same-second batch. The lab used to tell these comments in GitHub's order (read from the lists); a sent write can't know it (backlog: replay-parallel-arrival)"
	)
	const (
		hidden = "GitHub's comment lists and counts left out the comments of ghtwin-charlie, which is flagged (its issue was a 404 to others, issues-rest 020), and of ghtwin-admin: bravo and the anonymous reader (123, 124, 463, 464) saw only bravo's comments, charlie (112, 452) saw bravo's and its own, admin (111, 118, 451) saw bravo's and its own (never charlie's), and an issue's comments count (98, 104, 131, 259) counted bravo's only. So admin's account looks flagged too, though nothing says so (docs/test-org.md names charlie only). The twin shows every comment of a repository the viewer can read and counts them all, so each list holds comments GitHub's lacks, and every item after the first difference is another comment's; what does compare is every status, header and error. Nothing to fix: no account can be made to test it (card 094)"
		bump   = "on a plain issue GitHub's updated_at moved for a comment's creation (issues-rest 093, 098, 104) and for admin's own edit (106, read at 131), but not for bravo's edit of its own comment (103, read at 104) nor for bravo's delete of admin's (129, read at 131); the twin bumps for the edit and the delete, as a pull request's do (captured: pr-bumps). A late bump (consistency.md) would fit the reads a second or two after, or the issue's author causing none; no capture tells them apart (backlog: issue-write-unknowns)"
		bravo  = "GitHub refused bravo, who has write, a second comment on admin's closed issue (422 \"Could not resolve to a node with the global id of 'I_...'\", issues-rest 097 and 437), where the twin accepts it; the issue then shows the one comment fewer and no bump from it (card 091's cause, backlog: issue-write-unknowns). The reads of bravo's issue after the assignments the twin made (card 091's) show its assignee too"
	)
	hiddenLists := []int{111, 112, 114, 118, 119, 120, 121, 123, 124, 451, 452, 454, 458, 459, 460, 461, 463, 464}
	issueReads := []int{98, 104, 131, 259, 260, 263, 438, 444, 471}
	listItems := "body[*].id|body[*].node_id|body[*].html_url|body[*].url|body[*].reactions.url|body[*].body|body[*].issue_url|body[*].created_at|body[*].updated_at|body[*]"
	gqlItems := "body.data.repository.pullRequest.comments.nodes[*].databaseId|body.data.repository.pullRequest.comments.nodes[*].body|body.data.repository.pullRequest.comments.nodes[*].createdAt|body.data.repository.pullRequest.comments.nodes[*].updatedAt|body.data.repository.pullRequest.comments.nodes[*]|body.data.repository.pullRequest.comments.edges[*].node.databaseId|body.data.repository.pullRequest.comments.edges[*].node.body|body.data.repository.pullRequest.comments.edges[*]"
	return []Declared{
		{Cause: causePinRollout, Reason: pin, Scenario: scTies, Where: wherePin, Kind: DivExtra},
		{Cause: causePinRollout, Reason: pin, Scenario: scPRBumps, Where: wherePin, Kind: DivExtra},
		{Cause: causePinRollout, Reason: pin, Scenario: scEdges, Where: wherePin, Kind: DivExtra},
		{Cause: causePinRollout, Reason: pin, Scenario: scScopes, Where: wherePin, Kind: DivExtra},
		{Cause: causePinRollout, Reason: pin, Scenario: scMediaTypes, Where: wherePin, Kind: DivExtra},
		{Cause: causeHiddenAccounts, Reason: hidden, Scenario: scIssuesREST, Steps: hiddenLists, Where: WhereItems + "|header link|header etag"},
		{Cause: causeHiddenAccounts, Reason: hidden, Scenario: scIssuesREST, Steps: issueReads, Where: "body.comments", Kind: DivValue},
		{Cause: causeBravoRefused, Reason: bravo, Scenario: scIssuesREST, Steps: []int{97, 437}},
		{Cause: causeBravoRefused, Reason: bravo, Scenario: scIssuesREST, Steps: []int{98, 438}, Where: whereUpdated, Kind: DivOrder},
		{Cause: causeBravoRefused, Reason: bravo, Scenario: scIssuesREST, Steps: []int{93, 104, 131, 433, 444, 471}, Where: whereAssignee},
		{Cause: causeCommentBump, Reason: bump, Scenario: scIssuesREST, Steps: []int{104, 131, 471}, Where: whereUpdated, Kind: DivOrder},
		{Cause: causeParallelArrival, Reason: race, Scenario: scTies, Where: listItems + "|" + gqlItems},
		{Cause: causeParallelArrival, Reason: race, Scenario: scEdges, Where: listItems + "|body.created_at|body.updated_at|" + gqlItems},
	}
}
