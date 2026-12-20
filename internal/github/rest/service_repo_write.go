package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// Repository create and delete (card 072), the twin's first writes, as
// command handlers (write.go). docs/rest-organisation.md#writes says what
// each answers and what of it was observed.

// GitHub's messages for the repository writes. Believed, from GitHub's
// answers outside the captures (no capture was refused one of these writes):
// each would be confirmed by org-writes.sh's denied viewers.
const (
	// A member creating in an organisation that doesn't let them, or a
	// non-member.
	msgNeedOrgAdmin = "You need admin access to the organization before adding a repository to it."
	// A viewer who can see a repository but isn't its admin, or whose
	// token lacks delete_repo, deleting it.
	msgNeedRepoAdmin = "Must have admin rights to Repository."
	// A name already taken in the account, case folded: GitHub's 422
	// message and its one errors[] entry.
	msgCreateFailed = "Repository creation failed."
	msgNameTaken    = "name already exists on this account"
)

// createRepo is a create body, the organisation's or the viewer's, as one
// request: what RepoCreated records, and what the twin doesn't model yet.
type createRepo struct {
	owner      string
	payload    orgdomain.RepoCreated // all but the visibility, which createRepo checks
	visibility string
	unmodelled []string // the fields sent that the twin can't honour
}

// visibilityOf is the visibility a create body asks for: visibility, else
// private, else public (GitHub's default), through the rule GraphQL's
// createRepository shares (orgdomain.NewRepoVisibility). believed:
// visibility wins over private when both are sent, as GitHub's description
// has private only for the older clients.
func visibilityOf(visibility string, private oas.OptBool) string {
	switch {
	case visibility != "":
		return visibility
	case private.Or(false):
		return string(orgdomain.Private)
	}
	return string(orgdomain.Public)
}

// The defaults GitHub's description gives a create body's flags. The
// generated decoder leaves a flag that wasn't sent unset (the generator
// strips request bodies' defaults, docs/rest-codegen.md), so a handler
// applies GitHub's default itself, by name, where it needs one.
const defHasDownloads = true

// sentBool is a body's flag as the event records it: what was sent, or nil
// for not sent, which the domain reads as GitHub's default.
func sentBool(o oas.OptBool) *bool {
	if v, ok := o.Get(); ok {
		return &v
	}
	return nil
}

// offDefault reports whether a flag the twin doesn't model was sent as other
// than GitHub's default: sending the default asks for nothing the twin
// can't honour.
//

func offDefault(o oas.OptBool, def bool) bool {
	v, ok := o.Get()
	return ok && v != def
}

// field is a body field the twin doesn't model, and whether it was sent.
type field struct {
	name string
	set  bool
}

// sentIf is the field name, sent if set.
func sentIf(name string, set bool) field { return field{name: name, set: set} }

// sent names the fields that were sent.
func sent(fields ...field) []string {
	var out []string
	for _, f := range fields {
		if f.set {
			out = append(out, f.name)
		}
	}
	return out
}

func orgCreate(org string, req *oas.ReposCreateInOrgReq) createRepo {
	return createRepo{
		owner: org,
		payload: orgdomain.RepoCreated{
			Owner: org, Name: req.Name,
			AutoInit: req.AutoInit.Or(false), Description: req.Description.Or(""), Homepage: req.Homepage.Or(""),
			HasIssues: sentBool(req.HasIssues), HasProjects: sentBool(req.HasProjects),
			HasWiki: sentBool(req.HasWiki), IsTemplate: req.IsTemplate.Or(false),
			RepoSettingsChange: createSettings(req.AllowAutoMerge, req.DeleteBranchOnMerge,
				//nolint:staticcheck // deprecated in the description, still taken
				req.UseSquashPrTitleAsDefault,
				sentString(req.SquashMergeCommitTitle.Get()), sentString(req.SquashMergeCommitMessage.Get()),
				sentString(req.MergeCommitTitle.Get()), sentString(req.MergeCommitMessage.Get()),
				mergeMethodsSent(req.AllowMergeCommit, req.AllowSquashMerge, req.AllowRebaseMerge)),
		},
		visibility: visibilityOf(string(req.Visibility.Or("")), req.Private),
		unmodelled: sent(
			sentIf("has_downloads", offDefault(req.HasDownloads, defHasDownloads)), sentIf("team_id", req.TeamID.Set),
			sentIf("gitignore_template", req.GitignoreTemplate.Set), sentIf("license_template", req.LicenseTemplate.Set),
			sentIf("custom_properties", req.CustomProperties.Set),
		),
	}
}

