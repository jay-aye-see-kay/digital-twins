package rest

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The settings writes (card 073): PATCH /repos/{owner}/{repo} and PATCH
// /orgs/{org}, as command handlers (write.go). Neither is recorded yet, so
// every answer here but the shape of a write's 200 is believed;
// docs/rest-organisation.md#writes says what each answers and what
// org-writes.sh will confirm.
//
// A write appends one event (docs/event-log.md#writes), and the twin's
// events split what GitHub's one PATCH can change at once: a repository's
// settings, its visibility and archiving are three causes, and an
// organisation's profile and settings two. A field sent at the value it
// already has changes nothing and is left out, so a body that restates the
// rest (as a client sending the whole resource does) still makes one event.
// (allow_forking and web_commit_signoff_required are always taken as sent,
// since a read shows them with the organisation's.) A body that changes more
// than one of them is "not implemented" rather than
// half done, and one that changes nothing appends nothing and answers the
// resource as it is (believed: that leaves updated_at alone).

// GitHub's messages for the settings writes, believed (no capture was
// refused one).
const (
	// Any write to an archived repository but unarchiving it.
	msgArchived = "Repository was archived so is read-only."
	// A repository admin changing the visibility when the organisation
	// keeps that to its owners.
	msgVisibilityOwners = "Only organization owners can change the visibility of this repository."
	msgValidationFailed = "Validation Failed"
)

// The names a settings 422 gives: the resource, GitHub's invalid code, and
// the commit title and message fields.
const (
	resourceRepository = "Repository"
	codeInvalid        = "invalid"
	fieldSquashTitle   = "squash_merge_commit_title"
	fieldSquashMessage = "squash_merge_commit_message"
	fieldMergeTitle    = "merge_commit_title"
	fieldMergeMessage  = "merge_commit_message"
)

// sentString is the value as sent, or nil.
func sentString[T ~string](v T, ok bool) *string {
	if !ok {
		return nil
	}
	s := string(v)
	return &s
}

// commitSettings is the merge and squash commit titles and messages a body
// sends, with the closing-down use_squash_pr_title_as_default: true asks for
// the pull request's title (believed: GitHub's description says
// squash_merge_commit_title supersedes it, and so it wins when both are
// sent). It reports whether the flag asked for something the twin can't say
// (false where the title is the pull request's: what the message becomes
// isn't known).
func commitSettings(c *orgdomain.RepoSettingsChange, squashPRTitle oas.OptBool, current orgdomain.RepoSettings) (unmodelled bool) {
	v, ok := squashPRTitle.Get()
	if !ok || v == current.UseSquashPRTitleAsDefault() {
		return false
	}
	if !v {
		return c.SquashMergeCommitTitle == nil
	}
	if c.SquashMergeCommitTitle == nil {
		c.SquashMergeCommitTitle = new(orgdomain.CommitPRTitle)
	}
	return false
}

// noMergeMethodError is the 422 for a change that would leave no merge method
// allowed (orgdomain.ErrNoMergeMethod; believed, not captured: GitHub's
// custom code on the first merge method field, in the words of its settings
// page).
func noMergeMethodError() fieldError {
	return fieldError{Resource: resourceRepository, Code: "custom", Field: fieldAllowMergeCommit, Message: msgNoMergeMethod}
}

// msgNoMergeMethod is noMergeMethodError's message (believed).
const (
	msgNoMergeMethod      = "You must select at least one option for merging pull requests."
	fieldAllowMergeCommit = "allow_merge_commit"
)

// noMergeMethod is the case of a settings write's refusals for
// orgdomain.ErrNoMergeMethod: message is the operation's 422 message.
func (x *exchange) noMergeMethod(message string) refusalCase {
	return refusalCase{err: orgdomain.ErrNoMergeMethod, answer: func() error { return x.validationFailed(message, noMergeMethodError()) }}
}

// commitFieldError is the 422 for a title and message GitHub doesn't pair
// (the domain's RepoSettings.valid): believed, GitHub's invalid code on the
// first such field the body sent.
func commitFieldError(c orgdomain.RepoSettingsChange) fieldError {
	field := fieldMergeMessage
	for _, f := range []struct {
		name string
		v    *string
	}{
		{fieldSquashTitle, c.SquashMergeCommitTitle}, {fieldSquashMessage, c.SquashMergeCommitMessage},
		{fieldMergeTitle, c.MergeCommitTitle}, {fieldMergeMessage, c.MergeCommitMessage},
	} {
		if f.v != nil {
			field = f.name
			break
		}
	}
	return fieldError{Resource: resourceRepository, Code: codeInvalid, Field: field}
}

