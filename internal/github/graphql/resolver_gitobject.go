package graphql

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Card 108: a repository's git objects over GraphQL. Repository.object finds
// one by oid or by a rev-parse expression, and each kind is modelled from
// the object's bytes: a blob's content, a tree's entries, an annotated tag's
// header, and a commit through the projection's commit read. A tree entry's
// object, a tag's target and a commit's tree are read lazily, so a query
// pays only for the objects it asks for.

// blobTextLimit is the largest blob the twin answers: GitHub truncates a
// blob's text past some size (isTruncated), and how much it keeps is not
// known, so a larger blob is not implemented (believed, not captured).
const blobTextLimit = 512 << 10

// binarySniff is how far into a blob git looks for a NUL byte to call it
// binary (git's buffer_is_binary: the first 8000 bytes). GitHub's isBinary
// is believed to agree.
const binarySniff = 8000

func (r *Resolver) TreeEntry() exec.TreeEntryResolver { return treeEntryResolver{r: r} }
func (r *Resolver) Tag() exec.TagResolver             { return tagResolver{r: r} }

// Object is the git object an oid or a rev-parse expression names, null for
// none (the schema: "A Git object in the repository"). An expression is a
// full SHA, HEAD, a ref name as git resolves it (refs/…, a tag, a branch),
// optionally followed by ":path" for the tree or blob at that path. Other
// rev-parse syntax (^, ~, @{…}, short SHAs) is not implemented, as is
// giving both arguments or neither.
func (rr repositoryResolver) Object(ctx context.Context, obj *model.Repository, expression, oid *string) (model.GitObject, error) {
	if (expression == nil) == (oid == nil) {
		return nil, notImplementedArg("Repository.object with both oid and expression, or neither")
	}
	g, err := rr.r.pulls.GitObjects(ctx, viewerOf(ctx), obj.NameWithOwner)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	if oid != nil {
		o, ok := g.Store.Object(*oid)
		if !ok {
			return nil, nil //nolint:nilnil // no such object is null
		}
		return rr.r.objectModel(ctx, obj, g, o, "")
	}
	rev, path, hasPath := strings.Cut(*expression, ":")
	if strings.ContainsAny(rev, "^~@") || (rev == "" && hasPath) {
		return nil, notImplementedArg("Repository.object(expression:) beyond a name, a SHA, HEAD and name:path")
	}
	if rev == "HEAD" {
		if obj.DefaultBranchRef == nil {
			return nil, nil //nolint:nilnil // an empty repository's HEAD names nothing
		}
		rev = obj.DefaultBranchRef.Name
	}
	o, ok := g.Resolve(rev)
	if !ok {
		return nil, nil //nolint:nilnil // a name that resolves to nothing is null
	}
	if !hasPath {
		return rr.r.objectModel(ctx, obj, g, o, "")
	}
	o, ok, err = walkPath(g.Store, o, strings.Trim(path, "/"))
	if err != nil || !ok {
		return nil, err
	}
	return rr.r.objectModel(ctx, obj, g, o, strings.Trim(path, "/"))
}

// walkPath is the object at path below a commit or tree, peeling a tag to
// what it names first (git's "rev:path"). ok is false for a path that isn't
// there; an empty path is the root tree.
func walkPath(store *gitmodel.Store, o gitmodel.Object, path string) (gitmodel.Object, bool, error) {
	for o.Kind == gitmodel.KindTag {
		t, err := gitmodel.ParseTag(o.Body)
		if err != nil {
			return gitmodel.Object{}, false, fmt.Errorf("%w: tag %s: %w", ErrUnexpected, o.SHA, err)
		}
		next, ok := store.Object(t.Object)
		if !ok {
			return gitmodel.Object{}, false, nil
		}
		o = next
	}
	if o.Kind == gitmodel.KindCommit {
		c, err := gitmodel.ParseCommit(o.Body)
		if err != nil {
			return gitmodel.Object{}, false, fmt.Errorf("%w: commit %s: %w", ErrUnexpected, o.SHA, err)
		}
		tree, ok := store.Object(c.Tree)
		if !ok {
			return gitmodel.Object{}, false, nil
		}
		o = tree
	}
	if path == "" {
		return o, o.Kind == gitmodel.KindTree, nil
	}
	for name := range strings.SplitSeq(path, "/") {
		if o.Kind != gitmodel.KindTree {
			return gitmodel.Object{}, false, nil
		}
		entries, err := gitmodel.ParseTree(o.Body)
		if err != nil {
			return gitmodel.Object{}, false, fmt.Errorf("%w: tree %s: %w", ErrUnexpected, o.SHA, err)
		}
		found := false
		for _, e := range entries {
			if e.Name != name {
				continue
			}
			next, ok := store.Object(e.SHA)
			if !ok {
				// A submodule's commit isn't in the repository.
				return gitmodel.Object{}, false, nil
			}
			o, found = next, true
			break
		}
		if !found {
			return gitmodel.Object{}, false, nil
		}
	}
	return o, true, nil
}

