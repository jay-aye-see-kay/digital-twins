package fidelity

// Card 099 implemented an issue's events and timeline and a repository's
// events over REST: their steps in issues-rest are left out of card 050's
// scenario-wide cause and compared. What is left of them is declared below.

// eventRESTSteps are issues-rest's reads of events and timelines, in both
// versions: the repository's list, a single event, each issue's list and its
// timeline, and their 404s.
var eventRESTSteps = append(stepRange(207, 220), stepRange(545, 556)...) //nolint:gochecknoglobals // a constant list

// The causes of what is left of card 099's steps.
const (
	causeEventsOff    = "GitHub's events lists hold events the twin's causes don't make, and lack one: an extra assignment and close from bravo's refused writes, and admin's unsubscribed with no request that caused it"
	causeEventsHidden = "GitHub left admin's events out of the lists charlie and the anonymous reader read, though bravo's repository list had them"
	causeEventStamp   = "GitHub stamps an event after the write that caused it: an assignment's a second after the issue's updated_at, where the replay stamps both at the write's Date"
)

func eventDeclarations() []Declared {
	const (
		off    = "the lists of issue #1's (and #7's) events and of the repository's differ from GitHub's by four events, so every item after the first difference is another event's, and a page read after one inherits the IDs it bound: the twin has bravo's assignment of admin and its unassignment of bravo (040 and 380, which GitHub refused, 422: card 096's cause) and bravo's close of admin's issue #6 (#12: 062 and 402, refused with a 404: card 091's cause), and GitHub has an unsubscribed event by admin on #1 (#7) at the second after charlie's retitle, which no request of the capture explains (an unsubscribe is card 101's cause, and the twin has none to make here); and GitHub made mentioned after the first label of the issue bravo opened, where the twin writes it after the last (the labels, mention and subscription were made over 3 s after the create's response). What does compare is every other status, header and error"
		hidden = "GitHub left every event admin caused out of the list charlie and the anonymous reader read of issue #3 (#9), and of an assignment of admin, though bravo's list of the repository's events had them (211, 548) and admin's own: only the assignment of bravo and its removal were listed. Admin's account looks flagged (card 094) but bravo saw its events, so no rule of the twin gives this. The twin lists every event of an issue the viewer can read, so each list holds events GitHub's lacks"
		stamp  = "GitHub stamped the events of the assignment (176 and 516) a second after the issue's updated_at, the Date of the response, where the replay stamps the events at the Date"
		label  = "GitHub stamped the labeled events of the issue new-repos opened with two labels after its creation (04:04:45), and had not written the unlabeled event of the label deleted at 04:04:50 when the events were read a second later (it was in the timeline a second after that), where the twin writes them all at the write's Date"
		count  = "GitHub counts the comments of an issue an event carries as it counts them everywhere (card 094's cause): bravo's only, 0 on issue #3, where the twin counts admin's comment too"
	)
	off1 := []int{211, 212, 214, 216, 218, 548, 549, 551, 553, 554}
	return []Declared{
		{Cause: causeEventsOff, Reason: off, Scenario: scIssuesREST, Steps: off1, Where: WhereItems + "|header link|header etag"},
		{Cause: causeEventsHidden, Reason: hidden, Scenario: scIssuesREST, Steps: []int{213, 217, 550}, Where: WhereItems + "|header link|header etag"},
		{Cause: causeEventStamp, Reason: stamp, Scenario: scIssuesREST, Steps: []int{207, 545}, Where: "body[*].created_at", Kind: DivOrder},
		{Cause: causeEventStamp, Reason: label, Scenario: scNewRepos, Steps: []int{74, 75}, Where: "body[*].created_at", Kind: DivOrder},
		{Cause: causeEventStamp, Reason: label, Scenario: scNewRepos, Steps: []int{74}, Where: "body[3]", Kind: DivExtra},
		{Cause: causeHiddenAccounts, Reason: count, Scenario: scIssuesREST, Steps: []int{207, 208, 545, 546}, Where: "body[*].issue.comments|body.issue.comments", Kind: DivValue},
	}
}
