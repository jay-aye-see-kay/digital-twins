package prdb

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// GitRef is a ref of a repository as the refs API shows it (card 107): its
// full name, the object it points at and that object's type (commit or
// tag).
type GitRef struct {
	Name string
	SHA  string
	Kind string
}

// GitRefs are a repository's refs, with its ID for their node IDs.
type GitRefs struct {
	RepoID int64
	// Refs are sorted by name as git sorts them (bytewise).
	Refs []GitRef
}

// GitRefs are every ref of a repository the viewer can read: its branches,
// the refs made directly (git_refs), each pull request's refs/pull/N/head,
// and an open pull request's refs/pull/N/merge, its test merge as REST's
// merge_commit_sha names it now (card 137, read_testmerge.go). An unknown
// or hidden repository is ErrNotFound.
func (r *Reader) GitRefs(ctx context.Context, v Viewer, repo string) (GitRefs, error) {
	return r.GitRefsUnder(ctx, v, repo, "")
}

// GitRefsUnder are those of them whose names begin with a prefix.
func (r *Reader) GitRefsUnder(ctx context.Context, v Viewer, repo, prefix string) (GitRefs, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return GitRefs{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return GitRefs{}, err
	}
	branches, err := queryAll(ctx, e.db, func(rows *sql.Rows) (GitRef, error) {
		g := GitRef{Kind: KindCommit}
		return g, rows.Scan(&g.Name, &g.SHA)
	}, `SELECT 'refs/heads/' || name, tip_sha FROM git_branches WHERE repo_id = ?1 AND substr('refs/heads/' || name, 1, length(?2)) = ?2`, repoID, prefix)
	if err != nil {
		return GitRefs{}, err
	}
	direct, err := queryAll(ctx, e.db, func(rows *sql.Rows) (GitRef, error) {
		var g GitRef
		return g, rows.Scan(&g.Name, &g.SHA, &g.Kind)
	}, `SELECT name, sha, kind FROM git_refs WHERE repo_id = ?1 AND substr(name, 1, length(?2)) = ?2`, repoID, prefix)
	if err != nil {
		return GitRefs{}, err
	}
	refs := slices.Concat(branches, direct)
	if strings.HasPrefix(gitmodel.PullsPrefix, prefix) || strings.HasPrefix(prefix, gitmodel.PullsPrefix) {
		pulls, err := pullRefs(ctx, e.db, repoID)
		if err != nil {
			return GitRefs{}, err
		}
		for name, sha := range pulls {
			if strings.HasPrefix(name, prefix) {
				refs = append(refs, GitRef{Name: name, SHA: sha, Kind: KindCommit})
			}
		}
	}
	slices.SortFunc(refs, func(a, b GitRef) int { return strings.Compare(a.Name, b.Name) })
	return GitRefs{RepoID: repoID, Refs: refs}, nil
}

// KindCommit is the Kind of a ref that points at a commit.
const KindCommit = "commit"

// RefDeletion is the event a delete of the ref full in repo is (card 107).
// A branch that heads only closed pull requests of the repository, whose
// head is still there, is the last one's head_ref_deleted: GitHub's
// timeline shows its delete there however it was deleted (captured: ties,
// push-lag, merge-ok and the other captures' teardowns delete the head
// branch of a closed pull request with DELETE git/refs). Any other ref is a
// ref_deleted, which the check refuses (not modelled) for a branch an open
// pull request heads or one names as its base.
func (r *Reader) RefDeletion(ctx context.Context, v Viewer, repo, full string) (write.Payload, error) {
	plain := prdomain.RefDeleted{Repo: repo, Ref: full}
	branch, ok := strings.CutPrefix(full, gitmodel.HeadsPrefix)
	if !ok {
		return plain, nil
	}
	e, err := r.env(ctx, v)
	if err != nil {
		return nil, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return nil, err
	}
	type headPull struct {
		number int
		open   bool
	}
	pulls, err := queryAll(ctx, e.db, func(rows *sql.Rows) (headPull, error) {
		var p headPull
		return p, rows.Scan(&p.number, &p.open)
	}, `SELECT p.number, i.state = 'open' FROM pulls p JOIN issues i ON i.pull_id = p.id
		WHERE p.repo_id = ? AND p.head_repo_id = p.repo_id AND p.head_branch = ? AND p.head_deleted = 0
		ORDER BY p.number`, repoID, branch)
	if err != nil || len(pulls) == 0 {
		return plain, err
	}
	for _, p := range pulls {
		if p.open {
			return plain, nil
		}
	}
	return prdomain.HeadRefDeleted{Repo: repo, Number: pulls[len(pulls)-1].number}, nil
}
