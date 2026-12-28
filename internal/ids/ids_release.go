package ids

// Node ID prefixes of releases and their assets (card 357), believed: no
// capture read one (docs/domain-releases.md R1). Both are a repository's, so
// each is taken to be [0, repositoryID, id], as the pull request domain's.
const (
	Release      Kind = "RE"
	ReleaseAsset Kind = "RA"
)
