package fidelity

// pulls/create (milestone 4) made the recorded POSTs of a pull request the
// twin's own: their answers, and the reads after them, are compared. What is
// left is the time GitHub takes over the write.

// causePullOpenLate is GitHub dating a pull request's opening before its
// response's Date, where the replay sends it at the Date.
const causePullOpenLate = "GitHub dates a pull request's opening up to two seconds before it answers"

func pullCreateDeclarations() []Declared {
	const (
		window = "GitHub stamped each recorded opening as the request arrived and answered up to two seconds later (pr-bumps 008: created_at 03:47:45, answered :47; merge-gate 007: 04:01:26, answered :27; the other 201s 0 to 2 s). The replay sends the POST at the Date, so the twin's pull request is created, and its mergeable window (null for MergeableDelay after a change, docs/consistency.md) starts, later than GitHub's: the first read after the window GitHub was past (pr-bumps 010 at 03:47:49; merge-gate 009 at 04:01:29) is still in the twin's, mergeable null, mergeable_state unknown, merge_commit_sha null and rebaseable null (GraphQL: UNKNOWN and no potentialMergeCommit) for one read; the next reads match. Nothing to fix in the twin: the replay's clock, as causePullWriteSecond"
		shape  = "graphql-shape 008 opened #15 at 12:11:31 and answered at :32; 009, alpha asking bravo and the team at :34 (pulls/request-reviewers, milestone 4), is 3 s after GitHub's opening, past its mergeable window, so its pull-request-simple has the test merge's merge_commit_sha, and 2 s after the twin's, still in it, so the twin's is null. Nothing to fix in the twin: the replay's clock, as the reads above"
		pushed = "merge-ok 062 is pull request #5's opening, answered with base.repo and head.repo as they are: pushed_at is the contents write's, a second after its commit on GitHub (061: committed 04:06:31, pushed 04:06:32) and the same second in the twin, which makes the write at the answer's second (causeWriteSecond's rule, seen here once the opening is compared)"
	)
	return []Declared{
		{Cause: causePullOpenLate, Reason: window, Scenario: scPRBumps, Steps: []int{10}, Where: "body.mergeable|body.mergeable_state|body.merge_commit_sha|body.rebaseable"},
		{Cause: causePullOpenLate, Reason: shape, Scenario: scGraphQLShape, Steps: []int{9}, Where: "body.merge_commit_sha"},
		{Cause: causePullOpenLate, Reason: window, Scenario: scMergeGate, Steps: []int{9}, Where: "body.data.repository.pullRequest.mergeable|body.data.repository.pullRequest.mergeStateStatus|body.data.repository.pullRequest.potentialMergeCommit"},
		{Cause: causeWriteSecond, Reason: pushed, Scenario: scMergeOK, Steps: []int{62}, Where: "body.base.repo.pushed_at|body.head.repo.pushed_at", Kind: DivOrder},
	}
}
