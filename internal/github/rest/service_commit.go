package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's commits (card 109, docs/domain-git.md#history): its
// history listed and filtered, one commit with its changes, two compared,
// and the branches a commit heads. Captured in git-rest (303 to 323, and the
// same after a second round, 630 to 650), new-repos, forks, merge-ok and
// media-types.

const (
	opReposGetCommit = "repos/get-commit"
	opReposCompare   = "repos/compare-commits"

	msgRepoEmpty     = "Git Repository is empty."
	msgNoCommitFound = "No commit found for SHA: "

	// maxCommitFiles is the most changed files a commit or a comparison
	// lists before GitHub paginates them (docs: "up to 300 files"); the twin
	// doesn't paginate them yet.
	maxCommitFiles = 300
	// maxCompareCommits is the most commits a comparison lists (docs: 250).
	maxCompareCommits = 250
)

// commitRepo is the repository a commit read is on and its git database.
func (s *service) commitRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string) (string, prproj.GitObjects, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return "", prproj.GitObjects{}, err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	return r.DefaultBranch, g, err
}

// pagedFiles refuses a page of a commit's or a comparison's files: GitHub
// paginates them past maxCommitFiles, which no capture shows.
func (x *exchange) pagedFiles(page, perPage oas.OptString) error {
	if page.Set || perPage.Set {
		return x.notImplemented("a page of a commit's or a comparison's files")
	}
	return nil
}

// restCommit is a commit as REST shows it in a list.
func (s *service) restCommit(ctx context.Context, x *exchange, v auth.Viewer, repoID int64, sha string) (*obj, prproj.Commit, error) {
	c, err := s.pulls.Commit(ctx, v, repoID, sha)
	if err != nil {
		return nil, c, fmt.Errorf("commit %s: %w", sha, err)
	}
	return x.commit(c), c, nil
}

// ReposListCommits is GET /repos/{owner}/{repo}/commits: the history from
// sha (a branch, a tag or a SHA; the default branch when absent), newest
// first as git log walks it, filtered by path, author, committer, since and
// until (prproj.Reader.History). Captured: an empty repository is a 409, the
// Last-Modified is the newest committer date on the page (none for an empty
// page), and the Link is commitsLink's.
func (s *service) ReposListCommits(ctx context.Context, params oas.ReposListCommitsParams) (oas.ReposListCommitsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	branch, g, err := s.commitRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if len(g.Store.Branches()) == 0 {
		return nil, x.fail(http.StatusConflict, msgRepoEmpty)
	}
	head := branch
	if params.Sha.Set {
		head = params.Sha.Value
	}
	c, ok := g.Commit(head)
	if !ok {
		return nil, x.notImplemented("GitHub's answer to a list of commits from a revision that names none")
	}
	f := prproj.HistoryFilter{Path: params.Path.Value, Author: params.Author.Value, Committer: params.Committer.Value}
	if f.Since, err = x.commitTime(params.Since); err != nil {
		return nil, err
	}
	if f.Until, err = x.commitTime(params.Until); err != nil {
		return nil, err
	}
	shas, err := s.pulls.History(ctx, v, g, c.SHA, f)
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	args := pg.args()
	var objs []*obj
	for i := args.Offset; i < len(shas) && i < args.Offset+args.Size; i++ {
		o, pc, err := s.restCommit(ctx, x, v, g.RepoID, shas[i])
		if err != nil {
			return nil, err
		}
		if pc.Committer.At.After(x.lastModified) {
			x.lastModified = pc.Committer.At
		}
		objs = append(objs, o)
	}
	items, err := decodeAll[oas.Commit](objs)
	if err != nil {
		return nil, err
	}
	link := x.commitsLink(fmt.Sprintf("/repositories/%d/commits", g.RepoID), pg, len(items), len(shas))
	return &oas.ReposListCommitsOKHeaders{Link: optLink(link), Response: items}, nil
}

// commitsLink is list-commits' Link, which isn't the other lists' (link):
// next whenever the page is full, even the last (captured git-rest 304: three
// commits, three a page), and last the page count, at least 1 (merge-ok 30
// and 73). prev and first from page 2 are believed, as link's.
func (x *exchange) commitsLink(path string, p pagination, n, total int) string {
	if n == 0 {
		return ""
	}
	last := max(1, (int64(total)+p.perPage-1)/p.perPage)
	var rels []string
	add := func(rel string, page int64) {
		rels = append(rels, fmt.Sprintf("<%s>; rel=%q", x.api+path+"?"+x.queryWithPage(page), rel))
	}
	if p.page > 1 {
		add("prev", p.page-1)
	}
	if int64(n) == p.perPage {
		add("next", p.page+1)
		add("last", last)
	}
	if p.page > 1 {
		add("first", 1)
	}
	return strings.Join(rels, ", ")
}

