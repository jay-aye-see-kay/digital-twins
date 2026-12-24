package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Commit statuses (card 139, docs/checks.md): the write and two reads,
// whoever posts them. Every rule here is believed from GitHub's docs and
// pinned description; no capture has a status yet (card 147).

const (
	// defaultContext is the context of a status posted without one (the
	// create body's default).
	defaultContext = "default"
	// msgStatusLimit is the 422's message for a status beyond
	// prdomain.MaxStatusesPerContext (believed: GitHub's wording as
	// reported by clients; no capture).
	msgStatusLimit = "This SHA and context has reached the maximum number of statuses."
	resourceStatus = "Status"
)

// statusTarget is the repository and commit a status request is about: the
// repository as the viewer sees it, its git objects, and the commit ref
// names. An unknown ref is GitHub's 422 for a commit it can't find
// (believed: as repos/get-commit answers, captured; docs/domain-checks.md
// C8).
func (s *service) statusTarget(ctx context.Context, x *exchange, v auth.Viewer, owner, repo, ref string) (orgproj.Repo, prproj.GitObjects, *gitmodel.Commit, error) {
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return orgproj.Repo{}, prproj.GitObjects{}, nil, err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return orgproj.Repo{}, prproj.GitObjects{}, nil, err
	}
	c, ok := g.Commit(ref)
	if !ok {
		return orgproj.Repo{}, prproj.GitObjects{}, nil, x.fail(http.StatusUnprocessableEntity, msgNoCommitFound+ref)
	}
	return r, g, c, nil
}

// statusObj is a status as REST shows it: simple-commit-status, and with
// creator the full status. Its url is the commit's statuses (as GitHub's
// examples show), its avatar_url its creator's (an App's for its bot), and
// updated_at its created_at: a status never changes.
func (x *exchange) statusObj(repo string, st prproj.Status, creator bool) *obj {
	_, av := accountPage(st.Creator.Actor)
	o := newObj().
		set("url", x.repoAPI(repo)+"/statuses/"+st.SHA).set("avatar_url", av).
		set("id", st.ID).set("node_id", st.NodeID()).set("state", string(st.State)).
		set("description", st.Description).set("target_url", st.TargetURL).set("context", st.Context).
		set("created_at", timestamp(st.CreatedAt)).set("updated_at", timestamp(st.CreatedAt))
	if creator {
		o.set("creator", x.simpleUser(st.Creator.Actor))
	}
	return o
}

// statusesOf are a commit's statuses, newest first.
func (s *service) statusesOf(ctx context.Context, v auth.Viewer, g prproj.GitObjects, sha string) ([]prproj.Status, error) {
	all, err := s.pulls.Statuses(ctx, v, g.RepoID, sha)
	if err != nil {
		return nil, fmt.Errorf("commit statuses: %w", err)
	}
	return all, nil
}

// ReposCreateCommitStatus is POST /repos/{owner}/{repo}/statuses/{sha}: a
// user with push access, or an App's installation with statuses write,
// posts a status on a commit of the repository. 201 with the status and a
// Location of the commit's statuses (the description's example). Believed:
// a viewer who can see the repository but not push is refused 404 on a
// private one; on a public one GitHub's answer isn't known, so it isn't
// implemented. A ref or an abbreviated SHA in place of the commit's full SHA
// isn't implemented either (C8): the twin doesn't know whether GitHub
// resolves it.
func (s *service) ReposCreateCommitStatus(ctx context.Context, req *oas.ReposCreateCommitStatusReq, params oas.ReposCreateCommitStatusParams) (*oas.StatusHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	if err := x.requireScope(x.notFound, "repo:status"); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !auth.IsBot(v) && !r.Permission.AtLeast(orgdomain.Write) {
		return nil, s.statusNeedsPush(x, r)
	}
	if r.Archived {
		return nil, x.fail(http.StatusForbidden, msgArchived)
	}
	_, g, c, err := s.statusTarget(ctx, x, v, params.Owner, params.Repo, params.Sha)
	if err != nil {
		return nil, err
	}
	if c.SHA != params.Sha {
		return nil, x.notImplemented("a status posted on a ref or an abbreviated SHA, not a commit's full SHA")
	}
	p, err := statusPayload(x, req, r.FullName(), c.SHA)
	if err != nil {
		return nil, err
	}
	ev, err := s.commandEvent(x, v, p, refusals{
		cases: []refusalCase{{err: prdomain.ErrStatusLimit, answer: func() error {
			return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceStatus, Code: "custom", Field: "context", Message: msgStatusLimit})
		}}},
		notAllowed: func() error {
			if auth.IsBot(v) {
				return x.bot()
			}
			return s.statusNeedsPush(x, r)
		},
	})
	if err != nil {
		return nil, err
	}
	all, err := s.statusesOf(ctx, v, g, c.SHA)
	if err != nil {
		return nil, err
	}
	for _, st := range all {
		if st.ID == ev.Seq {
			var out oas.Status
			if err := decodeInto(x.statusObj(r.FullName(), st, true), &out); err != nil {
				return nil, err
			}
			return &oas.StatusHeaders{Location: oas.NewOptString(x.repoAPI(r.FullName()) + "/statuses/" + c.SHA), Response: out}, nil
		}
	}
	return nil, fmt.Errorf("%w: status %d after posting it", errStatusLost, ev.Seq)
}

