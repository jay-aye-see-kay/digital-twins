package rest

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// A repository's git objects read and made directly: the Git Data API's
// blobs, trees, commits and annotated tags (card 108,
// docs/domain-git.md#objects). Captured in git-rest (version a, 060 to 160
// and 209 to 238): each body, every refusal's message, that a reader
// (charlie) is refused a write with the same 404 as for no repository, and
// that any viewer of the repository reads its objects.

const (
	msgBadSHAParam     = "The sha parameter must be exactly 40 characters and contain only [0-9a-f]."
	msgInvalidTree     = "Invalid tree info"
	msgTreeMode        = "Must supply a valid tree.mode"
	msgTreePathBlank   = "tree.path cannot be blank"
	msgTreePathBad     = "tree.path contains a malformed path component"
	msgTreeBoth        = "Must supply either tree.sha or tree.content. Request will be rejected if both are present."
	msgBaseTree        = "base_tree is not a valid tree oid"
	msgTreeishWanted   = "Invalid object requested. SHA must identify a commit or a tree."
	msgTreeMissing     = "Tree SHA does not exist"
	msgTreeNotTree     = "Tree SHA is not a tree object"
	msgParentNotCommit = "Parent SHA does not exist or is not a commit object"
	msgTagName         = "Could not verify tag name"
	msgTagObject       = "Could not verify object"
	encodingBase64     = "base64"
	reasonUnsigned     = "unsigned"
	reasonNoUser       = "no_user"
)

// fullSHA is what get-blob takes (captured 088 and 089: a name or a short
// SHA is the 422 msgBadSHAParam).
var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// gitObjects is the repository's git database as the viewer reads it.
func (s *service) gitObjects(ctx context.Context, x *exchange, v auth.Viewer, repo string) (prdb.GitObjects, error) {
	g, err := s.pulls.GitObjects(ctx, v, repo)
	if errors.Is(err, prdb.ErrNotFound) {
		return prdb.GitObjects{}, x.notFound()
	}
	if err != nil {
		return prdb.GitObjects{}, fmt.Errorf("git objects: %w", err)
	}
	return g, nil
}

// objectOf is the object sha of kind in the repository, or the 404 GitHub
// answers for any other (captured: an unknown SHA, and a tree's or commit's
// SHA asked for as a blob, a tag's as a commit).
func (s *service) objectOf(ctx context.Context, x *exchange, v auth.Viewer, repo, sha, kind string) (prdb.GitObjects, gitmodel.Object, error) {
	g, err := s.gitObjects(ctx, x, v, repo)
	if err != nil {
		return g, gitmodel.Object{}, err
	}
	o, ok := g.Store.Object(sha)
	if !ok || o.Kind != kind {
		return g, gitmodel.Object{}, x.notFound()
	}
	return g, o, nil
}

// objectURL is the Git Data API's URL of an object of kind.
func (x *exchange) objectURL(repo, kind, sha string) string {
	return x.repoAPI(repo) + "/git/" + kind + "s/" + sha
}

// written is the object a write just made, read back.
func (s *service) written(ctx context.Context, x *exchange, v auth.Viewer, repo, sha string) (prdb.GitObjects, gitmodel.Object, error) {
	g, err := s.gitObjects(ctx, x, v, repo)
	if err != nil {
		return g, gitmodel.Object{}, err
	}
	o, ok := g.Store.Object(sha)
	if !ok {
		return g, gitmodel.Object{}, fmt.Errorf("%w: %s", errWrittenMissing, sha)
	}
	return g, o, nil
}

// objectRepo is the repository a git object write is on (refRepo). Its 404
// names the repo scope where the repository doesn't exist, and none where
// it is hidden from the caller (captured: git-rest 075 and 044, for a
// blob; believed for a tree, commit and tag, whose writes accept the same).
func (s *service) objectRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string) (orgdb.Repo, error) {
	r, err := s.refRepo(ctx, x, v, owner, repo)
	if err == nil || x.problem == nil || x.problem.status != http.StatusNotFound {
		return r, err
	}
	exists, xerr := s.reader.RepoExists(ctx, owner+"/"+repo)
	if xerr != nil {
		return orgdb.Repo{}, fmt.Errorf("repository: %w", xerr)
	}
	if !exists {
		scope := string(scopeRepo)
		x.acceptedScopes = &scope
	}
	return r, err
}

