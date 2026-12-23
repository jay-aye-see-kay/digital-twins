package pkgdomain

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Kind is a package's type, as REST's package_type.
type Kind string

// Container is an image, or anything else pushed to the container registry. npm
// is card 212's.
const Container Kind = "container"

// Name is a package's identity: the account it belongs to, its kind, and its
// name as REST has it, without the owner.
type Name struct {
	Kind  Kind
	Owner string
	Name  string
}

// String is the name as its registry has it: "acme/api/web".
func (n Name) String() string { return n.Owner + "/" + n.Name }

// The distribution spec's grammar of a repository's name, which has the owner as
// its first part, and of a tag.
var (
	containerName = regexp.MustCompile(`^[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*)*$`)
	containerTag  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}$`)
)

// ParseName reads a package's name as an event, and its registry, has it. An
// owner is matched ignoring case; the rest is lowercase.
func ParseName(kind Kind, s string) (Name, error) {
	if kind != Container {
		return Name{}, fmt.Errorf("%w: package type %q (want container)", eventlog.ErrInvalid, kind)
	}
	owner, name, ok := strings.Cut(s, "/")
	if !ok || owner == "" || !containerName.MatchString(name) {
		return Name{}, fmt.Errorf("%w: container package %q (want owner/name, the name in lowercase)", eventlog.ErrInvalid, s)
	}
	return Name{Kind: kind, Owner: owner, Name: name}, nil
}

// ValidTag is whether s can be a container's tag.
func ValidTag(s string) bool { return containerTag.MatchString(s) }