// commitTime reads since or until, an ISO 8601 time; any other is a 400 no
// capture shows.
func (x *exchange) commitTime(o oas.OptString) (time.Time, error) {
	if !o.Set {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, o.Value)
	if err != nil {
		return time.Time{}, x.notImplemented("GitHub's answer to a since or until that isn't an RFC 3339 time")
	}
	return t, nil
}

// ReposGetCommit is GET /repos/{owner}/{repo}/commits/{ref}: the commit a
// ref names (a SHA, short or whole, a branch, heads/<branch> or a tag,
// peeled), with its changes from its first parent (a root's from the empty
// tree) and their stats. Captured: an unknown ref is a 422 naming it, the
// Last-Modified is the commit's date, and the sha, diff and patch media
// types are the commit's SHA, git's diff and format-patch (media-types 056
// to 058).
func (s *service) ReposGetCommit(ctx context.Context, params oas.ReposGetCommitParams) (oas.ReposGetCommitRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	_, g, err := s.commitRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.pagedFiles(params.Page, params.PerPage); err != nil {
		return nil, err
	}
	c, ok := g.Commit(params.Ref)
	if !ok {
		return nil, x.fail(http.StatusUnprocessableEntity, msgNoCommitFound+params.Ref)
	}
	x.lastModified = c.Committer.When
	parent := ""
	if len(c.Parents) > 0 {
		parent = c.Parents[0]
	}
	if x.media != "" {
		return nil, x.commitText(g.Store, c, parent)
	}
	files := g.CommitFiles(c)
	if len(files) > maxCommitFiles {
		return nil, x.notImplemented("a commit of more than 300 files, whose files GitHub paginates")
	}
	o, pc, err := s.restCommit(ctx, x, v, g.RepoID, c.SHA)
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, len(files))
	var additions, deletions int
	for i, f := range files {
		objs[i] = x.fileAt(pc.Repo, c.SHA, parent, f)
		additions += f.Additions
		deletions += f.Deletions
	}
	o.set("stats", newObj().set("additions", additions).set("deletions", deletions).set("total", additions+deletions)).
		set("files", objs)
	var out oas.Commit
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// commitText is a commit's sha, diff or patch.
func (x *exchange) commitText(store *gitmodel.Store, c *gitmodel.Commit, parent string) error {
	var body string
	switch x.media {
	case mediaSHA:
		body = c.SHA
	case mediaDiff:
		body = store.Diff(parent, c.SHA)
	default:
		if len(c.Parents) > 1 {
			return x.notImplemented("the patch of a merge commit")
		}
		p, err := store.FormatPatch([]string{c.SHA})
		if errors.Is(err, gitmodel.ErrBinaryPatch) {
			return x.notImplemented("the patch of a commit that changes a binary file")
		}
		if err != nil {
			return fmt.Errorf("patch: %w", err)
		}
		body = p
	}
	x.text = &textBody{contentType: x.mediaType + "; charset=utf-8", body: body}
	return errTextBody
}

