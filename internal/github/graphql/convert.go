package graphql

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Conversions from what the projection's reader returns to the models gqlgen
// serves. Only the fields in fields.txt are ever read from a model, so a
// converter sets exactly those (the gate answers "not implemented" for the
// rest, before the struct is looked at).

// The URLs follow the rule shared with REST (internal/github/urls): web,
// avatar and git URLs are GitHub's.
const (
	webURL  = urls.Web
	sshHost = urls.SSH
)

func timestamp(t time.Time) string { return projection.FormatTime(t) }

func intp(n int64) *int {
	i := int(n)
	return &i
}

func avatar(id int64, size *int) string { return urls.Avatar(id, size) }

// isSiteAdmin is GitHub's site-admin flag, which only a GitHub Enterprise Server
// administrator has. The twin has no site-admin cause (TestNoSiteAdminOrArchiveCause),
// so it is the true value for every account the model can produce: false. A
// card that adds the cause makes this read the projection.
func isSiteAdmin(orgproj.Account) bool { return false }

// archivedAt is when an organisation was archived. The twin has no cause that
// archives an organisation (docs/domain.md: "always null"), so null is the true
// value for every organisation the model can produce. A card that adds the
// cause makes this read the projection.
func archivedAt(orgproj.Org) *string { return nil }

// templateRepository is the repository a repository was generated from:
// null, as no event generates a repository from a template (REST's
// TestConstantsNameTheirLimit; REST leaves template_repository out, as
// GitHub does for a repository not made from one).
func templateRepository(orgproj.Repo) *model.Repository { return nil }

func userModel(a orgproj.Account) *model.User {
	email := ""
	if a.Email != nil {
		email = *a.Email // GraphQL's email is non-null: empty when private
	}
	return &model.User{
		ID: a.NodeID(), DatabaseID: intp(a.ID), Login: a.Login, Name: a.Name, Email: email,
		URL: webURL + a.Login, ResourcePath: "/" + a.Login, IsSiteAdmin: isSiteAdmin(a),
		CreatedAt: timestamp(a.CreatedAt), UpdatedAt: timestamp(a.UpdatedAt),
		// A user's bio is their description (orgproj.Account).
		Bio: a.Description, Location: a.Location, UserViewType: userViewType(a),
		IsEmployee: isProgramMember(a), IsBountyHunter: isProgramMember(a), IsCampusExpert: isProgramMember(a),
		IsDeveloperProgramMember: isProgramMember(a), IsGitHubStar: isProgramMember(a),
		ProjectsURL: webURL + "users/" + a.Login + "/projects", ProjectsResourcePath: "/users/" + a.Login + "/projects",
		// Card 083's constants (resolver_account.go).
		PinnedItemsRemaining: pinnedItemsRemaining(a), HasSponsorsListing: hasSponsorsListing(a),
		IsSponsoringViewer: isSponsoring(a), ViewerIsSponsoring: isSponsoring(a), ViewerCanSponsor: viewerCanSponsor(a),
		EstimatedNextSponsorsPayoutInCents: sponsorsCents(a), MonthlyEstimatedSponsorsIncomeInCents: sponsorsCents(a),
	}
}

// orgModel is an organisation. Its name is its login until it has a profile
// name: GraphQL answered "ghtwin-lab" where REST's name was null, in the same
// capture (2026-12-01). A user's name stays null (captured).
func orgModel(o orgproj.Org) *model.Organization {
	name := o.Name
	if name == nil {
		name = &o.Login
	}
	return &model.Organization{
		ID: o.NodeID(), DatabaseID: intp(o.ID), Login: o.Login, Name: name, Description: o.Description,
		Email: o.Email, Location: o.Location, URL: webURL + o.Login, ResourcePath: "/" + o.Login,
		CreatedAt: timestamp(o.CreatedAt), UpdatedAt: timestamp(o.UpdatedAt),
		ArchivedAt: archivedAt(o), ViewerIsAMember: o.ViewerIsMember, ViewerCanAdminister: o.ViewerIsOwner,
		WebsiteURL: websiteURL(o), TwitterUsername: twitterUsername(o), IsVerified: isVerified(o),
		WebCommitSignoffRequired: webCommitSignoffRequired(o), OrganizationBillingEmail: organizationBillingEmail(o),
		ViewerCanCreateRepositories: viewerCanCreateRepositories(o), ViewerCanCreateTeams: viewerCanCreateTeams(o),
		NewTeamURL: webURL + "orgs/" + o.Login + "/new-team", NewTeamResourcePath: "/orgs/" + o.Login + "/new-team",
		TeamsURL: webURL + "orgs/" + o.Login + "/teams", TeamsResourcePath: "/orgs/" + o.Login + "/teams",
		ProjectsURL: webURL + "orgs/" + o.Login + "/projects", ProjectsResourcePath: "/orgs/" + o.Login + "/projects",
		// Card 083's constants (resolver_account.go).
		PinnedItemsRemaining: pinnedItemsRemaining(o.Account), ViewerCanChangePinnedItems: viewerCanChangeOrgPins(o),
		HasSponsorsListing: hasSponsorsListing(o.Account), IsSponsoringViewer: isSponsoring(o.Account),
		ViewerIsSponsoring: isSponsoring(o.Account), ViewerCanSponsor: viewerCanSponsor(o.Account),
		EstimatedNextSponsorsPayoutInCents: sponsorsCents(o.Account), MonthlyEstimatedSponsorsIncomeInCents: sponsorsCents(o.Account),
	}
}

