package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// GitHub's test merges as git objects and refs (card 137, docs/git.md).
//
// The mergeable system keeps each test merge's commit fields in test_merges
// but not its tree, which is the three-way merge of its parents. A read that
// needs the commit itself (a clone, the Git Data API, a commit read by SHA
// or by refs/pull/N/merge) makes it again from its parents and identities
// with gitmodel.Store.TestMergeCommit, and checks the SHA is the one the
// write made: the same inputs make the same bytes, so nothing is stored
// twice and a run replays exactly.
//
// refs/pull/N/merge is the test merge REST's merge_commit_sha names while
// the pull request is open (shownMergeSHA: the old one while a new one is
// hidden, none after an open until it is made, none for a conflict).
// believed: GitHub advertises it for open pull requests that merge cleanly
// (observed 2026-11-30 on octocat/Hello-World, for some pull requests,
// unrecorded which), and drops it on a close or a merge; that it follows
// merge_commit_sha's visibility rather than moving at once is the twin's
// choice, so a clone and REST agree at every moment.

// pullMergeRef is refs/pull/<n>/merge.
func pullMergeRef(n int) string { return "refs/pull/" + strconv.Itoa(n) + "/merge" }

// pullHeadRef is refs/pull/<n>/head.
func pullHeadRef(n int) string { return "refs/pull/" + strconv.Itoa(n) + "/head" }

// pullMerges maps each open pull request of the repository that has a test
// merge readable now to its SHA: its refs/pull/N/merge. q must be a read
// (ReadNow).
func pullMerges(ctx context.Context, q statedb.Querier, repoID int64) (map[int]string, error) {
	rows, err := queryAll(ctx, q, func(rows *sql.Rows) (pullHead, error) {
		var h pullHead
		return h, rows.Scan(&h.number, &h.sha)
	}, `SELECT number, sha FROM (SELECT p.number AS number, `+shownMergeSHA+` AS sha
		FROM pulls p JOIN issues i ON i.pull_id = p.id WHERE p.repo_id = ? AND i.state = 'open')
		WHERE sha IS NOT NULL ORDER BY number`, repoID)
	if err != nil {
		return nil, err
	}
	out := make(map[int]string, len(rows))
	for _, h := range rows {
		out[h.number] = h.sha
	}
	return out, nil
}

// pullHeads maps each pull request of the repository to its
// refs/pull/N/head: the head while open, else the head it was frozen at.
func pullHeads(ctx context.Context, q statedb.Querier, repoID int64) (map[int]string, error) {
	rows, err := queryAll(ctx, q, func(rows *sql.Rows) (pullHead, error) {
		var h pullHead
		return h, rows.Scan(&h.number, &h.sha)
	}, `SELECT number, COALESCE(frozen_head_sha, head_sha) FROM pulls
		WHERE repo_id = ? AND COALESCE(frozen_head_sha, head_sha) IS NOT NULL ORDER BY number`, repoID)
	if err != nil {
		return nil, err
	}
	out := make(map[int]string, len(rows))
	for _, h := range rows {
		out[h.number] = h.sha
	}
	return out, nil
}

type pullHead struct {
	number int
	sha    string
}

// testMergeCommits makes test merges of the repository again from store,
// which holds their parents, sorted by SHA: those for which where holds. GitHub
// keeps a superseded one until its gc (believed), and REST's merge_commit_sha may
// still name one (a closed pull request keeps its last).
func testMergeCommits(ctx context.Context, q statedb.Querier, repoID int64, store *gitmodel.Store, where string, args ...any) ([]*gitmodel.Commit, error) {
	type row struct {
		sha, an, ae, at, cn, ce, base, head string
	}
	rows, err := queryAll(ctx, q, func(rows *sql.Rows) (row, error) {
		var x row
		return x, rows.Scan(&x.sha, &x.an, &x.ae, &x.at, &x.cn, &x.ce, &x.base, &x.head)
	}, `SELECT sha, author_name, author_email, authored_at, committer_name, committer_email, base_sha, head_sha
		FROM test_merges WHERE repo_id = ?1 AND `+where+` ORDER BY sha`, append([]any{repoID}, args...)...)
	if err != nil {
		return nil, err
	}
	out := make([]*gitmodel.Commit, 0, len(rows))
	for _, x := range rows {
		if !holds(store, x.base, x.head) {
			continue // made by a write since the store was read
		}
		when, err := time.Parse(gitTime, x.at)
		if err != nil {
			return nil, fmt.Errorf("%w: test merge %s: %w", ErrInconsistent, x.sha, err)
		}
		c, _, err := store.TestMergeCommit(x.base, x.head, gitmodel.Identity{Name: x.an, Email: x.ae}, gitmodel.Identity{Name: x.cn, Email: x.ce}, when)
		if err != nil {
			return nil, fmt.Errorf("%w: test merge %s: %w", ErrInconsistent, x.sha, err)
		}
		if c == nil || c.SHA != x.sha {
			return nil, fmt.Errorf("%w: test merge %s of repository %d doesn't make again", ErrInconsistent, x.sha, repoID)
		}
		out = append(out, c)
	}
	return out, nil
}

func holds(store *gitmodel.Store, shas ...string) bool {
	for _, sha := range shas {
		if _, ok := store.Commit(sha); !ok {
			return false
		}
	}
	return true
}

// pullRefs are where the repository's refs/pull/N/head and refs/pull/N/merge point, by name.
func pullRefs(ctx context.Context, q statedb.Querier, repoID int64) (map[string]string, error) {
	heads, err := pullHeads(ctx, q, repoID)
	if err != nil {
		return nil, err
	}
	merges, err := pullMerges(ctx, q, repoID)
	refs := make(map[string]string, len(heads)+len(merges))
	for n, sha := range heads {
		refs[pullHeadRef(n)] = sha
	}
	for n, sha := range merges {
		refs[pullMergeRef(n)] = sha
	}
	return refs, err
}

// withPullRefs adds each pull request's refs/pull/N/head and refs/pull/N/merge to a
// read's store as refs, so a revision can name them (believed: GitHub resolves
// them as any ref), and has it make the repository's test merges once they are asked
// for: every push to a base makes one for each pull request into it, and hardly
// any is ever read.
func withPullRefs(ctx context.Context, q statedb.Querier, repoID int64, store *gitmodel.Store) {
	parents := store.Clone() // has no more to find
	ctx = context.WithoutCancel(ctx)
	store.FindPullRefs(func() map[string]string { return statedb.Must(pullRefs(ctx, q, repoID)) })
	store.FindMore(func(prefix string) []*gitmodel.Commit {
		where, args := `TRUE`, []any(nil)
		if prefix != "" {
			where = `sha IN (SELECT sha FROM test_merges WHERE repo_id = ?1 AND sha BETWEEN ?2 AND ?3
				UNION ALL SELECT sha FROM test_merges WHERE repo_id = ?1 AND tree_sha BETWEEN ?2 AND ?3)`
			args = []any{prefix, prefix + "g"} // which is after every hexadecimal digit
		}
		merges := statedb.Must(testMergeCommits(ctx, q, repoID, parents, where, args...))
		return merges
	})
}
