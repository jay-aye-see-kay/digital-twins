package prproj

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
)

// GitObjects is a repository's git database as a viewer reads it (card
// 108): every object its commits hold and every object made directly, with
// its refs, for the Git Data API's reads and for checking a write's names
// before it is appended. The store is the reader's own copy, with the
// pull requests' test merges and refs/pull/N/head and refs/pull/N/merge
// added (withPullRefs, card 137), which the domain's store doesn't hold.
type GitObjects struct {
	RepoID int64
	Store  *gitmodel.Store
}

// GitObjects loads the git database of a repository the viewer can read.
// An unknown or hidden repository is ErrNotFound.
func (r *Reader) GitObjects(ctx context.Context, v Viewer, repo string) (GitObjects, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return GitObjects{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return GitObjects{}, err
	}
	store, err := loadStore(ctx, e.db, repoID)
	if err != nil {
		return GitObjects{}, err
	}
	if err := withPullRefs(ctx, e.db, repoID, store); err != nil {
		return GitObjects{}, err
	}
	return GitObjects{RepoID: repoID, Store: store}, nil
}

// Resolve is the object a name means where GitHub reads a tree-ish (get-tree
// of a commit, a branch "main" or "heads/main"; captured): a full SHA of an
// object, else a ref under refs/, refs/tags/ or refs/heads/, in git's
// order (gitrevisions(7); the tag and refs/ forms believed).
func (g GitObjects) Resolve(name string) (gitmodel.Object, bool) {
	o, _, ok := g.resolve(name)
	return o, ok
}

// BranchNamed returns the branch name only when the winning ref in Resolve
// names a branch, not when a SHA or another ref points to the same commit.
func (g GitObjects) BranchNamed(name string) (string, bool) {
	_, ref, ok := g.resolve(name)
	branch, isBranch := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
	if !ok || !isBranch {
		return "", false
	}
	return branch, true
}

// resolve also returns the full ref that won, empty for an object ID.
func (g GitObjects) resolve(name string) (gitmodel.Object, string, bool) {
	if o, ok := g.Store.Object(name); ok {
		return o, "", true
	}
	for _, ref := range []string{name, "refs/" + name, "refs/tags/" + name, gitmodel.HeadsPrefix + name} {
		if sha, ok := g.Store.Ref(ref); ok {
			o, found := g.Store.Object(sha)
			return o, ref, found
		}
	}
	return gitmodel.Object{}, "", false
}

// Tag is an annotated tag as the GraphQL API reads it: its name, message as
// stored, tagger with the account the email belongs to, and the object it
// names.
type Tag struct {
	RepoID             int64
	SHA, Name, Message string
	Object, ObjectKind string
	Tagger             *GitIdentity
}

// Tag reads the annotated tag object sha of a repository the viewer can read.
// An unknown repository or object, or one that isn't a tag, is ErrNotFound.
func (r *Reader) Tag(ctx context.Context, v Viewer, repo, sha string) (Tag, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Tag{}, err
	}
	g, err := r.GitObjects(ctx, v, repo)
	if err != nil {
		return Tag{}, err
	}
	o, ok := g.Store.Object(sha)
	if !ok || o.Kind != gitmodel.KindTag {
		return Tag{}, fmt.Errorf("%w: tag %s", ErrNotFound, sha)
	}
	t, err := gitmodel.ParseTag(o.Body)
	if err != nil {
		return Tag{}, fmt.Errorf("%w: tag %s: %w", ErrInconsistent, sha, err)
	}
	out := Tag{RepoID: g.RepoID, SHA: sha, Name: t.Tag, Message: t.Message, Object: t.Object, ObjectKind: t.Type}
	if t.Tagger != nil {
		user, err := e.userOfEmail(ctx, t.Tagger.Email)
		if err != nil {
			return Tag{}, err
		}
		out.Tagger = &GitIdentity{Name: t.Tagger.Name, Email: t.Tagger.Email, At: t.Tagger.When, User: user}
	}
	return out, nil
}

// SearchDelay is the consistency setting's search lag in seconds: commit
// search reads it to refuse what it can't model (the twin keeps no time a
// commit reached a default branch, so no time it was indexed).
func (r *Reader) SearchDelay(ctx context.Context) (int, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("search delay: %w", err)
	}
	s, err := consistproj.Load(ctx, db)
	if err != nil {
		return 0, fmt.Errorf("search delay: %w", err)
	}
	return s.SearchDelay, nil
}
