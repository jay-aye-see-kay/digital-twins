package rest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/go-faster/jx"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's contents (card 111, docs/domain-git.md#contents): files,
// directories and the readme read at a ref, the archives' redirect, and a
// file written or deleted as one commit. Captured in git-rest (264 to 296,
// and the same in the second round, 591 to 623) and new-repos, and written
// by most of the pull request captures to make their branches.

const (
	opReposGetContent = "repos/get-content"
	opReposGetReadme  = "repos/get-readme"
	opReposGetReadmeD = "repos/get-readme-in-directory"
	// mediaObject is get-content's object media type: a directory as an
	// object with its entries (captured 286).
	mediaObject = "object"

	msgContentsEmpty  = "This repository is empty."
	msgNoCommitForRef = "No commit found for the ref "
	docsContentsV3    = "https://docs.github.com/v3/repos/contents/"
	docsContentsGet   = "https://docs.github.com/v3/repos/contents/#get-contents"
	rawURL            = "https://raw.githubusercontent.com/"
	codeloadURL       = "https://codeload.github.com/"

	contentFile = "file"
	contentDir  = "dir"
)

// contentsAt is the commit a contents read names: ref, or the default
// branch's tip, with the name its URLs carry (the ref as given, or the
// default branch's name; captured 277 and 280). An empty repository is
// empty, and a ref that names no commit GitHub's 404 (captured 284).
func (s *service) contentsAt(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, ref oas.OptString, empty func() error) (prproj.GitObjects, string, *gitmodel.Commit, error) {
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return g, "", nil, err
	}
	if g.Store.Empty() {
		return g, "", nil, empty()
	}
	name := ref.Or(r.DefaultBranch)
	c, ok := g.Commit(name)
	if !ok {
		return g, "", nil, x.failDocs(http.StatusNotFound, msgNoCommitForRef+name, docsContentsV3)
	}
	return g, name, c, nil
}

// contentEntry is one entry of a tree, reached by its path from the root.
type contentEntry struct {
	path string
	mode gitmodel.Mode
	sha  string
}

// entryAt walks a commit's tree to path ("" is the root tree), reporting
// false if nothing is there.
func entryAt(store *gitmodel.Store, c *gitmodel.Commit, path string) (contentEntry, bool, error) {
	path = strings.Trim(path, "/")
	e := contentEntry{mode: gitmodel.ModeTree, sha: c.Tree}
	if path == "" {
		return e, true, nil
	}
	for name := range strings.SplitSeq(path, "/") {
		if e.mode != gitmodel.ModeTree {
			return contentEntry{}, false, nil
		}
		entries, err := treeOf(store, e.sha)
		if err != nil {
			return contentEntry{}, false, err
		}
		i := slices.IndexFunc(entries, func(t gitmodel.TreeEntry) bool { return t.Name == name })
		if i < 0 {
			return contentEntry{}, false, nil
		}
		e = contentEntry{path: strings.TrimPrefix(e.path+"/"+name, "/"), mode: entries[i].Mode, sha: entries[i].SHA}
	}
	return e, true, nil
}

func treeOf(store *gitmodel.Store, sha string) ([]gitmodel.TreeEntry, error) {
	t, ok := store.Object(sha)
	if !ok || t.Kind != gitmodel.KindTree {
		return nil, fmt.Errorf("%w: tree %s", errWrittenMissing, sha)
	}
	entries, err := gitmodel.ParseTree(t.Body)
	if err != nil {
		return nil, fmt.Errorf("tree %s: %w", sha, err)
	}
	return entries, nil
}

