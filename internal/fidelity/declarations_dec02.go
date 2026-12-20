package fidelity

// dec02Declarations are the 2026-12-02 captures' divergences whose causes
// earlier scenarios already declared and nothing will fix, and those outside
// the twin's domains. Each card's own are in declarations_0NN_*.go.

func dec02Declarations() []Declared {
	const (
		weak      = "a token's ETag is strong on GitHub but for a non-empty pulls/list, and this issues/get read was weak, streamed without a Content-Length, where 317 others were strong; no rule tells it apart (docs/rate-limits.md#conditional-requests-observed)"
		labelLag  = "new-repos deletes the label capture from issue #1 at 04:04:48; GitHub's delayed bump was readable at 04:04:50 as 04:04:49, where the lab's updated_at_delay (10 s) holds the twin's back past the read, as for pr-bumps' pull request (card 033's causeLabelBumpLag; plain issue #1 is told since card 089)"
		mergeable = "GitHub's mergeable was still null 8 s after the fork's second push (04:13:04); in the lab the push reaches #11 2 s later and mergeable is known a second after that, by the 04:13:12 read (cards 023 and 032: the window varies); rebaseable is null with it (card 136)"
	)
	const etag = "header etag"
	return []Declared{
		{Cause: causeWeakETag, Reason: weak, Scenario: scReviewExtras, Steps: []int{74}, Where: etag, Kind: DivFormat},
		{Cause: causeMergeable, Reason: mergeable, Scenario: scForks, Steps: []int{38}, Where: WhereMergeable + "|body.rebaseable", Kind: DivType},
		{Cause: causeLabelBumpLag, Reason: labelLag, Scenario: scNewRepos, Steps: []int{73}, Where: whereUpdated, Kind: DivOrder},
	}
}
