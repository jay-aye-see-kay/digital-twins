package fidelity

// Card 042's divergences (the media-types capture), by root cause. Where
// GitHub's answer differs from the twin's only because of what the twin
// doesn't model, it's declared here; the rest were fixed.

const (
	causeCommitOffset = "commit dates carry a UTC offset on GitHub that the twin doesn't model"
	causeVersionMedia = "GitHub's version error under a diff or patch Accept is the media layer's bare message"
)

func mediaTypesDeclarations() []Declared {
	const (
		offset   = "the commits of #8, #9 and sandbox-b #3 and #4 were made through the Git Data and contents APIs with a +11:00 offset in their dates, which a patch's Date lines (and the commits' SHAs) carry; the twin writes every commit date in UTC, so the patch differs on those lines only (backlog: commit-date-offsets)"
		version  = "with a diff Accept, GitHub's 400 for an unsupported X-GitHub-Api-Version is {\"message\": <the text>} with no Bad Request, errors, documentation_url or status, and the text lists \"2026-03-10\" (most recent), and \"2022-11-28\" with a comma; without it (the reads capture) the body is the twin's. Only this one answer was captured (backlog: rest-media-type-extras)"
		clientID = "GitHub keeps X-OAuth-Client-Id (twice) on a 304 of a diff; the twin never sends it on a 304 (docs/server.md)"
		budgets  = "the lab's personas spend GitHub's budgets outside the capture (docs/rate-limits.md)"
	)
	return []Declared{
		{Cause: causeCommitOffset, Reason: offset, Scenario: scMediaTypes, Steps: []int{9, 13, 17, 21}, Where: "body", Kind: DivValue},
		{Cause: causeVersionMedia, Reason: version, Scenario: scMediaTypes, Steps: []int{44}},
		{Cause: causeClientID, Reason: clientID, Scenario: scMediaTypes, Steps: []int{33, 34}, Where: whereClientID, Kind: DivMissing},
		{Cause: causeBudgets, Reason: budgets, Scenario: scMediaTypes, Steps: []int{63}, Where: whereBudgets, Kind: DivValue},
	}
}