// escapedPath is a path as its URLs carry it, each segment escaped.
func escapedPath(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// contentObj is an entry as the contents API shows it, without a file's
// content: its links at ref (captured 278 and 282: a file's raw download,
// a directory's tree; a directory's size is 0 and download_url null). A
// symlink or a submodule, whose bodies no capture shows, is not
// implemented.
func (x *exchange) contentObj(store *gitmodel.Store, repo, ref string, e contentEntry) (*obj, error) {
	kind, size, web := contentFile, 0, "/blob/"
	switch e.mode {
	case gitmodel.ModeFile, gitmodel.ModeExec:
		b, ok := store.Object(e.sha)
		if !ok {
			return nil, fmt.Errorf("%w: blob %s", errWrittenMissing, e.sha)
		}
		size = len(b.Body)
	case gitmodel.ModeTree:
		kind, web = contentDir, "/tree/"
	case gitmodel.ModeSymlink, gitmodel.ModeGitlink:
		return nil, x.notImplemented("the contents API's body for a symlink or a submodule")
	default:
		return nil, fmt.Errorf("%w: mode %v", errWrittenMissing, e.mode)
	}
	p := escapedPath(e.path)
	// The ref as GitHub writes it, its slashes kept (captured pr-bumps 004).
	self := x.repoAPI(repo) + "/contents/" + p + "?ref=" + escapedPath(ref)
	git := x.objectURL(repo, e.mode.Kind(), e.sha)
	html := webURL + repo + web + ref + "/" + p
	var download any
	if kind == contentFile {
		if x.canonicalDownloads {
			download = rawURL + repo + "/" + ref + "/" + p
		} else {
			download = localDownloadURL(x.api, "raw", repo, ref, e.path)
		}
	}
	name := e.path[strings.LastIndexByte(e.path, '/')+1:]
	return newObj().set("name", name).set("path", e.path).set("sha", e.sha).set("size", size).
		set("url", self).set("html_url", html).set("git_url", git).set("download_url", download).
		set("type", kind).set("_links", newObj().set("self", self).set("git", git).set("html", html)), nil
}

// fileObj is a file with its content: base64 in lines of 60 (captured
// 277, as a blob's).
func (x *exchange) fileObj(store *gitmodel.Store, repo, ref string, e contentEntry) (*obj, error) {
	o, err := x.contentObj(store, repo, ref, e)
	if err != nil {
		return nil, err
	}
	b, _ := store.Object(e.sha)
	return o.set("content", rubyEncode64(b.Body)).set("encoding", encodingBase64), nil
}

// dirEntries are a directory's entries in bytewise order of their names
// (captured 282: README.md before docs).
func (x *exchange) dirEntries(store *gitmodel.Store, repo, ref string, dir contentEntry) ([]*obj, error) {
	entries, err := treeOf(store, dir.sha)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b gitmodel.TreeEntry) int { return strings.Compare(a.Name, b.Name) })
	out := make([]*obj, 0, len(entries))
	for _, t := range entries {
		o, err := x.contentObj(store, repo, ref, contentEntry{path: strings.TrimPrefix(dir.path+"/"+t.Name, "/"), mode: t.Mode, sha: t.SHA})
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// rawFile answers a file's bytes with the raw media type, in its Content-Type
// as asked for (captured 285: application/vnd.github.raw+json).
func (x *exchange) rawFile(store *gitmodel.Store, sha string) error {
	b, _ := store.Object(sha)
	x.text = &textBody{contentType: x.mediaType + "; charset=utf-8", body: string(b.Body)}
	return errTextBody
}

// rawJSON is a body written as built, past the generated encoder.
func rawJSON(v any) (jx.Raw, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	return jx.Raw(b), nil
}

// ReposGetContent is GET /repos/{owner}/{repo}/contents/{path}: a file with
// its content, a directory's entries (with the object media type, the
// directory with them as entries), or a file's bytes with the raw media
// type. Last-Modified is the commit's committer date for a file and the
// repository's updated_at for a directory (captured 277 to 286). A path
// that isn't there is "Not Found" (283), and an empty repository "This
// repository is empty." (new-repos).
func (s *service) ReposGetContent(ctx context.Context, params oas.ReposGetContentParams) (oas.ReposGetContentRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	g, ref, c, err := s.contentsAt(ctx, x, v, r, params.Ref, func() error {
		return x.failDocs(http.StatusNotFound, msgContentsEmpty, docsContentsGet)
	})
	if err != nil {
		return nil, err
	}
	path := params.Path
	if x.rootContents {
		path = ""
	}
	e, ok, err := entryAt(g.Store, c, path)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, x.notFound()
	}
	if e.mode != gitmodel.ModeTree {
		x.lastModified = c.Committer.When
		return x.fileContent(g.Store, r.FullName(), ref, e)
	}
	x.lastModified = r.UpdatedAt
	if x.media == mediaRaw {
		return nil, x.notImplemented("a directory read with the raw media type")
	}
	entries, err := x.dirEntries(g.Store, r.FullName(), ref, e)
	if err != nil {
		return nil, err
	}
	var body any = entries
	if x.media == mediaObject {
		o, err := x.contentObj(g.Store, r.FullName(), ref, e)
		if err != nil {
			return nil, err
		}
		body = o.set("entries", entries)
	}
	raw, err := rawJSON(body)
	if err != nil {
		return nil, err
	}
	out := oas.ReposGetContentOKApplicationJSON(raw)
	return &out, nil
}