// objectRefusals are a git object write's answers to the check refusing
// it, past the checks its handler makes first with GitHub's messages: a
// reader is refused with a 404 (captured), and any other refusal is one no
// capture shows.
func (x *exchange) objectRefusals() refusals {
	return refusals{
		notAllowed: x.notFound,
		exists:     x.unrecorded("a git object that exists"),
		invalid:    x.unrecorded("this object"),
		reference:  x.unrecorded("an object that names one that isn't there"),
	}
}

// rubyBase64 decodes as Ruby's unpack("m") does, which GitHub's create-blob
// uses: characters outside the alphabet are skipped, it stops at "=", and a
// lone trailing character is dropped (captured 069: "!!!not base64!!!" made
// the blob of "notbase6"'s bytes).
func rubyBase64(s string) []byte {
	var clean strings.Builder
	for _, r := range s {
		if r == '=' {
			break
		}
		if r < utf8.RuneSelf && (r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '/') {
			clean.WriteRune(r)
		}
	}
	c := clean.String()
	if len(c)%4 == 1 {
		c = c[:len(c)-1]
	}
	b, err := base64.RawStdEncoding.DecodeString(c)
	if err != nil { // unreachable: only the alphabet is left, in a decodable length
		return nil
	}
	return b
}

// rubyEncode64 is Ruby's Base64.encode64, as GitHub shows a blob's content:
// lines of 60 characters, each ending in a newline (captured 016, 077), and
// "" for no bytes (083).
func rubyEncode64(b []byte) string {
	enc := base64.StdEncoding.EncodeToString(b)
	var out strings.Builder
	for len(enc) > 60 {
		out.WriteString(enc[:60] + "\n")
		enc = enc[60:]
	}
	if enc != "" {
		out.WriteString(enc + "\n")
	}
	return out.String()
}

// GitCreateBlob is POST /repos/{owner}/{repo}/git/blobs: 201 with the
// blob's SHA and URL. Content is UTF-8 text unless the encoding is base64;
// any other encoding, or none, is taken as UTF-8 (captured 063, 067).
func (s *service) GitCreateBlob(ctx context.Context, req *oas.GitCreateBlobReq, params oas.GitCreateBlobParams) (oas.GitCreateBlobRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.objectRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	content := []byte(req.Content)
	if enc, ok := req.Encoding.Get(); ok && enc == encodingBase64 {
		content = rubyBase64(req.Content)
	}
	p := prdomain.BlobCreated{Repo: r.FullName(), Content: base64.StdEncoding.EncodeToString(content)}
	if err := s.command(x, v, p, x.objectRefusals()); err != nil {
		return nil, err
	}
	sha := gitmodel.HashObject(gitmodel.KindBlob, content)
	if _, _, err := s.written(ctx, x, v, r.FullName(), sha); err != nil {
		return nil, err
	}
	url := x.objectURL(r.FullName(), gitmodel.KindBlob, sha)
	return &oas.ShortBlobHeaders{Location: oas.NewOptString(url), Response: oas.ShortBlob{URL: url, Sha: sha}}, nil
}

// GitGetBlob is GET /repos/{owner}/{repo}/git/blobs/{file_sha}: the bytes
// in base64, or with the raw media type the bytes themselves, as
// text/plain for UTF-8 text and application/octet-stream otherwise
// (captured 084 and 085; the rule between them believed: a NUL or bytes
// that aren't UTF-8). It carries no Last-Modified (captured).
func (s *service) GitGetBlob(ctx context.Context, params oas.GitGetBlobParams) (oas.GitGetBlobRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !fullSHA.MatchString(params.FileSha) {
		return nil, x.fail(http.StatusUnprocessableEntity, msgBadSHAParam)
	}
	g, o, err := s.objectOf(ctx, x, v, r.FullName(), params.FileSha, gitmodel.KindBlob)
	if err != nil {
		return nil, err
	}
	x.immutable = true
	if x.media == mediaRaw {
		contentType := "text/plain; charset=utf-8"
		if !utf8.Valid(o.Body) || bytes.IndexByte(o.Body, 0) >= 0 {
			contentType = "application/octet-stream"
		}
		x.text = &textBody{contentType: contentType, body: string(o.Body)}
		return nil, errTextBody
	}
	return &oas.Blob{
		Content:  rubyEncode64(o.Body),
		Encoding: encodingBase64,
		URL:      x.objectURL(r.FullName(), gitmodel.KindBlob, o.SHA),
		Sha:      o.SHA,
		Size:     oas.NewNilInt(len(o.Body)),
		NodeID:   ids.NodeGitObject(ids.Blob, g.RepoID, o.SHA),
	}, nil
}

