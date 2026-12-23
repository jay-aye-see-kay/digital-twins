package fidelity

import "slices"

// Card 051's captures (milestone 3: the git database). The cards that
// implemented milestone 3 (106 to 114) narrowed a scenario-wide blanket step
// by step; card 115 removed it, and what is left is declared here by its
// root causes. The verification of commits GitHub signed and their web-flow
// and outside committers are card 109's (declarations_109_commits.go).

const (
	causeBranchProtection = "updates and deletions of a protected branch are not refused yet (card 173)"
	causeContributorsLag  = "GitHub computes a repository's contributors in the background"
	causeRepoBumpUnknown  = "GitHub moved git-rest's repository updated_at at the end of [a], by a write the capture can't single out"
)

func milestone3Declarations() []Declared {
	const (
		updates    = "git-rest's branch has the rule GitHub had (252 and 579), but the refs API doesn't ask about it yet, so GitHub's refusals of a ref update and a deletion are the twin's successes. The deletion (258 and 585) takes the branch, so what follows in each pass (a refused contents write, the rule put with enforce_admins off, an admin's contents write past it, the rule and the branch removed) finds no branch"
		lag        = "GitHub listed no contributors for git-rest's repositories minutes after their commits, with no Last-Modified: the list is computed in the background (believed: GitHub's docs on repository statistics). The twin lists them from the commits at once, as GitHub does once computed"
		bump       = "GitHub's [b] reads carry a Last-Modified of 15:40:43, the repository's updated_at, which moved between [a]'s last merge (337, 15:40:40) and its last ref deletions (338 to 341, from 15:40:42); the twin moves updated_at for none of them. No read between the writes says which moved it (a git-rest recapture with one, card 051 part 2)"
		signedData = "GitHub signs the commits it makes (a repository's initial commit, a web merge) with its web-flow key, and the Git Data API's commit shows the verification too: valid, with the signature and the commit it signs as payload. The twin can't sign as GitHub, so its commits read unsigned"
		short      = "a comparison's permalink_url names both ends by their 7-character SHAs, which the normaliser keeps as GitHub's (it numbers whole SHAs only); the twin's commits are its own, unsigned, so their SHAs differ from GitHub's signed ones"
	)
	refused := slices.Concat(stepRange(255, 263), stepRange(582, 590))
	return []Declared{
		{Cause: causeBranchProtection, Reason: updates, Scenario: scGitREST, Steps: refused},
		{Cause: causeContributorsLag, Reason: lag, Scenario: scGitREST, Steps: []int{325, 652}, Where: "body[*]|header last-modified"},
		{Cause: causeRepoBumpUnknown, Reason: bump, Scenario: scGitREST, FromStep: 344, Where: "header last-modified", Kind: DivOrder},
		{Cause: causeWebFlow, Reason: signedData, Scenario: scGitREST, Request: "GET /repos/*/git/commits/*|POST /repos/*/git/commits", Where: "body.verification*"},
		{Cause: causeShortSHAURL, Reason: short, Scenario: scGitREST, Request: "GET /repos/*/compare/*", Where: "body.permalink_url", Kind: DivValue},
	}
}
