package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Releases and their assets (card 360, docs/domain-releases.md#graphql), from
// the rows REST's releases are. Believed, from the schema's descriptions and
// what gh asks: no capture has a release.

func (r *Resolver) Release() exec.ReleaseResolver { return releaseResolver{r: r} }

func (r *Resolver) ReleaseAsset() exec.ReleaseAssetResolver { return releaseAssetResolver{r: r} }

type releaseResolver struct {
	UnimplementedRelease
	r *Resolver
}

type releaseAssetResolver struct {
	UnimplementedReleaseAsset
	r *Resolver
}

const noRelease = "Could not resolve to a Release."

// releaseModel is a release as GraphQL shows it, in the repository of the
// name: description is REST's body, url its html_url, and createdAt its
// created_at, the date of its commit. immutable is false of every release:
// the twin has no way to turn immutable releases on.
func releaseModel(repo string, rel prproj.Release) *model.Release {
	path := "/" + repo + "/releases/tag/" + rel.PageName()
	m := &model.Release{
		ID: rel.NodeID(), DatabaseID: intp(rel.ID), TagName: rel.TagName, Name: rel.Name, Description: rel.Body,
		IsDraft: rel.Draft, IsPrerelease: rel.Prerelease, IsLatest: rel.Latest, Immutable: false,
		CreatedAt: timestamp(rel.CreatedAt), UpdatedAt: timestamp(rel.UpdatedAt),
		URL: webURL + path[1:], ResourcePath: path,
	}
	if rel.PublishedAt != nil {
		at := timestamp(*rel.PublishedAt)
		m.PublishedAt = &at
	}
	return m
}

// releaseOf is the release a model of it holds, read again, with its
// repository as the viewer sees it.
func (r *Resolver) releaseOf(ctx context.Context, nodeID string) (orgproj.Repo, prproj.Release, error) {
	kind, repoID, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || kind != ids.Release {
		return orgproj.Repo{}, prproj.Release{}, fmt.Errorf("%w: %q is not a release's node ID", ErrUnexpected, nodeID)
	}
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return repo, prproj.Release{}, fail(err, noRelease)
	}
	rel, err := r.pulls.Release(ctx, v, repoID, id)
	if err != nil {
		return repo, rel, fail(err, noRelease)
	}
	return repo, rel, nil
}

// repoIDOf is a repository model's database ID.
func repoIDOf(obj *model.Repository) (int64, error) {
	if obj.DatabaseID == nil {
		return 0, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	return int64(*obj.DatabaseID), nil
}

// Release is the repository's release of a tag: the published one, or for a
// viewer who can push a draft that has the name for its tag (gh finds a draft
// so). Null for none.
func (rr repositoryResolver) Release(ctx context.Context, obj *model.Repository, tagName string) (*model.Release, error) {
	repoID, err := repoIDOf(obj)
	if err != nil {
		return nil, err
	}
	rel, err := rr.r.pulls.ReleaseNamed(ctx, viewerOf(ctx), repoID, tagName)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // no release of that tag is null
	}
	if err != nil {
		return nil, fail(err, noRelease)
	}
	return releaseModel(obj.NameWithOwner, rel), nil
}

// LatestRelease is the repository's latest release, "if one exists".
func (rr repositoryResolver) LatestRelease(ctx context.Context, obj *model.Repository) (*model.Release, error) {
	repoID, err := repoIDOf(obj)
	if err != nil {
		return nil, err
	}
	rel, err := rr.r.pulls.LatestRelease(ctx, viewerOf(ctx), repoID)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, nil //nolint:nilnil // a repository without a latest release has none
	}
	if err != nil {
		return nil, fail(err, noRelease)
	}
	return releaseModel(obj.NameWithOwner, rel), nil
}

// Releases are the repository's releases, drafts for a viewer who can push:
// by createdAt or by name as orderBy says, and by createdAt, the oldest
// first, when it says nothing (believed: the schema gives no default, and
// `releases(last: 1)` is how clients are told to ask for the newest).
func (rr repositoryResolver) Releases(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, orderBy *model.ReleaseOrder) (*model.ReleaseConnection, error) {
	repoID, err := repoIDOf(obj)
	if err != nil {
		return nil, err
	}
	order, ascending := prproj.ReleasesByCreated, true
	if orderBy != nil {
		ascending = orderBy.Direction == model.OrderDirectionAsc
		if orderBy.Field == model.ReleaseOrderFieldName {
			order = prproj.ReleasesByName
		}
	}
	return serveConn(ctx, prArgs(first, last, after, before, "releases"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Release], error) {
			page, err := rr.r.pulls.Releases(ctx, viewerOf(ctx), repoID, order, ascending, p)
			if err != nil {
				err = fail(err, "Could not resolve to a Repository.")
			}
			return page, err
		},
		plainConn[model.ReleaseEdge, model.ReleaseConnection](infallible(func(rel prproj.Release) *model.Release {
			return releaseModel(obj.NameWithOwner, rel)
		})))
}

// releaseUser is an account as the User that a release's author and an asset's
// uploader are. What GitHub answers for a bot's, which is no User, isn't
// known.
func releaseUser(a orgproj.Account, field string) (*model.User, error) {
	if a.Kind != orgproj.KindUser {
		return nil, notImplementedArg(field + " of a bot, which is no User")
	}
	return userModel(a), nil
}

