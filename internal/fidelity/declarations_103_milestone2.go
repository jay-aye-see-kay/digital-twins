package fidelity

import "slices"

// Card 103: what card 050's blanket (causeM2, "milestone 2 not implemented
// yet") still covered once cards 089 to 102 had landed, each step declared
// under the cause an earlier card already found for the same values.

// m2HiddenCountSteps read admin's issue #3 (#9 in the second version) after
// its comments: its labels, its type and its sub-issue edits.
var m2HiddenCountSteps = []int{137, 139, 146, 477, 479, 486, 591, 592, 595} //nolint:gochecknoglobals // a constant list

// m2TypeListSteps list the repository's issues filtered by type (type=*
// and type=none, in both versions).
var m2TypeListSteps = []int{261, 262, 593, 594} //nolint:gochecknoglobals // a constant list

// m2BravoIssueSteps read bravo's issue #1 (#7) after its reactions and its
// assignments.
var m2BravoIssueSteps = slices.Concat(stepRange(320, 323), stepRange(647, 649)) //nolint:gochecknoglobals // a constant list

func milestone2CheckDeclarations() []Declared {
	const (
		count  = "these reads of admin's issue #3 (#9) carry its comments count, which GitHub reads 0, leaving admin's comments out of counts (card 094's cause, as at 098), where the twin counts the two of them"
		list   = "the repository's issues filtered by type: GitHub's lists left admin's bare issues out (card 093's cause), so the twin's type=* list holds one more and its type=none page starts with admin's newest issue where GitHub's starts with bravo's #1 (#7)"
		bravo  = "bravo's issue #1 (#7) read after its assignments: GitHub refused bravo assigning admin (card 091's cause), where the twin assigned admin"
		reacts = "bravo's issue #1 (#7) read after its reactions: GitHub reads them without admin's rocket, whose reactions it hides (card 096's cause), where the twin counts it"
	)
	return []Declared{
		{Cause: causeHiddenAccounts, Reason: count, Scenario: scIssuesREST, Steps: m2HiddenCountSteps, Where: whereComments, Kind: DivValue},
		{Cause: causeListHidden, Reason: list, Scenario: scIssuesREST, Steps: m2TypeListSteps, Where: WhereItems + "|header link|header etag"},
		{Cause: causeBravoRefused, Reason: bravo, Scenario: scIssuesREST, Steps: m2BravoIssueSteps, Where: whereAssignee},
		{Cause: causeHiddenReactions, Reason: reacts, Scenario: scIssuesREST, Steps: m2BravoIssueSteps, Where: "body.reactions*", Kind: DivValue},
	}
}
