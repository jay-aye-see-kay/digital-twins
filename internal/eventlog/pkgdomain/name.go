package pkgdomain

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Kind is a package's type, as REST's package_type.
type Kind string

const (
	// Container is an image, or anything else pushed to the container registry.
	Container Kind = "container"
	// NPM is a package of npm's registry.
	NPM Kind = "npm"
)

// Name is a package's identity: the account it belongs to, its kind, and its
// name as REST has it, without the owner.
type Name struct {
	Kind  Kind
	Owner string
	Name  string
}

// String is the name as its registry has it, and an event: "acme/api/web", or
// "@acme/web" for npm, whose scopes are lowercase whatever the owner's login is.
func (n Name) String() string {
	if n.Kind == NPM {
		return "@" + orgdomain.Fold(n.Owner) + "/" + n.Name
	}
	return n.Owner + "/" + n.Name
}

// TarballPath is where npm's registry has a version's tarball, by its SHA-1:
// GitHub's path (believed, K13).
func (n Name) TarballPath(version, shasum string) string {
	return "/download/" + n.String() + "/" + version + "/" + shasum
}

// The distribution spec's grammar of a repository's name, which has the owner as
// its first part, and of a tag.
var (
	containerName = regexp.MustCompile(`^[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*)*$`)
	containerTag  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}$`)
)

// ParseName reads a package's name as an event, and its registry, has it. An
// owner is matched ignoring case; the rest is lowercase.
func ParseName(kind Kind, s string) (Name, error) {
	switch kind {
	case Container:
	case NPM:
		return parseNPMName(s)
	default:
		return Name{}, fmt.Errorf("%w: package type %q (want container or npm)", eventlog.ErrInvalid, kind)
	}
	owner, name, ok := strings.Cut(s, "/")
	if !ok || owner == "" || !containerName.MatchString(name) {
		return Name{}, fmt.Errorf("%w: container package %q (want owner/name, the name in lowercase)", eventlog.ErrInvalid, s)
	}
	return Name{Kind: kind, Owner: owner, Name: name}, nil
}

// ValidTag is whether s can be a container's tag.
func ValidTag(s string) bool { return containerTag.MatchString(s) }
