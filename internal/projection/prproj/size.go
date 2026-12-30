package prproj

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// runRepoSize derives repos.size, GitHub's size of a repository in KB (REST's
// size, GraphQL's diskUsage), from its content: the bytes of every distinct
// file version any of its commits holds (repo_blobs), rounded up to whole KB, and 0 for a
// repository with no commits (captured: every empty lab repository read 0).
//
// GitHub's size is its storage on disk (packed, compressed objects, commits
// and trees included), recomputed some time after a push (captured: a
// repository with one README read 0 on its own page and 4 in its
// organisation's list later; sandbox-a 192), which the twin can't derive, so
// replay declares the value (fidelity's causeStorageSize) and compares its
// type. Only the repositories an event can add commits to are recomputed, after the types
// that the event type table (typetable) says:
// those in the fork network of a new repository (its initial commit), a fork
// (its source's history), a repository made from a template (its new history), a push (fetched into the base of each pull request
// from the branch), a ref that git pushes, a commit made as an object, a contents write, a merge of branches, a fork's sync, a revert, an opened or reopened pull request (its head fetched into
// its base) and a merge.
func runRepoSize(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	const size = `UPDATE repos SET size = (SELECT (COALESCE(SUM(bytes), 0) + 1023) / 1024 FROM (`
	if everywhere(ctx) {
		return exec(ctx, tx, size+`SELECT length(CAST(content AS BLOB)) AS bytes FROM git_blobs WHERE sha IN (SELECT blob_sha FROM git_files WHERE repo_id = repos.id)))`)
	}
	var repo string
	switch p := ev.Payload.(type) {
	case orgdomain.RepoCreated:
		repo = p.Owner + "/" + p.Name
	case orgdomain.RepoForked:
		repo = p.Owner + "/" + p.Name
	case orgdomain.RepoGenerated:
		repo = p.Owner + "/" + p.Name
	case prdomain.CommitsPushed:
		repo = p.Repo
	case prdomain.CommitCreated: // no ref has it yet, and it is stored
		repo = p.Repo
	case prdomain.RefCreated: // a git push of a new branch or tag brings its commits
		repo = p.Repo
	case prdomain.RefUpdated:
		repo = p.Repo
	case prdomain.FileCommitted:
		repo = p.Repo
	case prdomain.BranchCommitted:
		repo = p.Repo
	case prdomain.BranchesMerged:
		repo = p.Repo
	case prdomain.ForkSynced:
		repo = p.Repo
	case prdomain.CommitReverted:
		repo = p.Repo
	case prdomain.PROpened, prdomain.PRReopened, prdomain.PRMerged, prdomain.MergeGroupMerged:
		repo, _ = eventRepo(ev)
	default:
		return fmt.Errorf("%w: the event type table has the size worked out after %s, and runRepoSize doesn't say of which repository", ErrPayload, ev.Type())
	}
	return exec(ctx, tx, size+`SELECT bytes FROM repo_blobs WHERE repo_id = repos.id))
		WHERE network_id = (SELECT network_id FROM repos WHERE full_name_key = ?)`, key(repo))
}