// fileContent is get-content's answer for a file: its bytes for the raw
// media type, else its object.
func (x *exchange) fileContent(store *gitmodel.Store, repo, ref string, e contentEntry) (oas.ReposGetContentRes, error) {
	if x.media == mediaRaw && (e.mode == gitmodel.ModeFile || e.mode == gitmodel.ModeExec) {
		return nil, x.rawFile(store, e.sha)
	}
	o, err := x.fileObj(store, repo, ref, e)
	if err != nil {
		return nil, err
	}
	raw, err := rawJSON(o)
	if err != nil {
		return nil, err
	}
	out := oas.ReposGetContentOKApplicationJSON(raw)
	return &out, nil
}

// readme is the readme of a directory at a ref: the first file whose name,
// in any case, is "readme" or starts "readme.", bytewise (believed: GitHub
// prefers some markups over others, and no capture had two), or the 404
// "Not Found" with none (captured 289), in a missing directory or an empty
// repository too. Last-Modified is the commit's committer date (287, 288).
func (s *service) readme(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, dir string, ref oas.OptString) (*oas.ContentFile, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return nil, err
	}
	g, name, c, err := s.contentsAt(ctx, x, v, r, ref, x.notFound)
	if err != nil {
		return nil, err
	}
	d, ok, err := entryAt(g.Store, c, dir)
	if err != nil {
		return nil, err
	}
	if !ok || d.mode != gitmodel.ModeTree {
		return nil, x.notFound()
	}
	entries, err := treeOf(g.Store, d.sha)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b gitmodel.TreeEntry) int { return strings.Compare(a.Name, b.Name) })
	i := slices.IndexFunc(entries, func(t gitmodel.TreeEntry) bool {
		n := strings.ToLower(t.Name)
		return (t.Mode == gitmodel.ModeFile || t.Mode == gitmodel.ModeExec) && (n == "readme" || strings.HasPrefix(n, "readme."))
	})
	if i < 0 {
		return nil, x.notFound()
	}
	e := contentEntry{path: strings.TrimPrefix(d.path+"/"+entries[i].Name, "/"), mode: entries[i].Mode, sha: entries[i].SHA}
	x.lastModified = c.Committer.When
	if x.media == mediaRaw {
		return nil, x.rawFile(g.Store, e.sha)
	}
	o, err := x.fileObj(g.Store, r.FullName(), name, e)
	if err != nil {
		return nil, err
	}
	var out oas.ContentFile
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReposGetReadme is GET /repos/{owner}/{repo}/readme: the root's readme.
func (s *service) ReposGetReadme(ctx context.Context, params oas.ReposGetReadmeParams) (oas.ReposGetReadmeRes, error) {
	return s.readme(ctx, exchangeFrom(ctx), auth.ViewerFrom(ctx), params.Owner, params.Repo, "", params.Ref)
}

// ReposGetReadmeInDirectory is GET /repos/{owner}/{repo}/readme/{dir}: a
// directory's readme.
func (s *service) ReposGetReadmeInDirectory(ctx context.Context, params oas.ReposGetReadmeInDirectoryParams) (oas.ReposGetReadmeInDirectoryRes, error) {
	return s.readme(ctx, exchangeFrom(ctx), auth.ViewerFrom(ctx), params.Owner, params.Repo, params.Dir, params.Ref)
}

// archive is the 302 to codeload GitHub answers for an archive (captured
// 290 and 291): the ref in full for a branch or a tag, the SHA for a commit.
// Local redirects pin the resolved commit; canonical replay keeps GitHub's host.
func (s *service) archive(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, ref, kind string) (string, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return "", err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return "", err
	}
	if ref == "" {
		ref = r.DefaultBranch
	}
	target := ""
	for _, full := range []string{gitmodel.HeadsPrefix + ref, "refs/tags/" + ref} {
		if _, ok := g.Store.Ref(full); ok {
			target = full
			break
		}
	}
	if target == "" {
		c, ok := g.Commit(ref)
		if !ok {
			return "", x.notImplemented("GitHub's answer to an archive of a ref that isn't there")
		}
		target = c.SHA
	}
	x.expires = s.clock.Now()
	if x.canonicalDownloads {
		return codeloadURL + r.FullName() + "/legacy." + kind + "/" + target, nil
	}
	c, ok := g.Commit(target)
	if !ok {
		return "", x.notFound()
	}
	return localDownloadURL(x.api, kind, r.FullName(), c.SHA, ""), nil
}

