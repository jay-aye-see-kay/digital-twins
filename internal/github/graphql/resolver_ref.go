package graphql

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's refs over GraphQL (card 107, docs/domain-git.md#refs): the
// same refs REST's git/refs serves (prproj.GitRefs: the branches, the refs
// made directly and each pull request's refs/pull/N/head), as Ref objects.
// None of it is recorded yet (card 051's git-graphql), so all of it is
// believed:
//
//   - a Ref's prefix is refs/heads/ or refs/tags/, or for any other ref all
//     of its name up to its last slash, and its name the rest; in
//     refs(refPrefix:) the prefix is the one asked for;
//   - ref(qualifiedName:) tries the name as it is, then under refs/heads/,
//     then under refs/tags/ (the schema's "fully qualified matches are
//     checked in order before falling back onto checks for short name
//     matches"), and is null for none;
//   - refs come in git's order, bytewise by name, with positional cursors;
//   - a ref's target is its commit; an annotated tag's (card 108) is not
//     implemented.
//
// refs/pull/N/merge, which GitHub keeps for an open pull request, isn't
// made: a lookup or a list that could meet one in a repository with pull
// requests is not implemented rather than missing it.

const (
	headsPrefix = "refs/heads/"
	tagsPrefix  = "refs/tags/"
	pullsPrefix = "refs/pull/"
)

// refSplit is a full ref name's prefix and name as a Ref shows them.
func refSplit(full string) (prefix, name string) {
	for _, p := range []string{headsPrefix, tagsPrefix} {
		if rest, ok := strings.CutPrefix(full, p); ok {
			return p, rest
		}
	}
	i := strings.LastIndexByte(full, '/')
	return full[:i+1], full[i+1:]
}

// refModel is a ref of a repository as a Ref, split at prefix ("" for the
// ref's own: refSplit).
func refModel(repoID int64, g prproj.GitRef, prefix string) *model.Ref {
	name := strings.TrimPrefix(g.Name, prefix)
	if prefix == "" {
		prefix, name = refSplit(g.Name)
	}
	return &model.Ref{ID: ids.NodeRef(repoID, g.Name), Prefix: prefix, Name: name}
}

// defaultBranchModel is a repository's default branch as a Ref.
func defaultBranchModel(repoID int64, branch string) *model.Ref {
	return &model.Ref{ID: ids.NodeRef(repoID, headsPrefix+branch), Prefix: headsPrefix, Name: branch}
}

// refOfNode is the ref a REF_ node ID names, and its repository, as the
// viewer sees them: NOT_FOUND for a repository it can't see, and ok false
// for a ref that is gone.
func (r *Resolver) refOfNode(ctx context.Context, id string) (orgproj.Repo, prproj.GitRef, bool, error) {
	repoID, full, err := ids.ParseRefNode(id)
	if err != nil {
		return orgproj.Repo{}, prproj.GitRef{}, false, nodeMissing(id)
	}
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return orgproj.Repo{}, prproj.GitRef{}, false, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	refs, err := r.pulls.GitRefs(ctx, v, repo.FullName())
	if err != nil {
		return orgproj.Repo{}, prproj.GitRef{}, false, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	i := slices.IndexFunc(refs.Refs, func(g prproj.GitRef) bool { return g.Name == full })
	if i < 0 {
		return repo, prproj.GitRef{Name: full}, false, nil
	}
	return repo, refs.Refs[i], true, nil
}

// refNode is node(id:) of a REF_ ID: NOT_FOUND for a ref that is gone.
func (r *Resolver) refNode(ctx context.Context, id string) (model.Node, error) {
	repo, g, ok, err := r.refOfNode(ctx, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nodeMissing(id)
	}
	return refModel(repo.ID, g, ""), nil
}

// Ref implements exec.ResolverRoot.
func (r *Resolver) Ref() exec.RefResolver { return refResolver{r: r} }

type refResolver struct {
	UnimplementedRef
	r *Resolver
}

// Target is the commit the ref points at, as the viewer sees it; null for a
// ref that is gone (the schema: "null when object does not exist").
func (rr refResolver) Target(ctx context.Context, obj *model.Ref) (model.GitObject, error) {
	repo, g, ok, err := rr.r.refOfNode(ctx, obj.ID)
	if err != nil || !ok {
		return nil, err
	}
	if g.Kind != prproj.KindCommit {
		return nil, notImplementedArg("Ref.target of an annotated tag")
	}
	c, err := rr.r.pulls.Commit(ctx, viewerOf(ctx), repo.ID, g.SHA)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Commit with the oid of '"+g.SHA+"'.")
	}
	return commitModel(c), nil
}

