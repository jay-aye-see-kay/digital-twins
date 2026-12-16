package fidelity

// Card 116 read review-extras' pull request again on 2026-12-16, after
// GitHub flagged ghtwin-admin (2026-12-13, docs/test-org.md). Everything the
// lab tells matched but admin's reviews, which GitHub now hides.

func prMetadataDeclarations() []Declared {
	const hidden = "GitHub flagged ghtwin-admin on 2026-12-13 (docs/test-org.md), and on 2026-12-16 alpha's read of sandbox-a #10 left out admin's two single-comment reviews and their file and multi-line comments (review-extras 038 and 052, seen by alpha at 112): reviews.totalCount 2, not 4, only bravo's COMMENTED and DISMISSED reviews, the same IDs as before. The twin doesn't model a flagged account and shows all four, so the list is 2 longer and its second item is admin's where GitHub's is bravo's dismissed review; every value of bravo's two reviews and comment compares. Nothing to fix: the flag is GitHub's, and no account can be made to test it (card 116)"
	return []Declared{
		{Cause: causeHiddenAccounts, Reason: hidden, Scenario: scPRMetadata, Steps: []int{2}, Where: "body.data.repository.pullRequest.reviews.nodes*|body.data.repository.pullRequest.reviews.totalCount"},
	}
}
