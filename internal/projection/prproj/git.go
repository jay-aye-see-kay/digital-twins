package prproj

import (
	"context"
	"database/sql"
	"fmt"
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

func repoIDOf(ctx context.Context, tx *sql.Tx, fullName string) (int64, error) {
	return one[int64](ctx, tx, `SELECT id FROM repos WHERE full_name_key = ?`, key(fullName))
}

func actorIDOf(ctx context.Context, tx *sql.Tx, login string) (int64, error) {
	return one[int64](ctx, tx, `SELECT id FROM actors WHERE login_key = ?`, key(login))
}

// loadStore reads a repository's commits, branches and other refs into the git model, the
// same type the domain's index uses, so a push or merge is planned by one
// implementation.
func loadStore(ctx context.Context, tx projection.Querier, repoID int64) (*gitmodel.Store, error) {
	files, modes, err := loadFiles(ctx, tx, repoID)
	if err != nil {
		return nil, err
	}
	parents, err := loadParents(ctx, tx, repoID)
	if err != nil {
		return nil, err
	}
	store := gitmodel.NewStore()
	if err := loadCommits(ctx, tx, repoID, store, files, modes, parents); err != nil {
		return nil, err
	}
	if err := loadObjects(ctx, tx, repoID, store); err != nil {
		return nil, err
	}
	branches, err := queryAll(ctx, tx, func(r *sql.Rows) ([2]string, error) {
		var x [2]string
		return x, scanErr(r.Scan(&x[0], &x[1]))
	}, `SELECT name, tip_sha FROM git_branches WHERE repo_id = ?`, repoID)
	if err != nil {
		return nil, err
	}
	for _, b := range branches {
		store.SetBranch(b[0], b[1])
	}
	refs, err := queryAll(ctx, tx, func(r *sql.Rows) ([2]string, error) {
		var x [2]string
		return x, scanErr(r.Scan(&x[0], &x[1]))
	}, `SELECT name, sha FROM git_refs WHERE repo_id = ?`, repoID)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		store.SetRef(r[0], r[1])
	}
	return store, nil
}

// loadFiles reads every commit's tree: SHA to path to content, and SHA to
// path to mode for the paths that aren't regular files.
func loadFiles(ctx context.Context, tx projection.Querier, repoID int64) (map[string]map[string]string, map[string]map[string]gitmodel.Mode, error) {
	rows, err := queryAll(ctx, tx, func(r *sql.Rows) ([4]string, error) {
		var x [4]string
		return x, scanErr(r.Scan(&x[0], &x[1], &x[2], &x[3]))
	}, `SELECT f.sha, f.path, b.content, f.mode FROM git_files f JOIN git_blobs b ON b.sha = f.blob_sha WHERE f.repo_id = ?`, repoID)
	if err != nil {
		return nil, nil, err
	}
	files := map[string]map[string]string{}
	modes := map[string]map[string]gitmodel.Mode{}
	for _, f := range rows {
		if files[f[0]] == nil {
			files[f[0]] = map[string]string{}
		}
		files[f[0]][f[1]] = f[2]
		if m := gitmodel.Mode(f[3]); m != gitmodel.ModeFile {
			if modes[f[0]] == nil {
				modes[f[0]] = map[string]gitmodel.Mode{}
			}
			modes[f[0]][f[1]] = m
		}
	}
	return files, modes, nil
}

// loadParents reads every commit's parents, in order.
func loadParents(ctx context.Context, tx projection.Querier, repoID int64) (map[string][]string, error) {
	rows, err := queryAll(ctx, tx, func(r *sql.Rows) ([2]string, error) {
		var x [2]string
		return x, scanErr(r.Scan(&x[0], &x[1]))
	}, `SELECT sha, parent_sha FROM git_parents WHERE repo_id = ? ORDER BY sha, pos`, repoID)
	if err != nil {
		return nil, err
	}
	parents := map[string][]string{}
	for _, p := range rows {
		parents[p[0]] = append(parents[p[0]], p[1])
	}
	return parents, nil
}

type commitRow struct {
	sha, tree, message string
	an, ae, ad         string
	cn, ce, cd         string
}