// repoUpdate is what a PATCH body asks of a repository, against how it is:
// the one event it causes (nil for none), or what the twin can't do.
type repoUpdate struct {
	settings   orgdomain.RepoSettingsChanged
	visibility *orgdomain.Visibility
	archived   *bool
	unmodelled []string
}

func newRepoUpdate(r orgproj.Repo, req oas.ReposUpdateReq, forks int) repoUpdate {
	u := repoUpdate{settings: orgdomain.RepoSettingsChanged{
		Repo: r.FullName(), Description: sentString(req.Description.Get()), Homepage: sentString(req.Homepage.Get()),
		DefaultBranch: sentString(req.DefaultBranch.Get()),
		HasIssues:     sentBool(req.HasIssues), HasProjects: sentBool(req.HasProjects), HasWiki: sentBool(req.HasWiki),
		HasPullRequests: sentBool(req.HasPullRequests), IsTemplate: sentBool(req.IsTemplate),
		RepoSettingsChange: orgdomain.RepoSettingsChange{
			AllowForking: sentBool(req.AllowForking), WebCommitSignoffRequired: sentBool(req.WebCommitSignoffRequired),
			AllowAutoMerge: sentBool(req.AllowAutoMerge), DeleteBranchOnMerge: sentBool(req.DeleteBranchOnMerge),
			AllowUpdateBranch:      sentBool(req.AllowUpdateBranch),
			SquashMergeCommitTitle: sentString(req.SquashMergeCommitTitle.Get()), SquashMergeCommitMessage: sentString(req.SquashMergeCommitMessage.Get()),
			MergeCommitTitle: sentString(req.MergeCommitTitle.Get()), MergeCommitMessage: sentString(req.MergeCommitMessage.Get()),
			AllowMergeCommit: sentBool(req.AllowMergeCommit), AllowSquashMerge: sentBool(req.AllowSquashMerge),
			AllowRebaseMerge: sentBool(req.AllowRebaseMerge),
		},
	}}
	if p, ok := req.PullRequestCreationPolicy.Get(); ok {
		u.settings.PullRequestCreationPolicy = new(orgdomain.PullRequestCreationPolicy(p))
	}
	u.settings = unlessNow(u.settings, r)
	u.unmodelled = sent(
		sentIf("name", req.Name.Set && req.Name.Value != r.Name), // a rename (backlog repository-rename)
		sentIf("security_and_analysis", req.SecurityAndAnalysis.Set),
		//nolint:staticcheck // deprecated in the description, still taken
		sentIf("use_squash_pr_title_as_default", commitSettings(&u.settings.RepoSettingsChange, req.UseSquashPrTitleAsDefault, r.Settings)),
	)
	// visibility wins over private, as on a create (visibilityOf).
	var vis orgdomain.Visibility
	switch {
	case req.Visibility.Set:
		vis = orgdomain.Visibility(req.Visibility.Value)
	case req.Private.Set:
		vis = map[bool]orgdomain.Visibility{true: orgdomain.Private, false: orgdomain.Public}[req.Private.Value]
	}
	if vis != "" && vis != r.Visibility {
		u.visibility = &vis
		// What becomes of the forks (GitHub detaches them into a network
		// of their own) isn't modelled, nor a fork's own visibility.
		u.unmodelled = append(u.unmodelled, sent(sentIf("a visibility change of a fork", r.Fork),
			sentIf("a visibility change of a repository with forks", forks > 0))...)
	}
	if a, ok := req.Archived.Get(); ok && a != r.Archived {
		u.archived = &a
	}
	return u
}

