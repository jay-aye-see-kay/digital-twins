package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// gitTime is how commit dates are stored: RFC 3339, keeping the zone (which is
// part of the commit's hash) and whole seconds.
const gitTime = time.RFC3339

func repoIDOf(ctx context.Context, tx projection.Tx, fullName string) (int64, error) {
	return one[int64](ctx, tx, `SELECT id FROM repos WHERE full_name_key = ?`, key(fullName))
}

func actorIDOf(ctx context.Context, tx projection.Tx, login string) (int64, error) {
	return one[int64](ctx, tx, `SELECT id FROM actors WHERE login_key = ?`, key(login))
}

// insertCommit records a commit and its tree. A commit already there (the same
// SHA is the same commit) is left alone.
func insertCommit(ctx context.Context, tx projection.Tx, repoID int64, c *gitmodel.Commit) error {
	if body, objs := c.Raw(); body != nil {
		// Its bytes, and its tree's, so loadStore makes the same commit
		// here and in a fork.
		for _, o := range objs {
			if err := insertObject(ctx, tx, repoID, o); err != nil {
				return err
			}
		}
		if err := insertObject(ctx, tx, repoID, gitmodel.Object{Kind: gitmodel.KindCommit, SHA: c.SHA, Body: body}); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO git_commits
		(repo_id, sha, tree_sha, message, author_name, author_email, authored_at, committer_name, committer_email, committed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		repoID, c.SHA, c.Tree, c.Message, c.Author.Name, c.Author.Email, c.Author.When.Format(gitTime),
		c.Committer.Name, c.Committer.Email, c.Committer.When.Format(gitTime))
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	for i, p := range c.Parents {
		if err := exec(ctx, tx, `INSERT INTO git_parents (repo_id, sha, pos, parent_sha) VALUES (?, ?, ?, ?)`, repoID, c.SHA, i, p); err != nil {
			return err
		}
	}
	return insertFiles(ctx, tx, repoID, c)
}

// insertFiles records a commit's whole tree, and the contents that the repository doesn't have
// yet, which of a large tree are few.
func insertFiles(ctx context.Context, tx projection.Tx, repoID int64, c *gitmodel.Commit) error {
	if len(c.Files) == 0 {
		return nil
	}
	blobs, contents := make(map[string]string, len(c.Files)), make(map[string]string, len(c.Files))
	for path, content := range c.Files {
		blobs[path] = gitmodel.BlobSHA(content)
		contents[blobs[path]] = content
	}
	list, err := json.Marshal(slices.Sorted(maps.Keys(contents)))
	if err != nil {
		return fmt.Errorf("%w: a commit's blobs: %w", projection.ErrFault, err)
	}
	lacks, err := queryAll(ctx, tx, scanOne[string], `SELECT value FROM json_each(?2) WHERE NOT EXISTS (SELECT 1 FROM repo_blobs WHERE repo_id = ?1 AND sha = value)`, repoID, string(list))
	if err != nil {
		return err
	}
	for _, blob := range lacks {
		if err := exec(ctx, tx, `INSERT OR IGNORE INTO git_blobs (sha, content) VALUES (?, ?)`, blob, contents[blob]); err != nil {
			return err
		}
		if err := exec(ctx, tx, `INSERT INTO repo_blobs (repo_id, sha, bytes) VALUES (?, ?, ?)`, repoID, blob, len(contents[blob])); err != nil {
			return err
		}
	}
	for path, blob := range blobs {
		if err := exec(ctx, tx, `INSERT INTO git_files (repo_id, sha, path, blob_sha, mode) VALUES (?, ?, ?, ?, ?)`, repoID, c.SHA, path, blob, string(c.ModeOf(path))); err != nil {
			return err
		}
	}
	return nil
}

func setBranch(ctx context.Context, tx projection.Tx, repoID int64, name, sha string) error {
	return exec(ctx, tx, `INSERT INTO git_branches (repo_id, name, tip_sha) VALUES (?, ?, ?)
		ON CONFLICT (repo_id, name) DO UPDATE SET tip_sha = excluded.tip_sha WHERE tip_sha <> excluded.tip_sha`, repoID, name, sha)
}

// runInitialCommits gives a repository that starts with content its history:
// a repository created with auto_init its initial commit and default branch,
// and a fork its source's branches.
func runInitialCommits(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case orgdomain.RepoCreated:
		if !p.AutoInit {
			return nil
		}
		// The organisation module has chosen the default branch.
		branch, err := one[string](ctx, tx, `SELECT default_branch FROM repos WHERE full_name_key = ?`, key(p.Owner+"/"+p.Name))
		if err != nil {
			return err
		}
		return initialCommit(ctx, tx, ev, p.Owner+"/"+p.Name, p.Name, p.Description, branch)
	case orgdomain.RepoForked:
		return forkHistory(ctx, tx, p)
	case orgdomain.RepoGenerated:
		return generatedHistory(ctx, tx, ev, p)
	}
	return nil
}