func loadCommits(ctx context.Context, tx projection.Querier, repoID int64, store *gitmodel.Store, files map[string]map[string]string, modes map[string]map[string]gitmodel.Mode, parents map[string][]string) error {
	commits, err := queryAll(ctx, tx, func(r *sql.Rows) (commitRow, error) {
		var x commitRow
		return x, scanErr(r.Scan(&x.sha, &x.tree, &x.message, &x.an, &x.ae, &x.ad, &x.cn, &x.ce, &x.cd))
	}, `SELECT sha, tree_sha, message, author_name, author_email, authored_at, committer_name, committer_email, committed_at
		FROM git_commits c WHERE repo_id = ?
		AND NOT EXISTS (SELECT 1 FROM git_objects o WHERE o.repo_id = c.repo_id AND o.sha = c.sha)
		ORDER BY sha`, repoID)
	if err != nil {
		return err
	}
	for _, x := range commits {
		ad, err := time.Parse(gitTime, x.ad)
		if err != nil {
			return fmt.Errorf("%w: author date of %s: %w", projection.ErrDatabase, x.sha, err)
		}
		cd, err := time.Parse(gitTime, x.cd)
		if err != nil {
			return fmt.Errorf("%w: committer date of %s: %w", projection.ErrDatabase, x.sha, err)
		}
		store.Add(&gitmodel.Commit{
			SHA: x.sha, Tree: x.tree, Message: x.message, Parents: parents[x.sha], Files: files[x.sha], Modes: modes[x.sha],
			Author:    gitmodel.Signature{Identity: gitmodel.Identity{Name: x.an, Email: x.ae}, When: ad},
			Committer: gitmodel.Signature{Identity: gitmodel.Identity{Name: x.cn, Email: x.ce}, When: cd},
		})
	}
	return nil
}

// insertCommit records a commit and its tree. A commit already there (the same
// SHA is the same commit) is left alone.
func insertCommit(ctx context.Context, tx *sql.Tx, repoID int64, c *gitmodel.Commit) error {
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
	for path, content := range c.Files {
		blob := gitmodel.BlobSHA(content)
		if err := exec(ctx, tx, `INSERT OR IGNORE INTO git_blobs (sha, content) VALUES (?, ?)`, blob, content); err != nil {
			return err
		}
		if err := exec(ctx, tx, `INSERT INTO git_files (repo_id, sha, path, blob_sha, mode) VALUES (?, ?, ?, ?, ?)`, repoID, c.SHA, path, blob, string(c.ModeOf(path))); err != nil {
			return err
		}
	}
	return nil
}

func setBranch(ctx context.Context, tx *sql.Tx, repoID int64, name, sha string) error {
	return exec(ctx, tx, `INSERT INTO git_branches (repo_id, name, tip_sha) VALUES (?, ?, ?)
		ON CONFLICT (repo_id, name) DO UPDATE SET tip_sha = excluded.tip_sha`, repoID, name, sha)
}

