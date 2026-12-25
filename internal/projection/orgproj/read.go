package orgproj

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Reads the APIs build on, shared by GraphQL and REST: viewer-aware lookups
// (repository, user, organisation) and keyset-paginated listings (repositories,
// members, collaborators, a user's organisations), in read.go, read_repos.go,
// read_account.go, read_members.go and read_collab.go. Every one takes the
// Viewer, so what a viewer may see is decided here, once. Reads go through
// Projection.Read, which makes the projection current first.

// Sentinel errors.
var (
	// ErrNotFound means there is no such thing, or the viewer can't see it:
	// the two are the same answer (a 404 on REST, NOT_FOUND on GraphQL).
	ErrNotFound = errors.New("not found")
	// ErrForbidden means the thing exists and the viewer can see it, but may
	// not ask for this part of it (a repository's collaborators without write
	// access, an organisation's pending members for a non-owner): a 403 on
	// REST and FORBIDDEN on GraphQL.
	ErrForbidden = errors.New("forbidden")
	// ErrSort means an unknown sort field.
	ErrSort = errors.New("unknown sort")
	// ErrFilter means an unknown value for a filter.
	ErrFilter = errors.New("unknown filter value")
)

// Viewer is who is reading, as a login: a user, or an App's bot
// ("slug[bot]"). The empty Viewer is anonymous, and so is a login the
// projection doesn't know: they see what any viewer sees of public
// repositories.
type Viewer string

// Repo is a repository as a viewer sees it.
type Repo struct {
	ID            int64
	Owner         Actor
	Name          string
	Visibility    orgdomain.Visibility
	Description   *string
	Homepage      *string
	DefaultBranch string
	// IsEmpty is true until the first push; defaultBranchRef is null then.
	IsEmpty    bool
	Archived   bool
	Disabled   bool
	Fork       bool
	ParentID   *int64
	IsTemplate bool

	HasIssues, HasWiki, HasProjects, HasDiscussions, HasPullRequests bool

	CreatedAt, UpdatedAt time.Time
	PushedAt             *time.Time
	// SetUpAt is when GitHub finishes creating it, which may be after the
	// moment it is read at (AsSetUp); nil for a fork or a template's copy.
	SetUpAt *time.Time

	// OpenIssues is the number of open pull requests (REST's open_issues:
	// GitHub counts them with issues, and the twin has no issues).
	OpenIssues int

	// Permission is the viewer's effective permission: never None, as a
	// repository the viewer can't read is not returned. It is Read for a
	// public repository the viewer has no other grant on, and for an
	// anonymous viewer.
	Permission orgdomain.Permission

	// Settings are its settings as reads show them
	// (orgdomain.RepoSettings.Effective: with its organisation's).
	Settings orgdomain.RepoSettings
	// Size is GitHub's size in KB, from its content (the pull request
	// module's repo_size system).
	Size int
	// NetworkCount is how many forks its fork network has, at every depth,
	// whoever can see them: the same for every repository of the network
	// (captured 2026-12-02, forks: sandbox-a and its fork both read 1).
	NetworkCount int
	// Security is nil unless the viewer is an admin (SecurityAndAnalysis).
	Security *SecurityAndAnalysis
	// Topics are its topics, in name order (repoTopicsColumn).
	Topics []RepoTopic

	// ArchivedAt is when it was archived, nil while it isn't (card 082).
	ArchivedAt *time.Time
	// InOrganization is GraphQL's isInOrganization: owned by an
	// organisation, or a private fork of an organisation's repository (the
	// field's description; believed: the fork's own parent, not its
	// network's root).
	InOrganization bool
	// VulnerabilityAlerts is whether Dependabot alerts are on: an
	// organisation's repository takes its organisation's
	// dependabot_alerts_enabled_for_new_repositories, read as it is now, as
	// SecurityAndAnalysis does, and a user's repository has them off
	// (believed: GitHub's default; not recorded). Every reader sees it.
	VulnerabilityAlerts bool
}

// AsSetUp is the repository as its creation answers with it: GitHub answers
// once it has set the repository up, so with the times that gives (captured:
// every 201, docs/consistency.md#repository-set-up), where the twin's clock is
// still at the creation. Only a creation's own answer is made of it.
func (r Repo) AsSetUp() Repo {
	if r.SetUpAt == nil {
		return r
	}
	if r.UpdatedAt.Before(*r.SetUpAt) {
		r.UpdatedAt = *r.SetUpAt
	}
	if r.PushedAt == nil || r.PushedAt.Before(*r.SetUpAt) {
		r.PushedAt = r.SetUpAt
	}
	return r
}