// objectModel is a git object as its GraphQL type. dir is the path of a tree
// below its commit's root, which its entries' paths start with ("" for the
// root, or for a tree found by oid, whose entries' paths are then their
// names: believed).
func (r *Resolver) objectModel(ctx context.Context, repo *model.Repository, g prproj.GitObjects, o gitmodel.Object, dir string) (model.GitObject, error) {
	switch o.Kind {
	case gitmodel.KindBlob:
		return blobModel(repo, g.RepoID, o)
	case gitmodel.KindTree:
		return treeModel(repo, g.RepoID, o, dir)
	case gitmodel.KindTag:
		t, err := r.pulls.Tag(ctx, viewerOf(ctx), repo.NameWithOwner, o.SHA)
		if err != nil {
			return nil, fail(err, "Could not resolve to a Tag.")
		}
		return tagModel(repo, t), nil
	case gitmodel.KindCommit:
		return r.commit(ctx, g.RepoID, o.SHA)
	}
	return nil, fmt.Errorf("%w: object %s of kind %q", ErrUnexpected, o.SHA, o.Kind)
}

// blobModel is a blob: binary if a NUL is in its first 8000 bytes, as git
// decides, with no text then; otherwise its UTF-8 text. A blob that is
// neither, or past blobTextLimit, is not implemented.
func blobModel(repo *model.Repository, repoID int64, o gitmodel.Object) (*model.Blob, error) {
	if len(o.Body) > blobTextLimit {
		return nil, notImplementedArg("Blob of more than 512 KiB, which GitHub truncates")
	}
	binary := bytes.IndexByte(o.Body[:min(len(o.Body), binarySniff)], 0) >= 0
	b := &model.Blob{
		ID: ids.NodeGitObject(ids.Blob, repoID, o.SHA), Oid: o.SHA, AbbreviatedOid: o.SHA[:7],
		ByteSize: len(o.Body), IsBinary: &binary, IsTruncated: false, Repository: repo,
	}
	if !binary {
		if !utf8.Valid(o.Body) {
			return nil, notImplementedArg("Blob whose text isn't UTF-8")
		}
		b.Text = new(string(o.Body))
	}
	return b, nil
}

// treeModel is a tree with its entries in git's order. An entry's mode is
// git's octal mode as a number (100644 is 33188; believed from the schema's
// Int), its type the kind of object it names, and its path dir/name.
func treeModel(repo *model.Repository, repoID int64, o gitmodel.Object, dir string) (*model.Tree, error) {
	entries, err := gitmodel.ParseTree(o.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: tree %s: %w", ErrUnexpected, o.SHA, err)
	}
	out := make([]*model.TreeEntry, 0, len(entries))
	for _, e := range entries {
		mode, err := strconv.ParseInt(string(e.Mode), 8, 32)
		if err != nil {
			return nil, fmt.Errorf("%w: tree %s mode %q", ErrUnexpected, o.SHA, e.Mode)
		}
		path := e.Name
		if dir != "" {
			path = dir + "/" + e.Name
		}
		out = append(out, &model.TreeEntry{
			Mode: int(mode), Name: e.Name, NameRaw: base64.StdEncoding.EncodeToString([]byte(e.Name)),
			Oid: e.SHA, Type: e.Mode.Kind(), Path: &path, Extension: fileExtension(e.Name),
			PathRaw: new(base64.StdEncoding.EncodeToString([]byte(path))), Repository: repo,
		})
	}
	return &model.Tree{
		ID: ids.NodeGitObject(ids.Tree, repoID, o.SHA), Oid: o.SHA, AbbreviatedOid: o.SHA[:7],
		Entries: out, Repository: repo,
	}, nil
}

// fileExtension is a file name's extension with its dot, as Ruby's
// File.extname gives it: none for a name without a dot past its leading
// ones (".gitignore") or ending in one (believed, card 113; not captured).
func fileExtension(name string) *string {
	trimmed := strings.TrimLeft(name, ".")
	i := strings.LastIndexByte(trimmed, '.')
	if i < 0 || i == len(trimmed)-1 {
		return nil
	}
	return new(trimmed[i:])
}

