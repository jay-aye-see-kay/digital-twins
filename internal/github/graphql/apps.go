package graphql

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What an App's installation token may resolve over GraphQL (card 081,
// docs/graphql-organisation.md "Apps"). Believed, all of it: no capture has
// an installation token.

// Installation permission names and levels.
const (
	levelRead   = "read"
	levelWrite  = "write"
	permMembers = "members"
	// permIssues and permPulls are the issue and pull request permissions (card 092).
	permIssues = "issues"
	permPulls  = "pull_requests"
	// permChecks is the checks permission (cards 142 and 143).
	permChecks = "checks"
)

// The permission sets fields and types need.
var (
	needMembers        = auth.Permissions{{permMembers: levelRead}}                        //nolint:gochecknoglobals // a constant set
	needPulls          = auth.Permissions{{permPulls: levelRead}}                          //nolint:gochecknoglobals // a constant set
	needIssuesOrPulls  = auth.Permissions{{permIssues: levelRead}, {permPulls: levelRead}} //nolint:gochecknoglobals // a constant set
	needIssues         = auth.Permissions{{permIssues: levelRead}}                         //nolint:gochecknoglobals // a constant set (card 092)
	needAdministration = auth.Permissions{{"administration": levelRead}}                   //nolint:gochecknoglobals // a constant set (card 085)
	needStatuses       = auth.Permissions{{"statuses": levelRead}}                         //nolint:gochecknoglobals // a constant set (card 139)
	needChecks         = auth.Permissions{{permChecks: levelRead}}                         //nolint:gochecknoglobals // a constant set (card 142)
	needRollup         = auth.Permissions{{permChecks: levelRead, "statuses": levelRead}}  //nolint:gochecknoglobals // a constant set (card 142)
)

// fieldPermissions describes ordinary permission gates, where any one set will
// do, as in REST's optable. Mixed checks and statuses reads instead use
// requireRollupPermissions.
func fieldPermissions(coord string) auth.Permissions {
	switch coord {
	case "Repository.pullRequests", "Repository.pullRequest":
		return needPulls
	case "Repository.labels":
		return needIssuesOrPulls
	case "Organization.membersWithRole", "Organization.pendingMembers", "Organization.teams", "Organization.team",
		"Organization.memberStatuses": // card 080: its members' statuses, as membersWithRole
		return needMembers
	// Card 082: who can be assigned or mentioned, as REST's
	// issues/list-assignees accepts (believed: GitHub's docs give it issues
	// or pull requests read). The rest of the repository's fields need
	// only metadata; viewerCanCreateIssues reads the token's issues itself.
	case "Repository.assignableUsers", "Repository.mentionableUsers", "Repository.suggestedActors":
		return needIssuesOrPulls
	// Card 090: an organisation's issue types, as REST's orgs/list-issue-types;
	// a repository's need only metadata, as repos/list-issue-types.
	case "Organization.issueTypes":
		return needIssueTypes
	// Card 092: an issue by number, as REST's issues/get; either one, and
	// the type it resolves to decides (typePermissions).
	case "Repository.issue":
		return needIssues
	case "Repository.issueOrPullRequest":
		return needIssuesOrPulls
	// Card 139: a commit's statuses, as REST's
	// repos/get-combined-status-for-ref.
	case "Commit.status":
		return needStatuses
	// Card 142: a commit's suites, as REST's checks/list-suites-for-ref.
	case "Commit.checkSuites":
		return needChecks
	// Card 144: gate the rule fields even if they would return null or an
	// empty connection, as REST's protection reads (believed).
	case "Ref.branchProtectionRule", "Repository.branchProtectionRules":
		return needAdministration
	}
	return nil
}