// unlessNow leaves out of a settings change each field the repository
// already has. allow_forking and web_commit_signoff_required stay as sent:
// a read shows them with the organisation's (orgdomain.Effective), not as
// the repository has them.
func unlessNow(p orgdomain.RepoSettingsChanged, r orgproj.Repo) orgdomain.RepoSettingsChanged {
	st := r.Settings
	p.Description, p.Homepage = unlessSame(p.Description, r.Description), unlessSame(p.Homepage, r.Homepage)
	p.DefaultBranch = unlessSame(p.DefaultBranch, &r.DefaultBranch)
	for _, f := range []struct {
		sent **bool
		now  bool
	}{
		{&p.HasIssues, r.HasIssues}, {&p.HasProjects, r.HasProjects}, {&p.HasWiki, r.HasWiki},
		{&p.HasPullRequests, r.HasPullRequests}, {&p.IsTemplate, r.IsTemplate},
		{&p.AllowAutoMerge, st.AllowAutoMerge}, {&p.DeleteBranchOnMerge, st.DeleteBranchOnMerge}, {&p.AllowUpdateBranch, st.AllowUpdateBranch},
		{&p.AllowMergeCommit, st.AllowMergeCommit}, {&p.AllowSquashMerge, st.AllowSquashMerge}, {&p.AllowRebaseMerge, st.AllowRebaseMerge},
	} {
		if *f.sent != nil && **f.sent == f.now {
			*f.sent = nil
		}
	}
	p.SquashMergeCommitTitle = unlessSame(p.SquashMergeCommitTitle, &st.SquashMergeCommitTitle)
	p.SquashMergeCommitMessage = unlessSame(p.SquashMergeCommitMessage, &st.SquashMergeCommitMessage)
	p.MergeCommitTitle = unlessSame(p.MergeCommitTitle, &st.MergeCommitTitle)
	p.MergeCommitMessage = unlessSame(p.MergeCommitMessage, &st.MergeCommitMessage)
	if pol := p.PullRequestCreationPolicy; pol != nil && *pol == st.PullRequestCreationPolicy {
		p.PullRequestCreationPolicy = nil
	}
	return p
}

// unlessSame is sent, or nil if it is what the field already holds (now,
// nil for none, which "" also means).
func unlessSame(sent, now *string) *string {
	if sent == nil || (now != nil && *now == *sent) || (now == nil && *sent == "") {
		return nil
	}
	return sent
}

// event is the one event the update causes, nil for none, or the causes it
// mixes.
func (u repoUpdate) event() (eventlog.Payload, []string) {
	var causes []string
	var p eventlog.Payload
	if orgdomain.AnySet(u.settings) {
		causes, p = append(causes, "settings"), u.settings
	}
	if u.visibility != nil {
		causes, p = append(causes, "visibility"), orgdomain.RepoVisibilityChanged{Repo: u.settings.Repo, Visibility: *u.visibility}
	}
	switch {
	case u.archived == nil:
	case *u.archived:
		causes, p = append(causes, "archived"), orgdomain.RepoArchived{Repo: u.settings.Repo}
	default:
		causes, p = append(causes, "archived"), orgdomain.RepoUnarchived{Repo: u.settings.Repo}
	}
	if len(causes) > 1 {
		return nil, causes
	}
	return p, nil
}

// ReposUpdate is PATCH /repos/{owner}/{repo} (card 073, believed): a
// repository admin changes its settings, its visibility, or archives or
// unarchives it, and gets the repository back as its create's 201 shows it.
func (s *service) ReposUpdate(ctx context.Context, req oas.OptReposUpdateReq, params oas.ReposUpdateParams) (oas.ReposUpdateRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	// One who sees it but isn't an admin gets the 404 (captured: org-writes
	// repo-2 002, alpha with read).
	needAdmin := x.notFound
	if !r.Permission.AtLeast(orgdomain.Admin) {
		return nil, needAdmin()
	}
	if err := x.requireScope(x.notFound, repoScopes(r)...); err != nil {
		return nil, err
	}
	forks, err := s.reader.ForkCount(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("fork count: %w", err)
	}
	u := newRepoUpdate(r, req.Or(oas.ReposUpdateReq{}), forks)
	if len(u.unmodelled) > 0 {
		return nil, x.notImplemented("updating a repository's " + strings.Join(u.unmodelled, ", "))
	}
	p, mixed := u.event()
	if len(mixed) > 0 {
		return nil, x.notImplemented("one update that changes a repository's " + strings.Join(mixed, " and ") + " together")
	}
	if p != nil {
		if _, unarchive := p.(orgdomain.RepoUnarchived); r.Archived && !unarchive {
			return nil, x.fail(http.StatusForbidden, msgArchived)
		}
		if err := s.command(x, v, p, refusals{
			// The admin is checked above, so what the domain refuses beyond
			// it is an organisation keeping visibility to its owners.
			notAllowed: func() error { return x.fail(http.StatusForbidden, msgVisibilityOwners) },
			invalid: func() error {
				return x.validationFailed(msgValidationFailed, commitFieldError(u.settings.RepoSettingsChange))
			},
			cases: []refusalCase{x.noMergeMethod(msgValidationFailed), {err: orgdomain.ErrRulesStranded, answer: func() error {
				return x.notImplemented("making a repository private whose protection rules its plan doesn't have there")
			}}, {err: orgdomain.ErrLinearHistoryStranded, answer: func() error {
				return x.notImplemented("allowing neither squash nor rebase merges where a protection rule or a ruleset requires a linear history")
			}}, {err: orgdomain.ErrAutoMergeStranded, answer: func() error {
				return x.notImplemented("turning off auto-merge, or a merge method, that an open pull request waits to be merged with")
			}}, {err: orgdomain.ErrQueueStranded, answer: func() error {
				return x.notImplemented("another default branch while pull requests are in a merge queue (Q40), or one that would have two (Q3)")
			}}},
			// GitHub's 422 for a default branch that doesn't exist (captured:
			// org-writes repo-2 006).
			reference: func() error {
				msg := "The branch " + req.Value.DefaultBranch.Value + " was not found. Please push that ref first or create it via the Git Data API."
				return x.validationFailed(msgValidationFailed, fieldError{Resource: resourceRepository, Code: codeInvalid, Field: "default_branch", Message: msg})
			},
		}); err != nil {
			return nil, err
		}
	}
	return s.writtenRepo(ctx, x, v, r.FullName(), true)
}

