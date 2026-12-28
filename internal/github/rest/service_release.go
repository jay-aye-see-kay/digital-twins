package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// A repository's releases (card 357, docs/domain-releases.md): the four
// reads and the three writes. Every rule here is believed, from GitHub's
// pinned description and its pages; nothing of a release is captured, so an
// answer no page gives is refused by name.

const (
	resourceRelease = "Release"
	opCreateRelease = "repos/create-release"
	opUpdateRelease = "repos/update-release"
	opDeleteRelease = "repos/delete-release"
	scopePublicRepo = "public_repo"
)

// releaseObj is a release as REST shows it.
//
//   - html_url is the release's page by its tag, and a draft's, which has no
//     tag yet, by "untagged-" and twenty hex digits (believed: remembered of
//     GitHub's drafts; the digits are the twin's own, of the release's ID).
//   - tarball_url and zipball_url are the archives of its tag, null for a
//     draft (the description lets them be; believed).
//   - upload_url is where its assets go, in the twin, with GitHub's template.
//   - immutable is false of every release: the twin has no way to turn
//     immutable releases on (those operations aren't implemented).
func (x *exchange) releaseObj(repo string, r prproj.Release, assets []*obj) *obj {
	api := x.repoAPI(repo)
	self := api + "/releases/" + strconv.FormatInt(r.ID, 10)
	var tarball, zipball *string
	if !r.Draft {
		t, z := api+"/tarball/"+r.TagName, api+"/zipball/"+r.TagName
		tarball, zipball = &t, &z
	}
	var published *string
	if r.PublishedAt != nil {
		at := timestamp(*r.PublishedAt)
		published = &at
	}
	// In the description's order, which a webhook's payload and the feed keep.
	return newObj().
		set("url", self).set("html_url", webURL+repo+"/releases/tag/"+releasePage(r)).
		set("assets_url", self+"/assets").set("upload_url", self+"/assets{?name,label}").
		set("tarball_url", tarball).set("zipball_url", zipball).
		set("id", r.ID).set("node_id", r.NodeID()).
		set("tag_name", r.TagName).set("target_commitish", r.TargetCommitish).set("name", r.Name).set("body", r.Body).
		set("draft", r.Draft).set("prerelease", r.Prerelease).set("immutable", false).
		set("created_at", timestamp(r.CreatedAt)).set("published_at", published).set("updated_at", timestamp(r.UpdatedAt)).
		set("author", x.simpleUser(r.Author.Actor)).set("assets", assets)
}