// createSettings is the merge and branch settings a create body asks for
// (card 073), on top of DefaultRepoSettings: what was sent, and
// use_squash_pr_title_as_default true as the pull request's title for a
// squash (as on an update, commitSettings).
func createSettings(autoMerge, deleteBranch, squashPRTitle oas.OptBool, squashTitle, squashMessage, mergeTitle, mergeMessage *string, methods orgdomain.RepoSettingsChange) orgdomain.RepoSettingsChange {
	c := methods
	c.AllowAutoMerge, c.DeleteBranchOnMerge = sentBool(autoMerge), sentBool(deleteBranch)
	c.SquashMergeCommitTitle, c.SquashMergeCommitMessage = squashTitle, squashMessage
	c.MergeCommitTitle, c.MergeCommitMessage = mergeTitle, mergeMessage
	commitSettings(&c, squashPRTitle, orgdomain.DefaultRepoSettings())
	return c
}

// mergeMethodsSent is the merge methods a create body turns off
// (allow_merge_commit, allow_squash_merge, allow_rebase_merge; card 133), as
// a settings change of those three alone: each defaults to true, and one
// sent true asks for nothing (the event records what differs from the
// default).
func mergeMethodsSent(mergeCommit, squash, rebase oas.OptBool) orgdomain.RepoSettingsChange {
	off := func(o oas.OptBool) *bool {
		if v, ok := o.Get(); ok && !v {
			return &v
		}
		return nil
	}
	return orgdomain.RepoSettingsChange{AllowMergeCommit: off(mergeCommit), AllowSquashMerge: off(squash), AllowRebaseMerge: off(rebase)}
}

func userCreate(login string, req *oas.ReposCreateForAuthenticatedUserReq) createRepo {
	return createRepo{
		owner: login,
		payload: orgdomain.RepoCreated{
			Owner: login, Name: req.Name,
			AutoInit: req.AutoInit.Or(false), Description: req.Description.Or(""), Homepage: req.Homepage.Or(""),
			HasIssues: sentBool(req.HasIssues), HasProjects: sentBool(req.HasProjects),
			HasWiki: sentBool(req.HasWiki), HasDiscussions: sentBool(req.HasDiscussions),
			IsTemplate: req.IsTemplate.Or(false),
			RepoSettingsChange: createSettings(req.AllowAutoMerge, req.DeleteBranchOnMerge, oas.OptBool{},
				sentString(req.SquashMergeCommitTitle.Get()), sentString(req.SquashMergeCommitMessage.Get()),
				sentString(req.MergeCommitTitle.Get()), sentString(req.MergeCommitMessage.Get()),
				mergeMethodsSent(req.AllowMergeCommit, req.AllowSquashMerge, req.AllowRebaseMerge)),
		},
		visibility: visibilityOf("", req.Private),
		unmodelled: sent(
			sentIf("has_downloads", offDefault(req.HasDownloads, defHasDownloads)), sentIf("team_id", req.TeamID.Set),
			sentIf("gitignore_template", req.GitignoreTemplate.Set), sentIf("license_template", req.LicenseTemplate.Set),
		),
	}
}