// SecurityAndAnalysis is REST's security_and_analysis: which security
// features are on. GitHub shows it to an admin only (captured 2026-12-02 and
// 2026-12-03, forks, org-reads and org-users: admin got it, alpha with push
// didn't), on a private repository in its organisation's list but not on
// its own page (captured: org-users 025 and the repos/get reads of
// private-sandbox), which REST's representation decides.
//
// believed: an organisation's repository takes its features from the
// organisation's *_enabled_for_new_repositories settings (the lab's are off,
// and its repositories read every feature disabled), read as they are now
// rather than when the repository was created; a user's public repository
// has secret scanning and push protection on, as GitHub turns them on for
// every user's public repository (captured: ghtwin-admin/sandbox-a, a fork),
// and off on a user's private one (believed: none is captured, and REST
// shows the field on neither a private repository's page nor a user's list).
// Non-provider patterns and validity checks need GitHub Advanced Security,
// which nothing turns on.
type SecurityAndAnalysis struct {
	DependabotSecurityUpdates, SecretScanning, SecretScanningNonProviderPatterns bool
	SecretScanningPushProtection, SecretScanningValidityChecks                   bool
}

// security derives a repository's SecurityAndAnalysis from its owner's
// settings (org, nil for a user's repository) and its visibility now.
func security(org *orgdomain.Settings, vis orgdomain.Visibility) SecurityAndAnalysis {
	if org == nil {
		public := vis == orgdomain.Public
		return SecurityAndAnalysis{SecretScanning: public, SecretScanningPushProtection: public}
	}
	return SecurityAndAnalysis{
		DependabotSecurityUpdates:    org.DependabotSecurityUpdatesForNewRepos,
		SecretScanning:               org.SecretScanningForNewRepos,
		SecretScanningPushProtection: org.SecretScanningPushProtectionForNewRepos,
	}
}

// FullName is "owner/name".
func (r Repo) FullName() string { return r.Owner.Login + "/" + r.Name }

// Private is true unless the repository is public.
func (r Repo) Private() bool { return r.Visibility != orgdomain.Public }

// CanAdminister is true if the viewer has admin permission on the repository.
func (r Repo) CanAdminister() bool { return r.Permission == orgdomain.Admin }

// NodeID is the repository's node ID, derived from its database ID.
func (r Repo) NodeID() string { return ids.Node(ids.Repository, r.ID) }

// TempCloneToken is GitHub's temporary credential for the viewer to clone a
// private repository read-only (REST's temp_clone_token, GraphQL's
// tempCloneToken), and "" for a public one. GitHub's is 29 base32 characters,
// new on every read (captured 2026-12-02 and 2026-12-03: admin's two reads
// of cap-init a second apart differ). The twin's is the same shape, derived
// from the viewer and the repository alone, so a read stays a function of
// the state: the same for both APIs and for every read (replay declares its
// value, fidelity's causeGitHubRandom). The twin's git server doesn't
// accept it (docs/git.md).
func (r Repo) TempCloneToken(v Viewer) string {
	if r.Visibility == orgdomain.Public {
		return ""
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("temp_clone_token\x00%s\x00%d", key(string(v)), r.ID)))
	return base32.StdEncoding.EncodeToString(sum[:])[:29]
}

// MergeMethods are the ways a repository allows its pull requests to be
// merged.
type MergeMethods struct{ MergeCommit, Squash, Rebase bool }

// MergeMethods are the merge methods the repository's settings allow
// (orgdomain.RepoSettings, card 133; all three by default, captured:
// allow_merge_commit, allow_squash_merge and allow_rebase_merge were true on
// every repository a persona with push read, 2026-11-29 to 2026-12-02).
func (r Repo) MergeMethods() MergeMethods {
	return MergeMethods{MergeCommit: r.Settings.AllowMergeCommit, Squash: r.Settings.AllowSquashMerge, Rebase: r.Settings.AllowRebaseMerge}
}