// viewerCanCreateRepositories: an owner can, a member if the organisation lets
// members create repositories, anyone else can't (believed, from the
// setting's meaning; REST's members_can_create_repositories is the same
// setting).
func viewerCanCreateRepositories(o orgproj.Org) bool {
	switch {
	case o.ViewerIsOwner:
		return true
	case o.Member != nil:
		return o.Member.Settings.MembersCanCreateRepos()
	default:
		return false
	}
}

// viewerCanCreateTeams: an owner can, a member if the organisation lets
// members create teams (members_can_create_teams, on by default), anyone else
// can't: orgdomain.TeamCreated's rule (believed, from the setting's meaning).
func viewerCanCreateTeams(o orgproj.Org) bool {
	switch {
	case o.ViewerIsOwner:
		return true
	case o.Member != nil:
		return o.Member.Settings.MembersCanCreateTeams
	default:
		return false
	}
}

// websiteURL and twitterUsername are an organisation's profile links: no
// event sets them, so null is the true value for every organisation the model
// can produce, as REST's blog and twitter_username, whose event list REST's
// TestConstantsNameTheirLimit guards.
func websiteURL(orgproj.Org) *string { return nil }

func twitterUsername(orgproj.Org) *string { return nil }

// isVerified is false: nothing verifies an organisation's domain, as REST's
// is_verified (REST's TestConstantsNameTheirLimit).
func isVerified(orgproj.Org) bool { return false }

// webCommitSignoffRequired is the organisation's setting, which every viewer
// sees (believed: the field is non-null and names no permission; not
// recorded). REST shows it to members only.
func webCommitSignoffRequired(o orgproj.Org) bool { return o.Public.WebCommitSignoffRequired }

// organizationBillingEmail is the owner's alone, and null to anyone else
// (believed: REST's billing_email is null to a member, captured; GraphQL's
// was not recorded). Null too until set, as REST's.
func organizationBillingEmail(o orgproj.Org) *string {
	if o.Settings == nil || o.Settings.BillingEmail == "" {
		return nil
	}
	return &o.Settings.BillingEmail
}

// botModel is an App's bot. GraphQL's login is the App's slug, without the
// "[bot]" REST adds, and its page is the App's (observed 2026-11-29 on
// dependabot: login "dependabot", url "https://github.com/apps/dependabot").
func botModel(a orgproj.Account) *model.Bot {
	slug := strings.TrimSuffix(a.Login, orgdomain.BotSuffix)
	return &model.Bot{
		ID: a.NodeID(), DatabaseID: intp(a.ID), Login: slug,
		URL: webURL + "apps/" + slug, ResourcePath: "/apps/" + slug,
		CreatedAt: timestamp(a.CreatedAt), UpdatedAt: timestamp(a.UpdatedAt),
	}
}

// visibilityOf maps a visibility the projection holds to GraphQL's enum. The
// twin has no internal repositories, so anything else is a bug, not a default.
func visibilityOf(v orgdomain.Visibility) (model.RepositoryVisibility, error) {
	switch v {
	case orgdomain.Public:
		return model.RepositoryVisibilityPublic, nil
	case orgdomain.Private:
		return model.RepositoryVisibilityPrivate, nil
	}
	return "", fmt.Errorf("%w: repository visibility %q", ErrUnexpected, v)
}

