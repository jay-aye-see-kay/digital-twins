package prdb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// gitTime is how commit dates are stored: RFC 3339, keeping the zone (which is
// part of the commit's hash) and whole seconds.
const gitTime = time.RFC3339

func repoIDOf(tx statedb.Tx, fullName string) int64 {
	return statedb.One[int64](tx.DB, `SELECT id FROM repos WHERE full_name_key = ?`, key(fullName))
}

func actorIDOf(tx statedb.Tx, login string) int64 {
	return statedb.One[int64](tx.DB, `SELECT id FROM actors WHERE login_key = ?`, key(login))
}

// insertCommit records a commit and its tree. A commit already there (the same
// SHA is the same commit) is left alone.
func insertCommit(tx statedb.Tx, repoID int64, c *gitmodel.Commit) {
	if body, objs := c.Raw(); body != nil {
		// Its bytes, and its tree's, so loadStore makes the same commit
		// here and in a fork.
		for _, o := range objs {
			insertObject(tx, repoID, o)
		}
		insertObject(tx, repoID, gitmodel.Object{Kind: gitmodel.KindCommit, SHA: c.SHA, Body: body})
	}
	res := statedb.Must(tx.ExecContext(tx.Context(), `INSERT OR IGNORE INTO git_commits
		(repo_id, sha, tree_sha, message, author_name, author_email, authored_at, committer_name, committer_email, committed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		repoID, c.SHA, c.Tree, c.Message, c.Author.Name, c.Author.Email, c.Author.When.Format(gitTime),
		c.Committer.Name, c.Committer.Email, c.Committer.When.Format(gitTime)))
	if n, _ := res.RowsAffected(); n == 0 {
		return
	}
	for i, p := range c.Parents {
		tx.ExecAll(`INSERT INTO git_parents (repo_id, sha, pos, parent_sha) VALUES (?, ?, ?, ?)`, repoID, c.SHA, i, p)
	}
	insertFiles(tx, repoID, c)
}

// insertFiles records a commit's whole tree, and the contents that the repository doesn't have
// yet, which of a large tree are few.
func insertFiles(tx statedb.Tx, repoID int64, c *gitmodel.Commit) {
	if len(c.Files) == 0 {
		return
	}
	blobs, contents := make(map[string]string, len(c.Files)), make(map[string]string, len(c.Files))
	for path, content := range c.Files {
		blobs[path] = gitmodel.BlobSHA(content)
		contents[blobs[path]] = content
	}
	list := statedb.Must(json.Marshal(slices.Sorted(maps.Keys(contents))))
	lacks := statedb.All(tx.DB, scanOne[string], `SELECT value FROM json_each(?2) WHERE NOT EXISTS (SELECT 1 FROM repo_blobs WHERE repo_id = ?1 AND sha = value)`, repoID, string(list))
	for _, blob := range lacks {
		tx.ExecAll(`INSERT OR IGNORE INTO git_blobs (sha, content) VALUES (?, ?)`, blob, contents[blob])
		tx.ExecAll(`INSERT INTO repo_blobs (repo_id, sha, bytes) VALUES (?, ?, ?)`, repoID, blob, len(contents[blob]))
	}
	for path, blob := range blobs {
		tx.ExecAll(`INSERT INTO git_files (repo_id, sha, path, blob_sha, mode) VALUES (?, ?, ?, ?, ?)`, repoID, c.SHA, path, blob, string(c.ModeOf(path)))
	}
}

func setBranch(tx statedb.Tx, repoID int64, name, sha string) {
	tx.ExecAll(`INSERT INTO git_branches (repo_id, name, tip_sha) VALUES (?, ?, ?)
		ON CONFLICT (repo_id, name) DO UPDATE SET tip_sha = excluded.tip_sha WHERE tip_sha <> excluded.tip_sha`, repoID, name, sha)
}

// runInitialCommits gives a repository that starts with content its history:
// a repository created with auto_init its initial commit and default branch,
// and a fork its source's branches.
func runInitialCommits(tx statedb.Tx, w write.Write) {
	switch p := w.Payload.(type) {
	case orgdomain.RepoCreated:
		if !p.AutoInit {
			return
		}
		// The organisation module has chosen the default branch.
		branch := statedb.One[string](tx.DB, `SELECT default_branch FROM repos WHERE full_name_key = ?`, key(p.Owner+"/"+p.Name))
		initialCommit(tx, w, p.Owner+"/"+p.Name, p.Name, p.Description, branch)
		return
	case orgdomain.RepoForked:
		forkHistory(tx, p)
		return
	case orgdomain.RepoGenerated:
		generatedHistory(tx, w, p)
		return
	}
}

// generatedHistory gives a repository made from a template its new history
// (prdomain.GeneratedHistory).
func generatedHistory(tx statedb.Tx, w write.Write, p orgdomain.RepoGenerated) {
	template := repoIDOf(tx, p.Template)
	repoID := repoIDOf(tx, p.Owner+"/"+p.Name)
	defaultBranch := statedb.One[string](tx.DB, `SELECT default_branch FROM repos WHERE id = ?`, template)
	caller := actorIDOf(tx, w.Actor)
	src := statedb.Must(loadStore(tx.Context(), tx, template))
	out := prdomain.GeneratedHistory(src, defaultBranch, p.IncludeAllBranches, prdomain.ActorIdentity(w.Actor, caller), w.At)
	for _, b := range out.Branches() {
		tip, _ := out.Tip(b)
		insertCommit(tx, repoID, tip)
		setBranch(tx, repoID, b, tip.SHA)
	}
}

func initialCommit(tx statedb.Tx, w write.Write, fullName, name, description, branch string) {
	repoID := repoIDOf(tx, fullName)
	creator := actorIDOf(tx, w.Actor)
	setUp := setupDelay(tx)
	root := gitmodel.RootCommit(name, description, gitmodel.Signature{Identity: prdomain.ActorIdentity(w.Actor, creator), When: w.At.Add(setUp)})
	insertCommit(tx, repoID, root)
	setBranch(tx, repoID, branch, root.SHA)
	tx.ExecAll(`INSERT INTO repo_origins (repo_id, name, description, creator_id, created_at, branch, root_sha)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, repoID, name, null(description), creator, ts(w), branch, root.SHA)
}

// forkHistory gives a fork its source's branches as they are now, or the
// default branch alone, with their commits: GitHub's fork is a copy of the source at that moment
// (captured 2026-12-02, forks: its main was the source's tip).
func forkHistory(tx statedb.Tx, p orgdomain.RepoForked) {
	source := repoIDOf(tx, p.Source)
	fork := repoIDOf(tx, p.Owner+"/"+p.Name)
	defaultBranch := statedb.One[string](tx.DB, `SELECT default_branch FROM repos WHERE id = ?`, source)
	src := statedb.Must(loadStore(tx.Context(), tx, source))
	dst := gitmodel.NewStore()
	for _, b := range src.Branches() {
		if p.DefaultBranchOnly && b != defaultBranch {
			continue
		}
		tip, _ := src.Tip(b)
		for _, c := range dst.Fetch(src, tip.SHA) {
			insertCommit(tx, fork, c)
		}
		setBranch(tx, fork, b, tip.SHA)
	}
	tx.ExecAll(`INSERT INTO repo_origins (repo_id, name, description, creator_id, created_at, branch, root_sha)
		SELECT ?, name, description, creator_id, created_at, branch, root_sha FROM repo_origins WHERE repo_id = ?`, fork, source)
}

// fetchHead copies a fork branch's commits into a base repository, as GitHub
// fetches a fork head into refs/pull/N/head (the domain's fetchHead), so the
// base's store can diff, list and test-merge them, and a clone of the base
// has them.
func fetchHead(tx statedb.Tx, baseID, headRepoID int64, branch string) {
	src := statedb.Must(loadStore(tx.Context(), tx, headRepoID))
	tip, ok := src.Tip(branch)
	if !ok {
		panic(fmt.Sprintf("head branch %q of repository %d has no tip", branch, headRepoID))
	}
	dst := statedb.Must(loadStore(tx.Context(), tx, baseID))
	for _, c := range dst.Fetch(src, tip.SHA) {
		insertCommit(tx, baseID, c)
	}
}

// crossHead is the head a pull request spans, for PullRange's frozen head,
// when its head is in a fork and it isn't frozen: the fork branch's tip,
// which fetchHead brought into the base, or once the fork is deleted the
// head it last had. It is the frozen head itself for a frozen pull request,
// and "" for one from its own repository, whose head the base's branch gives.
func crossHead(tx statedb.Tx, id int64) string {
	var (
		cross            int
		headRepo         sql.NullInt64
		branch           string
		frozen, lastHead sql.NullString
	)
	tx.Row(`SELECT head_repo_id IS NOT repo_id, head_repo_id, head_branch, frozen_head_sha, head_sha
		FROM pulls WHERE id = ?`, []any{id}, &cross, &headRepo, &branch, &frozen, &lastHead)
	switch {
	case frozen.Valid:
		return frozen.String
	case cross == 0:
		return ""
	case !headRepo.Valid:
		return lastHead.String
	}
	return statedb.One[string](tx.DB, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, headRepo.Int64, branch)
}

func applyCommitsPushed(tx statedb.Tx, w write.Write, p prdomain.CommitsPushed) {
	repoID := repoIDOf(tx, p.Repo)
	actor := actorIDOf(tx, w.Actor)
	store := statedb.Must(loadStore(tx.Context(), tx, repoID))
	insertPushed(tx, repoID, store, p.Objects)
	tip, made, err := p.Lands(store, prdomain.ActorIdentity(w.Actor, actor), w.At)
	if err != nil {
		panic(fmt.Sprintf("%v", err))
	}
	for _, c := range made {
		insertCommit(tx, repoID, c)
	}
	moveBranch(tx, w, repoID, p.Branch, tip)
	fetchForkHeads(tx, repoID, p.Branch)
	recordPush(tx, repoID, w)
}

// insertPushed records the objects a git push brought (prdomain's verbatim
// push, card 114): each blob, tree and tag as it is, then the commits,
// parents first, as store makes them.
func insertPushed(tx statedb.Tx, repoID int64, store *gitmodel.Store, pushed []prdomain.PushedObject) {
	if len(pushed) == 0 {
		return
	}
	objs := statedb.Must(prdomain.PushedObjects(pushed))
	for _, o := range objs {
		if o.Kind == gitmodel.KindCommit {
			continue
		}
		insertObject(tx, repoID, o)
	}
	commits := statedb.Must(store.PutObjects(objs))
	for _, c := range commits {
		insertCommit(tx, repoID, c)
	}
}

// fileWrite is a contents write (card 111), which is the push of its one commit.
type fileWrite interface {
	write.Payload
	prdomain.BranchMove
	Fits(store *gitmodel.Store, repo orgdomain.RepoInfo, at time.Time) error
	Push(caller gitmodel.Identity) prdomain.CommitsPushed
}

// checkFileWrite: the writer has write, GitHub takes the write as it is (Fits), and the push that
// it is can be made.
func checkFileWrite[P fileWrite](db statedb.DB, w write.Write, p P) error {
	repo, branch := p.MovedBranch()
	a, err := repoAccess(db, w, repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if err := p.Fits(store, a.RepoInfo, w.At); err != nil {
		return err //nolint:wrapcheck // the domain's refusal
	}
	by := prdomain.ActorIdentity(w.Actor, a.By.ID)
	tip, made, err := p.Push(by).Lands(store, by, w.At)
	if err != nil {
		return err
	}
	return checkMove(db, w, a, store, branch, tip, made...)
}

// applyFileWrite applies a contents write as the push it is.
func applyFileWrite[P fileWrite](tx statedb.Tx, w write.Write, p P) {
	actor := actorIDOf(tx, w.Actor)
	applyCommitsPushed(tx, w, p.Push(prdomain.ActorIdentity(w.Actor, actor)))
}

// fetchForkHeads has the base repositories of the open pull requests from a
// fork's branch fetch it, after the branch moved (a push, or a merge into it).
func fetchForkHeads(tx statedb.Tx, repoID int64, branch string) {
	bases := statedb.All(tx.DB, func(r *sql.Rows) (int64, error) {
		var id int64
		return id, r.Scan(&id)
	}, `SELECT DISTINCT repo_id FROM pulls WHERE `+pullIsOpen+` AND head_repo_id = ? AND head_branch = ? AND repo_id <> ? ORDER BY repo_id`,
		repoID, branch, repoID)
	for _, base := range bases {
		fetchHead(tx, base, repoID, branch)
	}
}

// recordPush marks the repository as pushed to at the write's time.
func recordPush(tx statedb.Tx, repoID int64, w write.Write) {
	orgdb.RecordPush(tx, repoID, w.At)
}

// insertObject keeps an object's bytes; one already there is left alone.
func insertObject(tx statedb.Tx, repoID int64, o gitmodel.Object) {
	tx.ExecAll(`INSERT OR IGNORE INTO git_objects (repo_id, sha, kind, body) VALUES (?, ?, ?, ?)`, repoID, o.SHA, o.Kind, o.Body)
}

// checkGitObject: the writer has write, and the repository has what the object is made of.
func checkGitObject[P prdomain.GitObjectEvent](db statedb.DB, w write.Write, p P) error {
	a, err := repoAccess(db, w, p.GitRepo(), orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if _, err := p.Build(store); err != nil {
		return fmt.Errorf("%s: %w", p.WriteType(), err)
	}
	return nil
}

// applyGitObject makes an object write's objects, built from the
// repository's store by the domain's own Build, and records the one it
// answers with. A commit joins the repository's commits.
func applyGitObject[P prdomain.GitObjectEvent](tx statedb.Tx, w write.Write, p P) {
	repoID := repoIDOf(tx, p.GitRepo())
	store := statedb.Must(loadStore(tx.Context(), tx, repoID))
	objs := statedb.Must(p.Build(store))
	for _, o := range objs {
		if o.Kind != gitmodel.KindCommit {
			insertObject(tx, repoID, o)
			continue
		}
		c := statedb.Must(store.CommitFromObject(o.Body))
		insertCommit(tx, repoID, c)
	}
	tx.ExecAll(`INSERT INTO git_object_events (seq, repo_id, sha) VALUES (?, ?, ?)`, w.Seq, repoID, objs[len(objs)-1].SHA)
}

// gitFeature is the commits a push brings and the objects made directly
// (card 108).
func gitFeature() feature {
	return feature{
		tables: gitTables(),
		// What they bump: a push bumps the pull requests from its branch; an object made directly,
		// none.
		writes: []change{
			{statedb.Checked(checkCommitsPushed, applyCommitsPushed), rule{
				Bumps: "the open pull requests whose head is the branch, at the push's time (not the commits' dates)", Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: commits_pushed and a force push; a push to the base is believed not to bump",
				rows:   rowsOf(func(_ statedb.Tx, p prdomain.CommitsPushed) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
			}},
			{statedb.Checked(checkGitObject[prdomain.BlobCreated], applyGitObject[prdomain.BlobCreated]), none(statedb.Believed, "domain-git.md objects: an object no ref names moves no branch")},
			{statedb.Checked(checkGitObject[prdomain.TreeCreated], applyGitObject[prdomain.TreeCreated]), none(statedb.Believed, "domain-git.md objects: an object no ref names moves no branch")},
			{statedb.Checked(checkGitObject[prdomain.CommitCreated], applyGitObject[prdomain.CommitCreated]), none(statedb.Believed, "domain-git.md objects: an object no ref names moves no branch")},
			{statedb.Checked(checkGitObject[prdomain.TagCreated], applyGitObject[prdomain.TagCreated]), none(statedb.Believed, "domain-git.md objects: an object no ref names moves no branch")},
		},
	}
}
