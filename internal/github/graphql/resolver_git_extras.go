package graphql

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Card 113: the rest of milestone 3's git fields over GraphQL. A commit's
// blame and the file at a path, its repository and the organisation it was
// made on behalf of; submodules from .gitmodules; a tree entry's size, line
// count and submodule; a git actor's avatar. None is in a capture, so each
// is believed, from the schema's descriptions and git's behaviour; blame and
// .gitmodules are checked against the git binary in gitmodel's tests.

func (r *Resolver) GitActor() exec.GitActorResolver { return gitActorResolver{r: r} }

type gitActorResolver struct {
	UnimplementedGitActor
	r *Resolver
}

// AvatarURL is the avatar of the account the email belongs to (believed:
// GitHub's avatar URL for the account, as User.avatarUrl gives it). An
// email that is no account's gets an avatar by email on GitHub, whose URL
// isn't known, so that is not implemented.
func (gitActorResolver) AvatarURL(_ context.Context, obj *model.GitActor, size *int) (string, error) {
	if obj.User == nil || obj.User.DatabaseID == nil {
		return "", notImplementedArg("GitActor.avatarUrl of an email that is no account's")
	}
	return urls.Avatar(int64(*obj.User.DatabaseID), size), nil
}

// gitCommit is a commit model's repository, git database and commit.
func (cr commitResolver) gitCommit(ctx context.Context, obj *model.Commit) (*model.Repository, prproj.GitObjects, *gitmodel.Commit, error) {
	repo, c, err := cr.commitRepo(ctx, obj)
	if err != nil {
		return nil, prproj.GitObjects{}, nil, err
	}
	g, err := cr.r.pulls.GitObjects(ctx, viewerOf(ctx), c.Repo)
	if err != nil {
		return nil, prproj.GitObjects{}, nil, fail(err, "Could not resolve to a Repository.")
	}
	gc, ok := g.Store.Commit(c.SHA)
	if !ok {
		return nil, prproj.GitObjects{}, nil, fmt.Errorf("%w: commit %s isn't in the git database", ErrUnexpected, c.SHA)
	}
	return repo, g, gc, nil
}

// Repository is the repository the commit is read from.
func (cr commitResolver) Repository(ctx context.Context, obj *model.Commit) (*model.Repository, error) {
	repo, _, err := cr.commitRepo(ctx, obj)
	return repo, err
}

// File is the tree entry at path in the commit's tree, null for a path that
// isn't there (the schema's nullable TreeEntry) or the empty path.
func (cr commitResolver) File(ctx context.Context, obj *model.Commit, path string) (*model.TreeEntry, error) {
	repo, g, gc, err := cr.gitCommit(ctx, obj)
	if err != nil {
		return nil, err
	}
	path = strings.Trim(path, "/")
	if path == "" {
		return nil, nil //nolint:nilnil // the empty path names no entry
	}
	dir, name := "", path
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		dir, name = path[:i], path[i+1:]
	}
	root, ok := g.Store.Object(gc.SHA)
	if !ok {
		return nil, fmt.Errorf("%w: commit %s has no object", ErrUnexpected, gc.SHA)
	}
	o, ok, err := walkPath(g.Store, root, dir)
	if err != nil || !ok || o.Kind != gitmodel.KindTree {
		return nil, err
	}
	tree, err := treeModel(repo, g.RepoID, o, dir)
	if err != nil {
		return nil, err
	}
	for _, e := range tree.Entries {
		if e.Name == name {
			return e, nil
		}
	}
	return nil, nil //nolint:nilnil // a path that isn't there is null
}

// Blame is git blame of the file at path, its ranges in line order, each
// with the commit that last changed it (gitmodel's Blame, checked against
// git). A path that isn't a file, a submodule and a binary file are not
// implemented: what GitHub answers for them isn't known.
func (cr commitResolver) Blame(ctx context.Context, obj *model.Commit, path string) (*model.Blame, error) {
	_, g, gc, err := cr.gitCommit(ctx, obj)
	if err != nil {
		return nil, err
	}
	content, ok := gc.Files[path]
	if !ok || gc.ModeOf(path) == gitmodel.ModeGitlink {
		return nil, notImplementedArg("Commit.blame of a path that isn't a file")
	}
	if gitmodel.IsBinary(content) {
		return nil, notImplementedArg("Commit.blame of a binary file")
	}
	ranges := g.Store.Blame(gc.SHA, path)
	commits := map[string]*model.Commit{}
	out := make([]*model.BlameRange, 0, len(ranges))
	for _, b := range ranges {
		m, ok := commits[b.Commit]
		if !ok {
			if m, err = cr.r.commitByOid(ctx, g.RepoID, b.Commit); err != nil {
				return nil, err
			}
			commits[b.Commit] = m
		}
		out = append(out, &model.BlameRange{Commit: m, StartingLine: b.StartingLine, EndingLine: b.EndingLine})
	}
	return &model.Blame{Ranges: out}, nil
}

// Submodules are the submodules the commit's .gitmodules names.
func (cr commitResolver) Submodules(ctx context.Context, obj *model.Commit, after, before *string, first, last *int) (*model.SubmoduleConnection, error) {
	_, _, gc, err := cr.gitCommit(ctx, obj)
	if err != nil {
		return nil, err
	}
	return submoduleConn(ctx, gc, prArgs(first, last, after, before, "submodules"))
}