// Author is who made the release.
func (rs releaseResolver) Author(ctx context.Context, obj *model.Release) (*model.User, error) {
	_, rel, err := rs.r.releaseOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	return releaseUser(rel.Author, "Release.author")
}

// Repository is the release's repository.
func (rs releaseResolver) Repository(ctx context.Context, obj *model.Release) (*model.Repository, error) {
	repo, _, err := rs.r.releaseOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	return repoModel(repo, viewerOf(ctx))
}

// Tag is "the Git tag the release points to": null for a draft, which has
// none yet, even where a tag of its name is there (believed).
func (rs releaseResolver) Tag(ctx context.Context, obj *model.Release) (*model.Ref, error) {
	repo, rel, err := rs.r.releaseOf(ctx, obj.ID)
	if err != nil || rel.Draft {
		return nil, err
	}
	refs, err := rs.r.pulls.GitRefs(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fail(err, noRelease)
	}
	if i := slices.IndexFunc(refs.Refs, func(g prproj.GitRef) bool { return g.Name == tagsPrefix+rel.TagName }); i >= 0 {
		return refModel(refs.RepoID, refs.Refs[i], ""), nil
	}
	return nil, nil //nolint:nilnil // its tag is gone
}

// TagCommit is "the tag commit for this release": the commit the release is
// of, and null for a draft (believed).
func (rs releaseResolver) TagCommit(ctx context.Context, obj *model.Release) (*model.Commit, error) {
	_, rel, err := rs.r.releaseOf(ctx, obj.ID)
	if err != nil || rel.Draft {
		return nil, err
	}
	return rs.r.commit(ctx, rel.RepoID, rel.CommitSHA)
}

// assetModel is an asset as GraphQL shows it, of a release: downloadUrl is
// REST's browser_download_url, on the twin's own origin.
func assetModel(ctx context.Context, repo string, rel prproj.Release, of *model.Release, a prproj.ReleaseAsset) *model.ReleaseAsset {
	digest := a.Digest.String()
	return &model.ReleaseAsset{
		ID: a.NodeID(), Name: a.Name, ContentType: a.ContentType, Size: int(a.Size), Digest: &digest, DownloadCount: a.DownloadCount,
		CreatedAt: timestamp(a.CreatedAt), UpdatedAt: timestamp(a.UpdatedAt), Release: of,
		DownloadURL: apiOrigin(ctx) + "/" + repo + "/releases/download/" + rel.PageName() + "/" + a.Name,
	}
}

// ReleaseAssets are the release's assets in the order they were uploaded, or
// the one of the name.
func (rs releaseResolver) ReleaseAssets(ctx context.Context, obj *model.Release, after, before *string, first, last *int, name *string) (*model.ReleaseAssetConnection, error) {
	repo, rel, err := rs.r.releaseOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	return serveConn(ctx, prArgs(first, last, after, before, "releaseAssets"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.ReleaseAsset], error) {
			page, err := rs.r.pulls.ReleaseAssets(ctx, viewerOf(ctx), rel.RepoID, rel.ID, name, p)
			if err != nil {
				err = fail(err, noRelease)
			}
			return page, err
		},
		plainConn[model.ReleaseAssetEdge, model.ReleaseAssetConnection](infallible(func(a prproj.ReleaseAsset) *model.ReleaseAsset {
			return assetModel(ctx, repo.FullName(), rel, obj, a)
		})))
}

// UploadedBy is who uploaded the asset.
func (as releaseAssetResolver) UploadedBy(ctx context.Context, obj *model.ReleaseAsset) (*model.User, error) {
	kind, repoID, id, err := ids.ParseRepoNode(obj.ID)
	if err != nil || kind != ids.ReleaseAsset {
		return nil, fmt.Errorf("%w: %q is not a release asset's node ID", ErrUnexpected, obj.ID)
	}
	a, err := as.r.pulls.ReleaseAsset(ctx, viewerOf(ctx), repoID, id)
	if err != nil {
		return nil, fail(err, "Could not resolve to a ReleaseAsset.")
	}
	return releaseUser(a.Uploader, "ReleaseAsset.uploadedBy")
}

// releaseNode is node(id:) of a release ("RE_") or an asset ("RA_"):
// [0, repository, database ID], as public repositories' are seen to be. An
// installation token needs contents read, asked before the node is looked up,
// but for a public repository's.
func (r *Resolver) releaseNode(ctx context.Context, kind ids.Kind, id string) (model.Node, error) {
	_, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if err := r.requirePermissions(ctx, repoID, needContents); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, missing)
	}
	release := n
	var asset prproj.ReleaseAsset
	if kind == ids.ReleaseAsset {
		if asset, err = r.pulls.ReleaseAsset(ctx, v, repoID, n); err != nil {
			return nil, fail(err, missing)
		}
		release = asset.ReleaseID
	}
	rel, err := r.pulls.Release(ctx, v, repoID, release)
	if err != nil {
		return nil, fail(err, missing)
	}
	m := releaseModel(repo.FullName(), rel)
	if kind == ids.Release {
		return m, nil
	}
	return assetModel(ctx, repo.FullName(), rel, m, asset), nil
}