// treeEntries are a tree's entries as the API lists them: each with its
// path, its mode as git prints it, its kind and SHA, a blob's size, and a
// blob's or tree's URL (a submodule's commit has neither; captured 098).
// recursive lists every entry below too, each tree before what it holds,
// in git's order (captured 117, 120).
func (x *exchange) treeEntries(repo string, store *gitmodel.Store, sha, prefix string, recursive bool) ([]oas.GitTreeTreeItem, error) {
	t, ok := store.Object(sha)
	if !ok || t.Kind != gitmodel.KindTree {
		return nil, fmt.Errorf("%w: tree %s", errWrittenMissing, sha)
	}
	entries, err := gitmodel.ParseTree(t.Body)
	if err != nil {
		return nil, fmt.Errorf("tree %s: %w", sha, err)
	}
	var out []oas.GitTreeTreeItem
	for _, e := range entries {
		kind := e.Mode.Kind()
		item := oas.GitTreeTreeItem{Path: prefix + e.Name, Mode: e.Mode.Padded(), Type: kind, Sha: e.SHA}
		if kind != gitmodel.KindCommit {
			item.URL = oas.NewOptString(x.objectURL(repo, kind, e.SHA))
		}
		if kind == gitmodel.KindBlob {
			b, ok := store.Object(e.SHA)
			if !ok {
				return nil, fmt.Errorf("%w: blob %s", errWrittenMissing, e.SHA)
			}
			item.Size = oas.NewOptInt(len(b.Body))
		}
		out = append(out, item)
		if recursive && kind == gitmodel.KindTree {
			below, err := x.treeEntries(repo, store, e.SHA, item.Path+"/", true)
			if err != nil {
				return nil, err
			}
			out = append(out, below...)
		}
	}
	return out, nil
}

// gitTree is a tree as the API shows it. It is never truncated: the twin's
// trees are far below GitHub's limit of 100,000 entries (believed, from
// GitHub's docs).
func (x *exchange) gitTree(repo string, store *gitmodel.Store, sha string, recursive bool) (oas.GitTree, error) {
	entries, err := x.treeEntries(repo, store, sha, "", recursive)
	if err != nil {
		return oas.GitTree{}, err
	}
	if entries == nil {
		entries = []oas.GitTreeTreeItem{}
	}
	return oas.GitTree{Sha: sha, URL: oas.NewOptString(x.objectURL(repo, gitmodel.KindTree, sha)), Tree: entries}, nil
}

// treeSpecs are the request's entries as the write records them: a sha of
// null deletes the path (captured 095).
func treeSpecs(items []oas.GitCreateTreeReqTreeItem) []prdomain.TreeEntrySpec {
	specs := make([]prdomain.TreeEntrySpec, 0, len(items))
	for _, it := range items {
		e := prdomain.TreeEntrySpec{Path: it.Path.Or(""), Mode: string(it.Mode.Or("")), Type: string(it.Type.Or(""))}
		if sha, ok := it.Sha.Get(); ok {
			e.SHA = sha
		} else if it.Sha.Set && it.Sha.Null {
			e.Delete = true
		}
		if c, ok := it.Content.Get(); ok {
			e.Content = &c
		}
		specs = append(specs, e)
	}
	return specs
}

// checkTree is create-tree's checks against the repository, with GitHub's
// messages: the base tree, then each entry's object against the type it
// gives (captured 105: a blob given as a tree is "not a valid tree"). A
// submodule's commit isn't looked for (captured 098). An entry whose type
// its mode doesn't hold, or content for a tree, is one no capture shows.
func (x *exchange) checkTree(store *gitmodel.Store, base string, specs []prdomain.TreeEntrySpec) error {
	if _, err := prdomain.TreeOf(store, base); err != nil {
		return x.fail(http.StatusUnprocessableEntity, msgBaseTree)
	}
	for _, e := range specs {
		if e.SHA != "" && e.Type != gitmodel.KindCommit {
			if o, ok := store.Object(e.SHA); !ok || o.Kind != e.Type {
				return x.fail(http.StatusUnprocessableEntity, "tree.sha "+e.SHA+" is not a valid "+e.Type)
			}
		}
		if err := e.CheckShape(); err != nil {
			return x.unrecorded(fmt.Sprintf("the tree entry %q (%v)", e.Path, err))()
		}
	}
	return nil
}

