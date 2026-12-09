package fidelity

// Card 100 implemented Issue.timelineItems: its steps in issues-graphql (150
// to 152) are left out of card 050's scenario-wide cause and compared. What
// is left of them is declared below.

func timelineDeclarations() []Declared {
	const closed = "GitHub refused bravo's close of admin's issue #3 (issues-rest 062 and 402 are the same write over REST, 404), so its timeline has bravo's close and reopen only, where the twin, which lets bravo close it, has admin's own close too (15:07:18) and the three more events that follow from it: itemTypes [CLOSED_EVENT, REOPENED_EVENT] counts 6 where GitHub counts 2, and has a next page of three where GitHub's one holds both"
	const stamp = "GitHub stamped some of issue #1's events after the write that caused them, where the twin stamps each at the write's Date: the labeled, mentioned and subscribed events of its creation (nodes 2 to 4: 15:06:20 and 15:06:21, the create's response 15:06:17 and bravo's refused assignment of admin 15:06:19), the type's addition (11: 15:07:03, the update's Date 15:07:01) and the unlabeled event of the deleted label (23: the twin stamps it at the delete's Date, 15:08:49, GitHub at 15:08:49 after the next write's; the same causes as issues-rest 207 and new-repos 74 and 75)"
	const where = "body.data.repository.issue.timelineItems.nodes[2].createdAt|body.data.repository.issue.timelineItems.nodes[3].createdAt|body.data.repository.issue.timelineItems.nodes[4].createdAt|body.data.repository.issue.timelineItems.nodes[11].createdAt|body.data.repository.issue.timelineItems.nodes[23].createdAt"
	return []Declared{
		{Cause: causeEventStamp, Reason: stamp, Scenario: scIssuesGraphQL, Steps: []int{150}, Where: where, Kind: DivOrder},
		{Cause: causeBravoRefused, Reason: closed, Scenario: scIssuesGraphQL, Steps: []int{151}, Where: "body.data.repository.issue.timelineItems.nodes[2]|body.data.repository.issue.timelineItems.totalCount|body.data.repository.issue.timelineItems.pageInfo*"},
	}
}
