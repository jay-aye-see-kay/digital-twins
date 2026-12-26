package fidelity

// Card 109's divergences: the repository commit reads (GET .../commits, a
// commit, a comparison) show the commits GitHub made itself, and accounts
// beyond the test org.
const (
	causeOutsideAccount = "GitHub links a commit to the account outside the test org that owns its email"
	causeShortSHAURL    = "the normaliser leaves the abbreviated SHAs in a comparison's permalink as GitHub's"
)

// commitReads are the reads that render a commit as REST's commit object,
// with its verification and its author and committer accounts.
// Since card 110 a branch read's commit too, and a merge's answer.
const commitReads = "GET /repos/*/commits*|GET /repos/*/compare/*|GET /repos/*/branches*|POST /repos/*/merges|POST /repos/*/branches/*/rename"

func commitDeclarations() []Declared {
	const (
		outside = "git-rest's commits made with committer@example.com name GitHub's helli33 as their committer: an account outside the test org has that address verified. The lab's world has no such account, so the twin's committer is null, as GitHub's is for an address nobody owns (nothing to fix: GitHub's world beyond the test org)"
		signed  = "GitHub signs the commits it makes (a repository's initial commit, a web merge) with its web-flow key: verification valid, with the signature and the commit it signs as payload. The twin can't sign as GitHub, so its commits read unsigned"
		late    = "on 2026-11-28 GitHub stamped sandbox-a's initial commit a second before its updated_at; the lab tells that day's repositories with one delay for both (lab.setup), as new-repos captured them (cap-init: the same second)"
		short   = "a comparison's permalink_url names both ends by their 7-character SHAs, which the normaliser keeps as GitHub's (it numbers whole SHAs only); the twin's are its own commits' (main...main: base and head the same, as on GitHub)"
	)
	return []Declared{
		{Cause: causeOutsideAccount, Reason: outside, Scenario: scGitREST, Steps: []int{161, 309, 488, 329, 656, 645, 636}, Where: "body.committer|body[0].committer|body.commit.committer|body.commits[1].committer", Kind: DivType},
		{Cause: causeOutsideAccount, Reason: outside, Scenario: scGitREST, Steps: []int{630}, Where: "body[2].committer", Kind: DivType},
		{Cause: causeWebFlow, Reason: signed, Request: commitReads, Where: "body*commit.verification*", AnyStep: anyGitHubCommit},
		{Cause: causeAsync, Reason: late, Scenario: scForks, Steps: []int{5}, Where: "body[1].commit.author.date|body[1].commit.committer.date", Kind: DivOrder},
		{Cause: causeShortSHAURL, Reason: short, Scenario: scGitREST, Steps: []int{320}, Where: "body.permalink_url", Kind: DivValue},
	}
}
