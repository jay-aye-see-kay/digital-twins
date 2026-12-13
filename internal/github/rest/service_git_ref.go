package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's refs read, made, moved and deleted (card 107,
// docs/domain-git.md#refs). Captured in git-rest (version a, 046 to 059,
// 162 to 208, 232 to 249): the bodies, every refusal's message, and that a
// reader (charlie) is refused with the same 404 as for no repository.

const (
	msgRefExists       = "Reference already exists"
	msgRefFailed       = "Reference update failed" // a D/F conflict, a blob or a tree
	msgRefPrefix       = "Reference name must start with 'refs/'."
	msgRefInvalidName  = " is not a valid ref name."
	msgObjectMissing   = "Object does not exist"
	msgRefMissing      = "Reference does not exist"
	msgNotFastForward  = "Update is not a fast forward"
	msgObjectNotCommit = "Object is not a commit"
	pullRefsPrefix     = "refs/pull/"
)

// refSHAPattern is GitHub's schema for a ref's sha, quoted in its refusal.
const refSHAPattern = `^([0-9a-f]{40}(?:[0-9a-f]{24})?)$`

var refSHA = regexp.MustCompile(refSHAPattern)

// checkRefSHA is GitHub's schema check of a write's sha: too short is the
// captured 422 (git-rest 176, 204: "abc"); a SHA-256 name or any other shape
// it refuses is not implemented, as the twin's objects are SHA-1 and no
// capture sent one.
func (x *exchange) checkRefSHA(sha string) error {
	switch {
	case len(sha) < 40:
		return x.fail(http.StatusUnprocessableEntity, invalidRequest+"At least 40 characters are required; only "+
			strconv.Itoa(len(sha))+" were supplied.\n"+sha+" does not match /"+refSHAPattern+"/.")
	case !refSHA.MatchString(sha):
		return x.notImplemented("GitHub's answer to a sha of another shape")
	case len(sha) != 40:
		return x.notImplemented("a SHA-256 object name")
	}
	return nil
}

// gitRefObj is a ref as the API shows it.
func (x *exchange) gitRefObj(repo string, repoID int64, g prproj.GitRef) oas.GitRef {
	objects := "commits"
	if g.Kind != "commit" {
		objects = "tags"
	}
	return oas.GitRef{
		Ref:    g.Name,
		NodeID: ids.NodeRef(repoID, g.Name),
		URL:    x.repoAPI(repo) + "/git/" + g.Name,
		Object: oas.GitRefObject{Type: g.Kind, Sha: g.SHA, URL: x.repoAPI(repo) + "/git/" + objects + "/" + g.SHA},
	}
}

// gitRefs are the repository's refs as the viewer reads them.
func (s *service) gitRefs(ctx context.Context, x *exchange, v auth.Viewer, repo string) (prproj.GitRefs, error) {
	refs, err := s.pulls.GitRefs(ctx, v, repo)
	if errors.Is(err, prproj.ErrNotFound) {
		return prproj.GitRefs{}, x.notFound()
	}
	if err != nil {
		return prproj.GitRefs{}, fmt.Errorf("refs: %w", err)
	}
	return refs, nil
}

// refRead tags a ref read of a repository the viewer can see with what
// GitHub sends on one: X-Poll-Interval 300, on a 404 for a ref too, and
// Last-Modified the repository's updated_at, which a push doesn't move
// (captured: git-rest 007 to 056 and 181 to 199, and every capture's
// get-ref of main: ties 002 has the repository's updated_at).
func refRead(x *exchange, r orgproj.Repo) {
	x.pollInterval = true
	x.lastModified = r.UpdatedAt
}

// pullMergeRefs is the answer to a read that would include a pull request's
// refs/pull/N/merge, which GitHub keeps and the twin doesn't make.
func (x *exchange) pullMergeRefs() error {
	return x.notImplemented("refs/pull/N/merge, a pull request's test merge ref")
}

