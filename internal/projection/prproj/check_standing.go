package prproj

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What the writes of an issue and those of a pull request ask alike: who may change it or add to
// its conversation (prdomain.Standing), and whom they may name.

// standingOn is a writer's standing on an issue or a pull request by author. Whether the
// repository is archived, they have been asked already (repoAccess).
func standingOn(a orgproj.RepoAccess, author int64, locked bool) prdomain.Standing {
	return prdomain.Standing{Perm: a.Role, Author: author == a.By.ID, SignedIn: true, Locked: locked}
}

// authorOrWrite is the common rule for changing a pull request: its author, or someone with write
// (docs/domain-pull-requests.md, believed).
func authorOrWrite(a orgproj.RepoAccess, author int64, number int, what string) error {
	if standingOn(a, author, false).Edit() {
		return nil
	}
	return fmt.Errorf("%w: %q is neither the author of #%d nor has write, so can't %s", eventlog.ErrNotAllowed, a.By.Login, number, what)
}

// canComment refuses who may not add to a conversation: a locked issue or pull request takes
// comments only from write (believed: the doc's rule for comments, applied to reviews and their
// comments too).
func canComment(a orgproj.RepoAccess, number int, locked bool) error {
	if standingOn(a, 0, locked).Comment() {
		return nil
	}
	return fmt.Errorf("%w: #%d is locked and %q doesn't have write", eventlog.ErrNotAllowed, number, a.By.Login)
}

// personIn is the ID of a user who can see the repository, which is who can be assigned or asked
// to review (believed: GitHub's rule is read on a public repository and collaborator on a private
// one; the twin uses read on both, as an organisation member with the base permission can be
// assigned).
func personIn(db projection.DB, a orgproj.RepoAccess, login string) (int64, error) {
	var id int64
	if !db.Get(`SELECT id FROM actors WHERE login_key = ? AND kind = 'User'`, []any{key(login)}, &id) {
		return 0, fmt.Errorf("%w: user %q", eventlog.ErrReference, login)
	}
	if a.Private && !db.Has(`SELECT 1 FROM repo_permissions WHERE actor_id = ? AND repo_id = ?`, id, a.ID) {
		return 0, fmt.Errorf("%w: %q can't see %s", eventlog.ErrNotAllowed, login, a.FullName)
	}
	return id, nil
}
