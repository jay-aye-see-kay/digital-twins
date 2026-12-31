package prdb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A repository's git store, for a check, a change and a read alike. The rows are the truth, and
// what is kept of them from one load to the next (statedb.KeptBy) is read again as far as it can
// have changed: the commits and the objects that came since the last, which only go with their
// repository, and the refs that moved since (apply_latest_push.go).

// loadStore is a repository's commits, objects, branches and other refs as they are now, for
// the caller to change if it likes.
func loadStore(db statedb.DB, repoID int64) (store *gitmodel.Store) {
	statedb.KeptBy(db, storeKey(repoID), newKeptStore, func(k *keptStore) {
		k.catchUp(db, repoID)
		store = k.store.Clone()
	})
	return store
}

// Store is loadStore for a story's step.
func Store(db statedb.DB, repoID int64) *gitmodel.Store { return loadStore(db, repoID) }

// storeKey is what a repository's store is kept under: its ID, which no other gets.
type storeKey int64

// keptStore is what is kept of a repository's store, and how far it has read.
type keptStore struct {
	store *gitmodel.Store
	// seq is the last write whose commits it has, pos the last object, and moved the last write
	// that moved a ref.
	seq, pos, moved int64
	// blobs are the contents of the files, by the blobs' IDs.
	blobs map[string]string
}

func newKeptStore() *keptStore {
	return &keptStore{store: gitmodel.NewStore(), blobs: map[string]string{}}
}

// runForgetStores drops the stores of repositories that are no more.
func runForgetStores(tx statedb.Tx, w write.Write) {
	if _, ok := w.Payload.(orgdomain.RepoDeleted); !ok {
		return
	}
	repos := statedb.All(tx.DB, statedb.Column[int64], `SELECT id FROM repos ORDER BY id`)
	statedb.Forget(tx, func(k storeKey) bool { return !slices.Contains(repos, int64(k)) })
}

// newCommits are the commits of the repository in ?1 that a store may lack, which has those
// of the writes up to ?2, but maybe not all of the last.
const newCommits = `(SELECT sha FROM git_commits WHERE repo_id = ?1 AND seq >= ?2)`

// catchUp reads what came to the repository since the last time.
func (k *keptStore) catchUp(q statedb.DB, repoID int64) {
	since := k.seq
	commits := statedb.All(q, func(r *sql.Rows) (commitRow, error) {
		var x commitRow
		return x, r.Scan(&x.sha, &x.tree, &x.message, &x.an, &x.ae, scanGitTime(&x.ad), &x.cn, &x.ce, scanGitTime(&x.cd), &x.seq, &x.object)
	}, `SELECT c.sha, c.tree_sha, c.message, c.author_name, c.author_email, c.authored_at, c.committer_name, c.committer_email, c.committed_at,
			c.seq, EXISTS (SELECT 1 FROM git_objects o WHERE o.repo_id = c.repo_id AND o.sha = c.sha)
		FROM `+newCommits+` n CROSS JOIN git_commits c ON c.repo_id = ?1 AND c.sha = n.sha ORDER BY c.sha`, repoID, since)
	lacks := false
	for _, x := range commits {
		k.seq = max(k.seq, x.seq)
		lacks = lacks || !x.object && !k.has(x.sha)
	}
	if lacks {
		k.addCommits(q, repoID, since, commits)
	}
	k.addObjects(q, repoID)
	k.store.Index()
	k.addRefs(q, repoID)
}

// addRefs has the refs be where the writes since the last time left them, and where this one, if one
// is being made, has touched them.
func (k *keptStore) addRefs(q statedb.DB, repoID int64) {
	statedb.All(q, func(r *sql.Rows) (none struct{}, err error) {
		var name string
		var sha sql.NullString
		var seq int64
		if err := r.Scan(&name, &sha, &seq); err != nil {
			return none, err
		}
		if k.moved = max(k.moved, seq); sha.Valid {
			k.store.SetRef(name, sha.String)
		} else {
			k.store.DeleteRef(name)
		}
		return none, nil
	}, `SELECT name, sha, seq FROM ref_moves WHERE repo_id = ?1 AND seq > ?2 AND name NOT IN (SELECT name FROM touched_refs WHERE repo_id = ?1)
		UNION ALL SELECT name, sha, 0 FROM touched WHERE repo_id = ?1`, repoID, k.moved)
}

// keepCommit gives the store that is kept of a repository a commit that a write has just made, so
// that nobody reads its whole tree back.
func keepCommit(tx statedb.Tx, repoID int64, c *gitmodel.Commit) {
	statedb.KeptBy(tx.DB, storeKey(repoID), newKeptStore, func(k *keptStore) {
		if !k.has(c.SHA) {
			k.store.Add(c)
		}
	})
}

