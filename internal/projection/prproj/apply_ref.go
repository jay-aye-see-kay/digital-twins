package prproj

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// A ref made, moved or deleted directly (card 107). A branch's is a
// git_branches row, so the systems see it as they see a push's; any other
// ref is a git_refs row. Making or moving a ref is a push to the repository
// (its pushed_at), and moving a branch moves the open pull requests from it
// (prdomain.BranchMove: the systems' switches take it as a push). believed:
// deleting a ref doesn't move pushed_at (no capture read it after one).

// refFeature is a repository's branches and other refs, and the refs written
// directly (card 107).
func refFeature() feature {
	return feature{
		Name:   "refs",
		Tables: slices.Concat(gitRefTables(), refTables()),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeRefCreated: projection.Checked(checkRefCreated, applyRefCreated),
			prdomain.TypeRefUpdated: projection.Checked(checkRefUpdated, applyRefUpdated),
			prdomain.TypeRefDeleted: projection.Checked(checkRefDeleted, applyRefDeleted),
		},
		Bumps: refBumpRules(),
	}
}

// refBumpRules are the rules for refs written directly (card 107): a
// branch's ref moved is a push without new commits.
func refBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeRefCreated: none(projection.Believed, "domain-git.md refs: no pull request is from a branch that doesn't exist yet"),
		prdomain.TypeRefUpdated: {
			Bumps: pushedHeadBumps, Status: projection.Believed,
			Source: "domain-git.md refs: a branch's ref moved is a push",
			rows: rowsOf(func(p prdomain.RefUpdated) []bump {
				if repo, branch, ok := prdomain.MovedBranchOf(p); ok {
					return []bump{pushedPullsBump(repo, branch)}
				}
				return nil
			}),
		},
		prdomain.TypeRefDeleted: none(projection.Believed, "domain-git.md refs: no pull request names a branch deleted directly"),
	}
}

// pushedHeadBumps is what a push to a branch bumps.
const pushedHeadBumps = "the open pull requests whose head is the branch, as commits_pushed"

func applyRefCreated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.RefCreated) error {
	if err := refObjects(ctx, tx, p.Repo, p.Objects); err != nil {
		return err
	}
	return setRef(ctx, tx, ev, p.Repo, p.Ref, p.SHA)
}

func applyRefUpdated(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.RefUpdated) error {
	if err := refObjects(ctx, tx, p.Repo, p.Objects); err != nil {
		return err
	}
	return setRef(ctx, tx, ev, p.Repo, p.Ref, p.SHA)
}

// refObjects records the objects a git push brought with a ref (card 114).
func refObjects(ctx context.Context, tx projection.Tx, repo string, pushed []prdomain.PushedObject) error {
	if len(pushed) == 0 {
		return nil
	}
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return err
	}
	store, err := loadStore(ctx, tx, repoID)
	if err != nil {
		return err
	}
	return insertPushed(ctx, tx, repoID, store, pushed)
}

func setRef(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo, ref, sha string) error {
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return err
	}
	if b, ok := strings.CutPrefix(ref, gitmodel.HeadsPrefix); ok {
		if err := moveBranch(ctx, tx, ev, repoID, b, sha); err != nil {
			return err
		}
		if err := fetchForkHeads(ctx, tx, repoID, b); err != nil {
			return err
		}
		return recordPush(ctx, tx, repoID, ev)
	}
	kind, err := objectKind(ctx, tx, repoID, sha)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `INSERT INTO git_refs (repo_id, name, sha, kind) VALUES (?, ?, ?, ?)
		ON CONFLICT (repo_id, name) DO UPDATE SET sha = excluded.sha, kind = excluded.kind`, repoID, ref, sha, kind); err != nil {
		return err
	}
	return recordPush(ctx, tx, repoID, ev)
}

// objectKind is the type of an object a ref may point at: a commit of the
// repository or a tag object made directly (card 108).
func objectKind(ctx context.Context, tx projection.Tx, repoID int64, sha string) (string, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM git_commits WHERE repo_id = ? AND sha = ?`, repoID, sha).Scan(&n); err != nil {
		return "", fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if n > 0 {
		return gitmodel.KindCommit, nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM git_objects WHERE repo_id = ? AND sha = ? AND kind = 'tag'`, repoID, sha).Scan(&n); err != nil {
		return "", fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if n == 0 {
		return "", fmt.Errorf("%w: ref target %s isn't a commit or tag of repository %d", projection.ErrFault, sha, repoID)
	}
	return gitmodel.KindTag, nil
}

func applyRefDeleted(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.RefDeleted) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if b, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		return execOne(ctx, tx, `DELETE FROM git_branches WHERE repo_id = ? AND name = ?`, repoID, b)
	}
	return execOne(ctx, tx, `DELETE FROM git_refs WHERE repo_id = ? AND name = ?`, repoID, p.Ref)
}