// GitGetRef is GET /repos/{owner}/{repo}/git/ref/{ref}: the ref
// "refs/{ref}" exactly, 404 for any other name (captured: heads, a prefix of
// a branch, and refs/heads/main with the prefix given twice).
func (s *service) GitGetRef(ctx context.Context, params oas.GitGetRefParams) (oas.GitGetRefRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	refRead(x, r)
	refs, err := s.gitRefs(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	full := "refs/" + params.Ref
	for _, g := range refs.Refs {
		if g.Name == full {
			out := x.gitRefObj(r.FullName(), refs.RepoID, g)
			return &out, nil
		}
	}
	if refs.Pulls && strings.HasPrefix(full, pullRefsPrefix) {
		return nil, x.pullMergeRefs()
	}
	return nil, x.notFound()
}

// GitListMatchingRefs is GET /repos/{owner}/{repo}/git/matching-refs/{ref}:
// every ref whose name starts with "refs/{ref}", sorted, in one page
// (captured: per_page=2 still gave all three, with no Link). An empty ref,
// and GET /git/refs, list them all (captured). A list that would include
// refs/pull/ in a repository with pull requests is not implemented.
func (s *service) GitListMatchingRefs(ctx context.Context, params oas.GitListMatchingRefsParams) (oas.GitListMatchingRefsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	refRead(x, r)
	refs, err := s.gitRefs(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	prefix := "refs/" + params.Ref
	if x.everyRef {
		prefix = "refs/"
	}
	if refs.Pulls && (strings.HasPrefix(pullRefsPrefix, prefix) || strings.HasPrefix(prefix, pullRefsPrefix)) {
		return nil, x.pullMergeRefs()
	}
	out := []oas.GitRef{}
	for _, g := range refs.Refs {
		if strings.HasPrefix(g.Name, prefix) {
			out = append(out, x.gitRefObj(r.FullName(), refs.RepoID, g))
		}
	}
	return &oas.GitListMatchingRefsOKHeaders{Response: out}, nil
}

// refRepo is the repository a ref write is on, for a viewer with write: a
// reader is refused with the same 404 as for none (captured: charlie on
// each write). An archived repository is read-only (believed, as card
// 073's writes).
func (s *service) refRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return orgproj.Repo{}, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return orgproj.Repo{}, x.notFound()
	}
	if r.Archived {
		return orgproj.Repo{}, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

// refNamed is a repository's ref by its full name, as the writer reads it.
func (s *service) refNamed(ctx context.Context, x *exchange, v auth.Viewer, repo, full string) (prproj.GitRef, int64, bool, error) {
	refs, err := s.gitRefs(ctx, x, v, repo)
	if err != nil {
		return prproj.GitRef{}, 0, false, err
	}
	for _, g := range refs.Refs {
		if g.Name == full {
			return g, refs.RepoID, true, nil
		}
	}
	return prproj.GitRef{}, refs.RepoID, false, nil
}

// refUnmodelled is the answer to a ref write the twin doesn't model (a pull
// request's branch, the default branch, refs/pull/).
func (x *exchange) refUnmodelled() refusalCase {
	return refusalCase{err: prdomain.ErrRefUnmodelled, answer: func() error {
		return x.notImplemented("a ref write on a pull request's branch, the default branch or refs/pull/")
	}}
}

// GitCreateRef is POST /repos/{owner}/{repo}/git/refs: 201 with the ref and
// its Location. The checks in GitHub's order as captured: the sha's shape,
// the refs/ prefix, the name, then a taken name, an object that isn't
// there, and one a ref can't name or a D/F conflict ("Reference update
// failed").
func (s *service) GitCreateRef(ctx context.Context, req *oas.GitCreateRefReq, params oas.GitCreateRefParams) (oas.GitCreateRefRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.refRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.checkRefSHA(req.Sha); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(req.Ref, "refs/") {
		return nil, x.fail(http.StatusUnprocessableEntity, msgRefPrefix)
	}
	if gitmodel.CheckRefName(req.Ref) != nil {
		return nil, x.fail(http.StatusUnprocessableEntity, req.Ref+msgRefInvalidName)
	}
	failed := func(msg string) func() error {
		return func() error { return x.fail(http.StatusUnprocessableEntity, msg) }
	}
	err = s.command(x, v, prdomain.RefCreated{Repo: r.FullName(), Ref: req.Ref, SHA: req.Sha}, refusals{
		cases:      []refusalCase{x.refUnmodelled()},
		notAllowed: x.notFound,
		exists:     failed(msgRefExists),
		invalid:    failed(msgRefFailed),
		reference:  failed(msgObjectMissing),
	})
	if err != nil {
		return nil, err
	}
	g, repoID, ok, err := s.refNamed(ctx, x, v, r.FullName(), req.Ref)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s", errWrittenMissing, req.Ref)
	}
	out := x.gitRefObj(r.FullName(), repoID, g)
	return &oas.GitRefHeaders{Location: oas.NewOptString(out.URL), Response: out}, nil
}

// errWrittenMissing means a write appended and its answer can't read back
// what it made: a twin bug.
var errWrittenMissing = errors.New("a written ref is missing")

// GitUpdateRef is PATCH /repos/{owner}/{repo}/git/refs/{ref}: 200 with the
// ref. The same SHA again is 200 and appends nothing (captured: 194, and no
// capture read pushed_at after it); a move that isn't a fast-forward needs
// force (captured, on a branch, the default one included).
func (s *service) GitUpdateRef(ctx context.Context, req *oas.GitUpdateRefReq, params oas.GitUpdateRefParams) (oas.GitUpdateRefRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.refRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.checkRefSHA(req.Sha); err != nil {
		return nil, err
	}
	full := "refs/" + params.Ref
	if strings.HasPrefix(full, pullRefsPrefix) {
		return nil, x.refUnmodelled().answer()
	}
	cur, repoID, ok, err := s.refNamed(ctx, x, v, r.FullName(), full)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		return nil, x.fail(http.StatusUnprocessableEntity, msgRefMissing)
	case cur.SHA == req.Sha:
		out := x.gitRefObj(r.FullName(), repoID, cur)
		return &out, nil
	}
	failed := func(msg string) func() error {
		return func() error { return x.fail(http.StatusUnprocessableEntity, msg) }
	}
	err = s.command(x, v, prdomain.RefUpdated{Repo: r.FullName(), Ref: full, SHA: req.Sha, Force: req.Force.Or(false)}, refusals{
		cases: []refusalCase{
			x.refUnmodelled(),
			{err: prdomain.ErrNotFastForward, answer: failed(msgNotFastForward)},
			{err: prdomain.ErrNotCommit, answer: failed(msgObjectNotCommit)},
		},
		notAllowed: x.notFound,
		invalid:    x.unrecorded("a ref update it refuses"),
		reference:  failed(msgObjectMissing),
	})
	if err != nil {
		return nil, err
	}
	g, repoID, ok, err := s.refNamed(ctx, x, v, r.FullName(), full)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s", errWrittenMissing, full)
	}
	out := x.gitRefObj(r.FullName(), repoID, g)
	return &out, nil
}

// GitDeleteRef is DELETE /repos/{owner}/{repo}/git/refs/{ref}: 204, and 422
// "Reference does not exist" for a name with no ref (captured: one just
// deleted, and one never made).
func (s *service) GitDeleteRef(ctx context.Context, params oas.GitDeleteRefParams) (oas.GitDeleteRefRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.refRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	full := "refs/" + params.Ref
	if strings.HasPrefix(full, pullRefsPrefix) {
		return nil, x.refUnmodelled().answer()
	}
	missing := func() error { return x.fail(http.StatusUnprocessableEntity, msgRefMissing) }
	p, err := s.pulls.RefDeletion(ctx, v, r.FullName(), full)
	if err != nil {
		return nil, fmt.Errorf("ref delete: %w", err)
	}
	err = s.command(x, v, p, refusals{
		cases:      []refusalCase{x.refUnmodelled()},
		notAllowed: x.notFound,
		reference:  missing,
	})
	if err != nil {
		return nil, err
	}
	return &oas.GitDeleteRefNoContent{}, nil
}
