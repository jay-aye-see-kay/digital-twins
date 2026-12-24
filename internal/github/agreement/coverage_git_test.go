package agreement

// gitRESTUnmatched are the git domain's lines of restUnmatched
// (coverage_test.go).
var gitRESTUnmatched = []reasoned{
	// card 112
	{"repos/list-tags", "tags in version order with archive URLs and legacy node IDs: GraphQL lists them as refs (Repository.refs with refs/tags/), which the ref entities compare; tested by TestTagsListed in internal/github/rest"},
	{"repos/list-contributors", "commit counts per author: GraphQL has no contributors list; tested by TestContributors in internal/github/rest"},
	{"repos/get-hash-algorithm", "sha1 for every repository: GraphQL has no hash algorithm field; tested by TestHashAlgorithm in internal/github/rest"},
	{"search/commits", "default branches' commits by message and qualifiers: GraphQL's search has no COMMIT type; each item is the commit the commit entities compare; tested by TestSearchCommits in internal/github/rest"},
	// card 111
	{"repos/get-readme", "the readme GitHub picks (any README.*, case ignored): GraphQL has no readme field; the file itself is compared by the file contents entity; tested by TestContentsReads in internal/github/rest"},
	{"repos/get-readme-in-directory", "as repos/get-readme, in a directory; tested by TestContentsReads in internal/github/rest"},
	{"repos/download-tarball-archive", "a 302 to codeload with a token; Commit.tarballUrl isn't served (card 111's scope is REST's); tested by TestContentsReads in internal/github/rest"},
	{"repos/download-zipball-archive", "as repos/download-tarball-archive, a zip; tested by TestContentsReads in internal/github/rest"},
	// card 109
	{"repos/list-branches-for-head-commit", "the branches whose tip is a commit: GraphQL has no such list (Commit.associatedPullRequests is pull requests); tested by TestCommitReads and TestBranchReads in internal/github/rest"},
	// card 167
	{"repos/get-branch-protection", "an admin's read of the branch's rule, whose settings no branch list shows; TestProtectionRESTWritesReadBackAcrossAPIs compares it with Ref.branchProtectionRule and Ref.refUpdateRule"},
	{"repos/get-pull-request-review-protection", "a part of repos/get-branch-protection; the same test compares the two"},
	{"repos/get-status-checks-protection", "a part of repos/get-branch-protection; the same test compares the two"},
	{"repos/get-all-status-check-contexts", "a part of repos/get-status-checks-protection; the same test compares the two"},
	// card 169
	{"repos/get-admin-branch-protection", "a part of repos/get-branch-protection; the same test compares the two"},
	// card 178
	{"repos/codeowners-errors", "the CODEOWNERS file's errors: GraphQL's Repository.codeowners isn't served; tested by TestConsumerRoutesReviewsToOwners in internal/server"},
	// card 174
	{"repos/get-commit-signature-protection", "a part of repos/get-branch-protection; the same test compares the two"},
	// card 175
	{"repos/get-access-restrictions", "a part of repos/get-branch-protection; the same test compares the two"},
	{"repos/get-users-with-access-to-protected-branch", "a part of repos/get-access-restrictions; the same test compares the two"},
	{"repos/get-teams-with-access-to-protected-branch", "a part of repos/get-access-restrictions; the same test compares the two"},
	{"repos/get-apps-with-access-to-protected-branch", "a part of repos/get-access-restrictions; the same test compares the two"},
	// card 227
	{"repos/get-repo-rulesets", "GraphQL's Repository.rulesets isn't served yet (card 231, which compares the two); tested by TestRulesetViewers in internal/github/rest"},
	{"repos/get-repo-ruleset", "GraphQL's Repository.ruleset isn't served yet (card 231, which compares the two); tested by TestRulesetViewers in internal/github/rest"},
	// card 229
	{"repos/get-branch-rules", "GraphQL's Ref.rules isn't served yet (card 231, which compares the two); tested by TestBranchRules and TestBranchRulesOfEveryType in internal/github/rest"},
	{"repos/get-repo-ruleset-history", "GraphQL has no history of a ruleset; tested by TestRulesetHistory in internal/github/rest"},
	{"repos/get-repo-ruleset-version", "GraphQL has no history of a ruleset; tested by TestRulesetHistory in internal/github/rest"},
}

// gitGQLUnmatched are the git domain's lines of gqlUnmatched
// (coverage_test.go).
var gitGQLUnmatched = []reasoned{
	// card 113
	{"Repository.submodules", "GraphQL only: REST has no list of submodules (its contents read shows one gitlink at a time); parsed from the default branch's .gitmodules, checked against git config by TestGitmodulesMatchGit in internal/gitmodel and tested by TestGitExtrasReads in internal/github/graphql"},
}
