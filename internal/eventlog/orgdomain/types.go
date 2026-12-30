package orgdomain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// HarnessActor is the actor of causes that are GitHub's own rather than a
// user's, such as setting an organisation's plan. It exists in every log, and
// no user can take the login.
const HarnessActor = eventlog.HarnessActor

// BotSuffix ends the login of an App's bot.
const BotSuffix = "[bot]"

// Permission is a repository permission level, spelled as REST's role_name.
type Permission string

// Permission levels, lowest first. None only appears as an organisation's base
// permission or an effective permission; a collaborator holds one of the
// other five.
const (
	None     Permission = "none"
	Read     Permission = "read"
	Triage   Permission = "triage"
	Write    Permission = "write"
	Maintain Permission = "maintain"
	Admin    Permission = "admin"
)

// Rank orders permissions: None is 0 and Admin is 5. An unknown value is -1.
func (p Permission) Rank() int {
	switch p {
	case None:
		return 0
	case Read:
		return 1
	case Triage:
		return 2
	case Write:
		return 3
	case Maintain:
		return 4
	case Admin:
		return 5
	}
	return -1
}

// AtLeast reports whether p grants everything q does.
func (p Permission) AtLeast(q Permission) bool { return p.Rank() >= q.Rank() && q.Rank() >= 0 }

// AssignableAtLeast is the permission that lets a user be assigned to a
// repository's issues and pull requests, with membership of the owning
// organisation as the other way in (card 096). It is the one rule: the
// domain's checks (prdomain), the projection's checks before a write
// (prproj.Reader.Unassignable), and the lists of who can be assigned
// (orgproj.Reader.RepoUsers: REST's assignees, GraphQL's assignableUsers and
// suggestedActors) all take it from here. Believed, from GitHub's docs on
// assigning ("anyone with write permissions to the repository, and
// organization members with read permissions to the repository"); captured
// only that a collaborator with write can (bravo), and an outsider with read
// can't (charlie), in issues-rest 015, 171, 172 and 175.
const AssignableAtLeast = Write

// CanBeAssigned says whether a user who can read a repository can be
// assigned to its issues, from their permission on it and whether they are
// an active member of the organisation that owns it.
func CanBeAssigned(p Permission, activeMember bool) bool {
	return p.AtLeast(AssignableAtLeast) || activeMember
}

// ValidCollaborator refuses one that no collaborator has.
func (p Permission) ValidCollaborator() error {
	if p.Rank() < Read.Rank() {
		return fmt.Errorf("%w: permission %q (want read, triage, write, maintain or admin)", eventlog.ErrInvalid, p)
	}
	return nil
}

func (p Permission) validBase() bool {
	return p == None || p == Read || p == Write || p == Admin
}

// Role is a user's role in an organisation.
type Role string

// Roles. Admin means owner. Billing managers are not modelled.
const (
	RoleMember Role = "member"
	RoleAdmin  Role = "admin"
)

// Valid refuses any other.
func (r Role) Valid() error {
	if r != RoleMember && r != RoleAdmin {
		return fmt.Errorf("%w: role %q (want member or admin)", eventlog.ErrInvalid, r)
	}
	return nil
}

// Visibility is a repository's visibility. Internal repositories need an
// enterprise and are a known gap, so events can't create them.
type Visibility string

// Visibilities.
const (
	Public  Visibility = "public"
	Private Visibility = "private"
)

// Valid refuses any other.
func (v Visibility) Valid() error {
	if v != Public && v != Private {
		return fmt.Errorf("%w: visibility %q (want public or private)", eventlog.ErrInvalid, v)
	}
	return nil
}

// Selection says which of an organisation's repositories an installation can
// access.
type Selection string

// Repository selections, as REST's repository_selection.
const (
	SelectionAll      Selection = "all"
	SelectionSelected Selection = "selected"
)

func (s Selection) valid() bool { return s == SelectionAll || s == SelectionSelected }

// DefaultBranchName is the default branch when a repository's creation names
// none.
const DefaultBranchName = "main"

var (
	loginPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	repoPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	slugPattern  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,98}[a-z0-9])?$`)
)

func fold(s string) string { return strings.ToLower(s) }

// Fold is the form logins, repository names and slugs are compared in: GitHub
// matches them case-insensitively, so the projection's lookup keys use it too.
func Fold(s string) string { return fold(s) }

// ValidLogin refuses a login that no account can have.
func ValidLogin(login string) error {
	if !loginPattern.MatchString(login) || strings.Contains(login, "--") {
		return fmt.Errorf("%w: %q is not a valid login", eventlog.ErrInvalid, login)
	}
	return nil
}

func validRepoName(name string) error {
	if !repoPattern.MatchString(name) || name == "." || name == ".." {
		return fmt.Errorf("%w: %q is not a valid repository name", eventlog.ErrInvalid, name)
	}
	return nil
}

// Why a name asked for at creation isn't created as sent (CheckNewRepoName).
var (
	// ErrNameTooShort is an empty name, which GitHub refuses (believed: its
	// message for a too-short name, NameTooShort).
	ErrNameTooShort = errors.New("repository name is empty")
	// ErrNameRewritten is a name GitHub doesn't keep as sent (characters
	// outside letters, digits, '-', '_' and '.', or "." and ".."): GitHub
	// rewrites it ("my repo" becomes "my-repo") rather than refusing it. Its
	// exact rule wasn't captured, so both APIs answer "not implemented"
	// rather than guess.
	ErrNameRewritten = errors.New("a repository name GitHub would rewrite")
)

// NameTooShort is GitHub's message for ErrNameTooShort, as REST's 422
// errors[] words it (believed); GraphQL capitalises it.
const NameTooShort = "name is too short (minimum is 1 character)"

// CheckNewRepoName is the rule REST's creates and GraphQL's createRepository
// share for the name a caller asks for: nil, ErrNameTooShort or
// ErrNameRewritten.
func CheckNewRepoName(name string) error {
	if name == "" {
		return ErrNameTooShort
	}
	if validRepoName(name) != nil {
		return fmt.Errorf("%w: %q", ErrNameRewritten, name)
	}
	return nil
}

// ErrVisibilityNotModelled is a visibility asked for at creation that the
// twin can't create: internal (an enterprise's, a known gap), or one GitHub
// doesn't have. Both APIs answer "not implemented" rather than guess.
var ErrVisibilityNotModelled = errors.New("a repository visibility the twin doesn't model")

// NewRepoVisibility is the rule REST's creates and GraphQL's
// createRepository share for the visibility a caller asks for, in either
// API's spelling (REST's "private", GraphQL's PRIVATE): Public, Private, or
// ErrVisibilityNotModelled.
func NewRepoVisibility(asked string) (Visibility, error) {
	v := Visibility(fold(asked))
	if v.Valid() != nil {
		return "", fmt.Errorf("%w: %q", ErrVisibilityNotModelled, asked)
	}
	return v, nil
}

// SplitRepo splits "owner/name" into its parts.
func SplitRepo(fullName string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(fullName, "/")
	if !ok || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("%w: %q is not owner/name", eventlog.ErrInvalid, fullName)
	}
	if err := ValidLogin(owner); err != nil {
		return "", "", err
	}
	if err := validRepoName(name); err != nil {
		return "", "", err
	}
	return owner, name, nil
}