// release is a release's body, with its assets.
func (s *service) release(ctx context.Context, x *exchange, v auth.Viewer, repo string, r prproj.Release) (*oas.Release, error) {
	assets, err := s.assetsOf(ctx, x, v, repo, r)
	if err != nil {
		return nil, err
	}
	o, err := s.withReleaseReactions(ctx, x, v, x.releaseObj(repo, r, assets), repo, r)
	if err != nil {
		return nil, err
	}
	var out oas.Release
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// releaseRead answers a release read's error: one that isn't there, or that
// the viewer can't see, is the operation's 404.
func releaseRead(x *exchange, err error) error {
	if errors.Is(err, prproj.ErrNotFound) {
		return x.notFound()
	}
	return fmt.Errorf("release: %w", err)
}

// ReposListReleases is GET /repos/{owner}/{repo}/releases: the repository's
// releases, drafts only for a viewer with push access, paged with a Link
// header. Newest first by created_at, ties by ID (believed: no page says how
// the list is ordered; docs/domain-releases.md R2).
func (s *service) ReposListReleases(ctx context.Context, params oas.ReposListReleasesParams) (oas.ReposListReleasesRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	list, err := s.pulls.Releases(ctx, v, r.ID, prproj.ReleasesByCreated, false, pg.args())
	if err != nil {
		return nil, releaseRead(x, err)
	}
	objs := make([]*obj, len(list.Items))
	for i, rel := range list.Items {
		assets, err := s.assetsOf(ctx, x, v, r.FullName(), rel)
		if err != nil {
			return nil, err
		}
		if objs[i], err = s.withReleaseReactions(ctx, x, v, x.releaseObj(r.FullName(), rel, assets), r.FullName(), rel); err != nil {
			return nil, err
		}
	}
	items, err := decodeAll[oas.Release](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/releases", r.ID)
	return &oas.ReposListReleasesOKHeaders{Link: optLink(x.link(path, pg, list.Total)), Response: items}, nil
}

// ReposGetRelease is GET /repos/{owner}/{repo}/releases/{release_id}. A
// draft is a 404 to a viewer without push access.
func (s *service) ReposGetRelease(ctx context.Context, params oas.ReposGetReleaseParams) (oas.ReposGetReleaseRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, int64(params.ReleaseID))
	if err != nil {
		return nil, releaseRead(x, err)
	}
	return s.release(ctx, x, v, r.FullName(), rel)
}

// ReposGetLatestRelease is GET /repos/{owner}/{repo}/releases/latest: "the
// latest published full release", a 404 for a repository with none.
func (s *service) ReposGetLatestRelease(ctx context.Context, params oas.ReposGetLatestReleaseParams) (oas.ReposGetLatestReleaseRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.LatestRelease(ctx, v, r.ID)
	if err != nil {
		return nil, releaseRead(x, err)
	}
	return s.release(ctx, x, v, r.FullName(), rel)
}

// ReposGetReleaseByTag is GET /repos/{owner}/{repo}/releases/tags/{tag}: "a
// published release with the specified tag", so a draft's tag_name finds
// nothing, for anyone.
func (s *service) ReposGetReleaseByTag(ctx context.Context, params oas.ReposGetReleaseByTagParams) (oas.ReposGetReleaseByTagRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.ReleaseByTag(ctx, v, r.ID, params.Tag)
	if err != nil {
		return nil, releaseRead(x, err)
	}
	return s.release(ctx, x, v, r.FullName(), rel)
}

// releaseWriteRepo is the repository of a release write, as its writer sees
// it: "Users with push access to the repository can ..." each of them.
//
//   - A classic token needs repo, or public_repo for a public repository
//     (believed: GitHub hides a write from a token whose scopes don't reach it).
//   - A viewer who sees the repository and can't push gets the 404 of a
//     private one; what a public one answers isn't known.
func (s *service) releaseWriteRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, repo string) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.repo(ctx, x, v, owner, repo)
	if err != nil {
		return orgproj.Repo{}, err
	}
	need := []orgdomain.Scope{scopeRepo}
	if !r.Private() {
		need = append(need, scopePublicRepo)
	}
	if err := x.requireScope(x.notFound, need...); err != nil {
		return orgproj.Repo{}, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return orgproj.Repo{}, s.releaseNeedsPush(x, r)
	}
	if r.Archived {
		return orgproj.Repo{}, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

func (s *service) releaseNeedsPush(x *exchange, r orgproj.Repo) error {
	if r.Private() {
		return x.notFound()
	}
	return x.unrecorded("a release written by a viewer without push access to a public repository")()
}

// releaseWorkflows refuses a release whose target commit "adds or modifies
// any file under .github/workflows/ relative to the repository's default
// branch" to a token that isn't let to change workflows: a classic token
// without the workflow scope gets the documented 404. An installation's
// token needs workflows at write, and a job's can't be given it; "some
// authentication paths surface 403 Resource not accessible by integration
// instead", and which do isn't said, so those two are refused by name.
func (s *service) releaseWorkflows(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, target string) error {
	if target == "" {
		return nil
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return err
	}
	path := prdomain.ReleaseWorkflow(g.Store, r.DefaultBranch, target)
	if path == "" {
		return nil
	}
	if in := x.cred.Installation; in != nil {
		if orgdomain.LevelRank(in.Permissions["workflows"]) >= orgdomain.LevelRank("write") {
			return nil
		}
		return x.unrecorded("a release by an App's or a job's token at a commit that changes the workflow `" + path + "`")()
	}
	return x.requireScope(x.notFound, "workflow")
}

// releaseRefusals are a release write's answers to what the domain refuses.
// The 422s are GitHub's validation errors as its clients report them
// (believed): already_exists on tag_name for a tag that a published release
// has, invalid on target_commitish for one that names nothing.
func (s *service) releaseRefusals(x *exchange, r orgproj.Repo) refusals {
	field := func(code, name string) func() error {
		return func() error {
			return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceRelease, Code: code, Field: name})
		}
	}
	return refusals{
		cases: append([]refusalCase{
			{err: prdomain.ErrReleaseUnmodelled, detail: func(err error) error { return x.notImplemented(prdomain.ReleaseCase(err)) }},
			{err: prdomain.ErrReleaseTagTaken, answer: field("already_exists", "tag_name")},
			{err: prdomain.ErrReleaseTarget, answer: field("invalid", "target_commitish")},
			{err: prdomain.ErrReleaseTag, answer: x.unrecorded("a release whose tag_name is empty or no name git takes")},
			{err: prdomain.ErrReleaseLatest, answer: x.unrecorded("make_latest \"true\" for a prerelease")},
			{err: prdomain.ErrRefConflict, answer: x.unrecorded("a release whose tag can't sit beside another ref")},
			{err: prdomain.ErrWorkflowFiles, answer: x.unrecorded("a release by a job's token whose tag would bring in a workflow file")},
		}, x.protectedCreation(x.unrecorded("a release whose tag a ruleset keeps its maker from making"))...),
		notAllowed: func() error { return s.releaseNeedsPush(x, r) },
		reference:  x.notFound,
	}
}

