package prdb

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
		tables: slices.Concat(gitRefTables(), refTables()),
		// What they bump, for refs written directly (card 107): a branch's ref moved is a push
		// without new commits.
		writes: []change{
			{statedb.Checked(checkRefCreated, applyRefCreated), none(orgdb.Believed, "domain-git.md refs: no pull request is from a branch that doesn't exist yet")},
			{statedb.Checked(checkRefUpdated, applyRefUpdated), rule{
				Bumps: pushedHeadBumps, Status: orgdb.Believed,
				Source: "domain-git.md refs: a branch's ref moved is a push",
				rows: rowsOf(func(_ statedb.Tx, p prdomain.RefUpdated) []bump {
					if repo, branch, ok := prdomain.MovedBranchOf(p); ok {
						return []bump{pushedPullsBump(repo, branch)}
					}
					return nil
				}),
			}},
			{statedb.Checked(checkRefDeleted, applyRefDeleted), none(orgdb.Believed, "domain-git.md refs: no pull request names a branch deleted directly")},
		},
	}
}

// pushedHeadBumps is what a push to a branch bumps.
const pushedHeadBumps = "the open pull requests whose head is the branch, as commits_pushed"

func applyRefCreated(tx statedb.Tx, w write.Write, p prdomain.RefCreated) {
	refObjects(tx, w, p.Repo, p.Objects)
	setRef(tx, w, p.Repo, p.Ref, p.SHA)
}

func applyRefUpdated(tx statedb.Tx, w write.Write, p prdomain.RefUpdated) {
	refObjects(tx, w, p.Repo, p.Objects)
	setRef(tx, w, p.Repo, p.Ref, p.SHA)
}

// refObjects records the objects a git push brought with a ref (card 114).
func refObjects(tx statedb.Tx, w write.Write, repo string, pushed []prdomain.PushedObject) {
	if len(pushed) == 0 {
		return
	}
	repoID := repoIDOf(tx, repo)
	store := loadStore(tx.DB, repoID)
	insertPushed(tx, w, repoID, store, pushed)
}

func setRef(tx statedb.Tx, w write.Write, repo, ref, sha string) {
	repoID := repoIDOf(tx, repo)
	if b, ok := strings.CutPrefix(ref, gitmodel.HeadsPrefix); ok {
		moveBranch(tx, w, repoID, b, sha)
		fetchForkHeads(tx, w, repoID, b)
		recordPush(tx, repoID, w)
		return
	}
	kind := objectKind(tx, repoID, sha)
	tx.ExecAll(`INSERT INTO git_refs (repo_id, name, sha, kind) VALUES (?, ?, ?, ?)
		ON CONFLICT (repo_id, name) DO UPDATE SET sha = excluded.sha, kind = excluded.kind`, repoID, ref, sha, kind)
	recordPush(tx, repoID, w)
}

// objectKind is the type of an object a ref may point at: a commit of the
// repository or a tag object made directly (card 108).
func objectKind(tx statedb.Tx, repoID int64, sha string) string {
	if tx.Has(`SELECT 1 FROM git_commits WHERE repo_id = ? AND sha = ?`, repoID, sha) {
		return gitmodel.KindCommit
	}
	if !tx.Has(`SELECT 1 FROM git_objects WHERE repo_id = ? AND sha = ? AND kind = 'tag'`, repoID, sha) {
		panic(fmt.Sprintf("ref target %s isn't a commit or tag of repository %d", sha, repoID))
	}
	return gitmodel.KindTag
}

func applyRefDeleted(tx statedb.Tx, _ write.Write, p prdomain.RefDeleted) {
	repoID := repoIDOf(tx, p.Repo)
	if b, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		tx.Exec(`DELETE FROM git_branches WHERE repo_id = ? AND name = ?`, repoID, b)
		return
	}
	tx.Exec(`DELETE FROM git_refs WHERE repo_id = ? AND name = ?`, repoID, p.Ref)
}