// Submodules are the submodules of the default branch's tip: none for an
// empty repository.
func (rr repositoryResolver) Submodules(ctx context.Context, obj *model.Repository, after, before *string, first, last *int) (*model.SubmoduleConnection, error) {
	var gc *gitmodel.Commit
	if obj.DefaultBranchRef != nil {
		g, err := rr.r.pulls.GitObjects(ctx, viewerOf(ctx), obj.NameWithOwner)
		if err != nil {
			return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
		}
		gc, _ = g.Store.Tip(obj.DefaultBranchRef.Name)
	}
	return submoduleConn(ctx, gc, prArgs(first, last, after, before, "submodules"))
}

// submoduleConn lists a commit's submodules by position, in .gitmodules'
// order; a nil commit has none.
func submoduleConn(ctx context.Context, gc *gitmodel.Commit, a connArgs) (*model.SubmoduleConnection, error) {
	var subs []*model.Submodule
	if gc != nil {
		for _, s := range gitmodel.ParseGitmodules(gc.Files[".gitmodules"]) {
			subs = append(subs, submoduleModel(gc, s))
		}
	}
	return serveConn(ctx, a, true,
		func(p projection.PageArgs) (projection.Paged[*model.Submodule], error) {
			return projection.PaginatePositions(subs, p)
		},
		plainConn[model.SubmoduleEdge, model.SubmoduleConnection](func(s *model.Submodule) (*model.Submodule, error) { return s, nil }))
}

// submoduleModel is a .gitmodules section. gitUrl is the url as the file
// has it, relative or not, and subprojectCommitOid the commit the gitlink
// at its path pins, null if the commit has none there (believed).
func submoduleModel(gc *gitmodel.Commit, s gitmodel.Submodule) *model.Submodule {
	m := &model.Submodule{
		Name: s.Name, NameRaw: base64.StdEncoding.EncodeToString([]byte(s.Name)),
		Path: s.Path, PathRaw: base64.StdEncoding.EncodeToString([]byte(s.Path)), GitURL: s.URL,
	}
	if s.Branch != "" {
		m.Branch = new(s.Branch)
	}
	if sha, ok := gc.Files[s.Path]; ok && gc.ModeOf(s.Path) == gitmodel.ModeGitlink {
		m.SubprojectCommitOid = new(sha)
	}
	return m
}

// OnBehalfOf is the organisation an `on-behalf-of: @org <email>` trailer in
// the message's last paragraph names, as GitHub's web edits for an
// organisation add it; null with no such trailer or no such organisation
// (believed, not captured).
func (cr commitResolver) OnBehalfOf(ctx context.Context, obj *model.Commit) (*model.Organization, error) {
	paragraphs := strings.Split(strings.TrimRight(obj.Message, "\n"), "\n\n")
	if len(paragraphs) < 2 {
		return nil, nil //nolint:nilnil // no trailer, no organisation
	}
	for line := range strings.SplitSeq(paragraphs[len(paragraphs)-1], "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "on-behalf-of") {
			continue
		}
		login, ok := strings.CutPrefix(strings.TrimSpace(value), "@")
		if !ok {
			continue
		}
		login, _, _ = strings.Cut(login, " ")
		o, err := cr.r.reader.Org(ctx, viewerOf(ctx), login)
		if errors.Is(err, orgproj.ErrNotFound) {
			return nil, nil //nolint:nilnil // an organisation that isn't there is null
		}
		if err != nil {
			return nil, fail(err, "Could not resolve to an Organization.")
		}
		return orgModel(o), nil
	}
	return nil, nil //nolint:nilnil // no trailer, no organisation
}

// entryObject is the object a tree entry names, and whether the repository
// has it (a submodule's commit isn't there).
func (tr treeEntryResolver) entryObject(ctx context.Context, obj *model.TreeEntry) (gitmodel.Object, bool, error) {
	g, err := tr.r.pulls.GitObjects(ctx, viewerOf(ctx), obj.Repository.NameWithOwner)
	if err != nil {
		return gitmodel.Object{}, false, fail(err, "Could not resolve to a Repository with the name '"+obj.Repository.NameWithOwner+"'.")
	}
	o, ok := g.Store.Object(obj.Oid)
	return o, ok, nil
}

// Size is a blob's size in bytes, and 0 for a tree or a submodule (believed).
func (tr treeEntryResolver) Size(ctx context.Context, obj *model.TreeEntry) (int, error) {
	o, ok, err := tr.entryObject(ctx, obj)
	if err != nil || !ok || o.Kind != gitmodel.KindBlob {
		return 0, err
	}
	return len(o.Body), nil
}

// LineCount is a text blob's number of lines, a last line without a newline
// counted; null for a binary blob, a tree or a submodule (believed).
func (tr treeEntryResolver) LineCount(ctx context.Context, obj *model.TreeEntry) (*int, error) {
	o, ok, err := tr.entryObject(ctx, obj)
	if err != nil || !ok || o.Kind != gitmodel.KindBlob || gitmodel.IsBinary(string(o.Body)) {
		return nil, err
	}
	return new(len(gitmodel.Lines(string(o.Body)))), nil
}

// gitlinkMode is a submodule entry's mode, 160000 in octal.
const gitlinkMode = 0o160000

// Submodule is null for an entry that isn't a submodule. A submodule's is
// read from .gitmodules of the commit the tree belongs to, which an entry
// doesn't know (a tree is reached by oid as well as from a commit), so it is
// not implemented.
func (tr treeEntryResolver) Submodule(_ context.Context, obj *model.TreeEntry) (*model.Submodule, error) {
	if obj.Mode != gitlinkMode {
		return nil, nil //nolint:nilnil // an entry that isn't a submodule has none
	}
	return nil, notImplementedArg("TreeEntry.submodule of a submodule")
}