// Actor is a repository's owner.
type Actor struct {
	ID int64
	// Kind is "User", "Organization" or "Bot".
	Kind  string
	Login string
	// Legacy says the account has a legacy node ID: it was created before
	// LegacyNodesBefore (legacyNode).
	Legacy bool
}

// LegacyNodesBefore is when GitHub's accounts stopped getting legacy node
// IDs: those created before it keep them, in REST and GraphQL alike (card
// 086; docs/domain-pull-requests.md). Believed: the captures only bound it.
// Every account they show up to ID 59704711 (the cli organisation, 2020)
// has a legacy ID (mojombo, user 1, "MDQ6VXNlcjE="; GitHub's first
// organisations; web-flow, 19864447), and every one from 228642342 (2025)
// a new one; 2021 is in between. The lab's GitHub-era accounts (mojombo,
// defunkt, pjhyett and the first organisations, card 067) are told before
// it, and the personas, the strangers and the acme world after.
func LegacyNodesBefore() time.Time {
	t, err := projection.ParseTime(legacyCutoff)
	if err != nil {
		panic(err) // a constant in the stored format
	}
	return t
}

// legacyCutoff is LegacyNodesBefore as the projection stores times, and
// legacyOwner and legacyAccount the column of Actor.Legacy for an account
// joined as o or a.
const (
	legacyCutoff  = "2021-01-01T00:00:00Z"
	legacyOwner   = `(o.created_at < '` + legacyCutoff + `')`
	legacyAccount = `(a.created_at < '` + legacyCutoff + `')`
)

// NodeID is the actor's node ID, derived from its kind and database ID: the
// legacy format for an account created before LegacyNodesBefore.
func (a Actor) NodeID() string {
	if a.Legacy {
		return ids.LegacyNode(a.Kind, a.ID)
	}
	return a.NextNodeID()
}

// NextNodeID is the actor's node ID in the current format, which GitHub
// gives an account with a legacy ID too when asked (REST's
// X-Github-Next-Global-ID: 1).
func (a Actor) NextNodeID() string {
	switch a.Kind {
	case "Organization":
		return ids.Node(ids.Organization, a.ID)
	case "Bot":
		return ids.Node(ids.Bot, a.ID)
	default:
		return ids.Node(ids.User, a.ID)
	}
}

// SQL fragments several reads share.
const (
	// accountID is an account's ID in a query on actors a.
	accountID = "a.id"
	// fromMemberUsers joins each membership to its user's account.
	fromMemberUsers = `FROM memberships m JOIN actors a ON a.id = m.user_id`
	// fromActors is a listing of accounts a, and isUser keeps the users.
	fromActors = `FROM actors a`
	isUser     = `a.kind = 'User'`
)

// Reader reads the organisation domain from a projection. Every read goes
// through Projection.Read, which first makes the projection current with the
// log, so a read can't see state that is behind the clock.
type Reader struct{ p *projection.Projection }

// NewReader returns a reader of p, which must be bound to its log
// (Projection.Bind) or every read fails with projection.ErrUnbound.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// repoFrom joins the viewer's permission row on a repository r, and
// repoVisible keeps the rows the viewer can see: public, or with a row. The
// viewer is one bind argument, the lowercase login.
const (
	// repoUpdatedAt and repoPushedAt are a repository r's times as a read sees
	// them: GitHub's set-up of a new one moves both, once the clock reaches it
	// (docs/consistency.md#repository-set-up).
	repoUpdatedAt = `(CASE WHEN r.set_up_at <= ` + projection.ReadNow + ` THEN max(r.updated_at, r.set_up_at) ELSE r.updated_at END)`
	repoPushedAt  = `(CASE WHEN r.set_up_at <= ` + projection.ReadNow + ` THEN max(r.pushed_at, r.set_up_at) ELSE r.pushed_at END)`

	repoColumns = `r.id, o.id, o.kind, o.login, ` + legacyOwner + `, r.name, r.visibility, r.description, r.homepage, r.default_branch,
		r.is_empty, r.archived, r.disabled, r.fork, r.parent_id, r.is_template,
		r.has_issues, ` + wikiShown + `, r.has_projects, r.has_discussions, r.has_pull_requests,
		r.created_at, ` + repoUpdatedAt + `, ` + repoPushedAt + `, r.set_up_at, r.open_issues,
		COALESCE(rp.permission, 'read'),
		r.settings, (SELECT settings FROM orgs WHERE actor_id = r.owner_id), r.size,
		(SELECT COUNT(*) - 1 FROM repos n WHERE n.network_id = r.network_id), ` + repoTopicsColumn + `,
		r.archived_at, ` + inOrganization
	repoFrom    = ` FROM repos r JOIN actors o ON o.id = r.owner_id` + ViewerJoin
	repoVisible = RepoVisible
)

