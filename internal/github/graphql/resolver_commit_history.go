package graphql

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A commit's history and changes, and a ref compared with another, over
// GraphQL (card 109, docs/domain-git.md#history): the same walks REST's
// list-commits and compare-commits make (prproj.Reader.History,
// prproj.GitObjects.Compare). No git-graphql recording exists yet (card
// 051), so all of it is believed:
//
//   - history is git log from the commit, newest first, with positional
//     cursors (GitHub's are "SHA N"; a consumer treats them as opaque);
//     since and until bound the committer date, inclusive; author's id
//     takes precedence over its emails, as the schema says;
//   - additions, deletions and changedFilesIfAvailable count the commit's
//     changes against its first parent, as REST's stats and files do;
//   - compare(headRef:) resolves headRef as REST's compare resolves an end
//     (a branch, a tag or a SHA), and is null for one that names no
//     commit, as ref(qualifiedName:) is for a missing ref; its commits are
//     the head's commits the base lacks, oldest first, as REST's.

// commitGit is the repository's git database and the commit a Commit model
// names, as the viewer sees them.
func (cr commitResolver) commitGit(ctx context.Context, obj *model.Commit) (prproj.GitObjects, *gitmodel.Commit, error) {
	_, c, err := cr.commitRepo(ctx, obj)
	if err != nil {
		return prproj.GitObjects{}, nil, err
	}
	g, err := cr.r.pulls.GitObjects(ctx, viewerOf(ctx), c.Repo)
	if err != nil {
		return prproj.GitObjects{}, nil, fail(err, "Could not resolve to a Repository.")
	}
	gc, ok := g.Store.Commit(c.SHA)
	if !ok {
		return prproj.GitObjects{}, nil, fmt.Errorf("%w: commit %s isn't in the git database", ErrUnexpected, c.SHA)
	}
	return g, gc, nil
}

// History is the commits reachable from the commit, newest first.
func (cr commitResolver) History(ctx context.Context, obj *model.Commit, after *string, author *model.CommitAuthor, before *string, first, last *int, path, since, until *string) (*model.CommitHistoryConnection, error) {
	g, c, err := cr.commitGit(ctx, obj)
	if err != nil {
		return nil, err
	}
	f := prproj.HistoryFilter{}
	if path != nil {
		f.Path = *path
	}
	if author != nil {
		switch {
		case author.ID != nil:
			if f.Author, err = cr.r.userOfNode(ctx, *author.ID); err != nil {
				return nil, err
			}
		case author.Emails != nil:
			f.AuthorEmails = author.Emails
		}
	}
	if f.Since, err = gitTimestamp("since", since); err != nil {
		return nil, err
	}
	if f.Until, err = gitTimestamp("until", until); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	shas, err := cr.r.pulls.History(ctx, v, g, c.SHA, f)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return serveConn(ctx, prArgs(first, last, after, before, "history"), true,
		func(p projection.PageArgs) (projection.Paged[string], error) {
			return projection.PaginatePositions(shas, p)
		},
		plainConn[model.CommitEdge, model.CommitHistoryConnection](func(sha string) (*model.Commit, error) {
			return cr.r.commitByOid(ctx, g.RepoID, sha)
		}))
}

// commitByOid is a commit of the repository as a Commit model.
func (r *Resolver) commitByOid(ctx context.Context, repoID int64, sha string) (*model.Commit, error) {
	pc, err := r.pulls.Commit(ctx, viewerOf(ctx), repoID, sha)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Commit with the oid of '"+sha+"'.")
	}
	return commitModel(pc), nil
}

// gitTimestamp is a history bound: unset is unbounded, and anything but an
// ISO 8601 time with a zone is not implemented (GitHub's GitTimestamp
// parsing of other forms isn't known).
func gitTimestamp(arg string, s *string) (time.Time, error) {
	if s == nil {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, *s)
	if err != nil {
		return time.Time{}, notImplementedArg("Commit.history(" + arg + ") not in ISO 8601 with a zone")
	}
	return t, nil
}

// changes are the commit's files against its first parent.
func (cr commitResolver) changes(ctx context.Context, obj *model.Commit) ([]prproj.File, error) {
	g, c, err := cr.commitGit(ctx, obj)
	if err != nil {
		return nil, err
	}
	return g.CommitFiles(c), nil
}

// Additions is the lines the commit adds.
func (cr commitResolver) Additions(ctx context.Context, obj *model.Commit) (int, error) {
	files, err := cr.changes(ctx, obj)
	n := 0
	for _, f := range files {
		n += f.Additions
	}
	return n, err
}

// Deletions is the lines the commit removes.
func (cr commitResolver) Deletions(ctx context.Context, obj *model.Commit) (int, error) {
	files, err := cr.changes(ctx, obj)
	n := 0
	for _, f := range files {
		n += f.Deletions
	}
	return n, err
}

