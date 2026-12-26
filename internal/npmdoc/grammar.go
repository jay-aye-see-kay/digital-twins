package npmdoc

import (
	"regexp"
	"strconv"
	"strings"
)

// LatestTag is the dist-tag that every package has, on the version an install gets
// when it asks for none.
const LatestTag = "latest"

// MaxName is the longest a whole name may be, with its scope
// (validate-npm-package-name).
const MaxName = 214

// The limits of a version (node-semver).
const (
	maxVersion     = 256
	maxSafeInteger = 1<<53 - 1
)

var (
	// name is what validate-npm-package-name takes of a new package: a URL's
	// unreserved characters without ~'!()*, no capital, no leading period. A name
	// with no scope can't start with a hyphen or an underscore either.
	name = regexp.MustCompile(`^(?:@([a-z0-9_-][a-z0-9._-]*)/([a-z0-9_-][a-z0-9._-]*)|([a-z0-9][a-z0-9._-]*))$`)
	// semver is node-semver's strict grammar, without the build metadata that npm's client
	// takes off before it publishes.
	semver = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-(` + prerelease + `(?:\.` + prerelease + `)*))?$`)
	build  = regexp.MustCompile(`^[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*$`)
	// distTag is what a tag's place in a URL lets it have (npm-package-arg).
	distTag = regexp.MustCompile(`^[A-Za-z0-9_.!~*'()-]+$`)
	// semverRange is node-semver's grammar of a range, as far as distTag's
	// characters can spell one.
	semverRange = regexp.MustCompile(`^~?v*` + rangePart + `(?:\.` + rangePart + `(?:\.` + rangePart + `(?:-` + prerelease + `(?:\.` + prerelease + `)*)?)?)?$`)
)

const (
	prerelease = `(?:\d*[A-Za-z-][0-9A-Za-z-]*|0|[1-9]\d*)`
	rangePart  = `(?:0|[1-9]\d*|[xX*])`
)

// Name is a package's.
type Name struct {
	// Scope is without its @, and "" for a package that has none.
	Scope, Name string
}

// String is the name as npm writes it: "@acme/web", or "web".
func (n Name) String() string {
	if n.Scope == "" {
		return n.Name
	}
	return "@" + n.Scope + "/" + n.Name
}

// ParseName reads a name that a new package may have, scoped or not, or is false.
// npm's client also warns of the name of a module of node's own, which this takes:
// packages have them (believed).
func ParseName(s string) (Name, bool) {
	m := name.FindStringSubmatch(s)
	if m == nil || len(s) > MaxName || s == "node_modules" || s == "favicon.ico" {
		return Name{}, false
	}
	return Name{Scope: m[1], Name: m[2] + m[3]}, true
}

// VersionReason is why a text isn't a version that npm's client publishes.
type VersionReason string

const (
	// VersionGood is no reason: it is one.
	VersionGood VersionReason = ""
	// VersionBuild is a version with build metadata, which the client takes off.
	VersionBuild VersionReason = "build-metadata"
	// VersionNotSemantic is anything else that node-semver doesn't take.
	VersionNotSemantic VersionReason = "not-semantic"
	// VersionNumber is a number too large for JavaScript to count with.
	VersionNumber VersionReason = "number-too-large"
)

// CheckVersion is what is wrong with a version, if anything.
func CheckVersion(s string) VersionReason {
	if core, meta, ok := strings.Cut(s, "+"); ok && semver.MatchString(core) && build.MatchString(meta) {
		return VersionBuild
	}
	m := semver.FindStringSubmatch(s)
	if m == nil || len(s) > maxVersion {
		return VersionNotSemantic
	}
	for _, part := range m[1:4] {
		if n, err := strconv.ParseInt(part, 10, 64); err != nil || n > maxSafeInteger {
			return VersionNumber
		}
	}
	return VersionGood
}

// ValidDistTag is whether s can be a dist-tag: something a URL can have as it is,
// and nothing that could be read as a range of versions.
func ValidDistTag(s string) bool { return distTag.MatchString(s) && !semverRange.MatchString(s) }