// GitCreateTree is POST /repos/{owner}/{repo}/git/trees: 201 with the new
// tree's top level and its Location. The entries' shapes are checked
// before the body is decoded (gitBodyRule); their objects here.
func (s *service) GitCreateTree(ctx context.Context, req *oas.GitCreateTreeReq, params oas.GitCreateTreeParams) (oas.GitCreateTreeRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.objectRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	p := prdomain.TreeCreated{Repo: r.FullName(), BaseTree: req.BaseTree.Or(""), Entries: treeSpecs(req.Tree)}
	if err := x.checkTree(g.Store, p.BaseTree, p.Entries); err != nil {
		return nil, err
	}
	objs, err := p.Build(g.Store)
	if err != nil {
		return nil, x.unrecorded(fmt.Sprintf("this tree (%v)", err))()
	}
	if err := s.command(x, v, p, x.objectRefusals()); err != nil {
		return nil, err
	}
	sha := objs[len(objs)-1].SHA
	g, _, err = s.written(ctx, x, v, r.FullName(), sha)
	if err != nil {
		return nil, err
	}
	out, err := x.gitTree(r.FullName(), g.Store, sha, false)
	if err != nil {
		return nil, err
	}
	return &oas.GitTreeHeaders{Location: out.URL, Response: out}, nil
}

// GitGetTree is GET /repos/{owner}/{repo}/git/trees/{tree_sha}: a tree, or
// a commit's, named by SHA or by a branch ("main", "heads/main"); captured
// 113 to 129. Any recursive value lists the whole tree (captured: 1, true
// and 0 all did). A blob is a 422; a name that isn't there is a 404, even
// the empty tree's SHA in a repository without it (129). Last-Modified is
// the repository's updated_at (captured).
func (s *service) GitGetTree(ctx context.Context, params oas.GitGetTreeParams) (oas.GitGetTreeRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	x.lastModified = r.UpdatedAt
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	o, ok := g.Resolve(params.TreeSha)
	if !ok {
		return nil, x.notFound()
	}
	sha := o.SHA
	switch o.Kind {
	case gitmodel.KindBlob:
		return nil, x.fail(http.StatusUnprocessableEntity, msgTreeishWanted)
	case gitmodel.KindTag:
		return nil, x.notImplemented("GitHub's answer to a tag object's SHA where a tree is wanted")
	case gitmodel.KindCommit:
		c, err := gitmodel.ParseCommit(o.Body)
		if err != nil {
			return nil, fmt.Errorf("commit %s: %w", o.SHA, err)
		}
		sha = c.Tree
	}
	out, err := x.gitTree(r.FullName(), g.Store, sha, params.Recursive.Set)
	if err != nil {
		return nil, err
	}
	if o.Kind == gitmodel.KindCommit {
		// A commit's tree, named by the commit or a branch, answers with the
		// commit's SHA as its own (captured git-rest 122 to 125: the same
		// body and ETag for the SHA, main and heads/main).
		out.Sha = o.SHA
		out.URL = oas.NewOptString(x.objectURL(r.FullName(), gitmodel.KindTree, o.SHA))
	}
	x.immutable = fullSHA.MatchString(params.TreeSha)
	return &out, nil
}

// caller is the viewer's account, whose login, noreply address and time
// zone make the identity of a commit or tag that names none (captured 131:
// "ghtwin-bravo <id+ghtwin-bravo@users.noreply.github.com>", at now in the
// account's zone, +1100 for the lab's personas).
func (s *service) caller(ctx context.Context, v auth.Viewer) (orgdb.Account, error) {
	a, err := s.reader.Owner(ctx, string(v))
	if err != nil {
		return orgdb.Account{}, fmt.Errorf("caller %s: %w", v, err)
	}
	return a, nil
}

// signatureOf is an identity the request gives, or the caller's, with its
// date: one given keeps its offset (captured 132: +13:00 stays +1300 in the
// object), and none is now in the caller's zone (captured 136).
func (s *service) signatureOf(a orgdb.Account, name, email string, date oas.OptDateTime) prdomain.GitSignature {
	when := s.clock.Now().In(a.Zone())
	if d, ok := date.Get(); ok {
		when = d
	}
	return prdomain.GitSignature{Name: name, Email: email, Date: when.Format(time.RFC3339)}
}