// typePermissions are the installation permissions an object of a GraphQL
// type needs, whichever field reached it (security review M2: node(id:), a
// team's members, a pull request's comments): a team and its connections
// members=read, a pull request and its parts pull_requests=read, a label or
// an issue comment issues=read or pull_requests=read, as REST's operations
// reading the same accept (optable). Believed, as
// fieldPermissions.
func typePermissions(typeName string) auth.Permissions {
	switch {
	// Card 139: a status and its contexts statuses=read, as REST's reads
	// (card 142: and their counts by state).
	case typeName == "Status", typeName == "StatusContext", typeName == "StatusContextStateCount":
		return needStatuses
	// Card 142: check runs, suites, annotations, steps and their
	// connections and counts checks=read, as REST's checks reads. The
	// rollup's types carry data from both permissions.
	case strings.HasPrefix(typeName, "Check"):
		return needChecks
	// Card 146: Actions workflows and runs are exposed through checks, so
	// require checks=read even if a different field reaches them.
	// WorkflowRunFile is a run's.
	case typeName == "Workflow", typeName == "WorkflowRun", typeName == "WorkflowRunFile":
		return needChecks
	case strings.HasPrefix(typeName, "StatusCheckRollup"):
		return needRollup
	// Card 144: a branch's rule administration=read, as REST's
	// repos/get-branch-protection (believed).
	// Card 176: who its lists name too. RefUpdateRule needs nothing: it is
	// for whoever sees the branch.
	case strings.HasPrefix(typeName, "BranchProtectionRule"), typeName == "RequiredStatusCheckDescription",
		strings.HasPrefix(typeName, "PushAllowance"), strings.HasPrefix(typeName, "BypassForcePushAllowance"),
		strings.HasPrefix(typeName, "BypassPullRequestAllowance"), strings.HasPrefix(typeName, "ReviewDismissalAllowance"):
		return needAdministration
	// Card 231: a ruleset's rule about pull requests is no pull request. What
	// rulesets need is asked where they are read (readsRulesets, R13).
	case typeName == "PullRequestParameters":
		return nil
	case strings.HasPrefix(typeName, "Team"):
		return needMembers
	case strings.HasPrefix(typeName, "PullRequest"):
		return needPulls
	case strings.HasPrefix(typeName, "Label"), strings.HasPrefix(typeName, "IssueComment"):
		return needIssuesOrPulls
	// Card 085: an organisation's invitations members=read, as
	// orgs/list-pending-invitations and teams/list-pending-invitations-in-org,
	// and a repository's administration=read, as repos/list-invitations.
	case strings.HasPrefix(typeName, "OrganizationInvitation"):
		return needMembers
	case strings.HasPrefix(typeName, "RepositoryInvitation"):
		return needAdministration
	// Card 092: a plain issue issues=read, as REST's issues/get (believed).
	case typeName == "Issue":
		return needIssues
	}
	return nil
}

// installationGate decides a field for an installation token before it
// resolves: FORBIDDEN for one its permissions don't cover, or
// NOT_IMPLEMENTED for mixed checks and statuses reads with partial access.
// It returns nil to let the field resolve, then reachable checks the result.
//
// Lists across repositories (Organization.repositories, Query.search,
// Query.node and the rest) need nothing here: the projection reads as the
// token (orgproj.AccessKey), so a list holds only repositories of its
// installation's account that it was narrowed to (security review H2, H3).
func installationGate(ctx context.Context, coord string) error {
	switch coord {
	case "Commit.statusCheckRollup", "PullRequest.statusCheckRollup", "Status.combinedContexts":
		return requireRollupPermissions(ctx, coord)
	}
	return requireInstallationPermissions(ctx, fieldPermissions(coord))
}

func requireInstallationPermissions(ctx context.Context, sets auth.Permissions) error {
	if g := auth.CredentialFrom(ctx).Installation; g != nil && !sets.Permits(g.Permissions) {
		return integrationForbidden()
	}
	return nil
}

// Refuse partial rollups until card 147 can establish what GitHub shows.
// Gate before reading either kind: even presence, state, counts and cursors
// can reveal the kind the token cannot read.
func requireRollupPermissions(ctx context.Context, coord string) error {
	g := auth.CredentialFrom(ctx).Installation
	if g == nil || needRollup.Permits(g.Permissions) {
		return nil
	}
	if needChecks.Permits(g.Permissions) || needStatuses.Permits(g.Permissions) {
		return notImplementedArg(coord + " with only one of checks:read and statuses:read")
	}
	return integrationForbidden()
}

