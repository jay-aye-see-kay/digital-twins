package fidelity

// Card 111's divergences: the contents API's signed links, and a
// contents write taking a second on GitHub.

const (
	causeWriteSecond = "GitHub dates a contents write's commit a second before it answers"
	causeUnseenID    = "a noreply address holds an ID no answer of the scenario gave"
)

func contentsDeclarations() []Declared {
	const codeload = "GitHub signs a token into an archive's codeload redirect, and into a private repository's raw download_url, for the host that serves the bytes; canonical replay has no signing key, so it compares the URL without a token; normal clients follow local links (docs/domain-git.md#contents)"
	const pushed = "a contents write took about a second on GitHub: it dated its commit as the request arrived and answered, with pushed_at moved, a second later (push-lag 035: committed 04:04:39, answered 04:04:40; merge-gate 048: 04:02:03 and 04:02:04; pr-bumps 004 to 009 and new-repos 053 to 054: pushed_at strictly after the commit's date). The replay sends the write at the answer's second and the twin does it in one tick, so its commit is dated a second later than GitHub's, pushed_at equals that date, and the push reaches the pull request a second later (push-lag 037 still has the old head; merge-gate 050 is past the mergeable window GitHub was in)"
	const pushedAt = "body.base.repo.pushed_at|body.head.repo.pushed_at|body.pushed_at|body.data.repository.pushedAt"
	// The first exchange of each capture that shows pushed_at after a
	// contents write: only there. pushed_at out of order anywhere else, such
	// as on a read after a repository's creation, has another cause.
	afterWrite := []Declared{
		{Scenario: scPRBumps, Steps: []int{8}},
		{Scenario: scEdges, Steps: []int{5}},
		{Scenario: scMergeGate, Steps: []int{80}},
		{Scenario: scNewRepos, Steps: []int{54}},
		{Scenario: scReviewExtras, Steps: []int{5}},
	}
	out := make([]Declared, 0, 5+len(afterWrite))
	out = append(out,
		Declared{Cause: causeGitHubRandom, Reason: codeload, Scenario: scGitREST, Steps: []int{290, 291, 617, 618}, Where: "header location", Kind: DivValue},
		Declared{Cause: causeGitHubRandom, Reason: codeload, Scenario: "new-repos", Steps: []int{20, 21, 43, 44}, Where: "body.download_url|body[*].download_url", Kind: DivValue},
	)
	const unseen = "a contents write's author defaults to the caller's noreply address, which holds their database ID; merge-gate's answers never give ghtwin-admin's ID, so the normaliser can't make it a placeholder and GitHub's real ID is compared with the twin's (the twin's address has the same shape, from its own ID for the account)"
	out = append(out,
		Declared{Cause: causeUnseenID, Reason: unseen, Scenario: scMergeGate, Steps: []int{48, 79}, Where: "body.commit.author.email|body.commit.committer.email", Kind: DivValue},
		Declared{Cause: causeWriteSecond, Reason: pushed, Scenario: scPushLag, Steps: []int{37}, Where: "body.data.repository.pullRequest.*"},
		Declared{Cause: causeWriteSecond, Reason: pushed, Scenario: scMergeGate, Steps: []int{50}, Where: "body.data.repository.pullRequest.*"},
	)
	for _, at := range afterWrite {
		out = append(out, Declared{Cause: causeWriteSecond, Reason: pushed, Scenario: at.Scenario, Steps: at.Steps, Where: pushedAt, Kind: DivOrder})
	}
	return out
}