// ReposDownloadTarballArchive is GET /repos/{owner}/{repo}/tarball/{ref}.
func (s *service) ReposDownloadTarballArchive(ctx context.Context, params oas.ReposDownloadTarballArchiveParams) (*oas.ReposDownloadTarballArchiveFound, error) {
	loc, err := s.archive(ctx, exchangeFrom(ctx), auth.ViewerFrom(ctx), params.Owner, params.Repo, params.Ref, "tar.gz")
	if err != nil {
		return nil, err
	}
	return &oas.ReposDownloadTarballArchiveFound{Location: oas.NewOptString(loc)}, nil
}

// ReposDownloadZipballArchive is GET /repos/{owner}/{repo}/zipball/{ref}.
func (s *service) ReposDownloadZipballArchive(ctx context.Context, params oas.ReposDownloadZipballArchiveParams) (*oas.ReposDownloadZipballArchiveFound, error) {
	loc, err := s.archive(ctx, exchangeFrom(ctx), auth.ViewerFrom(ctx), params.Owner, params.Repo, params.Ref, "zip")
	if err != nil {
		return nil, err
	}
	return &oas.ReposDownloadZipballArchiveFound{Location: oas.NewOptString(loc)}, nil
}

// person is a contents write's author or committer as the event takes it:
// GitHub ignores a date given (captured 269: the commit is dated now).
func person(name, email string) *prdomain.Person {
	return &prdomain.Person{Name: name, Email: email}
}

// contentsRefusals are a contents write's answers (captured 271 to 276 and
// 292 to 296): a SHA that isn't the file's a 409 naming both (an empty one
// too, with nothing after "match "), an update without one the 422 for a
// field not supplied, a branch that isn't there a 404 naming it, and a
// caller who can't push the 404 for the repository. A commit the branch's
// rule refuses is a 409, "Could not create file: " and its words (captured
// 259; update and delete are believed), change being what it would do.
func (x *exchange) contentsRefusals(path, sha, branch, change string) refusals {
	return refusals{
		cases: append(x.protectedChange(http.StatusConflict, "Could not "+change+" file: "), []refusalCase{
			{err: prdomain.ErrSHAMismatch, answer: func() error { return x.fail(http.StatusConflict, path+" does not match "+sha) }},
			{err: prdomain.ErrSHARequired, answer: func() error {
				return x.fail(http.StatusUnprocessableEntity, invalidRequest+`"sha" wasn't supplied.`)
			}},
			{err: prdomain.ErrBranchMissing, answer: func() error { return x.fail(http.StatusNotFound, "Branch "+branch+" not found") }},
			{err: prdomain.ErrNotSetUp, detail: func(err error) error { return x.notImplemented(prdomain.NotSetUpCase(err)) }},
			{err: prdomain.ErrContentsUnmodelled, answer: func() error {
				return x.notImplemented("a contents write to a directory, an empty repository's other branch, or a SHA for a file that isn't there")
			}},
		}...),
		notAllowed: x.notFound,
		reference:  x.notFound,
		invalid:    func() error { return x.notImplemented("GitHub's answer to this contents write") },
	}
}