// permissionOf maps a permission the projection holds to GraphQL's enum. None
// is an error: a viewer without access can't read the repository, so no
// converted repository or collaborator has it.
func permissionOf(p orgdomain.Permission) (model.RepositoryPermission, error) {
	switch p {
	case orgdomain.Admin:
		return model.RepositoryPermissionAdmin, nil
	case orgdomain.Maintain:
		return model.RepositoryPermissionMaintain, nil
	case orgdomain.Write:
		return model.RepositoryPermissionWrite, nil
	case orgdomain.Triage:
		return model.RepositoryPermissionTriage, nil
	case orgdomain.Read:
		return model.RepositoryPermissionRead, nil
	case orgdomain.None:
	}
	return "", fmt.Errorf("%w: permission %q", ErrUnexpected, p)
}

// repoModel converts a repository as the viewer sees it. viewerPermission is
// null for an App's bot, which the schema allows and GitHub does (believed:
// the schema says so, and nothing observed contradicts it).
//
// Its settings (forkingAllowed and the rest, the merge settings included)
// are every reader's, as the merge methods are (believed: not recorded;
// REST shows the merge group only to a viewer with push, a declared
// difference). diskUsage is REST's size and tempCloneToken REST's
// temp_clone_token, for the same viewer.
func repoModel(r orgproj.Repo, viewer orgproj.Viewer) (*model.Repository, error) {
	vis, err := visibilityOf(r.Visibility)
	if err != nil {
		return nil, err
	}
	// Every viewer who can read the repository sees its merge methods
	// (believed: GitHub's REST shows them only to a viewer with push, but gh
	// reads them in every "gh repo clone", which works for anyone who can
	// read the repository).
	merges, st := r.MergeMethods(), r.Settings
	m := &model.Repository{
		ID: r.NodeID(), DatabaseID: intp(r.ID), FullDatabaseID: new(strconv.FormatInt(r.ID, 10)),
		Name: r.Name, NameWithOwner: r.FullName(), Visibility: vis, IsPrivate: r.Private(),
		Description: r.Description, HomepageURL: r.Homepage,
		IsFork: r.Fork, IsArchived: r.Archived, IsDisabled: r.Disabled, IsTemplate: r.IsTemplate, IsEmpty: r.IsEmpty,
		HasIssuesEnabled: r.HasIssues, HasWikiEnabled: r.HasWiki, HasProjectsEnabled: r.HasProjects,
		HasDiscussionsEnabled: r.HasDiscussions, HasPullRequestsEnabled: r.HasPullRequests,
		CreatedAt: timestamp(r.CreatedAt), UpdatedAt: timestamp(r.UpdatedAt),
		URL: webURL + r.FullName(), ResourcePath: "/" + r.FullName(), SSHURL: sshHost + r.FullName() + ".git",
		ViewerCanAdminister: r.CanAdminister(), MergeCommitAllowed: merges.MergeCommit, SquashMergeAllowed: merges.Squash, RebaseMergeAllowed: merges.Rebase,
		ForkingAllowed: st.AllowForking, WebCommitSignoffRequired: st.WebCommitSignoffRequired,
		PullRequestCreationPolicy: new(model.PullRequestCreationPolicy(strings.ToUpper(string(st.PullRequestCreationPolicy)))),
		AutoMergeAllowed:          st.AllowAutoMerge, DeleteBranchOnMerge: st.DeleteBranchOnMerge, AllowUpdateBranch: st.AllowUpdateBranch,
		MergeCommitTitle: model.MergeCommitTitle(st.MergeCommitTitle), MergeCommitMessage: model.MergeCommitMessage(st.MergeCommitMessage),
		SquashMergeCommitTitle:   model.SquashMergeCommitTitle(st.SquashMergeCommitTitle),
		SquashMergeCommitMessage: model.SquashMergeCommitMessage(st.SquashMergeCommitMessage),
		DiskUsage:                new(r.Size), TempCloneToken: new(r.TempCloneToken(viewer)),
		TemplateRepository:    templateRepository(r),
		ViewerCanUpdateTopics: viewerCanUpdateTopics(r, viewer),
	}
	for _, ok := range []bool{
		m.PullRequestCreationPolicy.IsValid(), m.MergeCommitTitle.IsValid(), m.MergeCommitMessage.IsValid(),
		m.SquashMergeCommitTitle.IsValid(), m.SquashMergeCommitMessage.IsValid(),
	} {
		if !ok {
			return nil, fmt.Errorf("%w: repository %s settings %+v", ErrUnexpected, r.FullName(), st)
		}
	}
	if r.PushedAt != nil {
		m.PushedAt = new(timestamp(*r.PushedAt))
	}
	if !r.IsEmpty {
		m.DefaultBranchRef = defaultBranchModel(r.ID, r.DefaultBranch)
	}
	if !isBot(viewer) {
		p, err := permissionOf(r.Permission)
		if err != nil {
			return nil, err
		}
		m.ViewerPermission = &p
	}
	repoRest(m, r)
	return m, nil
}