// Repository is the ref's repository.
func (rr refResolver) Repository(ctx context.Context, obj *model.Ref) (*model.Repository, error) {
	repoID, _, err := ids.ParseRefNode(obj.ID)
	if err != nil {
		return nil, nodeMissing(obj.ID)
	}
	v := viewerOf(ctx)
	repo, err := rr.r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return repoModel(repo, v)
}

// gitRefs are the repository's refs as the viewer sees them.
func (rr repositoryResolver) gitRefs(ctx context.Context, obj *model.Repository) (prproj.GitRefs, error) {
	refs, err := rr.r.pulls.GitRefs(ctx, viewerOf(ctx), obj.NameWithOwner)
	if err != nil {
		return prproj.GitRefs{}, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	return refs, nil
}

// Ref is the ref a name names: as it is, then a branch, then a tag; null
// for none.
func (rr repositoryResolver) Ref(ctx context.Context, obj *model.Repository, qualifiedName string) (*model.Ref, error) {
	refs, err := rr.gitRefs(ctx, obj)
	if err != nil {
		return nil, err
	}
	for _, full := range []string{qualifiedName, headsPrefix + qualifiedName, tagsPrefix + qualifiedName} {
		if i := slices.IndexFunc(refs.Refs, func(g prproj.GitRef) bool { return g.Name == full }); i >= 0 {
			return refModel(refs.RepoID, refs.Refs[i], ""), nil
		}
	}
	if refs.Pulls && (strings.HasPrefix(qualifiedName, pullsPrefix) || strings.HasPrefix(qualifiedName, "pull/")) {
		return nil, notImplementedArg("Repository.ref of a pull request's merge ref")
	}
	return nil, nil //nolint:nilnil // no such ref is null
}

// Refs are the refs under a prefix, each named after it. A prefix that
// doesn't end in a slash, the deprecated direction, query, and ordering by
// tag commit date are not implemented.
func (rr repositoryResolver) Refs(ctx context.Context, obj *model.Repository, after, before *string, direction *model.OrderDirection, first, last *int, orderBy *model.RefOrder, query *string, refPrefix string) (*model.RefConnection, error) {
	switch {
	case !strings.HasSuffix(refPrefix, "/"):
		return nil, notImplementedArg("Repository.refs with a refPrefix that doesn't end in /")
	case direction != nil:
		return nil, notImplementedArg("Repository.refs(direction:)")
	case query != nil:
		return nil, notImplementedArg("Repository.refs(query:)")
	case orderBy != nil && orderBy.Field != model.RefOrderFieldAlphabetical:
		return nil, notImplementedArg("Repository.refs(orderBy: TAG_COMMIT_DATE)")
	}
	refs, err := rr.gitRefs(ctx, obj)
	if err != nil {
		return nil, err
	}
	if refs.Pulls && (strings.HasPrefix(refPrefix, pullsPrefix) || strings.HasPrefix(pullsPrefix, refPrefix)) {
		return nil, notImplementedArg("Repository.refs that would list a pull request's merge ref")
	}
	var under []prproj.GitRef
	for _, g := range refs.Refs {
		if strings.HasPrefix(g.Name, refPrefix) {
			under = append(under, g)
		}
	}
	if orderBy != nil && orderBy.Direction == model.OrderDirectionDesc {
		slices.Reverse(under)
	}
	return serveConn(ctx, prArgs(first, last, after, before, "refs"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.GitRef], error) {
			return projection.PaginatePositions(under, p)
		},
		plainConn[model.RefEdge, model.RefConnection](infallible(func(g prproj.GitRef) *model.Ref {
			return refModel(refs.RepoID, g, refPrefix)
		})))
}

// errRefGone is a ref a mutation just wrote that its read-back can't find.
var errRefGone = errors.New("twin: the ref just written isn't there")
