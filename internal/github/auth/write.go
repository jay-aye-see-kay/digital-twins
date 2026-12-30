package auth

import (
	"errors"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// Who may write (card 081, docs/server.md "Apps"). A user's token may try
// any write: the domain's rules and the token's scopes decide. An App acts
// through its installation token, whose permissions decide which writes it
// may make, and through its JWT only for its own operations. MayWrite is the
// one rule both APIs' write gates call (rest's service.writeGate, graphql's
// Resolver.writeGate).

// Sentinel errors: why a credential may not make a write.
var (
	// ErrIntegration is GitHub's 403 "Resource not accessible by
	// integration" (REST) or FORBIDDEN (GraphQL): an installation token
	// without the permission the write needs, or on a write that is a user's
	// own.
	ErrIntegration = errors.New("resource not accessible by integration")
	// ErrBotUnmodelled means GitHub lets an installation token make the
	// write but the twin doesn't model it for one yet: "not implemented".
	ErrBotUnmodelled = errors.New("a write the twin doesn't model for an installation token")
)

// BotWrite is how a write treats an App's credentials.
type BotWrite int

// How a write treats an App. The zero value refuses, so a write that
// forgets to say is closed to Apps rather than open.
const (
	// BotRefused is a user's own write (POST /user/repos, accepting an
	// invitation, blocking a user): an installation token gets the
	// integration 403, whatever its permissions (believed: GitHub's
	// /user endpoints refuse installation tokens).
	BotRefused BotWrite = iota
	// BotUnmodelled is a write GitHub lets an installation token make with
	// the permission, which the twin's domain doesn't model for a bot yet
	// (an organisation's settings and blocks, creating a repository): not
	// implemented once the permission is held.
	BotUnmodelled
	// BotAllowed is a write the installation token may make when its
	// permissions satisfy the write's: the domain then checks the bot's role
	// on the resource as for any actor.
	BotAllowed
	// AppOwn is one of the App's own writes: making an installation token
	// (its JWT) and revoking one (the token itself). Nothing else may.
	AppOwn
)

// Permissions are what an installation token needs for an operation: any
// one of the sets, each a permission name to its least level. No sets means
// none is needed.
type Permissions []map[string]string

// Permits reports whether a token's permissions satisfy one of the sets. A
// level includes those below it (admin, write, read), and metadata=read is
// every installation's (GitHub makes it mandatory).
func (ps Permissions) Permits(have map[string]string) bool {
	if len(ps) == 0 {
		return true
	}
	held := func(name, level string) bool {
		if name == "metadata" && level == "read" {
			return true
		}
		return orgdomain.LevelRank(have[name]) >= orgdomain.LevelRank(level)
	}
	for _, set := range ps {
		if !slices.ContainsFunc(slices.Sorted(maps.Keys(set)), func(name string) bool { return !held(name, set[name]) }) {
			return true
		}
	}
	return false
}

// MayWrite reports whether a signed-in caller's credential may make a write
// that treats Apps as w and needs the permissions: nil, ErrIntegration or
// ErrBotUnmodelled. The anonymous caller is each API's to refuse first.
//
//   - A user's token may.
//   - An App's JWT (the App itself) may make only its own writes (AppOwn).
//   - An installation token may make its App's own (revoking itself), and
//     a BotAllowed write its permissions satisfy. Without the permission any
//     other write is refused, and with it a BotUnmodelled one is not
//     implemented.
//   - A bot known by login only, with no installation token (a test's
//     WithViewer), holds no permissions, so it is refused.
func MayWrite(c Credential, w BotWrite, needs Permissions) error {
	switch {
	case c.App != "" && c.Installation == nil:
		if w == AppOwn {
			return nil
		}
		return ErrIntegration
	case !IsBot(c.Viewer):
		return nil
	case w == AppOwn:
		if c.Installation == nil {
			return ErrIntegration
		}
		return nil
	case w == BotRefused || c.Installation == nil || !needs.Permits(c.Installation.Permissions):
		return ErrIntegration
	case w == BotUnmodelled:
		return ErrBotUnmodelled
	}
	return nil
}