// ChangedFilesIfAvailable is how many files the commit changes; the twin
// always can count them.
func (cr commitResolver) ChangedFilesIfAvailable(ctx context.Context, obj *model.Commit) (*int, error) {
	files, err := cr.changes(ctx, obj)
	if err != nil {
		return nil, err
	}
	n := len(files)
	return &n, nil
}

// Compare is the ref's commit compared with headRef's.
func (rr refResolver) Compare(ctx context.Context, obj *model.Ref, headRef string) (*model.Comparison, error) {
	repo, ref, ok, err := rr.r.refOfNode(ctx, obj.ID)
	if err != nil || !ok {
		return nil, err
	}
	g, err := rr.r.pulls.GitObjects(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	base, okB := g.Commit(ref.SHA)
	head, okH := g.Commit(headRef)
	if !okB || !okH {
		return nil, nil //nolint:nilnil // null, as for a ref that isn't there
	}
	cmp, ok := g.Compare(base, head)
	if !ok {
		return nil, notImplementedArg("Ref.compare(headRef) of a commit with no history in common")
	}
	baseM, err := rr.r.commitByOid(ctx, g.RepoID, base.SHA)
	if err != nil {
		return nil, err
	}
	headM, err := rr.r.commitByOid(ctx, g.RepoID, head.SHA)
	if err != nil {
		return nil, err
	}
	statuses := map[string]model.ComparisonStatus{
		"identical": model.ComparisonStatusIdentical, "ahead": model.ComparisonStatusAhead,
		"behind": model.ComparisonStatusBehind, "diverged": model.ComparisonStatusDiverged,
	}
	return &model.Comparison{
		AheadBy: len(cmp.Ahead), BehindBy: len(cmp.Behind), Status: statuses[cmp.Status()],
		BaseTarget: baseM, HeadTarget: headM,
	}, nil
}

// Comparison implements exec.ResolverRoot.
func (r *Resolver) Comparison() exec.ComparisonResolver { return comparisonResolver{r: r} }

type comparisonResolver struct {
	UnimplementedComparison
	r *Resolver
}

// Commits are the head's commits the base lacks, oldest first.
func (cr comparisonResolver) Commits(ctx context.Context, obj *model.Comparison, after, before *string, first, last *int) (*model.ComparisonCommitConnection, error) {
	base, okB := obj.BaseTarget.(*model.Commit)
	head, okH := obj.HeadTarget.(*model.Commit)
	if !okB || !okH {
		return nil, fmt.Errorf("%w: a comparison's ends aren't commits", ErrUnexpected)
	}
	repoID, baseSHA, err := ids.ParseCommitNode(base.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, base.ID)
	}
	repo, err := cr.r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	g, err := cr.r.pulls.GitObjects(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	b, okB := g.Store.Commit(baseSHA)
	h, okH := g.Store.Commit(head.Oid)
	if !okB || !okH {
		return nil, fmt.Errorf("%w: a comparison's ends aren't in the git database", ErrUnexpected)
	}
	cmp, _ := g.Compare(b, h)
	authors, err := cr.authorCount(ctx, g.RepoID, cmp.Ahead)
	if err != nil {
		return nil, err
	}
	return serveConn(ctx, prArgs(first, last, after, before, "commits"), true,
		func(p projection.PageArgs) (projection.Paged[string], error) {
			return projection.PaginatePositions(cmp.Ahead, p)
		},
		connModel[string, model.Commit, model.CommitEdge, model.ComparisonCommitConnection]{
			node: func(sha string) (*model.Commit, error) { return cr.r.commitByOid(ctx, g.RepoID, sha) },
			edge: func(cursor string, n *model.Commit) *model.CommitEdge {
				return &model.CommitEdge{Cursor: cursor, Node: n}
			},
			assemble: func(nodes []*model.Commit, edges []*model.CommitEdge, total int, info *model.PageInfo) *model.ComparisonCommitConnection {
				return &model.ComparisonCommitConnection{Edges: edges, Nodes: nodes, PageInfo: info, TotalCount: total, AuthorCount: authors}
			},
		})
}

// authorCount is the number of different people who wrote the commits, as
// authors or as co-authors in Co-authored-by trailers, told apart by email
// regardless of case (believed: the schema's "the total count of authors
// and co-authors across all commits"; not captured).
func (cr comparisonResolver) authorCount(ctx context.Context, repoID int64, shas []string) (int, error) {
	seen := map[string]bool{}
	for _, sha := range shas {
		c, err := cr.r.pulls.Commit(ctx, viewerOf(ctx), repoID, sha)
		if err != nil {
			return 0, fail(err, "Could not resolve to a Commit.")
		}
		seen[strings.ToLower(c.Author.Email)] = true
		for _, co := range c.CoAuthors {
			seen[strings.ToLower(co.Email)] = true
		}
	}
	return len(seen), nil
}
