package fidelity

// Card 032 modelled the push lag (push_visibility_delay, docs/consistency.md):
// a push reaches its pull requests 2 s after it, and mergeable reads null for
// a second after that. What is left is the mergeable window, which varies
// from push to push on GitHub, and reads that fell inside a second the twin
// can't split.

func pushLagDeclarations() []Declared {
	const (
		window = "after a push reached the pull request GitHub's mergeable read null for about a second in push-lag, pr-bumps' contents push and merge-gate, which is the lab's mergeable_push_delay of 1 s (docs/consistency.md); here it was still null later: 4 s after pr-bumps' Git Data pushes (172, 181) and 6 s after review-decision's (057, 106). mergeable_state, merge_commit_sha, rebaseable (card 136), mergeStateStatus and potentialMergeCommit move with it"
		second = "the read fell in the second the push reached the pull request or its mergeable flipped: merge-gate's GraphQL read (081) had UNKNOWN in the second its REST read (080) still had the old value, and REST had null a second after the other base move's window (051). The twin's whole-second clock puts each change at a second's start"
		lazy   = "push-lag's first read of #9 (009), 18 s after it opened and a second after the push, had mergeable null with the old head, which no later push showed (021 and 036 had the old value); believed: GitHub works mergeable out when it is first asked for, and nobody had asked since the open"
	)
	const (
		rest  = "body.mergeable|body.mergeable_state|body.merge_commit_sha|body.rebaseable"
		graph = "body.data.repository.pullRequest.mergeable|body.data.repository.pullRequest.mergeStateStatus|body.data.repository.pullRequest.potentialMergeCommit"
	)
	return []Declared{
		{Cause: causeMergeable, Reason: window, Scenario: scPRBumps, Steps: []int{172, 181}, Where: graph},
		{Cause: causeMergeable, Reason: window, Scenario: scReviewDecision, Steps: []int{57, 106}, Where: rest},
		{Cause: causeMergeable, Reason: second, Scenario: scMergeGate, Steps: []int{51, 81}, Where: rest + "|" + graph},
		{Cause: causeMergeable, Reason: lazy, Scenario: scPushLag, Steps: []int{9}, Where: rest},
	}
}
