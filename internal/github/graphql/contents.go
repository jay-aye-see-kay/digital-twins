package graphql

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	gqlgen "github.com/99designs/gqlgen/graphql"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What an installation token without contents=read may read of a private
// repository's git data: nothing, as over REST and git (card 328,
// docs/domain-git.md#who-may-read-it). A public repository's anyone may read, the token
// too. Believed, but for the words of REST's documentation: no capture has such a
// token.

// needContents is what REST's reads of git data ask (optable's git.txt).
var needContents = auth.Permissions{{permContents: levelRead}} //nolint:gochecknoglobals // a constant set

// contentsField says a field shows what REST guards by contents. Each is refused
// before it resolves, so that a null doesn't tell what isn't there.
//
// A Ref in itself is no more than a name, which REST shows without contents where
// it is a repository's default branch or a pull request's base or head. So what
// is asked is to look a ref up, to list them, and to follow one.
func contentsField(coord string) bool {
	switch coord {
	case "Repository.object", "Repository.ref", "Repository.refs", "Repository.submodules",
		// Card 360: a repository's releases, as REST's repos/list-releases.
		"Repository.release", "Repository.releases", "Repository.latestRelease",
		"Ref.target", "Ref.compare", "BranchProtectionRule.matchingRefs",
		// Of a commit REST shows without contents (contentsShown), what it doesn't.
		"Commit.tree", "Commit.parents", "Commit.history", "Commit.blame", "Commit.file", "Commit.submodules",
		"Commit.additions", "Commit.deletions", "Commit.changedFilesIfAvailable":
		return true
	}
	return false
}

// contentsType says a type is git data, whichever field reaches it: a pull
// request's mergeCommit, a review's commit, an event's.
func contentsType(typeName string) bool {
	switch typeName {
	case "Commit", "CommitConnection", "CommitEdge", "CommitHistoryConnection", "Blob", "Tree", "TreeEntry", "Tag",
		"Blame", "BlameRange", "Comparison", "ComparisonCommitConnection", "Submodule", "SubmoduleConnection", "SubmoduleEdge",
		// Card 360: a release and its assets, contents=read as REST's.
		"Release", "ReleaseConnection", "ReleaseEdge", "ReleaseAsset", "ReleaseAssetConnection", "ReleaseAssetEdge":
		return true
	}
	return false
}

// contentsShown says a field's commit is one that REST shows whole without
// contents: a pull request's commits by pull_requests (pulls/list-commits), and
// the head of a check suite by checks (its head_commit).
func contentsShown(coord string) bool {
	return coord == "PullRequestCommit.commit" || coord == "CheckSuite.commit"
}

// readPublicly says that what asks for these permissions is read of a public repository
// without them, as REST's operations that ask the same are (optable's " or public", card
// 346): an issue, a pull request, a check, a status, a run, a deployment or git data, and not a team or
// what administers. TestFieldsAskWhatRESTAsks holds the two against each other.
func readPublicly(sets auth.Permissions) bool {
	for _, set := range sets {
		for name, level := range set {
			if level != levelRead || !slices.Contains([]string{permContents, permChecks, permStatuses, permIssues, permPulls, permQueues, permDeployments, permActions}, name) {
				return false
			}
		}
	}
	return true
}

// permitted says an installation token's permissions satisfy the sets, or that
// what is read is a public repository's and is shown without them. v is the value read,
// nil for a field that isn't resolved yet.
func (g gate) permitted(ctx context.Context, fc *gqlgen.FieldContext, have map[string]string, sets auth.Permissions, v any) (bool, error) {
	if sets.Permits(have) {
		return true, nil
	}
	if !readPublicly(sets) {
		return false, nil
	}
	return g.ofPublic(ctx, fc, v)
}

// publicObjects says that whatever a token with these permissions lacks for a
// field's objects, a public repository shows without, or that each is one contentsShown has.
func (g gate) publicObjects(ctx context.Context, fc *gqlgen.FieldContext, have map[string]string, v any) (bool, error) {
	shown := contentsShown(fc.Object + "." + fc.Field.Name)
	for typeName, obj := range objectsOf(v) {
		if shown && contentsType(typeName) {
			continue
		}
		if ok, err := g.permitted(ctx, fc, have, typePermissions(typeName), obj); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// ofPublic says a value is in a public repository, which its ID names, or that of
// the nearest object above it that has one. One that can't be told isn't.
func (g gate) ofPublic(ctx context.Context, fc *gqlgen.FieldContext, v any) (bool, error) {
	if public, ok, err := g.publicObject(ctx, v); ok || err != nil {
		return public, err
	}
	for at := fc.Parent; at != nil; at = at.Parent {
		if public, ok, err := g.publicObject(ctx, objectOf(at.Result)); ok || err != nil {
			return public, err
		}
	}
	return false, nil
}

// publicObject says an object is in a public repository; ok is false for one
// that doesn't say where it is.
func (g gate) publicObject(ctx context.Context, v any) (public, ok bool, err error) {
	if repo, ok := v.(*model.Repository); ok && repo != nil {
		return !repo.IsPrivate, true, nil
	}
	n, ok := v.(interface{ GetID() string })
	if !ok || g.r == nil || reflect.ValueOf(v).IsNil() {
		return false, false, nil
	}
	id, ok := ids.RepoOfNode(n.GetID())
	if !ok {
		return false, false, nil // the one above it may say
	}
	public, err = g.r.isPublic(ctx, id)
	return public, true, err
}

// isPublic says a repository is one the viewer sees, and public.
func (r *Resolver) isPublic(ctx context.Context, id int64) (bool, error) {
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), id)
	if errors.Is(err, orgproj.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("twin: the repository %d: %w", id, err)
	}
	return !repo.Private(), nil
}

// objectOf is the object a field resolved to: gqlgen holds a list's item as a
// pointer to it, which may be of an interface.
func objectOf(result any) any {
	v := reflect.ValueOf(result)
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer && !v.IsNil() && v.Elem().Kind() != reflect.Struct {
		v = v.Elem()
	}
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		return nil
	}
	return v.Interface()
}

// gitNodeGate refuses node(id:) of git data in a private repository to an
// installation token without contents=read, before looking for it: that it is
// there is itself what may not be read. A repository the token doesn't reach has
// no nodes, as ever.
func (r *Resolver) gitNodeGate(ctx context.Context, id string) error {
	g := auth.CredentialFrom(ctx).Installation
	if g == nil || needContents.Permits(g.Permissions) {
		return nil
	}
	repoID, ok := ids.RepoOfGitNode(id)
	if !ok {
		return nil
	}
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("twin: the repository of %s: %w", id, err)
	case repo.Private():
		return integrationForbidden()
	}
	return nil
}