// ReposCreateRelease is POST /repos/{owner}/{repo}/releases: 201 with the
// release and its Location. A published one makes its tag at
// target_commitish when the repository hasn't got it. generate_release_notes
// writes its name and body (service_release_notes.go);
// discussion_category_name isn't implemented.
func (s *service) ReposCreateRelease(ctx context.Context, req *oas.ReposCreateReleaseReq, params oas.ReposCreateReleaseParams) (oas.ReposCreateReleaseRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.releaseWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if req.DiscussionCategoryName.Set {
		return nil, x.notImplemented("a release with a discussion (discussion_category_name)")
	}
	p := prdomain.ReleaseCreated{
		Repo: r.FullName(), TagName: req.TagName, TargetCommitish: req.TargetCommitish.Value,
		Draft: req.Draft.Value, Prerelease: req.Prerelease.Value, MakeLatest: prdomain.ReleaseLatest(req.MakeLatest.Value),
	}
	if req.TargetCommitish.Set && p.TargetCommitish == "" {
		return nil, x.unrecorded("an empty target_commitish")()
	}
	if name, ok := req.Name.Get(); ok {
		p.Name = &name
	}
	if body, ok := req.Body.Get(); ok {
		p.Body = &body
	}
	if err := s.releaseWorkflows(ctx, x, v, r, p.TargetCommitish); err != nil {
		return nil, err
	}
	if req.GenerateReleaseNotes.Value {
		// "If `name` is specified, the specified name will be used; otherwise, a
		// name will be automatically generated. If `body` is specified, the body
		// will be pre-pended to the automatically generated notes."
		notes, err := s.releaseNotes(ctx, x, v, r, notesAsked{tag: p.TagName, target: p.TargetCommitish})
		if err != nil {
			return nil, err
		}
		if p.Name == nil {
			p.Name = &notes.name
		}
		if p.Body != nil {
			notes.body = *p.Body + "\n" + notes.body
		}
		p.Body = &notes.body
	}
	ev, err := s.commandEvent(x, v, p, s.releaseRefusals(x, r))
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("release %d after making it: %w", ev.Seq, err)
	}
	out, err := s.release(ctx, x, v, r.FullName(), rel)
	if err != nil {
		return nil, err
	}
	return &oas.ReleaseHeaders{Location: oas.NewOptString(out.URL), Response: *out}, nil
}