// inOrganization is GraphQL's isInOrganization for a repository r owned by
// o (Repo.InOrganization). It looks at the parent's owner only, keyed off
// the row the viewer may already see, and says nothing of the parent but
// whether an organisation owns it.
const inOrganization = `(o.kind = 'Organization' OR (r.fork = 1 AND r.visibility = 'private' AND EXISTS (
			SELECT 1 FROM repos pr JOIN actors po ON po.id = pr.owner_id
			WHERE pr.id = r.parent_id AND po.kind = 'Organization')))`

// noWiki is whether a repository r can't have a wiki: a private repository
// of an organisation on GitHub Free (captured: new-repos 015,
// private-sandbox and private-collab), or of a user (captured: org-writes
// 073, admin's, asked for none). The twin doesn't model a user's plan: a
// user is taken to be on GitHub Free, as every persona is.
const noWiki = `r.visibility = 'private' AND (
			(SELECT plan_name FROM orgs WHERE actor_id = r.owner_id) = 'free'
			OR (SELECT kind FROM actors WHERE id = r.owner_id) = 'User')`

// wikiShown is whether a repository r shows a wiki: has_wiki, unless it
// can't have one (noWiki). A repository created where it can't is stored
// without one (applyRepoCreated), so it has none once public either
// (captured: org-writes repo-2 012, cap-writes made public); one made
// private later is hidden at read time (believed: GitHub keeps the setting
// and gates it on the plan; backlog plan-derived-features has the rest of
// what follows the plan).
const wikiShown = `CASE WHEN ` + noWiki + ` THEN 0 ELSE r.has_wiki END`

// ViewerJoin joins the viewer's permission row (rp) to a query on a repository
// r, and RepoVisible keeps the rows the viewer may see: public, or with a row.
// The join has one bind argument, AccessKey: an installation token's reads
// join the token's own rows, so it sees only its installation's
// repositories, narrowed as it was (security review H1 to H3). Other
// modules' reads (pull requests) use them, so who may see a repository is
// decided in one place.
const (
	ViewerJoin = `
		LEFT JOIN repo_permissions rp ON rp.repo_id = r.id
			AND rp.actor_id = (SELECT id FROM viewer_ids WHERE viewer_key = ?)`
	RepoVisible = ` (r.visibility = 'public' OR rp.repo_id IS NOT NULL)`
)

// ViewerKey is the viewer's lowercase login, which SQL compares with
// actors.login_key (an author, an owner). It is not ViewerJoin's bind:
// that is AccessKey.
func ViewerKey(v Viewer) string { return key(string(v)) }

// Repo returns the repository "owner/name" as the viewer sees it, or
// ErrNotFound if there is none or the viewer can't read it.
func (r *Reader) Repo(ctx context.Context, v Viewer, fullName string) (Repo, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Repo{}, fmt.Errorf("read repository: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (Repo, error) { return scanRepo(rows.Scan) },
		`SELECT `+repoColumns+repoFrom+` WHERE r.full_name_key = ? AND`+repoVisible, AccessKey(ctx, v), key(fullName))
	if err != nil {
		return Repo{}, err
	}
	if len(rows) == 0 {
		return Repo{}, fmt.Errorf("%w: repository %q", ErrNotFound, fullName)
	}
	return rows[0], nil
}

// RepoByID returns the repository with the database ID, as the viewer sees
// it, or ErrNotFound if there is none or the viewer can't read it.
func (r *Reader) RepoByID(ctx context.Context, v Viewer, id int64) (Repo, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Repo{}, fmt.Errorf("read repository: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (Repo, error) { return scanRepo(rows.Scan) },
		`SELECT `+repoColumns+repoFrom+` WHERE r.id = ? AND`+repoVisible, AccessKey(ctx, v), id)
	if err != nil {
		return Repo{}, err
	}
	if len(rows) == 0 {
		return Repo{}, fmt.Errorf("%w: repository %d", ErrNotFound, id)
	}
	return rows[0], nil
}

