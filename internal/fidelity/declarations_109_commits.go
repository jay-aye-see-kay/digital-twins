package fidelity

// Card 109's divergences: the repository commit reads (GET .../commits, a
// commit, a comparison) show the commits GitHub made itself, and accounts
// beyond the test org.
const (
	causeOutsideAccount = "GitHub links a commit to the account outside the test org that owns its email"
	causeWebFlowAccount = "GitHub links the commits it makes to its web-flow account"
	causeShortSHAURL    = "the normaliser leaves the abbreviated SHAs in a comparison's permalink as GitHub's"
)

// commitReads are the reads that render a commit as REST's commit object,
// with its verification and its author and committer accounts.
// Since card 110 a branch read's commit too, and a merge's answer.
const commitReads = "GET /repos/*/commits*|GET /repos/*/compare/*|GET /repos/*/branches*|POST /repos/*/merges|POST /repos/*/branches/*/rename"

func commitDeclarations() []Declared {
	const (
		outside = "git-rest's commits made with committer@example.com name GitHub's helli33 as their committer: an account outside the test org has that address verified. The lab's world has no such account, so the twin's committer is null, as GitHub's is for an address nobody owns (nothing to fix: GitHub's world beyond the test org)"
		account = "GitHub's REST commit names the web-flow account as the committer of the commits it makes (a repository's initial commit, a web merge), from noreply@github.com; the twin has no web-flow account, so its committer is null, as for any address no account owns (backlog: web-flow-account)"
		signed  = "GitHub signs the commits it makes (a repository's initial commit, a web merge) with its web-flow key: verification valid, with the signature and the commit it signs as payload. The twin can't sign as GitHub, so its commits read unsigned"
		late    = "on 2026-11-28 GitHub stamped sandbox-a's initial commit a second before its updated_at; the lab tells that day's repositories with one delay for both (lab.setup), as new-repos captured them (cap-init: the same second)"
		short   = "a comparison's permalink_url names both ends by their 7-character SHAs, which the normaliser keeps as GitHub's (it numbers whole SHAs only); the twin's are its own commits' (main...main: base and head the same, as on GitHub)"
	)
	return []Declared{
		// Before the web-flow account: these committers are helli33.
		{Cause: causeOutsideAccount, Reason: outside, Scenario: scGitREST, Steps: []int{161, 309, 488, 329, 656, 645}, Where: "body.committer|body[0].committer|body.commit.committer|body.commits[1].committer", Kind: DivType},
		{Cause: causeWebFlowAccount, Reason: account, Request: commitReads, Where: "body[*].committer|body.commits[*].committer|body.committer|body.base_commit.committer|body.merge_base_commit.committer|body.commit.committer", Kind: DivType, GitHubSent: true, AnyStep: anyGitHubCommit},
		{Cause: causeWebFlow, Reason: signed, Request: commitReads, Where: "body*commit.verification*", AnyStep: anyGitHubCommit},
		{Cause: causeAsync, Reason: late, Scenario: scForks, Steps: []int{5}, Where: "body[1].commit.author.date|body[1].commit.committer.date", Kind: DivOrder},
		{Cause: causeShortSHAURL, Reason: short, Scenario: scGitREST, Steps: []int{320}, Where: "body.permalink_url", Kind: DivValue},
	}
}
