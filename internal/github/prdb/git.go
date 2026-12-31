package prdb

import (
	"database/sql"
	"fmt"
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

// scanGitTime scans a commit's date.
func scanGitTime(t *time.Time) sql.Scanner { return gitDate{t} }

type gitDate struct{ t *time.Time }

// Scan implements sql.Scanner.
func (d gitDate) Scan(v any) (err error) {
	text, _ := v.(string)
	if *d.t, err = time.Parse(gitTime, text); err != nil {
		return fmt.Errorf("a commit's date: %w", err)
	}
	return nil
}

func repoIDOf(tx statedb.Tx, fullName string) int64 {
	return statedb.One[int64](tx.DB, `SELECT id FROM repos WHERE full_name_key = ?`, key(fullName))
}

func actorIDOf(tx statedb.Tx, login string) int64 {
	return statedb.One[int64](tx.DB, `SELECT id FROM actors WHERE login_key = ?`, key(login))
}

// insertCommit records a commit that a write brings a repository, and its tree. A commit already
// there (the same SHA is the same commit) is left alone. in is a store that has its parents, of any
// repository.
func insertCommit(tx statedb.Tx, w write.Write, repoID int64, in *gitmodel.Store, c *gitmodel.Commit) {
	if body, objs := c.Raw(); body != nil {
		// Its bytes, and its tree's, so loadStore makes the same commit
		// here and in a fork.
		for _, o := range objs {
			insertObject(tx, repoID, o)
		}
		insertObject(tx, repoID, gitmodel.Object{Kind: gitmodel.KindCommit, SHA: c.SHA, Body: body})
	}
	if tx.ExecAll(`INSERT OR IGNORE INTO git_commits
		(repo_id, sha, tree_sha, message, author_name, author_email, authored_at, committer_name, committer_email, committed_at, seq)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		repoID, c.SHA, c.Tree, c.Message, c.Author.Name, c.Author.Email, c.Author.When.Format(gitTime),
		c.Committer.Name, c.Committer.Email, c.Committer.When.Format(gitTime), w.Seq) == 0 {
		return
	}
	for i, p := range c.Parents {
		tx.ExecAll(`INSERT INTO git_parents (repo_id, sha, pos, parent_sha) VALUES (?, ?, ?, ?)`, repoID, c.SHA, i, p)
	}
	var parent *gitmodel.Commit
	if len(c.Parents) > 0 {
		parent, _ = in.Commit(c.Parents[0])
	}
	insertFiles(tx, repoID, c, parent)
	keepCommit(tx, repoID, c)
}

// insertFiles records a commit's whole tree, which is its parent's but for a few files, and the
// contents that the repository doesn't have yet. parent is nil for a first commit.
//
// With new contents goes the repository's size, GitHub's in KB (REST's size, GraphQL's diskUsage):
// the bytes of every distinct file version that any of its commits has, rounded up to whole KB, and
// 0 with no commits (captured: every empty lab repository read 0). GitHub's is its storage on disk,
// packed, with commits and trees, and "is calculated hourly" (its description; captured: a
// repository with one README read 0 on its own page and 4 in its organisation's list later). The
// twin can't derive the one, so replay declares the value (fidelity's causeStorageSize), and doesn't
// model the other: here it moves with the commits, those of a merge group as that is built.
func insertFiles(tx statedb.Tx, repoID int64, c, parent *gitmodel.Commit) {
	if len(c.Files) == 0 {
		return
	}
	was := gitmodel.Commit{}
	if parent != nil {
		was = *parent
		tx.ExecAll(`INSERT INTO git_files (repo_id, sha, path, blob_sha, mode) SELECT repo_id, ?3, path, blob_sha, mode FROM git_files WHERE repo_id = ?1 AND sha = ?2`,
			repoID, was.SHA, c.SHA)
	}
	grown := false
	for path, content := range c.Files {
		if had, ok := was.Files[path]; ok && had == content && was.ModeOf(path) == c.ModeOf(path) {
			continue
		}
		blob := gitmodel.BlobSHA(content)
		if tx.ExecAll(`INSERT OR IGNORE INTO repo_blobs (repo_id, sha, bytes) VALUES (?, ?, ?)`, repoID, blob, len(content)) == 1 {
			tx.ExecAll(`INSERT OR IGNORE INTO git_blobs (sha, content) VALUES (?, ?)`, blob, content)
			grown = true
		}
		tx.ExecAll(`INSERT INTO git_files (repo_id, sha, path, blob_sha, mode) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET blob_sha = excluded.blob_sha, mode = excluded.mode`, repoID, c.SHA, path, blob, string(c.ModeOf(path)))
	}
	for path := range was.Files {
		if _, ok := c.Files[path]; !ok {
			tx.Exec(`DELETE FROM git_files WHERE repo_id = ? AND sha = ? AND path = ?`, repoID, c.SHA, path)
		}
	}
	if grown {
		tx.Exec(`UPDATE repos SET size = (SELECT (SUM(bytes) + 1023) / 1024 FROM repo_blobs WHERE repo_id = ?1) WHERE id = ?1`, repoID)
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
		forkHistory(tx, w, p)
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
	src := loadStore(tx.DB, template)
	out := prdomain.GeneratedHistory(src, defaultBranch, p.IncludeAllBranches, prdomain.ActorIdentity(w.Actor, caller), w.At)
	for _, b := range out.Branches() {
		tip, _ := out.Tip(b)
		insertCommit(tx, w, repoID, out, tip)
		setBranch(tx, repoID, b, tip.SHA)
	}
}

func initialCommit(tx statedb.Tx, w write.Write, fullName, name, description, branch string) {
	repoID := repoIDOf(tx, fullName)
	creator := actorIDOf(tx, w.Actor)
	setUp := setupDelay(tx)
	root := gitmodel.RootCommit(name, description, gitmodel.Signature{Identity: prdomain.ActorIdentity(w.Actor, creator), When: w.At.Add(setUp)})
	insertCommit(tx, w, repoID, nil, root)
	setBranch(tx, repoID, branch, root.SHA)
	tx.ExecAll(`INSERT INTO repo_origins (repo_id, name, description, creator_id, created_at, branch, root_sha)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, repoID, name, null(description), creator, ts(w), branch, root.SHA)
}

// forkHistory gives a fork its source's branches as they are now, or the
// default branch alone, with their commits: GitHub's fork is a copy of the source at that moment
// (captured 2026-12-02, forks: its main was the source's tip).
func forkHistory(tx statedb.Tx, w write.Write, p orgdomain.RepoForked) {
	source := repoIDOf(tx, p.Source)
	fork := repoIDOf(tx, p.Owner+"/"+p.Name)
	defaultBranch := statedb.One[string](tx.DB, `SELECT default_branch FROM repos WHERE id = ?`, source)
	src := loadStore(tx.DB, source)
	dst := gitmodel.NewStore()
	for _, b := range src.Branches() {
		if p.DefaultBranchOnly && b != defaultBranch {
			continue
		}
		tip, _ := src.Tip(b)
		for _, c := range dst.Fetch(src, tip.SHA) {
			insertCommit(tx, w, fork, dst, c)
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
func fetchHead(tx statedb.Tx, w write.Write, baseID, headRepoID int64, branch string) {
	src := loadStore(tx.DB, headRepoID)
	tip, ok := src.Tip(branch)
	if !ok {
		panic(fmt.Sprintf("head branch %q of repository %d has no tip", branch, headRepoID))
	}
	dst := loadStore(tx.DB, baseID)
	for _, c := range dst.Fetch(src, tip.SHA) {
		insertCommit(tx, w, baseID, dst, c)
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
	store := loadStore(tx.DB, repoID)
	insertPushed(tx, w, repoID, store, p.Objects)
	tip, made, err := p.Lands(store, prdomain.ActorIdentity(w.Actor, actor), w.At)
	if err != nil {
		panic(err)
	}
	for _, c := range made {
		insertCommit(tx, w, repoID, store, c)
	}
	moveBranch(tx, w, repoID, p.Branch, tip)
	fetchForkHeads(tx, w, repoID, p.Branch)
	recordPush(tx, repoID, w)
}

// insertPushed records the objects a git push brought (prdomain's verbatim
// push, card 114): each blob, tree and tag as it is, then the commits,
// parents first, as store makes them.
func insertPushed(tx statedb.Tx, w write.Write, repoID int64, store *gitmodel.Store, pushed []prdomain.PushedObject) {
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
		insertCommit(tx, w, repoID, store, c)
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
	store := loadStore(db, a.ID)
	if err := p.Fits(store, a.RepoInfo, w.At); err != nil {
		return err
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
func fetchForkHeads(tx statedb.Tx, w write.Write, repoID int64, branch string) {
	bases := statedb.All(tx.DB, statedb.Column[int64], `SELECT DISTINCT repo_id FROM pulls WHERE `+pullIsOpen+` AND head_repo_id = ? AND head_branch = ? AND repo_id <> ? ORDER BY repo_id`,
		repoID, branch, repoID)
	for _, base := range bases {
		fetchHead(tx, w, base, repoID, branch)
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
	store := loadStore(db, a.ID)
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
	store := loadStore(tx.DB, repoID)
	objs := statedb.Must(p.Build(store))
	for _, o := range objs {
		if o.Kind != gitmodel.KindCommit {
			insertObject(tx, repoID, o)
			continue
		}
		c := statedb.Must(store.CommitFromObject(o.Body))
		insertCommit(tx, w, repoID, store, c)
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
