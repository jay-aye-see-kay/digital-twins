package agreement

// releaseRESTUnmatched are the releases domain's lines of restUnmatched
// (coverage_test.go).
var releaseRESTUnmatched = []reasoned{
	// card 361
	{"repos/generate-release-notes", "GraphQL writes no notes; TestGenerateReleaseNotes in internal/github/rest, and internal/github/releasenotes for the text"},
}

// releaseGQLUnmatched are card 360's lines of gqlUnmatched.
var releaseGQLUnmatched = []reasoned{
	{"Release.isLatest", "REST's release doesn't say: the latest release entity compares which one it is, and TestReleases in internal/github/graphql the flag"},
	{"Release.tagCommit", "REST's release has no commit, only what it was made from; TestReleases in internal/github/graphql"},
	{"ReleaseAsset.release", "REST's asset doesn't name its release; TestReleases in internal/github/graphql"},
}
