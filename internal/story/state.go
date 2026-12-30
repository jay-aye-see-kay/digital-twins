package story

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// What a step needs of the state that the story has come to: an ID, a commit.

// ask has fn ask the state, once what is held back is made, and is whether it could. What fn
// returns fails the story.
func (w *World) ask(fn func(db projection.DB) error) bool {
	w.settle()
	if !w.ok() {
		return false
	}
	if err := w.line.Ask(fn); err != nil {
		if !errors.Is(err, ErrStory) {
			err = fmt.Errorf("%w: %w", ErrStory, err)
		}
		w.fail(err)
		return false
	}
	return true
}

func missing(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrStory, fmt.Sprintf(format, args...))
}

// refSHA is where a ref points, a branch by its short name or any ref in full. It fails the
// story for one that isn't there.
func (w *World) refSHA(repo, ref string) (sha string, ok bool) {
	ok = w.ask(func(db projection.DB) error {
		var there bool
		if sha, there = refSHA(db, repo, ref); !there {
			return missing("%s has no ref %s", repo, ref)
		}
		return nil
	})
	return sha, ok
}

func refSHA(db projection.DB, repo, ref string) (sha string, ok bool) {
	branch, isBranch := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
	if !isBranch && strings.HasPrefix(ref, "refs/") {
		return sha, db.Get(`SELECT g.sha FROM git_refs g JOIN repos r ON r.id = g.repo_id WHERE r.full_name_key = ? AND g.name = ?`, []any{orgdomain.Fold(repo), ref}, &sha)
	}
	return sha, db.Get(`SELECT b.tip_sha FROM git_branches b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ? AND b.name = ?`, []any{orgdomain.Fold(repo), branch}, &sha)
}

// git has fn ask the git store of a repository, which is its own to change.
func (w *World) git(repo string, fn func(store *gitmodel.Store) error) bool {
	return w.ask(func(db projection.DB) error {
		var id int64
		if !db.Get(`SELECT id FROM repos WHERE full_name_key = ?`, []any{orgdomain.Fold(repo)}, &id) {
			return fmt.Errorf("%w: repository %q", eventlog.ErrReference, repo)
		}
		store, err := prproj.Store(db, id)
		if err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
		return fn(store)
	})
}

// commit is a commit of a repository, by its SHA.
func (w *World) commit(repo, sha string) (c *gitmodel.Commit, ok bool) {
	ok = w.git(repo, func(store *gitmodel.Store) error {
		var there bool
		if c, there = store.Commit(sha); !there {
			return missing("no commit %s in %s", sha, repo)
		}
		return nil
	})
	return c, ok
}

// displayTitle is what GitHub shows of a workflow run with no run-name: of a pull request's,
// the title of the open one whose head is the commit, the first of several, and else the
// commit's subject (prdomain.DefaultDisplayTitle).
func (w *World) displayTitle(repo, sha, event string) (title string, ok bool) {
	if event != "pull_request" && event != "pull_request_target" {
		c, ok := w.commit(repo, sha)
		if ok {
			title, _, _ = strings.Cut(c.Message, "\n")
		}
		return title, ok
	}
	ok = w.ask(func(db projection.DB) error {
		if !db.Get(`SELECT i.title FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id
			WHERE r.full_name_key = ? AND p.head_sha = ? AND i.state = 'open' ORDER BY p.number LIMIT 1`, []any{orgdomain.Fold(repo), sha}, &title) {
			return missing("no open pull request of %s has the head %s to name its run after: use RunTitled", repo, sha)
		}
		return nil
	})
	return title, ok
}

// branchAt is the one branch whose tip is a commit.
func (w *World) branchAt(repo, sha string) (branch string, ok bool) {
	ok = w.ask(func(db projection.DB) error {
		var n int
		if db.Get(`SELECT count(*), coalesce(min(b.name), '') FROM git_branches b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = ? AND b.tip_sha = ?`,
			[]any{orgdomain.Fold(repo), sha}, &n, &branch); n != 1 {
			return missing("%s is the tip of no branch of %s, or of several: say which with On", sha, repo)
		}
		return nil
	})
	return branch, ok
}

// identity is how git names an account.
func (w *World) identity(login string) (id gitmodel.Identity, ok bool) {
	ok = w.ask(func(db projection.DB) error {
		var account int64
		if !db.Get(`SELECT id FROM actors WHERE login_key = ?`, []any{orgdomain.Fold(login)}, &account) {
			return missing("no account %q to make an object as", login)
		}
		id = prdomain.ActorIdentity(login, account)
		return nil
	})
	return id, ok
}