// generatedHistory gives a repository made from a template its new history
// (prdomain.GeneratedHistory).
func generatedHistory(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.RepoGenerated) error {
	template, err := repoIDOf(ctx, tx, p.Template)
	if err != nil {
		return err
	}
	repoID, err := repoIDOf(ctx, tx, p.Owner+"/"+p.Name)
	if err != nil {
		return err
	}
	defaultBranch, err := one[string](ctx, tx, `SELECT default_branch FROM repos WHERE id = ?`, template)
	if err != nil {
		return err
	}
	caller, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	src, err := loadStore(ctx, tx, template)
	if err != nil {
		return err
	}
	out := prdomain.GeneratedHistory(src, defaultBranch, p.IncludeAllBranches, prdomain.ActorIdentity(ev.Actor, caller), ev.At)
	for _, b := range out.Branches() {
		tip, _ := out.Tip(b)
		if err := insertCommit(ctx, tx, repoID, tip); err != nil {
			return err
		}
		if err := setBranch(ctx, tx, repoID, b, tip.SHA); err != nil {
			return err
		}
	}
	return nil
}

func initialCommit(ctx context.Context, tx projection.Tx, ev eventlog.Event, fullName, name, description, branch string) error {
	repoID, err := repoIDOf(ctx, tx, fullName)
	if err != nil {
		return err
	}
	creator, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	setUp, err := setupDelay(ctx, tx)
	if err != nil {
		return err
	}
	root := gitmodel.RootCommit(name, description, gitmodel.Signature{Identity: prdomain.ActorIdentity(ev.Actor, creator), When: ev.At.Add(setUp)})
	if err := insertCommit(ctx, tx, repoID, root); err != nil {
		return err
	}
	if err := setBranch(ctx, tx, repoID, branch, root.SHA); err != nil {
		return err
	}
	return exec(ctx, tx, `INSERT INTO repo_origins (repo_id, name, description, creator_id, created_at, branch, root_sha)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, repoID, name, null(description), creator, ts(ev), branch, root.SHA)
}

// forkHistory gives a fork its source's branches as they are now, or the
// default branch alone, with their commits: GitHub's fork is a copy of the source at that moment
// (captured 2026-12-02, forks: its main was the source's tip).
func forkHistory(ctx context.Context, tx projection.Tx, p orgdomain.RepoForked) error {
	source, err := repoIDOf(ctx, tx, p.Source)
	if err != nil {
		return err
	}
	fork, err := repoIDOf(ctx, tx, p.Owner+"/"+p.Name)
	if err != nil {
		return err
	}
	defaultBranch, err := one[string](ctx, tx, `SELECT default_branch FROM repos WHERE id = ?`, source)
	if err != nil {
		return err
	}
	src, err := loadStore(ctx, tx, source)
	if err != nil {
		return err
	}
	dst := gitmodel.NewStore()
	for _, b := range src.Branches() {
		if p.DefaultBranchOnly && b != defaultBranch {
			continue
		}
		tip, _ := src.Tip(b)
		for _, c := range dst.Fetch(src, tip.SHA) {
			if err := insertCommit(ctx, tx, fork, c); err != nil {
				return err
			}
		}
		if err := setBranch(ctx, tx, fork, b, tip.SHA); err != nil {
			return err
		}
	}
	return exec(ctx, tx, `INSERT INTO repo_origins (repo_id, name, description, creator_id, created_at, branch, root_sha)
		SELECT ?, name, description, creator_id, created_at, branch, root_sha FROM repo_origins WHERE repo_id = ?`, fork, source)
}

// fetchHead copies a fork branch's commits into a base repository, as GitHub
// fetches a fork head into refs/pull/N/head (the domain's fetchHead), so the
// base's store can diff, list and test-merge them, and a clone of the base
// has them.
func fetchHead(ctx context.Context, tx projection.Tx, baseID, headRepoID int64, branch string) error {
	src, err := loadStore(ctx, tx, headRepoID)
	if err != nil {
		return err
	}
	tip, ok := src.Tip(branch)
	if !ok {
		return fmt.Errorf("%w: head branch %q of repository %d has no tip", projection.ErrFault, branch, headRepoID)
	}
	dst, err := loadStore(ctx, tx, baseID)
	if err != nil {
		return err
	}
	for _, c := range dst.Fetch(src, tip.SHA) {
		if err := insertCommit(ctx, tx, baseID, c); err != nil {
			return err
		}
	}
	return nil
}

// crossHead is the head a pull request spans, for PullRange's frozen head,
// when its head is in a fork and it isn't frozen: the fork branch's tip,
// which fetchHead brought into the base, or once the fork is deleted the
// head it last had. It is the frozen head itself for a frozen pull request,
// and "" for one from its own repository, whose head the base's branch gives.
func crossHead(ctx context.Context, tx projection.Tx, id int64) (string, error) {
	var (
		cross            int
		headRepo         sql.NullInt64
		branch           string
		frozen, lastHead sql.NullString
	)
	if err := tx.QueryRowContext(ctx, `SELECT head_repo_id IS NOT repo_id, head_repo_id, head_branch, frozen_head_sha, head_sha
		FROM pulls WHERE id = ?`, id).Scan(&cross, &headRepo, &branch, &frozen, &lastHead); err != nil {
		return "", fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	switch {
	case frozen.Valid:
		return frozen.String, nil
	case cross == 0:
		return "", nil
	case !headRepo.Valid:
		return lastHead.String, nil
	}
	return one[string](ctx, tx, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, headRepo.Int64, branch)
}

func applyCommitsPushed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CommitsPushed) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	actor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	store, err := loadStore(ctx, tx, repoID)
	if err != nil {
		return err
	}
	if err := insertPushed(ctx, tx, repoID, store, p.Objects); err != nil {
		return err
	}
	tip, made, err := p.Lands(store, prdomain.ActorIdentity(ev.Actor, actor), ev.At)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	for _, c := range made {
		if err := insertCommit(ctx, tx, repoID, c); err != nil {
			return err
		}
	}
	if err := moveBranch(ctx, tx, ev, repoID, p.Branch, tip); err != nil {
		return err
	}
	if err := fetchForkHeads(ctx, tx, repoID, p.Branch); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// insertPushed records the objects a git push brought (prdomain's verbatim
// push, card 114): each blob, tree and tag as it is, then the commits,
// parents first, as store makes them.
func insertPushed(ctx context.Context, tx projection.Tx, repoID int64, store *gitmodel.Store, pushed []prdomain.PushedObject) error {
	if len(pushed) == 0 {
		return nil
	}
	objs, err := prdomain.PushedObjects(pushed)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	for _, o := range objs {
		if o.Kind == gitmodel.KindCommit {
			continue
		}
		if err := insertObject(ctx, tx, repoID, o); err != nil {
			return err
		}
	}
	commits, err := store.PutObjects(objs)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	for _, c := range commits {
		if err := insertCommit(ctx, tx, repoID, c); err != nil {
			return err
		}
	}
	return nil
}

// fileWrite is a contents write (card 111), which the domain says is the
// push of its one commit.
type fileWrite interface {
	eventlog.Payload
	prdomain.BranchMove
	Fits(store *gitmodel.Store, repo orgdomain.RepoInfo, at time.Time) error
	Push(caller gitmodel.Identity) prdomain.CommitsPushed
}

// checkFileWrite: the writer has write, GitHub takes the write as it is (Fits), and the push that
// it is can be made.
func checkFileWrite[P fileWrite](db projection.DB, ev eventlog.Event, p P) error {
	repo, branch := p.MovedBranch()
	a, err := repoAccess(db, ev, repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if err := p.Fits(store, a.RepoInfo, ev.At); err != nil {
		return err //nolint:wrapcheck // the domain's refusal
	}
	by := prdomain.ActorIdentity(ev.Actor, a.By.ID)
	tip, made, err := p.Push(by).Lands(store, by, ev.At)
	if err != nil {
		return err
	}
	return checkMove(db, ev, a, store, branch, tip, made...)
}

// applyFileWrite applies a contents write as the push it is.
func applyFileWrite[P fileWrite](ctx context.Context, tx projection.Tx, ev eventlog.Event, p P) error {
	actor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return applyCommitsPushed(ctx, tx, ev, p.Push(prdomain.ActorIdentity(ev.Actor, actor)))
}

// fetchForkHeads has the base repositories of the open pull requests from a
// fork's branch fetch it, after the branch moved (a push, or a merge into it).
func fetchForkHeads(ctx context.Context, tx projection.Tx, repoID int64, branch string) error {
	bases, err := queryAll(ctx, tx, func(r *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(r.Scan(&id))
	}, `SELECT DISTINCT repo_id FROM pulls WHERE `+pullIsOpen+` AND head_repo_id = ? AND head_branch = ? AND repo_id <> ? ORDER BY repo_id`,
		repoID, branch, repoID)
	if err != nil {
		return err
	}
	for _, base := range bases {
		if err := fetchHead(ctx, tx, base, repoID, branch); err != nil {
			return err
		}
	}
	return nil
}

// recordPush marks the repository as pushed to at the event's time.
func recordPush(ctx context.Context, tx projection.Tx, repoID int64, ev eventlog.Event) error {
	if err := orgproj.RecordPush(ctx, tx, repoID, ev.At); err != nil {
		return fmt.Errorf("record the push: %w", err)
	}
	return nil
}

// insertObject keeps an object's bytes; one already there is left alone.
func insertObject(ctx context.Context, tx projection.Tx, repoID int64, o gitmodel.Object) error {
	return exec(ctx, tx, `INSERT OR IGNORE INTO git_objects (repo_id, sha, kind, body) VALUES (?, ?, ?, ?)`, repoID, o.SHA, o.Kind, o.Body)
}

// checkGitObject: the writer has write, and the repository has what the object is made of.
func checkGitObject[P prdomain.GitObjectEvent](db projection.DB, ev eventlog.Event, p P) error {
	a, err := repoAccess(db, ev, p.GitRepo(), orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if _, err := p.Build(store); err != nil {
		return fmt.Errorf("%s: %w", p.EventType(), err)
	}
	return nil
}

// applyGitObject makes an object event's objects, built from the
// repository's store by the domain's own Build, and records the one it
// answers with. A commit joins the repository's commits.
func applyGitObject[P prdomain.GitObjectEvent](ctx context.Context, tx projection.Tx, ev eventlog.Event, p P) error {
	repoID, err := repoIDOf(ctx, tx, p.GitRepo())
	if err != nil {
		return err
	}
	store, err := loadStore(ctx, tx, repoID)
	if err != nil {
		return err
	}
	objs, err := p.Build(store)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	for _, o := range objs {
		if o.Kind != gitmodel.KindCommit {
			if err := insertObject(ctx, tx, repoID, o); err != nil {
				return err
			}
			continue
		}
		c, err := store.CommitFromObject(o.Body)
		if err != nil {
			return fmt.Errorf("%w: %w", projection.ErrFault, err)
		}
		if err := insertCommit(ctx, tx, repoID, c); err != nil {
			return err
		}
	}
	return exec(ctx, tx, `INSERT INTO git_object_events (seq, repo_id, sha) VALUES (?, ?, ?)`, ev.Seq, repoID, objs[len(objs)-1].SHA)
}

// gitFeature is the commits a push brings and the objects made directly
// (card 108).
func gitFeature() feature {
	return feature{
		Name:   "git objects",
		Tables: gitTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeCommitsPushed: projection.Checked(checkCommitsPushed, applyCommitsPushed),
			prdomain.TypeBlobCreated:   projection.Checked(checkGitObject[prdomain.BlobCreated], applyGitObject[prdomain.BlobCreated]),
			prdomain.TypeTreeCreated:   projection.Checked(checkGitObject[prdomain.TreeCreated], applyGitObject[prdomain.TreeCreated]),
			prdomain.TypeCommitCreated: projection.Checked(checkGitObject[prdomain.CommitCreated], applyGitObject[prdomain.CommitCreated]),
			prdomain.TypeTagCreated:    projection.Checked(checkGitObject[prdomain.TagCreated], applyGitObject[prdomain.TagCreated]),
		},
		Bumps: gitBumpRules(),
	}
}

// gitBumpRules: a push bumps the pull requests from its branch; an object made
// directly, none.
func gitBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeCommitsPushed: {
			Bumps: "the open pull requests whose head is the branch, at the push's time (not the commits' dates)", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: commits_pushed and a force push; a push to the base is believed not to bump",
			rows:   rowsOf(func(p prdomain.CommitsPushed) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
		prdomain.TypeBlobCreated:   none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
		prdomain.TypeTreeCreated:   none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
		prdomain.TypeCommitCreated: none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
		prdomain.TypeTagCreated:    none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
	}
}