// writtenRepo is a repository write's answer: the repository as a read
// shows it a moment later, less temp_clone_token, which GitHub adds only on
// a later GET (captured: a create's 201, new-repos 002 and 015, and every
// update's 200 in org-writes). An update's answer has security_and_analysis
// even for a private repository, which a GET never shows; a create's has it
// for neither (captured: org-writes repo-2's updates, new-repos' creates), and
// is of the repository once set up (orgproj.Repo.AsSetUp).
func (s *service) writtenRepo(ctx context.Context, x *exchange, v auth.Viewer, fullName string, update bool) (*oas.FullRepository, error) {
	r, err := s.reader.Repo(ctx, v, fullName)
	if err != nil {
		return nil, fmt.Errorf("the repository just written: %w", err)
	}
	if !update {
		r = r.AsSetUp()
	}
	o, err := s.fullRepoObj(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	o.without("temp_clone_token")
	switch {
	case !update:
		o.without("security_and_analysis")
	case r.Security != nil:
		o.set("security_and_analysis", securityAndAnalysis(*r.Security))
	}
	var body oas.FullRepository
	if err := decodeInto(o, &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// orgUpdate is what a PATCH body asks of an organisation: its profile
// (OrgProfileChanged) and its settings (OrgSettingChanged), each only as
// far as it changes them.
func orgUpdate(o orgproj.Org, req oas.OrgsUpdateReq) (profile orgdomain.OrgProfileChanged, settings orgdomain.OrgSettingChanged, unmodelled []string) {
	profile = orgdomain.OrgProfileChanged{
		Org: o.Login, Name: unlessSame(sentString(req.Name.Get()), o.Name), Description: unlessSame(sentString(req.Description.Get()), o.Description),
		Email: unlessSame(sentString(req.Email.Get()), o.Email), Location: unlessSame(sentString(req.Location.Get()), o.Location),
	}
	settings = orgdomain.OrgSettingChanged{
		Org: o.Login, BillingEmail: sentString(req.BillingEmail.Get()),
		HasOrganizationProjects: sentBool(req.HasOrganizationProjects), HasRepositoryProjects: sentBool(req.HasRepositoryProjects),
		MembersCanCreateRepositories:        sentBool(req.MembersCanCreateRepositories),
		MembersCanCreatePrivateRepositories: sentBool(req.MembersCanCreatePrivateRepositories),
		MembersCanCreatePublicRepositories:  sentBool(req.MembersCanCreatePublicRepositories),
		MembersCanCreatePages:               sentBool(req.MembersCanCreatePages),
		MembersCanCreatePublicPages:         sentBool(req.MembersCanCreatePublicPages),
		MembersCanCreatePrivatePages:        sentBool(req.MembersCanCreatePrivatePages),
		MembersCanForkPrivateRepos:          sentBool(req.MembersCanForkPrivateRepositories),
		WebCommitSignoffRequired:            sentBool(req.WebCommitSignoffRequired),
		//nolint:staticcheck // deprecated in the description, still taken
		AdvancedSecurityForNewRepos: sentBool(req.AdvancedSecurityEnabledForNewRepositories),
		//nolint:staticcheck // deprecated in the description, still taken
		DependabotAlertsForNewRepos: sentBool(req.DependabotAlertsEnabledForNewRepositories),
		//nolint:staticcheck // deprecated in the description, still taken
		DependabotSecurityUpdatesForNewRepos: sentBool(req.DependabotSecurityUpdatesEnabledForNewRepositories),
		//nolint:staticcheck // deprecated in the description, still taken
		DependencyGraphForNewRepos: sentBool(req.DependencyGraphEnabledForNewRepositories),
		//nolint:staticcheck // deprecated in the description, still taken
		SecretScanningForNewRepos: sentBool(req.SecretScanningEnabledForNewRepositories),
		//nolint:staticcheck // deprecated in the description, still taken
		SecretScanningPushProtectionForNewRepos:       sentBool(req.SecretScanningPushProtectionEnabledForNewRepositories),
		SecretScanningPushProtectionCustomLinkEnabled: sentBool(req.SecretScanningPushProtectionCustomLinkEnabled),
		SecretScanningPushProtectionCustomLink:        sentString(req.SecretScanningPushProtectionCustomLink.Get()),
		DeployKeysEnabled:                             sentBool(req.DeployKeysEnabledForRepositories),
	}
	if p, ok := req.DefaultRepositoryPermission.Get(); ok {
		settings.DefaultRepositoryPermission = new(orgdomain.Permission(p))
	}
	// members_allowed_repository_creation_type, closing down: believed to
	// set the public and private flags (all both, private only private, none
	// neither), and the flags themselves win when sent alongside.
	if t, ok := req.MembersAllowedRepositoryCreationType.Get(); ok {
		public, private := t == oas.OrgsUpdateReqMembersAllowedRepositoryCreationTypeAll, t != oas.OrgsUpdateReqMembersAllowedRepositoryCreationTypeNone
		if settings.MembersCanCreatePublicRepositories == nil {
			settings.MembersCanCreatePublicRepositories = &public
		}
		if settings.MembersCanCreatePrivateRepositories == nil {
			settings.MembersCanCreatePrivateRepositories = &private
		}
	}
	unmodelled = sent(
		// The organisation's company, blog and Twitter username aren't
		// modelled (always null: rep_account.go's orgFull).
		sentIf("company", req.Company.Set), sentIf("blog", req.Blog.Set), sentIf("twitter_username", req.TwitterUsername.Set),
		// Internal repositories are GitHub Enterprise Cloud's; what GitHub
		// answers on another plan isn't known.
		sentIf("members_can_create_internal_repositories", req.MembersCanCreateInternalRepositories.Set),
	)
	return profile, settings, unmodelled
}

// OrgsUpdate is PATCH /orgs/{org} (card 073, believed): an owner changes the
// organisation's profile or settings, and gets it back as GET /orgs/{org}
// shows it to them.
func (s *service) OrgsUpdate(ctx context.Context, req oas.OptOrgsUpdateReq, params oas.OrgsUpdateParams) (oas.OrgsUpdateRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	// believed: an organisation's settings are hidden from anyone but its
	// owners, as its other owner-only operations are (requireOwner), and a
	// token needs admin:org.
	if !o.ViewerIsOwner {
		return nil, x.notFound()
	}
	if err := x.requireScope(x.notFound, "admin:org"); err != nil {
		return nil, err
	}
	profile, settings, unmodelled := orgUpdate(o, req.Or(oas.OrgsUpdateReq{}))
	if len(unmodelled) > 0 {
		return nil, x.notImplemented("updating an organisation's " + strings.Join(unmodelled, ", "))
	}
	var p eventlog.Payload
	switch changesProfile, changesSettings := orgdomain.AnySet(profile), orgdomain.AnySet(settings); {
	case changesProfile && changesSettings:
		return nil, x.notImplemented("one update that changes an organisation's profile and settings together")
	case changesProfile:
		p = profile
	case changesSettings:
		p = settings
	}
	if p != nil {
		if err := s.command(x, v, p, refusals{notAllowed: x.notFound}); err != nil {
			return nil, err
		}
	}
	o, err = s.org(ctx, x, v, o.Login)
	if err != nil {
		return nil, err
	}
	f, err := s.follows(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	var out oas.OrganizationFull
	if err := decodeInto(x.orgFull(o, f), &out); err != nil {
		return nil, err
	}
	return &out, nil
}