// ReposListBranchesForHeadCommit is GET
// /repos/{owner}/{repo}/commits/{commit_sha}/branches-where-head: the
// branches whose tip is the commit, by name, none if it heads none, and a
// 422 naming a SHA that isn't a commit (captured 314 to 316). protected is
// whether review rules guard the branch, as the branch reads have it.
func (s *service) ReposListBranchesForHeadCommit(ctx context.Context, params oas.ReposListBranchesForHeadCommitParams) (oas.ReposListBranchesForHeadCommitRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	g, err := s.branches(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	c, ok := g.Commit(params.CommitSha)
	if !ok {
		return nil, x.fail(http.StatusUnprocessableEntity, msgNoCommitFound+params.CommitSha)
	}
	names := g.BranchesAt(c.SHA)
	if err := x.protectedKnown(g, names...); err != nil {
		return nil, err
	}
	objs := make([]*obj, len(names))
	for i, name := range names {
		objs[i] = newObj().set("name", name).
			set("commit", newObj().set("sha", c.SHA).set("url", x.repoAPI(r.FullName())+"/commits/"+c.SHA)).
			set("protected", g.Protected[name])
	}
	items, err := decodeAll[oas.BranchShort](objs)
	if err != nil {
		return nil, err
	}
	out := oas.ReposListBranchesForHeadCommitOKApplicationJSON(items)
	return &out, nil
}

// ReposCompareCommits is GET /repos/{owner}/{repo}/compare/{basehead}:
// base...head as git's three-dot range, the commits from the merge base to
// head oldest first, the files changed from the merge base to head, and
// how far each side is ahead. Captured (git-rest 317 to 323): two dots, a
// single name or a name that isn't there is a 404; the Last-Modified is the
// later of the two ends' committer dates; the permalink names each end by
// owner and seven-character SHA; the diff media type is git's diff of the
// range (media-types 059).
func (s *service) ReposCompareCommits(ctx context.Context, params oas.ReposCompareCommitsParams) (oas.ReposCompareCommitsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	_, g, err := s.commitRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.pagedFiles(params.Page, params.PerPage); err != nil {
		return nil, err
	}
	cmp, err := x.comparison(g, params.Basehead)
	if err != nil {
		return nil, err
	}
	base, head := cmp.Base, cmp.Head
	mb, ahead := cmp.MergeBase, cmp.Ahead
	if len(ahead) > maxCompareCommits {
		return nil, x.notImplemented("a comparison of more than 250 commits")
	}
	if x.media != "" {
		return nil, x.compareText(g.Store, mb, head.SHA, ahead)
	}
	files := g.Changes(mb, head.SHA)
	if len(files) > maxCommitFiles {
		return nil, x.notImplemented("a comparison of more than 300 files, whose files GitHub paginates")
	}
	baseObj, bc, err := s.restCommit(ctx, x, v, g.RepoID, base.SHA)
	if err != nil {
		return nil, err
	}
	mbObj, _, err := s.restCommit(ctx, x, v, g.RepoID, mb)
	if err != nil {
		return nil, err
	}
	commits := make([]*obj, len(ahead))
	for i, sha := range ahead {
		if commits[i], _, err = s.restCommit(ctx, x, v, g.RepoID, sha); err != nil {
			return nil, err
		}
	}
	fileObjs := make([]*obj, len(files))
	for i, f := range files {
		fileObjs[i] = x.fileAt(bc.Repo, head.SHA, mb, f)
	}
	repo := bc.Repo
	web := fmt.Sprintf("%s%s/compare/%s", webURL, repo, params.Basehead)
	o := newObj().
		set("url", x.repoAPI(repo)+"/compare/"+params.Basehead).set("html_url", web).
		set("permalink_url", fmt.Sprintf("%s%s/compare/%s:%s...%s:%s", webURL, repo, params.Owner, base.SHA[:7], params.Owner, head.SHA[:7])).
		set("diff_url", web+".diff").set("patch_url", web+".patch").
		set("base_commit", baseObj).set("merge_base_commit", mbObj).
		set("status", cmp.Status()).
		set("ahead_by", len(ahead)).set("behind_by", len(cmp.Behind)).set("total_commits", len(ahead)).
		set("commits", commits).set("files", fileObjs)
	var out oas.CommitComparison
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// comparison is the comparison basehead names ("base...head"), with the
// Last-Modified the later of the ends' committer dates.
func (x *exchange) comparison(g prproj.GitObjects, basehead string) (prproj.Comparison, error) {
	baseName, headName, ok := strings.Cut(basehead, "...")
	if !ok {
		return prproj.Comparison{}, x.notFound()
	}
	if strings.Contains(baseName, ":") || strings.Contains(headName, ":") {
		return prproj.Comparison{}, x.notImplemented("a comparison across forks (owner:ref)")
	}
	// No branch, tag or SHA holds a ~ or a ^ (git check-ref-format), so such
	// an end is a revision expression (main~1), which GitHub is believed to
	// resolve: not the captured 404 of an end that isn't there.
	if strings.ContainsAny(baseName, "~^") || strings.ContainsAny(headName, "~^") {
		return prproj.Comparison{}, x.notImplemented("a comparison of a revision expression (~, ^)")
	}
	base, okB := g.Commit(baseName)
	head, okH := g.Commit(headName)
	if !okB || !okH {
		return prproj.Comparison{}, x.notFound()
	}
	cmp, ok := g.Compare(base, head)
	if !ok {
		return prproj.Comparison{}, x.notImplemented("a comparison of two commits with no merge base")
	}
	x.lastModified = base.Committer.When
	if head.Committer.When.After(x.lastModified) {
		x.lastModified = head.Committer.When
	}
	return cmp, nil
}

// compareText is a comparison's diff (git diff base...head) or patch (git
// format-patch of its commits).
func (x *exchange) compareText(store *gitmodel.Store, mb, head string, commits []string) error {
	body := store.Diff(mb, head)
	if x.media == mediaPatch {
		p, err := store.FormatPatch(commits)
		if errors.Is(err, gitmodel.ErrBinaryPatch) {
			return x.notImplemented("the patch of a commit that changes a binary file")
		}
		if err != nil {
			return fmt.Errorf("patch: %w", err)
		}
		body = p
	}
	x.text = &textBody{contentType: x.mediaType + "; charset=utf-8", body: body}
	return errTextBody
}
