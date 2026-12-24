package ids

import "github.com/jay-aye-see-kay/digital-twins/internal/msgpack"

// Node ID prefixes of an issue's events (card 099), one per kind of event.
// Captured (issues-rest 207 to 220, 545 to 556; merge-ok 31 to 74; new-repos
// 74 and 75): CE, REE, LE, UNLE, MIE, DEME, AE, UNE, LOE, UNLOE, RTE, MEE, SE,
// UE, CDE, ICPE, ICUPE, ITAE, ITRE, BBAE, BBRE, BAE, BRE, SIAE, SIRE, PIAE,
// PIRE and ME. Believed (GraphQL's names for the same events, no capture
// lists them): ITCE, PE, UPE, RRE, RRRE, RFRE, CTDE, HRDE and RDE, and card
// 128's BRCE, HRFPE and BRFPE, card 133c's ABCSE, and card 222's AMEE, ASEE,
// AREE and AMDE, and card 256's ATMQE and RFMQE.
const (
	EventClosed               Kind = "CE"
	EventReopened             Kind = "REE"
	EventLabeled              Kind = "LE"
	EventUnlabeled            Kind = "UNLE"
	EventMilestoned           Kind = "MIE"
	EventDemilestoned         Kind = "DEME"
	EventAssigned             Kind = "AE"
	EventUnassigned           Kind = "UNE"
	EventLocked               Kind = "LOE"
	EventUnlocked             Kind = "UNLOE"
	EventRenamed              Kind = "RTE"
	EventMentioned            Kind = "MEE"
	EventSubscribed           Kind = "SE"
	EventUnsubscribed         Kind = "UE"
	EventCommentDeleted       Kind = "CDE"
	EventCommentPinned        Kind = "ICPE"
	EventCommentUnpinned      Kind = "ICUPE"
	EventTypeAdded            Kind = "ITAE"
	EventTypeChanged          Kind = "ITCE"
	EventTypeRemoved          Kind = "ITRE"
	EventBlockedByAdded       Kind = "BBAE"
	EventBlockedByRemoved     Kind = "BBRE"
	EventBlockingAdded        Kind = "BAE"
	EventBlockingRemoved      Kind = "BRE"
	EventSubIssueAdded        Kind = "SIAE"
	EventSubIssueRemoved      Kind = "SIRE"
	EventParentIssueAdded     Kind = "PIAE"
	EventParentIssueRemoved   Kind = "PIRE"
	EventMerged               Kind = "ME"
	EventPinned               Kind = "PE"
	EventUnpinned             Kind = "UPE"
	EventReviewRequested      Kind = "RRE"
	EventReviewRequestRemoved Kind = "RRRE"
	EventReadyForReview       Kind = "RFRE"
	EventConvertToDraft       Kind = "CTDE"
	EventHeadRefDeleted       Kind = "HRDE"
	EventReviewDismissed      Kind = "RDE"
	// EventBaseRefChanged and the force pushes are card 128's, believed:
	// the initials of GraphQL's type names, as the others are.
	EventBaseRefChanged     Kind = "BRCE"
	EventHeadRefForcePushed Kind = "HRFPE"
	EventBaseRefForcePushed Kind = "BRFPE"
	// EventAutomaticBaseChangeSucceeded is card 133c's, believed likewise.
	EventAutomaticBaseChangeSucceeded Kind = "ABCSE"
	// EventAutoMergeEnabled and the three after it are card 222's, believed likewise.
	EventAutoMergeEnabled  Kind = "AMEE"
	EventAutoSquashEnabled Kind = "ASEE"
	EventAutoRebaseEnabled Kind = "AREE"
	EventAutoMergeDisabled Kind = "AMDE"
	// EventAddedToMergeQueue and the next are card 256's, believed likewise.
	EventAddedToMergeQueue     Kind = "ATMQE"
	EventRemovedFromMergeQueue Kind = "RFMQE"
)

// NodeEvent is an issue event's node ID: the kind's prefix and the
// MessagePack array [0, repositoryID, issueID, eventID] (captured: every
// event of issues-rest decodes so, the issue's ID being the issue's database
// ID, a pull request's issue facet's included).
func NodeEvent(kind Kind, repoID, issueID, eventID int64) string {
	return nodeIn(kind, msgpack.Array4, 0, repoID, issueID, eventID)
}

// EventBase is added to an issue event's ID so that it is never an ID of
// another kind: the bijection the replay checks (docs/fidelity.md) is across
// kinds, and ids.Child gives a pull request's issue and an event the same
// number. Events keep the order of their causes.
const EventBase int64 = 1 << 40

// EventID is the database ID of the i'th event (from 1) of the cause with
// the given sequence, below ChildrenPerSequence of them.
func EventID(seq int64, i int) int64 { return EventBase + Child(seq, i) }