// Permission is the viewer's effective permission on a repository, or
// ErrNotFound if the viewer can't read it.
func (r *Reader) Permission(ctx context.Context, v Viewer, fullName string) (orgdomain.Permission, error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return orgdomain.None, err
	}
	return repo.Permission, nil
}

// scanRepo reads a repository row through scan, which takes the destinations
// of repoColumns (a *sql.Rows' Scan, or the one Paginate gives).
func scanRepo(scan func(dest ...any) error) (Repo, error) {
	var (
		r                                                  Repo
		vis, perm, created, updated                        string
		desc, home, pushed, setUp, orgSettings, archivedAt sql.NullString
		settings, topics                                   string
		parent                                             sql.NullInt64
		empty, archived, disabled, fork, tmpl, inOrg       int
		issues, wiki, projects, discussions, pullRequests  int
	)
	if err := scan(&r.ID, &r.Owner.ID, &r.Owner.Kind, &r.Owner.Login, &r.Owner.Legacy, &r.Name, &vis, &desc, &home, &r.DefaultBranch,
		&empty, &archived, &disabled, &fork, &parent, &tmpl,
		&issues, &wiki, &projects, &discussions, &pullRequests,
		&created, &updated, &pushed, &setUp, &r.OpenIssues, &perm,
		&settings, &orgSettings, &r.Size, &r.NetworkCount, &topics, &archivedAt, &inOrg); err != nil {
		return Repo{}, scanErr(err)
	}
	if err := scanTopics(topics, &r); err != nil {
		return Repo{}, err
	}
	r.Visibility, r.Permission = orgdomain.Visibility(vis), orgdomain.Permission(perm)
	if err := json.Unmarshal([]byte(settings), &r.Settings); err != nil {
		return Repo{}, fmt.Errorf("%w: repository %d settings: %w", projection.ErrDatabase, r.ID, err)
	}
	var org *orgdomain.Settings
	if orgSettings.Valid {
		org = new(orgdomain.Settings)
		if err := json.Unmarshal([]byte(orgSettings.String), org); err != nil {
			return Repo{}, fmt.Errorf("%w: repository %d owner settings: %w", projection.ErrDatabase, r.ID, err)
		}
	}
	r.Settings = r.Settings.Effective(r.Visibility, org)
	r.InOrganization, r.VulnerabilityAlerts = inOrg != 0, org != nil && org.DependabotAlertsForNewRepos
	if r.Permission == orgdomain.Admin {
		r.Security = new(security(org, r.Visibility))
	}
	r.Description, r.Homepage = nullable(desc), nullable(home)
	r.IsEmpty, r.Archived, r.Disabled, r.Fork, r.IsTemplate = empty != 0, archived != 0, disabled != 0, fork != 0, tmpl != 0
	r.HasIssues, r.HasWiki, r.HasProjects, r.HasDiscussions, r.HasPullRequests = issues != 0, wiki != 0, projects != 0, discussions != 0, pullRequests != 0
	if parent.Valid {
		r.ParentID = &parent.Int64
	}
	var err error
	if r.CreatedAt, err = parseTime(created, r.ID, "created_at"); err != nil {
		return Repo{}, err
	}
	if r.UpdatedAt, err = parseTime(updated, r.ID, "updated_at"); err != nil {
		return Repo{}, err
	}
	if r.PushedAt, err = optTime(pushed, r.ID, "pushed_at"); err != nil {
		return Repo{}, err
	}
	if r.SetUpAt, err = optTime(setUp, r.ID, "set_up_at"); err != nil {
		return Repo{}, err
	}
	if r.ArchivedAt, err = optTime(archivedAt, r.ID, "archived_at"); err != nil {
		return Repo{}, err
	}
	return r, nil
}

// optTime parses a nullable time column: nil for NULL.
func optTime(s sql.NullString, repoID int64, column string) (*time.Time, error) {
	if !s.Valid {
		return nil, nil //nolint:nilnil // NULL: no time, and no error
	}
	t, err := parseTime(s.String, repoID, column)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func parseTime(s string, repoID int64, column string) (time.Time, error) {
	t, err := projection.ParseTime(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: repository %d %s: %w", projection.ErrDatabase, repoID, column, err)
	}
	return t, nil
}

func nullable(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}
