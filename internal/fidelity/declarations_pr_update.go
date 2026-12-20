package fidelity

// pulls/update (milestone 4) made the recorded PATCHes of a pull request the
// twin's own: their answers, and the reads after them, are compared. What is
// left is the second GitHub takes over the write.

// causePullWriteSecond is GitHub dating a pull request PATCH a second before
// its response's Date, where the replay sends it at the Date.
const causePullWriteSecond = "GitHub dates a pull request PATCH a second before it answers"

func pullUpdateDeclarations() []Declared {
	const (
		second    = "GitHub stamped each recorded close and reopen a second before its response's Date (ties 067, 069, 071: closed_at 04:02:10, :12, :14, answered :11, :13, :15; pr-bumps 367 and 375: 03:53:19 and :27, answered :20 and :28), as the contents writes are (causeWriteSecond). The replay sends the PATCH at the Date, so the twin's closed_at and updated_at are a second later than GitHub's: in ties 071 GitHub's close shares a second with the branch deletion answered just before it (070, base.repo.pushed_at 04:02:14), where the twin's is a second after it. Nothing to fix in the twin: the replay's clock"
		mergeable = "the reopen's mergeable window (null for MergeableDelay after a change, docs/consistency.md) starts at the twin's stamp, a second after GitHub's (pr-bumps 375: reopened 03:53:27, answered :28), so the read at 03:53:30 (377) is still in the twin's window where GitHub's had closed: mergeable null, mergeable_state unknown, merge_commit_sha null and rebaseable null for one read; 378 and 379 match"
	)
	return []Declared{
		{Cause: causePullWriteSecond, Reason: second, Scenario: scTies, Steps: []int{71}, Where: "body.closed_at|body.updated_at", Kind: DivOrder},
		{Cause: causePullWriteSecond, Reason: mergeable, Scenario: scPRBumps, Steps: []int{377}, Where: "body.mergeable|body.mergeable_state|body.merge_commit_sha|body.rebaseable"},
	}
}