// ReposUpdateRelease is PATCH /repos/{owner}/{repo}/releases/{release_id}:
// 200 with the release. What the body restates as it is changes nothing;
// "draft": false publishes a draft, after the other changes, and "draft":
// true for a published release isn't implemented: what an unpublished
// release reads as no page says.
func (s *service) ReposUpdateRelease(ctx context.Context, req oas.OptReposUpdateReleaseReq, params oas.ReposUpdateReleaseParams) (oas.ReposUpdateReleaseRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.releaseWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, int64(params.ReleaseID))
	if err != nil {
		return nil, releaseRead(x, err)
	}
	body := req.Value
	if body.DiscussionCategoryName.Set {
		return nil, x.notImplemented("a release with a discussion (discussion_category_name)")
	}
	if body.Draft.Value && !rel.Draft {
		return nil, x.notImplemented("making a published release a draft again")
	}
	target := rel.TargetCommitish
	if body.TargetCommitish.Set {
		if target = body.TargetCommitish.Value; target == "" {
			return nil, x.unrecorded("an empty target_commitish")()
		}
	}
	if err := s.releaseWorkflows(ctx, x, v, r, target); err != nil {
		return nil, err
	}
	answers := s.releaseRefusals(x, r)
	var causes []cause
	for _, p := range releaseUpdate(r.FullName(), rel, body) {
		causes = append(causes, cause{payload: p, refusals: answers})
	}
	if _, err := s.commandAll(x, v, causes); err != nil {
		return nil, err
	}
	if rel, err = s.pulls.Release(ctx, v, r.ID, rel.ID); err != nil {
		return nil, fmt.Errorf("release %d after its update: %w", rel.ID, err)
	}
	return s.release(ctx, x, v, r.FullName(), rel)
}

// releaseUpdate is the events an update's body asks for of a release as it
// is: an edit of each field that it changes, then its publishing. make_latest
// goes with the publishing if there is one, and is otherwise an edit of its
// own where it would change which release is the latest.
func releaseUpdate(repo string, rel prproj.Release, body oas.ReposUpdateReleaseReq) []eventlog.Payload {
	edit := prdomain.ReleaseEdited{Repo: repo, Release: rel.ID}
	changed := false
	text := func(sent oas.OptString, is *string, to **string) {
		if value, ok := sent.Get(); ok && (is == nil || *is != value) {
			*to, changed = &value, true
		}
	}
	text(body.TagName, &rel.TagName, &edit.TagName)
	text(body.TargetCommitish, &rel.TargetCommitish, &edit.TargetCommitish)
	text(body.Name, rel.Name, &edit.Name)
	text(body.Body, rel.Body, &edit.Body)
	if pre, ok := body.Prerelease.Get(); ok && pre != rel.Prerelease {
		edit.Prerelease, changed = &pre, true
	}
	latest := prdomain.ReleaseLatest(body.MakeLatest.Value)
	publishes := rel.Draft && body.Draft.Set && !body.Draft.Value
	prerelease := rel.Prerelease
	if edit.Prerelease != nil {
		prerelease = *edit.Prerelease
	}
	if !publishes && latest != prdomain.LatestUnset {
		// Nothing to say of a draft, a prerelease that isn't asked to be the
		// latest, the latest asked to be, or another asked not to be.
		quiet := rel.Draft || prerelease && latest == prdomain.LatestFalse ||
			!prerelease && (latest == prdomain.LatestTrue) == rel.Latest && latest != prdomain.LatestLegacy
		if !quiet {
			edit.MakeLatest, changed = latest, true
		}
	}
	var out []eventlog.Payload
	if changed {
		out = append(out, edit)
	}
	if publishes {
		out = append(out, prdomain.ReleasePublished{Repo: repo, Release: rel.ID, MakeLatest: latest})
	}
	return out
}

// ReposDeleteRelease is DELETE /repos/{owner}/{repo}/releases/{release_id}:
// 204. The release's tag stays.
func (s *service) ReposDeleteRelease(ctx context.Context, params oas.ReposDeleteReleaseParams) (oas.ReposDeleteReleaseRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.releaseWriteRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	rel, err := s.pulls.Release(ctx, v, r.ID, int64(params.ReleaseID))
	if err != nil {
		return nil, releaseRead(x, err)
	}
	if err := s.command(x, v, prdomain.ReleaseDeleted{Repo: r.FullName(), Release: rel.ID}, s.releaseRefusals(x, r)); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteReleaseNoContent{}, nil
}
