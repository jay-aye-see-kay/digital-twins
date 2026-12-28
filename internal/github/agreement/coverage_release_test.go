package agreement

// releaseRESTUnmatched are the releases domain's lines of restUnmatched
// (coverage_test.go).
var releaseRESTUnmatched = []reasoned{
	// card 357: GraphQL's Release comes with a card of its own.
	{"repos/list-releases", "GraphQL's Release isn't served yet (docs/domain-releases.md); TestListReleases and TestDraftRelease in internal/github/rest"},
	{"repos/get-release", "as repos/list-releases; TestCreateRelease in internal/github/rest reads one each way"},
	{"repos/get-latest-release", "as repos/get-release"},
	{"repos/get-release-by-tag", "as repos/get-release"},
	// card 358
	{"repos/list-release-assets", "GraphQL's ReleaseAsset isn't served yet (docs/domain-releases.md); TestReleaseAssetWritesReadBack compares the rows with each asset read by itself, and TestConsumerPublishesAndDownloadsAssets in internal/server"},
	{"repos/get-release-asset", "as repos/list-release-assets"},
	// card 361
	{"repos/generate-release-notes", "GraphQL writes no notes; TestGenerateReleaseNotes in internal/github/rest, and internal/github/releasenotes for the text"},
}
