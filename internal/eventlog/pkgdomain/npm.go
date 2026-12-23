package pkgdomain

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // G505: npm's shasum is SHA-1
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What a version of an npm package is made of (docs/packages.md#npms-model).

// LatestTag is the dist-tag that every npm package has, on the version an install
// gets when it asks for none.
const LatestTag = "latest"

// MaxTarball is the size a tarball has to be smaller than: GitHub's 256 MB, in
// binary units (believed).
const MaxTarball = 256 << 20

// maxNPMName and maxVersion are npm's own limits, of a whole name with its scope
// (validate-npm-package-name) and of a version (node-semver).
const (
	maxNPMName     = 214
	maxVersion     = 256
	maxSafeInteger = 1<<53 - 1
)

var (
	// npmName is what validate-npm-package-name takes of a new scoped package: a
	// URL's unreserved characters without ~'!()*, no capital, no leading period.
	npmName = regexp.MustCompile(`^@([a-z0-9_-][a-z0-9._-]*)/([a-z0-9_-][a-z0-9._-]*)$`)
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

func parseNPMName(s string) (Name, error) {
	m := npmName.FindStringSubmatch(s)
	if m == nil || len(s) > maxNPMName {
		return Name{}, fmt.Errorf("%w: npm package %q (want @owner/name in lowercase, %d characters at most)", eventlog.ErrInvalid, s, maxNPMName)
	}
	return Name{Kind: NPM, Owner: m[1], Name: m[2]}, nil
}

// checkVersion is whether s is a version npm publishes.
func checkVersion(s string) error {
	if core, meta, ok := strings.Cut(s, "+"); ok && semver.MatchString(core) && build.MatchString(meta) {
		return declined("npm version %q with build metadata, which npm's client takes off (K37)", s)
	}
	m := semver.FindStringSubmatch(s)
	if m == nil || len(s) > maxVersion {
		return fmt.Errorf("%w: npm version %q isn't a semantic version", eventlog.ErrInvalid, s)
	}
	for _, part := range m[1:4] {
		if n, err := strconv.ParseInt(part, 10, 64); err != nil || n > maxSafeInteger {
			return fmt.Errorf("%w: npm version %q has a number too large", eventlog.ErrInvalid, s)
		}
	}
	return nil
}

// ValidDistTag is whether s can be an npm dist-tag: something a URL can have as it
// is, and nothing that could be read as a range of versions.
func ValidDistTag(s string) bool { return distTag.MatchString(s) && !semverRange.MatchString(s) }

func checkDistTag(s string) error {
	if !ValidDistTag(s) {
		return fmt.Errorf("%w: dist-tag %q (want URL-safe characters that aren't a range of versions)", eventlog.ErrInvalid, s)
	}
	return nil
}

// Dist is how npm names a tarball's bytes, in a manifest's dist.
type Dist struct {
	// Shasum is the SHA-1, in hexadecimal.
	Shasum string
	// Integrity is the SHA-512, as a subresource integrity: "sha512-" and base64.
	Integrity string
}

// DistHash works out a Dist of the bytes written to it.
type DistHash struct{ sha1, sha512 hash.Hash }

// NewDistHash is a hash of nothing yet.
func NewDistHash() *DistHash {
	return &DistHash{sha1: sha1.New(), sha512: sha512.New()} //nolint:gosec // G401: npm's shasum is SHA-1
}

// Write implements io.Writer, and never fails.
func (h *DistHash) Write(p []byte) (int, error) {
	_, _ = h.sha1.Write(p)
	return h.sha512.Write(p) //nolint:wrapcheck // a hash's Write never fails
}

// Dist is of what has been written.
func (h *DistHash) Dist() Dist {
	return Dist{
		Shasum:    hex.EncodeToString(h.sha1.Sum(nil)),
		Integrity: integrityPrefix + base64.StdEncoding.EncodeToString(h.sha512.Sum(nil)),
	}
}

const integrityPrefix = "sha512-"

// NPMContents is what an npm version's manifest says.
type NPMContents struct {
	// Description and License are "" for none.
	Description, License string
	Dist                 Dist
	// repository is the address in the field of that name, "" for none.
	repository string
}

// ReadNPM reads a version's manifest by itself, whose name and version have to be
// those given. The error is one of the event log's.
func ReadNPM(name, version string, manifest json.RawMessage) (NPMContents, error) {
	if len(manifest) > MaxDocument {
		return NPMContents{}, declined("an npm manifest of %d bytes, over %d", len(manifest), MaxDocument)
	}
	if !utf8.Valid(manifest) {
		return NPMContents{}, badManifest("it isn't UTF-8")
	}
	m, err := members(manifest)
	if err != nil {
		return NPMContents{}, err
	}
	for _, f := range []struct{ key, want string }{{"name", name}, {"version", version}} {
		if got, ok := text(m[f.key]); !ok || got != f.want {
			return NPMContents{}, badManifest("its %s is %s, and it was published as %q", f.key, m[f.key], f.want)
		}
	}
	var c NPMContents
	// npm's client sends what a package.json has, and it can have anything there.
	for _, f := range []struct {
		key string
		to  *string
	}{{"description", &c.Description}, {"license", &c.License}} {
		if raw, there := m[f.key]; there {
			var ok bool
			if *f.to, ok = text(raw); !ok {
				return NPMContents{}, declined("an npm manifest whose %s isn't a string (K37)", f.key)
			}
		}
	}
	if c.repository, err = repositoryURL(m["repository"]); err != nil {
		return NPMContents{}, err
	}
	c.Dist, err = readDist(m["dist"])
	return c, err
}

// readDist reads a manifest's dist, which npm's client always sends with both
// hashes.
func readDist(raw json.RawMessage) (Dist, error) {
	if raw == nil {
		return Dist{}, declined("an npm manifest without a dist (K37)")
	}
	m, err := members(raw)
	if err != nil {
		return Dist{}, err
	}
	shasum, hasSum := text(m["shasum"])
	integrity, hasIntegrity := text(m["integrity"])
	if !hasSum || !hasIntegrity {
		return Dist{}, declined("an npm manifest whose dist lacks its shasum or its integrity (K37)")
	}
	if sum, err := hex.DecodeString(shasum); err != nil || len(sum) != sha1.Size {
		return Dist{}, badManifest("its shasum %q isn't a SHA-1", shasum)
	}
	encoded, ok := strings.CutPrefix(integrity, integrityPrefix)
	if !ok || strings.ContainsAny(encoded, " ?") {
		return Dist{}, declined("an npm manifest whose integrity isn't one sha512, %q (K37)", integrity)
	}
	if sum, err := base64.StdEncoding.DecodeString(encoded); err != nil || len(sum) != sha512.Size {
		return Dist{}, badManifest("its integrity %q isn't a SHA-512", integrity)
	}
	return Dist{Shasum: shasum, Integrity: integrity}, nil
}

// Check is whether the bytes that got was worked out from are the ones d names.
func (d Dist) Check(got Dist) error {
	if d != got {
		return badManifest("its tarball is %s and %s, and its dist says %s and %s", got.Shasum, got.Integrity, d.Shasum, d.Integrity)
	}
	return nil
}

// repositoryURL is the address in a manifest's repository: a string, or an
// object's url. A package.json may have either, or neither.
func repositoryURL(raw json.RawMessage) (string, error) {
	if raw == nil || string(raw) == "null" {
		return "", nil
	}
	if s, ok := text(raw); ok {
		return s, nil
	}
	m, err := members(raw)
	if err != nil {
		return "", declined("an npm manifest whose repository is neither a string nor an object (K37)")
	}
	if m["url"] == nil {
		return "", nil
	}
	s, ok := text(m["url"])
	if !ok {
		return "", declined("an npm manifest whose repository's url isn't a string (K37)")
	}
	return s, nil
}

var (
	// shorthand is npm's for a repository on GitHub, which its client writes out
	// before it publishes.
	shorthand = regexp.MustCompile(`^(?:github:)?([^/:@#\s]+/[^/:@#\s]+)(?:#.*)?$`)
	// scp is ssh's short form of an address, and what people make of it.
	scp = regexp.MustCompile(`^(?:(?:git\+)?ssh://)?(?:git@)?github\.com:([^/#]+/[^/#]+)(?:#.*)?$`)
)

// SourceRepo is the repository the manifest's repository field names,
// "owner/name", or false if it names none: it isn't a repository's address on
// GitHub, in any of the forms npm takes. It may not exist.
func (c NPMContents) SourceRepo() (string, bool) {
	s := strings.TrimSpace(c.repository)
	if m := shorthand.FindStringSubmatch(s); m != nil {
		return repoPath(m[1])
	}
	if m := scp.FindStringSubmatch(s); m != nil {
		return repoPath(m[1])
	}
	u, err := url.Parse(strings.TrimPrefix(s, "git+"))
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return "", false
	}
	switch u.Scheme {
	case "https", "http", "git", "ssh":
		return repoPath(u.Path)
	}
	return "", false
}

// text is a JSON string's value.
func text(raw json.RawMessage) (string, bool) {
	var s *string
	if raw == nil || json.Unmarshal(raw, &s) != nil || s == nil {
		return "", false
	}
	return *s, true
}

// members are a JSON object's, by their exact names.
func members(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, badManifest("%w", err)
	}
	if m == nil {
		return nil, badManifest("%s isn't an object", bytes.TrimSpace(raw))
	}
	return m, nil
}