// tagModel is an annotated tag; its target is read lazily.
func tagModel(repo *model.Repository, t prproj.Tag) *model.Tag {
	m := &model.Tag{
		ID: ids.NodeGitObject(ids.Tag, t.RepoID, t.SHA), Oid: t.SHA, AbbreviatedOid: t.SHA[:7],
		Name: t.Name, Message: &t.Message, Repository: repo,
	}
	if t.Tagger != nil {
		m.Tagger = gitActor(*t.Tagger)
	}
	return m
}

type treeEntryResolver struct {
	UnimplementedTreeEntry
	r *Resolver
}

// Object is the object the entry names, null for a submodule's commit,
// which isn't in the repository (believed).
func (tr treeEntryResolver) Object(ctx context.Context, obj *model.TreeEntry) (model.GitObject, error) {
	g, err := tr.r.pulls.GitObjects(ctx, viewerOf(ctx), obj.Repository.NameWithOwner)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.Repository.NameWithOwner+"'.")
	}
	o, ok := g.Store.Object(obj.Oid)
	if !ok {
		return nil, nil //nolint:nilnil // a submodule's commit is null
	}
	dir := ""
	if obj.Path != nil {
		dir = *obj.Path
	}
	return tr.r.objectModel(ctx, obj.Repository, g, o, dir)
}

type tagResolver struct {
	UnimplementedTag
	r *Resolver
}

// Target is the object the tag names.
func (tr tagResolver) Target(ctx context.Context, obj *model.Tag) (model.GitObject, error) {
	t, err := tr.r.pulls.Tag(ctx, viewerOf(ctx), obj.Repository.NameWithOwner, obj.Oid)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Tag.")
	}
	g, err := tr.r.pulls.GitObjects(ctx, viewerOf(ctx), obj.Repository.NameWithOwner)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.Repository.NameWithOwner+"'.")
	}
	o, ok := g.Store.Object(t.Object)
	if !ok {
		return nil, fmt.Errorf("%w: tag %s names %s, which isn't there", ErrUnexpected, t.SHA, t.Object)
	}
	return tr.r.objectModel(ctx, obj.Repository, g, o, "")
}

// commitRepo is the repository of a commit model, and the commit as the
// projection reads it.
func (cr commitResolver) commitRepo(ctx context.Context, obj *model.Commit) (*model.Repository, prproj.Commit, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, prproj.Commit{}, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	v := viewerOf(ctx)
	c, err := cr.r.pulls.Commit(ctx, v, repoID, sha)
	if err != nil {
		return nil, prproj.Commit{}, fail(err, "Could not resolve to a Commit.")
	}
	repo, err := cr.r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, prproj.Commit{}, fail(err, "Could not resolve to a Repository.")
	}
	m, err := repoModel(repo, v)
	return m, c, err
}

// Tree is the commit's root tree.
func (cr commitResolver) Tree(ctx context.Context, obj *model.Commit) (*model.Tree, error) {
	repo, c, err := cr.commitRepo(ctx, obj)
	if err != nil {
		return nil, err
	}
	g, err := cr.r.pulls.GitObjects(ctx, viewerOf(ctx), c.Repo)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	o, ok := g.Store.Object(c.TreeSHA)
	if !ok {
		return nil, fmt.Errorf("%w: commit %s has no tree %s", ErrUnexpected, c.SHA, c.TreeSHA)
	}
	return treeModel(repo, g.RepoID, o, "")
}

// Signature is null for an unsigned commit, as everything the twin makes is
// unless GitHub signed it; a signed commit's signature is not implemented
// (card 111 meets GitHub's own).
func (cr commitResolver) Signature(ctx context.Context, obj *model.Commit) (model.GitSignature, error) {
	_, c, err := cr.commitRepo(ctx, obj)
	if err != nil {
		return nil, err
	}
	g, err := cr.r.pulls.GitObjects(ctx, viewerOf(ctx), c.Repo)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	o, ok := g.Store.Object(c.SHA)
	if !ok {
		return nil, fmt.Errorf("%w: commit %s isn't in the git database", ErrUnexpected, c.SHA)
	}
	parsed, err := gitmodel.ParseCommit(o.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: commit %s: %w", ErrUnexpected, c.SHA, err)
	}
	for _, h := range parsed.Extra {
		if h.Key == "gpgsig" || h.Key == "gpgsig-sha256" {
			return nil, notImplementedArg("Commit.signature of a signed commit")
		}
	}
	return nil, nil //nolint:nilnil // an unsigned commit's signature is null
}