// reachable is a resolved value as an installation token may have it: an
// object whose type needs a permission the token lacks is FORBIDDEN
// (typePermissions; a list holding one is too), and a private repository it
// doesn't reach NOT_FOUND, as one it can't see (the projection's reads
// already hide one; this is the check on what came back).
func reachable(ctx context.Context, v any) (any, error) {
	g := auth.CredentialFrom(ctx).Installation
	if g == nil || v == nil {
		return v, nil
	}
	if _, denied := deniedType(v, g.Permissions); denied {
		return nil, integrationForbidden()
	}
	repo, ok := v.(*model.Repository)
	if !ok || repo == nil || !repo.IsPrivate || repo.DatabaseID == nil {
		return v, nil
	}
	owner, _, _ := strings.Cut(repo.NameWithOwner, "/")
	if g.Reaches(owner, int64(*repo.DatabaseID)) {
		return v, nil
	}
	fc := gqlgen.GetFieldContext(ctx)
	if fc.Args != nil {
		if owner, ok := fc.Args["owner"].(string); ok {
			if name, ok := fc.Args["name"].(string); ok {
				return nil, notFound("Could not resolve to a Repository with the name '%s/%s'.", owner, name)
			}
		}
	}
	return nil, notFound("Could not resolve to a Repository.")
}

// deniedType is the GraphQL type of v (an object, or a list's element)
// whose typePermissions have doesn't satisfy, if there is one. Only objects
// (pointers to model structs) are asked: an enum named for a type
// (PullRequestMergeMethod on a repository) is the field's, not the
// object's.
func deniedType(v any, have map[string]string) (string, bool) {
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Slice {
		for i := range rv.Len() {
			if el := rv.Index(i); el.IsValid() && (el.Kind() != reflect.Interface || !el.IsNil()) {
				if name, ok := deniedType(el.Interface(), have); ok {
					return name, true
				}
			}
		}
		return "", false
	}
	if rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return "", false
	}
	name := rv.Elem().Type().Name()
	if !typePermissions(name).Permits(have) {
		return name, true
	}
	return "", false
}

// appNode is node(id:) of an App ("A_" or legacy): public Apps are seen by
// anyone; private ones follow orgproj.Reader.SeesApp.
func (r *Resolver) appNode(ctx context.Context, id int64) (*model.App, error) {
	a, err := r.reader.AppByIssuer(ctx, strconv.FormatInt(id, 10))
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	sees, err := r.reader.SeesApp(ctx, viewerOf(ctx), a)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	if !sees {
		return nil, orgproj.ErrNotFound
	}
	return appModel(a)
}

// appModel is an App, as node(id:) and a check suite's app show it.
func appModel(a orgproj.App) (*model.App, error) {
	if a.URL == nil {
		return nil, notImplementedArg("App.url of an App registered without its homepage")
	}
	out := &model.App{
		ID: a.NodeID(), DatabaseID: intp(a.ID), Slug: a.Slug, Name: a.Name,
		Description: a.Description, URL: *a.URL,
		LogoURL:   urls.AppAvatar(a.ID, nil),
		CreatedAt: timestamp(a.CreatedAt), UpdatedAt: timestamp(a.UpdatedAt),
	}
	// A built-in App's client ID and logo colour aren't known: its fields
	// answer "not implemented" (appResolver). Believed for the others: an
	// App that hasn't chosen a colour has a white badge.
	if a.ClientID != "" {
		out.ClientID, out.LogoBackgroundColor = &a.ClientID, "ffffff"
	}
	return out, nil
}

// App is the resolver of App's fields that a built-in App (GitHub Actions,
// card 146) can't answer.
func (r *Resolver) App() exec.AppResolver { return appResolver{} }

type appResolver struct{ UnimplementedApp }

// ClientID is the App's client ID; GitHub Actions' isn't known.
func (appResolver) ClientID(_ context.Context, obj *model.App) (*string, error) {
	if obj.ClientID == nil {
		return nil, notImplementedArg("App.clientId of the built-in GitHub Actions App")
	}
	return obj.ClientID, nil
}

// LogoBackgroundColor is the App's badge colour; GitHub Actions' isn't
// known.
func (appResolver) LogoBackgroundColor(_ context.Context, obj *model.App) (string, error) {
	if obj.LogoBackgroundColor == "" {
		return "", notImplementedArg("App.logoBackgroundColor of the built-in GitHub Actions App")
	}
	return obj.LogoBackgroundColor, nil
}