// commitIdentities are create-commit's author and committer: the caller's
// when no author is given, and the author's when no committer is (GitHub's
// docs; captured 131 and 136). A committer without a name or an email,
// which the schema allows, is one no capture shows.
func (s *service) commitIdentities(x *exchange, a orgdb.Account, req *oas.GitCreateCommitReq) (prdomain.GitSignature, prdomain.GitSignature, error) {
	author := s.signatureOf(a, a.Login, gitmodel.NoReplyEmail(a.ID, a.Login), oas.OptDateTime{})
	if au, ok := req.Author.Get(); ok {
		author = s.signatureOf(a, au.Name, au.Email, au.Date)
	}
	committer := author
	if c, ok := req.Committer.Get(); ok {
		name, nameOK := c.Name.Get()
		email, emailOK := c.Email.Get()
		if !nameOK || !emailOK {
			return author, committer, x.notImplemented("GitHub's answer to a committer without a name or an email")
		}
		committer = s.signatureOf(a, name, email, c.Date)
	}
	return author, committer, nil
}

// checkCommit is create-commit's checks of the objects it names, with
// GitHub's messages (captured 139 to 142).
func (x *exchange) checkCommit(store *gitmodel.Store, tree string, parents []string) error {
	o, ok := store.Object(tree)
	switch {
	case !ok:
		return x.fail(http.StatusUnprocessableEntity, msgTreeMissing)
	case o.Kind != gitmodel.KindTree:
		return x.fail(http.StatusUnprocessableEntity, msgTreeNotTree)
	}
	for _, sha := range parents {
		if _, ok := store.Commit(sha); !ok {
			return x.fail(http.StatusUnprocessableEntity, msgParentNotCommit)
		}
	}
	return nil
}

