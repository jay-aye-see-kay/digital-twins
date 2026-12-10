package fidelity

// Card 101 implemented the rest of Issue's fields (what the viewer can do,
// the thread subscription, the participants, the rendered body): their
// selections are in issues-graphql's creates, updates, closes and reads. What
// differs from GitHub there is a consequence of causes declared already (the
// flagged ghtwin-charlie, and ghtwin-admin, whose content GitHub hides from
// the others), and is declared below, narrowly.

func fieldDeclarations() []Declared {
	const (
		author   = "GitHub left the flagged ghtwin-charlie unsubscribed from the issue it had just opened (step 012: createIssue's viewerSubscription is UNSUBSCRIBED), where every other author read SUBSCRIBED; the twin doesn't model a flagged account, so subscribes its author as it does anyone's"
		viaAdmin = "admin's reopen of charlie's issue (41) is refused by GitHub, which hides the flagged account's issue from everyone else, and done by the twin, which makes admin a participant of it: charlie's close of its own issue (43) counts 1 participant on GitHub (charlie) and 2 on the twin"
		hidden   = "GitHub hides what ghtwin-admin did on issue #1 from bravo and charlie (admin's account looks flagged too: card 094), so they read 1 participant (bravo, the author) where admin's own read (142) counted 2; the twin shows every participant of an issue the viewer can read"
	)
	return []Declared{
		{Cause: causeFlagged, Reason: author, Scenario: scIssuesGraphQL, Steps: []int{12}, Where: "body.data.createIssue.issue.viewerSubscription", Kind: DivValue},
		{Cause: causeFlagged, Reason: viaAdmin, Scenario: scIssuesGraphQL, Steps: []int{43}, Where: "body.data.closeIssue.issue.participants.totalCount", Kind: DivValue},
		{Cause: causeHiddenAccounts, Reason: hidden, Scenario: scIssuesGraphQL, Steps: []int{143, 144}, Where: "body.data.repository.issue.participants.totalCount", Kind: DivValue},
	}
}