// repoRest sets card 082's fields that need no read beyond the repository:
// derived from it, or documented constants (repoConstants).
func repoRest(m *model.Repository, r orgproj.Repo) {
	if r.ArchivedAt != nil {
		m.ArchivedAt = new(timestamp(*r.ArchivedAt))
	}
	m.IsInOrganization, m.HasVulnerabilityAlertsEnabled = r.InOrganization, r.VulnerabilityAlerts
	m.ProjectsURL, m.ProjectsResourcePath = webURL+r.FullName()+"/projects", "/"+r.FullName()+"/projects"
	m.OpenGraphImageURL = openGraphImageURL(r)
	m.IsUserConfigurationRepository = isUserConfigurationRepository(r)
	c := repoConstants(r)
	m.UsesCustomOpenGraphImage, m.HasSponsorshipsEnabled = c.customOpenGraphImage, c.sponsorships
	m.IsLocked, m.LockReason, m.IsMirror, m.MirrorURL = c.locked, c.lockReason, c.mirror, c.mirrorURL
	m.IssueCreationPolicy, m.ViewerCanSeeIssueFields = &c.issueCreationPolicy, c.viewerCanSeeIssueFields
}

// repoConstantValues are a repository's documented constants (card 082):
// each is the true value for every repository the model can produce,
// because no event can change it. REST's TestConstantsNameTheirLimit lists
// the events reviewed against them (its repository group), and
// TestNoRepositoryFieldCause names the settings that would change them.
type repoConstantValues struct {
	// customOpenGraphImage: no event uploads a social preview.
	customOpenGraphImage bool
	// sponsorships is the repository's "Sponsorships" setting, which no
	// event turns on (and which shows a button only with a FUNDING.yml).
	sponsorships bool
	// locked and lockReason: GitHub locks a repository for billing, a
	// migration, a move, a rename or a transfer, none of which the twin
	// models.
	locked     bool
	lockReason *model.RepositoryLockReason
	// mirror and mirrorURL: the twin makes no mirrors (REST's mirror_url
	// is null too).
	mirror    bool
	mirrorURL *string
	// issueCreationPolicy is ALL: no event sets the newer
	// collaborators-only policy (believed: ALL is GitHub's default, as
	// pull_request_creation_policy's all; issues aren't modelled).
	issueCreationPolicy model.IssueCreationPolicy
	// viewerCanSeeIssueFields is false: the twin models no issue fields
	// (Repository.issueFields is later), so no viewer has any to see.
	viewerCanSeeIssueFields bool
}

func repoConstants(orgproj.Repo) repoConstantValues {
	return repoConstantValues{issueCreationPolicy: model.IssueCreationPolicyAll}
}

// isUserConfigurationRepository is a user's profile repository, the one
// named for its owner (believed, from GitHub's docs on profile READMEs; an
// organisation's profile lives in its .github repository, which the field's
// name doesn't cover).
func isUserConfigurationRepository(r orgproj.Repo) bool {
	return r.Owner.Kind == orgproj.KindUser && strings.EqualFold(r.Name, r.Owner.Login)
}

// openGraphImageURL is the image GitHub's Open Graph data shows for a
// repository without a custom one: opengraph.githubassets.com/<hash>/<owner>/<name>
// (believed: GitHub's form, from its pages' og:image; its hash is a cache
// key the twin can't know, so the twin's is derived from the repository's
// ID alone, stable across reads and runs).
func openGraphImageURL(r orgproj.Repo) string {
	sum := sha256.Sum256([]byte("open_graph_image\x00" + strconv.FormatInt(r.ID, 10)))
	return "https://opengraph.githubassets.com/" + hex.EncodeToString(sum[:]) + "/" + r.FullName()
}
