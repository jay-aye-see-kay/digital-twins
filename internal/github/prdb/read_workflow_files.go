package prdb

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// ErrNameUnknown means that the twin can't tell what GitHub calls a workflow, as it
// can't read its file whole. The error says which file, and why.
var ErrNameUnknown = errors.New("the workflow's name isn't known")

// nameKey is a workflow file: what its workflow is called depends on nothing else.
type nameKey struct{ path, blob string }

// WorkflowName is what GitHub calls a workflow now: as its file on the default branch
// says, or said when it went, or as its latest run did for one that never was on that
// branch (docs/actions.md#which-workflows-there-are). It is ErrNameUnknown for a file that
// the twin can't read. w is one that the viewer has read.
func (r *Reader) WorkflowName(ctx context.Context, w Workflow) (string, error) {
	if w.BlobSHA == "" {
		return w.RunName, nil
	}
	e, err := r.env(ctx, "") // it is the same for every viewer
	if err != nil {
		return "", err
	}
	return kept(&e.workflowNames, nameKey{w.Path, w.BlobSHA}, func() (string, error) {
		content, err := queryAll(ctx, e.db, statedb.Column[string], `SELECT content FROM git_blobs WHERE sha = ?`, w.BlobSHA)
		if err != nil {
			return "", err
		}
		if len(content) != 1 {
			return "", fmt.Errorf("%w: the file of %s, blob %s", ErrInconsistent, w.Path, w.BlobSHA)
		}
		name, refusals := workflowfile.NameOf(w.Path, []byte(content[0]))
		if len(refusals) > 0 {
			return "", fmt.Errorf("%w: %s: %s", ErrNameUnknown, w.Path, refusals[0])
		}
		return name, nil
	})
}

// HasFile reports whether a commit of a repository, which the viewer has read, has a file
// at the path.
func (r *Reader) HasFile(ctx context.Context, repoID int64, sha, path string) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("file of a commit: %w", err)
	}
	found, err := queryAll(ctx, db, statedb.Column[string], `SELECT mode FROM git_files WHERE repo_id = ? AND sha = ? AND path = ? AND mode IN (?, ?)`,
		repoID, sha, path, string(gitmodel.ModeFile), string(gitmodel.ModeExec))
	return len(found) > 0, err
}
