package agreement

import "slices"

// packageRESTUnmatched are the packages domain's lines of restUnmatched
// (coverage_test.go): all of it, as GraphQL has no side to compare. Its
// PackageType deprecates every type a package here can be, container's has no
// value at all, and GitHub's docs say its packages API can't be used with a
// registry that has granular permissions, as both of the twin's have
// (docs/packages.md#later).
var packageRESTUnmatched = slices.Concat(
	noGraphQLPackages("tested by TestWhoReadsPackages, TestPackageQueries and TestPackagePages in internal/github/rest",
		"packages/list-packages-for-organization",
		"packages/list-packages-for-user",
		"packages/list-packages-for-authenticated-user",
	),
	noGraphQLPackages("tested by TestWhoReadsPackages and TestPackageBodies in internal/github/rest",
		"packages/get-package-for-organization",
		"packages/get-package-for-user",
		"packages/get-package-for-authenticated-user",
		"packages/get-package-version-for-organization",
		"packages/get-package-version-for-user",
		"packages/get-package-version-for-authenticated-user",
	),
	noGraphQLPackages("tested by TestWhoReadsPackages and TestPackagePages in internal/github/rest, and against the container registry by TestConsumerFindsATagsDigest in internal/server",
		"packages/get-all-package-versions-for-package-owned-by-org",
		"packages/get-all-package-versions-for-package-owned-by-user",
		"packages/get-all-package-versions-for-package-owned-by-authenticated-user",
	),
)

func noGraphQLPackages(tested string, ops ...string) []reasoned {
	out := make([]reasoned, len(ops))
	for i, op := range ops {
		out[i] = reasoned{op, "GitHub's GraphQL packages API serves no registry with granular permissions, and every real package type is deprecated in it; " + tested}
	}
	return out
}