// statusPayload is the event a create-commit-status body asks for: the
// context "default" when it names none, and an empty one not implemented.
func statusPayload(x *exchange, req *oas.ReposCreateCommitStatusReq, repo, sha string) (prdomain.StatusPosted, error) {
	p := prdomain.StatusPosted{Repo: repo, SHA: sha, State: prdomain.StatusState(req.State), Context: defaultContext}
	if req.Context.Set {
		if req.Context.Value == "" {
			return p, x.unrecorded("a status with an empty context")()
		}
		p.Context = req.Context.Value
	}
	if d, ok := req.Description.Get(); ok {
		p.Description = &d
	}
	if u, ok := req.TargetURL.Get(); ok {
		p.TargetURL = &u
	}
	return p, nil
}

// errStatusLost is a posted status the projection can't read back.
var errStatusLost = errors.New("the posted status isn't in the projection")

// statusNeedsPush refuses a viewer who may see the repository but not post
// on it: 404 on a private repository (believed, as GitHub hides what only
// writers may do); on a public one GitHub's answer isn't known.
func (s *service) statusNeedsPush(x *exchange, r orgproj.Repo) error {
	if r.Private() {
		return x.notFound()
	}
	return x.unrecorded("a status posted by a viewer without push access to a public repository")()
}

// ReposListCommitStatusesForRef is GET
// /repos/{owner}/{repo}/commits/{ref}/statuses: every status on the commit
// ref names (a SHA, a branch or a tag), newest first, paged with a Link
// header (believed, from the docs).
func (s *service) ReposListCommitStatusesForRef(ctx context.Context, params oas.ReposListCommitStatusesForRefParams) (oas.ReposListCommitStatusesForRefRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, g, c, err := s.statusTarget(ctx, x, v, params.Owner, params.Repo, params.Ref)
	if err != nil {
		return nil, err
	}
	all, err := s.statusesOf(ctx, v, g, c.SHA)
	if err != nil {
		return nil, err
	}
	args := pg.args()
	objs := []*obj{}
	for i := args.Offset; i < len(all) && i < args.Offset+args.Size; i++ {
		objs = append(objs, x.statusObj(r.FullName(), all[i], true))
	}
	items, err := decodeAll[oas.Status](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/commits/%s/statuses", r.ID, params.Ref)
	return &oas.ReposListCommitStatusesForRefOKHeaders{Link: optLink(x.link(path, pg, len(all))), Response: items}, nil
}

// ReposGetCombinedStatusForRef is GET
// /repos/{owner}/{repo}/commits/{ref}/status: the latest status of each
// context on the commit ref names and the state they combine to
// (prproj.Combine), pending with none. total_count counts the contexts, and
// per_page and page them (believed, from the docs).
func (s *service) ReposGetCombinedStatusForRef(ctx context.Context, params oas.ReposGetCombinedStatusForRefParams) (oas.ReposGetCombinedStatusForRefRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, g, c, err := s.statusTarget(ctx, x, v, params.Owner, params.Repo, params.Ref)
	if err != nil {
		return nil, err
	}
	all, err := s.statusesOf(ctx, v, g, c.SHA)
	if err != nil {
		return nil, err
	}
	combined := prproj.Combine(all)
	required, ruled, err := s.refRequired(ctx, v, g, params.Ref)
	if err != nil {
		return nil, err
	}
	args := pg.args()
	objs := []*obj{}
	for i := args.Offset; i < len(combined.Latest) && i < args.Offset+args.Size; i++ {
		o := x.statusObj(r.FullName(), combined.Latest[i], false)
		if ruled {
			o.set("required", required.HasStatus(combined.Latest[i]))
		}
		objs = append(objs, o)
	}
	repo, err := s.repoObj(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	commitURL := x.repoAPI(r.FullName()) + "/commits/" + c.SHA
	o := newObj().set("state", string(combined.State)).set("statuses", objs).set("sha", c.SHA).
		set("total_count", len(combined.Latest)).set("repository", repo).
		set("commit_url", commitURL).set("url", commitURL+"/status")
	var out oas.CombinedCommitStatus
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// refRequired is what the layers of the branch a combined status's ref names
// require, when it names a branch that has one (cards 144 and 230, believed,
// docs/domain-checks.md C6): each entry's required is then whether it is among
// them. A SHA, a tag or a branch without a layer leaves required out, as GitHub's
// example does.
func (s *service) refRequired(ctx context.Context, v auth.Viewer, g prproj.GitObjects, ref string) (prproj.RequiredChecks, bool, error) {
	branch, ok := g.BranchNamed(ref)
	if !ok {
		return nil, false, nil
	}
	checks, ok, err := s.pulls.RequiredChecks(ctx, v, g.RepoID, branch)
	if err != nil {
		return nil, false, fmt.Errorf("required checks: %w", err)
	}
	return checks, ok, nil
}
