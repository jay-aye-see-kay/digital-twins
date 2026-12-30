package pkgdomain

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// What a version of an npm package is made of (docs/packages.md#npms-model). What
// npm's protocol says of it is npmdoc's; GitHub's rules and words are here.

// MaxTarball is the size a tarball has to be smaller than: GitHub's 256 MB, in
// binary units (believed).
const MaxTarball = 256 << 20

// parseNPMName reads the name of a package of GitHub's, which has a scope.
func parseNPMName(s string) (Name, error) {
	n, ok := npmdoc.ParseName(s)
	if !ok || n.Scope == "" {
		return Name{}, fmt.Errorf("%w: npm package %q (want @owner/name in lowercase, %d characters at most)", eventlog.ErrInvalid, s, npmdoc.MaxName)
	}
	return Name{Kind: NPM, Owner: n.Scope, Name: n.Name}, nil
}

// checkVersion is whether s is a version npm publishes.
func checkVersion(s string) error {
	switch npmdoc.CheckVersion(s) {
	case npmdoc.VersionGood:
		return nil
	case npmdoc.VersionBuild:
		return Declined("npm version %q with build metadata, which npm's client takes off (K37)", s)
	case npmdoc.VersionNumber:
		return fmt.Errorf("%w: npm version %q has a number too large", eventlog.ErrInvalid, s)
	case npmdoc.VersionNotSemantic:
	}
	return fmt.Errorf("%w: npm version %q isn't a semantic version", eventlog.ErrInvalid, s)
}

// CheckDistTag is whether s can be a dist-tag.
func CheckDistTag(s string) error {
	if !npmdoc.ValidDistTag(s) {
		return fmt.Errorf("%w: dist-tag %q (want URL-safe characters that aren't a range of versions)", eventlog.ErrInvalid, s)
	}
	return nil
}

// NPMContents is what an npm version's manifest says.
type NPMContents struct {
	// Description and License are "" for none.
	Description, License string
	Dist                 npmdoc.Dist
	// repository is the address in the field of that name, "" for none.
	repository string
}

// ReadNPM reads a version's manifest by itself, whose name and version have to be
// those given. The error is one of the event log's.
func ReadNPM(name, version string, manifest json.RawMessage) (NPMContents, error) {
	if len(manifest) > MaxDocument {
		return NPMContents{}, Declined("an npm manifest of %d bytes, over %d", len(manifest), MaxDocument)
	}
	m, refused := npmdoc.ReadManifest(manifest, name, version)
	if refused != nil {
		return NPMContents{}, manifestRefusal(*refused)
	}
	var c NPMContents
	if c.Description, refused = m.Text("description"); refused != nil {
		return NPMContents{}, manifestRefusal(*refused)
	}
	if c.License, refused = m.Text("license"); refused != nil {
		return NPMContents{}, manifestRefusal(*refused)
	}
	if c.repository, refused = m.RepositoryURL(); refused != nil {
		return NPMContents{}, manifestRefusal(*refused)
	}
	if c.Dist, refused = m.Dist(); refused != nil {
		return NPMContents{}, manifestRefusal(*refused)
	}
	return c, nil
}

// manifestRefusal is why a manifest can't be read, in the twin's words. What npm's
// client doesn't send is an open question (K37), and what contradicts itself is
// refused.
func manifestRefusal(r npmdoc.ManifestRefusal) error {
	switch r.Reason {
	case npmdoc.ManifestNotUTF8:
		return badManifest("it isn't UTF-8")
	case npmdoc.ManifestNull:
		return badManifest("%s isn't an object", r.Got)
	case npmdoc.ManifestOther:
		return badManifest("its %s is %s, and it was published as %q", r.Member, cmp.Or(r.Got, "null"), r.Want)
	case npmdoc.ManifestNotText:
		if r.Member == "repository.url" {
			return Declined("an npm manifest whose repository's url isn't a string (K37)")
		}
		return Declined("an npm manifest whose %s isn't a string (K37)", r.Member)
	case npmdoc.ManifestRepository:
		return Declined("an npm manifest whose repository is neither a string nor an object (K37)")
	case npmdoc.ManifestNoDist:
		return Declined("an npm manifest without a dist (K37)")
	case npmdoc.ManifestNoHash:
		return Declined("an npm manifest whose dist lacks its shasum or its integrity (K37)")
	case npmdoc.ManifestShasum:
		return badManifest("its shasum %q isn't a SHA-1", r.Got)
	case npmdoc.ManifestIntegrity:
		return Declined("an npm manifest whose integrity isn't one sha512, %q (K37)", r.Got)
	case npmdoc.ManifestIntegrityHash:
		return badManifest("its integrity %q isn't a SHA-512", r.Got)
	case npmdoc.ManifestMalformed:
	}
	return badManifest("%w", r.Err)
}

// CheckDist is whether a tarball, whose bytes got was worked out from, is the one a
// manifest's dist names.
func CheckDist(dist, got npmdoc.Dist) error {
	if dist != got {
		return badManifest("its tarball is %s and %s, and its dist says %s and %s", got.Shasum, got.Integrity, dist.Shasum, dist.Integrity)
	}
	return nil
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