func (k *keptStore) has(sha string) bool {
	_, ok := k.store.Commit(sha)
	return ok
}

type commitRow struct {
	sha, tree, message string
	an, ae, cn, ce     string
	ad, cd             time.Time
	seq                int64
	object             bool // made from its bytes, which git_objects has
}

// addCommits adds those of the commits that it lacks and that aren't made from an object.
func (k *keptStore) addCommits(q statedb.DB, repoID, since int64, commits []commitRow) {
	parents := statedb.All(q, func(r *sql.Rows) ([2]string, error) {
		var x [2]string
		return x, r.Scan(&x[0], &x[1])
	}, `SELECT p.sha, p.parent_sha FROM `+newCommits+` n CROSS JOIN git_parents p ON p.repo_id = ?1 AND p.sha = n.sha ORDER BY p.sha, p.pos`, repoID, since)
	parentsOf := map[string][]string{}
	for _, p := range parents {
		parentsOf[p[0]] = append(parentsOf[p[0]], p[1])
	}
	trees := k.treesOf(q, repoID, since)
	for _, x := range commits {
		if x.object || k.has(x.sha) {
			continue
		}
		k.store.Add(&gitmodel.Commit{
			SHA: x.sha, Tree: x.tree, Message: x.message, Parents: parentsOf[x.sha], Files: trees[x.sha].files, Modes: trees[x.sha].modes,
			Author:    gitmodel.Signature{Identity: gitmodel.Identity{Name: x.an, Email: x.ae}, When: x.ad},
			Committer: gitmodel.Signature{Identity: gitmodel.Identity{Name: x.cn, Email: x.ce}, When: x.cd},
		})
	}
}

// commitTree is a commit's files, and the modes of those that aren't regular ones.
type commitTree struct {
	files map[string]string
	modes map[string]gitmodel.Mode
}

// treesOf reads the trees of the new commits, by their SHAs.
func (k *keptStore) treesOf(q statedb.DB, repoID, since int64) map[string]commitTree {
	type file struct{ sha, path, blob, mode string }
	files := statedb.All(q, func(r *sql.Rows) (file, error) {
		var x file
		return x, r.Scan(&x.sha, &x.path, &x.blob, &x.mode)
	}, `SELECT f.sha, f.path, f.blob_sha, f.mode FROM `+newCommits+` n CROSS JOIN git_files f ON f.repo_id = ?1 AND f.sha = n.sha`, repoID, since)
	lacks := map[string]bool{}
	for _, f := range files {
		if _, ok := k.blobs[f.blob]; !ok {
			lacks[f.blob] = true
		}
	}
	k.addBlobs(q, slices.Sorted(maps.Keys(lacks)))
	out := map[string]commitTree{}
	for _, f := range files {
		t := out[f.sha]
		if t.files == nil {
			t.files = map[string]string{}
		}
		t.files[f.path] = k.blobs[f.blob]
		if m := gitmodel.Mode(f.mode); m != gitmodel.ModeFile {
			if t.modes == nil {
				t.modes = map[string]gitmodel.Mode{}
			}
			t.modes[f.path] = m
		}
		out[f.sha] = t
	}
	return out
}

// addBlobs reads the contents of these blobs.
func (k *keptStore) addBlobs(q statedb.DB, shas []string) {
	if len(shas) == 0 {
		return
	}
	for _, b := range statedb.All(q, func(r *sql.Rows) ([2]string, error) {
		var x [2]string
		return x, r.Scan(&x[0], &x[1])
	}, `SELECT b.sha, b.content FROM json_each(?) j CROSS JOIN git_blobs b ON b.sha = j.value`, string(statedb.Must(json.Marshal(shas)))) {
		k.blobs[b[0]] = b[1]
	}
}

// addObjects adds the new objects that are kept as bytes (git_objects), in the order they
// came: a commit is made from its bytes once its tree and parents are there, which those of
// addCommits may be.
func (k *keptStore) addObjects(q statedb.DB, repoID int64) {
	objs := statedb.All(q, func(r *sql.Rows) (gitmodel.Object, error) {
		var o gitmodel.Object
		return o, r.Scan(&k.pos, &o.Kind, &o.SHA, &o.Body)
	}, `SELECT pos, kind, sha, body FROM git_objects WHERE repo_id = ? AND pos > ? ORDER BY pos`, repoID, k.pos)
	if err := prdomain.PutGitObjects(k.store, objs); err != nil {
		panic(fmt.Sprintf("repository %d's objects: %v", repoID, err))
	}
}