// GitCreateCommit is POST /repos/{owner}/{repo}/git/commits: 201 with the
// commit and its Location. The message is stored as sent (captured: the
// SHAs of 131 and 147 hash it byte for byte). A signed commit is not
// implemented: the twin verifies no signature.
func (s *service) GitCreateCommit(ctx context.Context, req *oas.GitCreateCommitReq, params oas.GitCreateCommitParams) (oas.GitCreateCommitRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.objectRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if sig, ok := req.Signature.Get(); ok && !malformedSignature(sig) {
		return nil, x.notImplemented("a commit with a well-formed signature: the twin verifies no key")
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	if err := x.checkCommit(g.Store, req.Tree, req.Parents); err != nil {
		return nil, err
	}
	a, err := s.caller(ctx, v)
	if err != nil {
		return nil, err
	}
	author, committer, err := s.commitIdentities(x, a, req)
	if err != nil {
		return nil, err
	}
	p := prdomain.CommitCreated{Repo: r.FullName(), Message: req.Message, Tree: req.Tree, Parents: req.Parents, Author: author, Committer: committer, Signature: req.Signature.Or("")}
	objs, err := p.Build(g.Store)
	if err != nil {
		return nil, x.unrecorded(fmt.Sprintf("this commit (%v)", err))()
	}
	if err := s.command(x, v, p, x.objectRefusals()); err != nil {
		return nil, err
	}
	g, o, err := s.written(ctx, x, v, r.FullName(), objs[0].SHA)
	if err != nil {
		return nil, err
	}
	out, err := x.gitCommit(r.FullName(), g.RepoID, o)
	if err != nil {
		return nil, err
	}
	return &oas.GitCommitHeaders{Location: oas.NewOptString(out.URL), Response: out}, nil
}

// GitGetCommit is GET /repos/{owner}/{repo}/git/commits/{commit_sha}: a
// commit object by its full SHA, a 404 for anything else (captured 156 to
// 159: an unknown SHA, a tree's, "main" and a short SHA). Last-Modified is
// the committer's date (captured 153: 2021's for a commit dated then).
func (s *service) GitGetCommit(ctx context.Context, params oas.GitGetCommitParams) (oas.GitGetCommitRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	g, o, err := s.objectOf(ctx, x, v, r.FullName(), params.CommitSha, gitmodel.KindCommit)
	if err != nil {
		return nil, err
	}
	out, err := x.gitCommit(r.FullName(), g.RepoID, o)
	if err != nil {
		return nil, err
	}
	if x.lastModified, err = time.Parse(time.RFC3339, out.Committer.Date); err != nil {
		return nil, fmt.Errorf("commit %s: %w", o.SHA, err)
	}
	return &out, nil
}

// gitCommit is a commit object as the Git Data API shows it: dates in UTC,
// the message without its trailing newlines (captured 131), and its
// verification. A signed one's is not implemented.
func (x *exchange) gitCommit(repo string, repoID int64, o gitmodel.Object) (oas.GitCommit, error) {
	c, err := gitmodel.ParseCommit(o.Body)
	if err != nil {
		return oas.GitCommit{}, fmt.Errorf("commit %s: %w", o.SHA, err)
	}
	verification, err := x.commitVerification(c)
	if err != nil {
		return oas.GitCommit{}, err
	}
	parents := make([]oas.GitCommitParentsItem, 0, len(c.Parents))
	for _, p := range c.Parents {
		parents = append(parents, oas.GitCommitParentsItem{
			Sha: p, URL: x.objectURL(repo, gitmodel.KindCommit, p), HTMLURL: webURL + repo + "/commit/" + p,
		})
	}
	return oas.GitCommit{
		Sha:          o.SHA,
		NodeID:       ids.CommitNode(repoID, o.SHA, c.Committer.When),
		URL:          x.objectURL(repo, gitmodel.KindCommit, o.SHA),
		HTMLURL:      webURL + repo + "/commit/" + o.SHA,
		Author:       oas.GitCommitAuthor{Date: timestamp(c.Author.When), Email: c.Author.Email, Name: c.Author.Name},
		Committer:    oas.GitCommitCommitter{Date: timestamp(c.Committer.When), Email: c.Committer.Email, Name: c.Committer.Name},
		Message:      strings.TrimRight(c.Message, "\n"),
		Tree:         oas.GitCommitTree{Sha: c.Tree, URL: x.objectURL(repo, gitmodel.KindTree, c.Tree)},
		Parents:      parents,
		Verification: verification,
	}, nil
}

// commitVerification is a commit's signature as GitHub checked it. An
// unsigned commit's is all null (captured 131). A signed one shows its
// signature and the bytes it signs, the commit without the gpgsig header;
// its reason is known only for a signature that isn't armoured OpenPGP:
// "no_user" (captured 147, "bogus" in the armour). Checking one that is
// takes keys the twin doesn't model, so it is not implemented.
func (x *exchange) commitVerification(c gitmodel.CommitObject) (oas.GitCommitVerification, error) {
	unsigned := oas.GitCommitVerification{
		Verified: false, Reason: reasonUnsigned, Signature: oas.NilString{Null: true},
		Payload: oas.NilString{Null: true}, VerifiedAt: oas.NilString{Null: true},
	}
	i := slices.IndexFunc(c.Extra, func(h gitmodel.Header) bool { return h.Key == "gpgsig" || h.Key == "gpgsig-sha256" })
	if i < 0 {
		return unsigned, nil
	}
	sig := c.Extra[i].Value
	if !malformedSignature(sig) {
		return unsigned, x.notImplemented("a signed commit's verification: the twin holds no keys to check it with")
	}
	c.Extra = slices.Delete(slices.Clone(c.Extra), i, i+1)
	return oas.GitCommitVerification{
		Verified: false, Reason: reasonNoUser, Signature: oas.NewNilString(sig),
		Payload: oas.NewNilString(string(c.Encode())), VerifiedAt: oas.NilString{Null: true},
	}, nil
}

// malformedSignature is whether a signature is not ASCII-armoured data:
// its armour's body, less the checksum line, isn't base64.
func malformedSignature(sig string) bool {
	lines := strings.Split(strings.TrimSpace(sig), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "-----BEGIN ") || !strings.HasPrefix(lines[len(lines)-1], "-----END ") {
		return true
	}
	body, inHeaders := "", true
	for _, l := range lines[1 : len(lines)-1] {
		switch {
		case inHeaders && l == "":
			inHeaders = false
		case inHeaders && strings.Contains(l, ": "):
		case strings.HasPrefix(l, "="):
		default:
			inHeaders = false
			body += l
		}
	}
	_, err := base64.StdEncoding.DecodeString(body)
	return body == "" || err != nil
}

// GitCreateTag is POST /repos/{owner}/{repo}/git/tags: 201 with the tag
// object and its Location. The type the request gives is ignored: the tag
// records the object's own kind (captured 216 and 218: "tree" for a commit,
// and "foo", both made a tag of a commit). The name is checked before the
// object (believed: each refusal was captured alone). The message is kept
// as sent (captured 210: "Release one\n").
func (s *service) GitCreateTag(ctx context.Context, req *oas.GitCreateTagReq, params oas.GitCreateTagParams) (oas.GitCreateTagRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.objectRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if gitmodel.CheckRefName("refs/tags/"+req.Tag) != nil {
		return nil, x.fail(http.StatusUnprocessableEntity, msgTagName)
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	if _, ok := g.Store.Object(req.Object); !ok {
		return nil, x.fail(http.StatusUnprocessableEntity, msgTagObject)
	}
	a, err := s.caller(ctx, v)
	if err != nil {
		return nil, err
	}
	tagger := s.signatureOf(a, a.Login, gitmodel.NoReplyEmail(a.ID, a.Login), oas.OptDateTime{})
	if t, ok := req.Tagger.Get(); ok {
		tagger = s.signatureOf(a, t.Name, t.Email, t.Date)
	}
	p := prdomain.TagCreated{Repo: r.FullName(), Tag: req.Tag, Message: req.Message, Object: req.Object, Tagger: tagger}
	objs, err := p.Build(g.Store)
	if err != nil {
		return nil, x.unrecorded(fmt.Sprintf("this tag (%v)", err))()
	}
	if err := s.command(x, v, p, x.objectRefusals()); err != nil {
		return nil, err
	}
	g, o, err := s.written(ctx, x, v, r.FullName(), objs[0].SHA)
	if err != nil {
		return nil, err
	}
	out, err := x.gitTag(r.FullName(), g.RepoID, o)
	if err != nil {
		return nil, err
	}
	return &oas.GitTagHeaders{Location: oas.NewOptString(out.URL), Response: out}, nil
}

// GitGetTag is GET /repos/{owner}/{repo}/git/tags/{tag_sha}: an annotated
// tag object by its SHA, a 404 for anything else (captured 229 to 231: an
// unknown SHA, a commit's, and the tag's name). Last-Modified is the
// repository's updated_at (captured).
func (s *service) GitGetTag(ctx context.Context, params oas.GitGetTagParams) (oas.GitGetTagRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	x.lastModified = r.UpdatedAt
	g, o, err := s.objectOf(ctx, x, v, r.FullName(), params.TagSha, gitmodel.KindTag)
	if err != nil {
		return nil, err
	}
	out, err := x.gitTag(r.FullName(), g.RepoID, o)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// gitTag is an annotated tag as the API shows it: the tagger's date in UTC,
// the message as stored, unsigned. A tag with no tagger, or a signed one,
// is not implemented: nothing the API makes is either.
func (x *exchange) gitTag(repo string, repoID int64, o gitmodel.Object) (oas.GitTag, error) {
	t, err := gitmodel.ParseTag(o.Body)
	if err != nil {
		return oas.GitTag{}, fmt.Errorf("tag %s: %w", o.SHA, err)
	}
	if t.Tagger == nil || strings.Contains(t.Message, "-----BEGIN ") {
		return oas.GitTag{}, x.notImplemented("a tag without a tagger, or a signed one")
	}
	return oas.GitTag{
		NodeID:  ids.NodeGitObject(ids.Tag, repoID, o.SHA),
		Tag:     t.Tag,
		Sha:     o.SHA,
		URL:     x.objectURL(repo, gitmodel.KindTag, o.SHA),
		Message: t.Message,
		Tagger: oas.GitTagTagger{
			Date: t.Tagger.When.UTC().Format(time.RFC3339), Email: t.Tagger.Email, Name: t.Tagger.Name,
		},
		Object: oas.GitTagObject{Sha: t.Object, Type: t.Type, URL: x.objectURL(repo, t.Type, t.Object)},
		Verification: oas.NewOptVerification(oas.Verification{
			Verified: false, Reason: reasonUnsigned, Signature: oas.NilString{Null: true},
			Payload: oas.NilString{Null: true}, VerifiedAt: oas.NilString{Null: true},
		}),
	}, nil
}