// runInitialCommits gives a repository that starts with content its history:
// a repository created with auto_init its initial commit and default branch,
// and a fork its source's branches. The initial commit is built with the same
// function and identity as the domain's index (gitmodel.RootCommit,
// prdomain.ActorIdentity), so both report one SHA.
func runInitialCommits(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case orgdomain.RepoCreated:
		if !p.AutoInit {
			return nil
		}
		// The organisation module has chosen the default branch
		// (orgdomain.Domain.NewRepoBranch's rule).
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

// generatedHistory gives a repository made from a template its new history,
// built as the domain's index builds it (prdomain.GeneratedHistory).
func generatedHistory(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p orgdomain.RepoGenerated) error {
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

func initialCommit(ctx context.Context, tx *sql.Tx, ev eventlog.Event, fullName, name, description, branch string) error {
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
// default branch alone, with their commits (as the domain's index does,
// prdomain's forked): GitHub's fork is a copy of the source at that moment
// (captured 2026-12-02, forks: its main was the source's tip).
func forkHistory(ctx context.Context, tx *sql.Tx, p orgdomain.RepoForked) error {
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
func fetchHead(ctx context.Context, tx *sql.Tx, baseID, headRepoID int64, branch string) error {
	src, err := loadStore(ctx, tx, headRepoID)
	if err != nil {
		return err
	}
	tip, ok := src.Tip(branch)
	if !ok {
		return fmt.Errorf("%w: head branch %q of repository %d has no tip", projection.ErrApply, branch, headRepoID)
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
func crossHead(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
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

func applyCommitsPushed(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p prdomain.CommitsPushed) error {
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
	tip := p.SHA
	if tip != "" {
		if err := insertPushed(ctx, tx, repoID, store, p.Objects); err != nil {
			return err
		}
	} else {
		commits, err := store.PlanPush(p.Branch, p.From, p.Force, p.Specs(prdomain.ActorIdentity(ev.Actor, actor), ev.At))
		if err != nil {
			return fmt.Errorf("%w: %w", projection.ErrApply, err)
		}
		for _, c := range commits {
			if err := insertCommit(ctx, tx, repoID, c); err != nil {
				return err
			}
		}
		tip = commits[len(commits)-1].SHA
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
func insertPushed(ctx context.Context, tx *sql.Tx, repoID int64, store *gitmodel.Store, pushed []prdomain.PushedObject) error {
	if len(pushed) == 0 {
		return nil
	}
	objs, err := prdomain.PushedObjects(pushed)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrApply, err)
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
		return fmt.Errorf("%w: %w", projection.ErrApply, err)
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
	Push(caller gitmodel.Identity) prdomain.CommitsPushed
}

// applyFileWrite applies a contents write as the push it is.
func applyFileWrite[P fileWrite](ctx context.Context, tx *sql.Tx, ev eventlog.Event, p P) error {
	actor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return applyCommitsPushed(ctx, tx, ev, p.Push(prdomain.ActorIdentity(ev.Actor, actor)))
}

// fetchForkHeads has the base repositories of the open pull requests from a
// fork's branch fetch it, after the branch moved (a push, or a merge into it).
func fetchForkHeads(ctx context.Context, tx *sql.Tx, repoID int64, branch string) error {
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
func recordPush(ctx context.Context, tx *sql.Tx, repoID int64, ev eventlog.Event) error {
	if err := orgproj.RecordPush(ctx, tx, repoID, ev.At); err != nil {
		return fmt.Errorf("record the push: %w", err)
	}
	return nil
}

// loadObjects reads the objects kept as bytes (git_objects) into store, in
// the order they came: a commit is made from its bytes once its tree and
// parents are there (loadCommits added the commits built from specs).
func loadObjects(ctx context.Context, tx projection.Querier, repoID int64, store *gitmodel.Store) error {
	objs, err := queryAll(ctx, tx, func(r *sql.Rows) (gitmodel.Object, error) {
		var o gitmodel.Object
		return o, scanErr(r.Scan(&o.Kind, &o.SHA, &o.Body))
	}, `SELECT kind, sha, body FROM git_objects WHERE repo_id = ? ORDER BY pos`, repoID)
	if err != nil {
		return err
	}
	if err := prdomain.PutGitObjects(store, objs); err != nil {
		return fmt.Errorf("%w: repository %d's objects: %w", projection.ErrDatabase, repoID, err)
	}
	return nil
}

// insertObject keeps an object's bytes; one already there is left alone.
func insertObject(ctx context.Context, tx *sql.Tx, repoID int64, o gitmodel.Object) error {
	return exec(ctx, tx, `INSERT OR IGNORE INTO git_objects (repo_id, sha, kind, body) VALUES (?, ?, ?, ?)`, repoID, o.SHA, o.Kind, o.Body)
}

// applyGitObject makes an object event's objects, built from the
// repository's store by the domain's own Build, and records the one it
// answers with. A commit joins the repository's commits.
func applyGitObject[P prdomain.GitObjectEvent](ctx context.Context, tx *sql.Tx, ev eventlog.Event, p P) error {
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
		return fmt.Errorf("%w: %w", projection.ErrApply, err)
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
			return fmt.Errorf("%w: %w", projection.ErrApply, err)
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
		Handlers: map[eventlog.Type]handler{
			prdomain.TypeCommitsPushed: handle(applyCommitsPushed),
			prdomain.TypeBlobCreated:   handle(applyGitObject[prdomain.BlobCreated]),
			prdomain.TypeTreeCreated:   handle(applyGitObject[prdomain.TreeCreated]),
			prdomain.TypeCommitCreated: handle(applyGitObject[prdomain.CommitCreated]),
			prdomain.TypeTagCreated:    handle(applyGitObject[prdomain.TagCreated]),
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