// fileCommit is a contents write's answer: the commit it made, as the Git
// Data API shows it, and the file as it now is (null for a delete).
func (s *service) fileCommit(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, branch, path string, deleted bool) (oas.FileCommit, error) {
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return oas.FileCommit{}, err
	}
	tip, ok := g.Store.Tip(branch)
	if !ok {
		return oas.FileCommit{}, fmt.Errorf("%w: branch %s", errWrittenMissing, branch)
	}
	co, ok := g.Store.Object(tip.SHA)
	if !ok {
		return oas.FileCommit{}, fmt.Errorf("%w: commit %s", errWrittenMissing, tip.SHA)
	}
	commit, err := x.gitCommit(r.FullName(), g.RepoID, co)
	if err != nil {
		return oas.FileCommit{}, err
	}
	var content any
	if !deleted {
		e, ok, err := entryAt(g.Store, tip, path)
		if err != nil {
			return oas.FileCommit{}, err
		}
		if !ok {
			return oas.FileCommit{}, fmt.Errorf("%w: %s on %s", errWrittenMissing, path, branch)
		}
		if content, err = x.contentObj(g.Store, r.FullName(), branch, e); err != nil {
			return oas.FileCommit{}, err
		}
	}
	var out oas.FileCommit
	if err := decodeInto(newObj().set("content", content).set("commit", commit), &out); err != nil {
		return oas.FileCommit{}, err
	}
	return out, nil
}

// fileThere is whether path is a file at the branch's tip, before a write:
// an update answers 200 and a create 201 (captured 266 and 269).
func (s *service) fileThere(ctx context.Context, x *exchange, v auth.Viewer, repo, branch, path string) (bool, error) {
	g, err := s.gitObjects(ctx, x, v, repo)
	if err != nil {
		return false, err
	}
	tip, ok := g.Store.Tip(branch)
	if !ok {
		return false, nil
	}
	_, there := tip.Files[path]
	return there, nil
}

// ReposCreateOrUpdateFileContents is PUT /repos/{owner}/{repo}/contents/{path}:
// one commit writing the file on the branch (the default unless named), by
// the caller unless an author or committer is given, dated now whatever
// date is (captured 269). Content that isn't base64 has no capture.
func (s *service) ReposCreateOrUpdateFileContents(ctx context.Context, req *oas.ReposCreateOrUpdateFileContentsReq, params oas.ReposCreateOrUpdateFileContentsParams) (oas.ReposCreateOrUpdateFileContentsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	content, err := base64.StdEncoding.DecodeString(req.Content)
	if err != nil {
		return nil, x.notImplemented("GitHub's answer to content that isn't base64")
	}
	branch := req.Branch.Or(r.DefaultBranch)
	there, err := s.fileThere(ctx, x, v, r.FullName(), branch, params.Path)
	if err != nil {
		return nil, err
	}
	p := prdomain.FileCommitted{
		Repo: r.FullName(), Branch: branch, Path: params.Path, ContentBase64: base64.StdEncoding.EncodeToString(content),
		SHA: req.Sha.Or(""), Message: req.Message,
	}
	change := "create"
	if there {
		change = "update"
	}
	if a, ok := req.Author.Get(); ok {
		p.Author = person(a.Name, a.Email)
	}
	if c, ok := req.Committer.Get(); ok {
		p.Committer = person(c.Name, c.Email)
	}
	if err := s.command(x, v, p, x.contentsRefusals(params.Path, p.SHA, branch, change)); err != nil {
		return nil, err
	}
	out, err := s.fileCommit(ctx, x, v, r, branch, params.Path, false)
	if err != nil {
		return nil, err
	}
	if there {
		o := oas.ReposCreateOrUpdateFileContentsOK(out)
		return &o, nil
	}
	o := oas.ReposCreateOrUpdateFileContentsCreated(out)
	return &o, nil
}

// ReposDeleteFile is DELETE /repos/{owner}/{repo}/contents/{path}: one
// commit deleting the file, answered 200 with the commit and a null
// content (believed from GitHub's docs: every delete captured was refused).
func (s *service) ReposDeleteFile(ctx context.Context, req *oas.ReposDeleteFileReq, params oas.ReposDeleteFileParams) (oas.ReposDeleteFileRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	branch := req.Branch.Or(r.DefaultBranch)
	p := prdomain.FileDeleted{Repo: r.FullName(), Branch: branch, Path: params.Path, SHA: req.Sha, Message: req.Message}
	if a, ok := req.Author.Get(); ok {
		p.Author = person(a.Name.Or(""), a.Email.Or(""))
	}
	if c, ok := req.Committer.Get(); ok {
		p.Committer = person(c.Name.Or(""), c.Email.Or(""))
	}
	if err := s.command(x, v, p, x.contentsRefusals(params.Path, p.SHA, branch, "delete")); err != nil {
		return nil, err
	}
	out, err := s.fileCommit(ctx, x, v, r, branch, params.Path, true)
	if err != nil {
		return nil, err
	}
	return &out, nil
}