// ReposCreateInOrg is POST /orgs/{org}/repos (captured: new-repos, git-rest,
// issues-rest and issues-graphql, admin creating; the refusals are believed).
func (s *service) ReposCreateInOrg(ctx context.Context, req *oas.ReposCreateInOrgReq, params oas.ReposCreateInOrgParams) (oas.ReposCreateInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	out, err := s.createRepo(ctx, x, v, orgCreate(o.Login, req))
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReposCreateForAuthenticatedUser is POST /user/repos: the same create, in
// the viewer's own account (believed: not captured; org-writes.sh has it).
func (s *service) ReposCreateForAuthenticatedUser(ctx context.Context, req *oas.ReposCreateForAuthenticatedUserReq) (oas.ReposCreateForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	out, err := s.createRepo(ctx, x, v, userCreate(a.Login, req))
	if err != nil {
		return nil, err
	}
	return out, nil
}

// createRepo is what both creates do once the account is found: the token's
// scope, the body, one RepoCreated (whose check decides who may create in
// the account, and that the name is free), and the 201 with the repository
// as GET /repos/{owner}/{repo} would show it a moment later (less
// temp_clone_token and security_and_analysis) and its URL in Location (captured: the 201's body and Location, new-repos 002 and 015).
func (s *service) createRepo(ctx context.Context, x *exchange, v auth.Viewer, c createRepo) (*oas.FullRepositoryHeaders, error) {
	p := c.payload
	// believed: a classic token needs repo, or public_repo for a public
	// repository (X-Accepted-OAuth-Scopes: public_repo, repo, captured), and
	// GitHub hides the operation from one without, as it does other writes
	// a token's scopes don't reach.
	need := []orgdomain.Scope{scopeRepo}
	if c.visibility == string(orgdomain.Public) {
		need = append(need, "public_repo")
	}
	if err := x.requireScope(x.notFound, need...); err != nil {
		return nil, err
	}
	vis, err := orgdomain.NewRepoVisibility(c.visibility)
	if err != nil {
		// internal: an enterprise's, a known gap (orgdomain.Visibility)
		return nil, x.notImplemented("repository creation with visibility " + c.visibility)
	}
	p.Visibility = vis
	if len(c.unmodelled) > 0 {
		return nil, x.notImplemented("repository creation with " + strings.Join(c.unmodelled, ", "))
	}
	if err := x.checkRepoName(p.Name); err != nil {
		return nil, err
	}
	if err := s.command(x, v, p, refusals{
		notAllowed: func() error { return x.fail(http.StatusForbidden, msgNeedOrgAdmin) },
		exists: func() error {
			return x.validationFailed(msgCreateFailed, nameError(msgNameTaken))
		},
		// The name was checked above, so the domain's ErrInvalid is a merge
		// or squash title and message GitHub doesn't pair, or no merge
		// method left allowed.
		invalid: func() error { return x.validationFailed(msgCreateFailed, commitFieldError(p.RepoSettingsChange)) },
		cases:   []refusalCase{x.noMergeMethod(msgCreateFailed)},
	}); err != nil {
		return nil, err
	}
	body, err := s.writtenRepo(ctx, x, v, c.owner+"/"+p.Name, false)
	if err != nil {
		return nil, err
	}
	return &oas.FullRepositoryHeaders{Location: oas.NewOptString(x.repoAPI(body.FullName)), Response: *body}, nil
}

// checkRepoName answers for a name the twin won't create as asked
// (orgdomain.CheckNewRepoName, the rule GraphQL's createRepository shares):
// an empty one is GitHub's 422 (blankRepoName), and one GitHub would rewrite
// is "not implemented".
func (x *exchange) checkRepoName(name string) error {
	err := orgdomain.CheckNewRepoName(name)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, orgdomain.ErrNameTooShort):
		return x.validationFailed(msgNameBlank, blankRepoName()...)
	default:
		return x.notImplemented("a repository name GitHub would rewrite")
	}
}

// ReposDelete is DELETE /repos/{owner}/{repo} (captured: new-repos 077 and
// 078, forks 046, org-writes-delete 003, admin deleting; a member's 403,
// org-writes-delete 002). Its X-Accepted-OAuth-Scopes is delete_repo, but
// empty for a private repository, refused or deleted (captured: new-repos
// 078, org-writes-delete 002 and 003), and repo on a 404 (006). The
// repository is gone from every read, list and clone, and its name is free;
// deleting it again is a 404, as for any repository that doesn't exist
// (captured: new-repos 079 on).
func (s *service) ReposDelete(ctx context.Context, params oas.ReposDeleteParams) (oas.ReposDeleteRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if r.Private() {
		// Deleting the private cap-init named no scope (new-repos 078),
		// where both public deletions named delete_repo (new-repos 077,
		// forks 046), the same token a second apart; the private
		// cap-writes named none either, to alpha's 403 and admin's 204
		// (org-writes-delete 002 and 003).
		none := ""
		x.acceptedScopes = &none
	}
	needAdmin := func() error { return x.fail(http.StatusForbidden, msgNeedRepoAdmin) }
	if !r.Permission.AtLeast(orgdomain.Admin) {
		return nil, needAdmin()
	}
	// believed: without delete_repo (X-Accepted-OAuth-Scopes, captured)
	// GitHub answers as for a viewer who isn't an admin.
	if err := x.requireScope(needAdmin, "delete_repo"); err != nil {
		return nil, err
	}
	forks, err := s.reader.ForkCount(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("fork count: %w", err)
	}
	if forks > 0 {
		// What becomes of the forks isn't modelled (orgdomain.RepoDeleted).
		return nil, x.notImplemented("deleting a repository with forks")
	}
	// The domain's rule beyond the admin: an organisation that doesn't let
	// members delete repositories (card 066).
	if err := s.command(x, v, orgdomain.RepoDeleted{Repo: r.FullName()}, refusals{notAllowed: needAdmin}); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteNoContent{}, nil
}

// msgNameBlank is GitHub's 422 for a repository created with an empty
// name or none (captured: org-writes 056 and 057, and create's /user/repos).
const msgNameBlank = "New repository name must not be blank"

// blankRepoName is that 422's errors: the field missing, and too short.
func blankRepoName() []fieldError {
	return []fieldError{
		{Resource: resourceRepository, Code: "missing_field", Field: fieldName},
		nameError(orgdomain.NameTooShort),
	}
}

// nameError is the 422's error for a repository's name.
func nameError(message string) fieldError {
	return fieldError{Resource: resourceRepository, Code: codeCustom, Field: fieldName, Message: message}
}
