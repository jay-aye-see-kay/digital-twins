package graphql

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
)

// typeInsufficientScopes is GitHub's error for a field the token's scopes
// don't reach.
const typeInsufficientScopes = "INSUFFICIENT_SCOPES"

// fieldScopes are the implemented fields that need a scope, any one of the
// list, in the order GitHub's message names them (and the Projects fields
// of projectFieldScopes, which aren't implemented: the check runs before
// any field does, as GitHub's). Captured
// (captures/20261201T131250Z-scopes) for the scopes the persona tokens lack:
// user, read:user and user:email for all of them, admin:org for a member
// (and captures/20261202T041114Z-org-reads for permissionSources).
// Every other implemented field answered tokens with gist, read:org and repo,
// so a field that needs only repo or read:org would not show here: what a
// token without them gets is not captured (backlog: token-scopes).
const (
	scopeAdminOrg orgdomain.Scope = "admin:org"
	scopeRepo     orgdomain.Scope = "repo"
	scopeUser     orgdomain.Scope = "user"
	scopeWriteOrg orgdomain.Scope = "write:org"
)

// repoScopes are the scopes a repository write takes: public_repo or repo
// (believed for GraphQL, as REST's X-Accepted-OAuth-Scopes).
// followScopes are the scopes a follow takes: user:follow, which user
// includes (believed, card 079: REST's follows').
var followScopes = []orgdomain.Scope{"user:follow"} //nolint:gochecknoglobals // a constant list

var repoScopes = []orgdomain.Scope{"public_repo", scopeRepo} //nolint:gochecknoglobals // a constant list

// deploymentScopes are what the deployment mutations take (card 370).
var deploymentScopes = []orgdomain.Scope{"repo_deployment", scopeRepo} //nolint:gochecknoglobals // a constant list

// issueTypeScopes are what the issue type mutations take (card 090).
var issueTypeScopes = []orgdomain.Scope{scopeAdminOrg, scopeUser} //nolint:gochecknoglobals // a constant list

// issueTypeReadScopes are what REST's orgs/list-issue-types accepts (optable),
// and so Organization.issueTypes.
var issueTypeReadScopes = []orgdomain.Scope{scopeAdminOrg, "read:org", scopeWriteOrg} //nolint:gochecknoglobals // a constant list

// teamScopes are what REST's team reads accept (optable), and so
// updateTeamsRepository (card 077) and Team.invitations (card 085).
var teamScopes = []orgdomain.Scope{scopeAdminOrg, "read:org", scopeRepo, scopeUser, scopeWriteOrg} //nolint:gochecknoglobals // a constant list

// orgInvitationScopes are what REST's orgs/list-pending-invitations accepts,
// and repoInviteeScopes what repos/list-invitations-for-authenticated-user
// does (optable): an organisation's invitation, and a repository's for its
// invitee (scopeGate). A repository's admins need none, as
// repos/list-invitations names none.
var (
	orgInvitationScopes = []orgdomain.Scope{scopeAdminOrg, scopeRepo}                //nolint:gochecknoglobals // a constant list
	repoInviteeScopes   = []orgdomain.Scope{"public_repo", scopeRepo, "repo:invite"} //nolint:gochecknoglobals // a constant list
)

// emailScopes are the scopes a user's addresses need (captured for
// User.email).
var emailScopes = []orgdomain.Scope{"user:email", "read:user"} //nolint:gochecknoglobals // a constant list

func fieldScopes() map[string][]orgdomain.Scope {
	m := map[string][]orgdomain.Scope{
		"User.email": emailScopes,
		// believed (card 082's review): the viewer's own addresses, private
		// ones included, need what User.email does. An App's installation
		// token has no addresses (viewerEmails), and its permissions aren't
		// asked, as User.email's aren't.
		"Repository.viewerPossibleCommitEmails":        emailScopes,
		"Repository.viewerDefaultCommitEmail":          emailScopes,
		"Organization.requiresTwoFactorAuthentication": {scopeAdminOrg},
		"Organization.pendingMembers":                  {scopeAdminOrg},
		// Captured (org-reads): alpha's query got one error for each.
		"RepositoryCollaboratorEdge.permissionSources": {scopeAdminOrg},
		"PermissionSource.permission":                  {scopeAdminOrg},
		// believed (card 072): what REST's create accepts
		// (X-Accepted-OAuth-Scopes: public_repo, repo, captured), and only
		// repo for a repository that isn't public (argScopes).
		"Mutation.createRepository": repoScopes,
		// believed (card 073): as REST's PATCH writes, repo or public_repo
		// for a repository and admin:org for an organisation.
		"Mutation.updateRepository":                                       repoScopes,
		"Mutation.archiveRepository":                                      repoScopes,
		"Mutation.unarchiveRepository":                                    repoScopes,
		"Mutation.updateRepositoryWebCommitSignoffSetting":                repoScopes,
		"Mutation.updateOrganizationWebCommitSignoffSetting":              {scopeAdminOrg},
		"Mutation.updateOrganizationAllowPrivateRepositoryForkingSetting": {scopeAdminOrg},
		// believed (card 074): what REST's replace-all-topics accepts.
		"Mutation.updateTopics": repoScopes,
		// Captured (org-writes-graphql 032): admin:org alone; a write:org
		// token is refused.
		"Mutation.removeOutsideCollaborator": {scopeAdminOrg},
		// believed (card 077): what REST's team writes accept, the
		// repository permission's (captured) and a team edit's.
		"Mutation.updateTeamsRepository":      teamScopes,
		"Mutation.updateTeamReviewAssignment": {scopeAdminOrg, scopeRepo},
		// believed (card 079): REST's star and follow writes'
		// (optable). updateSubscription's notifications alone
		// is captured (org-writes-graphql 027): a repo token is refused.
		"Mutation.addStar":              repoScopes,
		"Mutation.removeStar":           repoScopes,
		"Mutation.updateSubscription":   {"notifications"},
		"Mutation.followUser":           followScopes,
		"Mutation.unfollowUser":         followScopes,
		"Mutation.followOrganization":   followScopes,
		"Mutation.unfollowOrganization": followScopes,
		// believed (card 080): GitHub's docs on user status ask for the
		// user scope, as REST's profile writes.
		"Mutation.changeUserStatus": {scopeUser},
		// believed (card 085): what REST's
		// teams/list-pending-invitations-in-org accepts.
		"Team.invitations": teamScopes,
		// Card 090: createIssueType's recorded INSUFFICIENT_SCOPES (bravo,
		// issues-graphql) names admin:org and user; update and delete are
		// believed the same.
		"Mutation.createIssueType": issueTypeScopes,
		"Mutation.updateIssueType": issueTypeScopes,
		"Mutation.deleteIssueType": issueTypeScopes,
		// believed (card 090's review): what REST's orgs/list-issue-types
		// accepts (X-Accepted-OAuth-Scopes, captured), as Team.invitations
		// mirrors REST's.
		"Organization.issueTypes": issueTypeReadScopes,
		// Card 107: the ref mutations, repo as REST's ref writes (believed).
		"Mutation.createRef":  repoScopes,
		"Mutation.updateRef":  repoScopes,
		"Mutation.updateRefs": repoScopes,
		"Mutation.deleteRef":  repoScopes,
		// Card 143: a user's check writes, a suite's rerequest and the
		// preferences, as REST's (believed: they check repo or public_repo
		// for a user). Creating or updating a run or a suite is an App's
		// alone, and an App has no scopes.
		"Mutation.rerequestCheckSuite":         repoScopes,
		"Mutation.updateCheckSuitePreferences": repoScopes,
		// Card 370: the deployment mutations, as REST's deployment writes,
		// whose descriptions name repo or repo_deployment (believed).
		"Mutation.createDeployment":       deploymentScopes,
		"Mutation.createDeploymentStatus": deploymentScopes,
		"Mutation.deleteDeployment":       deploymentScopes,
		// Card 375: the environment mutations, repo as REST's environment
		// writes (believed).
		"Mutation.createEnvironment": {scopeRepo},
		"Mutation.updateEnvironment": {scopeRepo},
		"Mutation.deleteEnvironment": {scopeRepo},
		// Card 177: a repository's rules, as its other settings (believed:
		// REST's protection writes send an empty X-Accepted-OAuth-Scopes).
		"Mutation.createBranchProtectionRule": repoScopes,
		"Mutation.updateBranchProtectionRule": repoScopes,
		"Mutation.deleteBranchProtectionRule": repoScopes,
		// Card 233: its rulesets, the same (believed).
		"Mutation.createRepositoryRuleset": repoScopes,
		"Mutation.updateRepositoryRuleset": repoScopes,
		"Mutation.deleteRepositoryRuleset": repoScopes,
	}
	return withScopes(m, issueMutationScopes(), issueLinkAndDraftScopes(), projectFieldScopes())
}

func issueMutationScopes() map[string][]orgdomain.Scope {
	return map[string][]orgdomain.Scope{
		// Card 092: the issue mutations, repo or public_repo, as REST's
		// issue writes (believed: createIssue's X-Accepted-OAuth-Scopes was
		// repo, captured, to a token holding it).
		"Mutation.createIssue":            repoScopes,
		"Mutation.updateIssue":            repoScopes,
		"Mutation.closeIssue":             repoScopes,
		"Mutation.reopenIssue":            repoScopes,
		"Mutation.unmarkIssueAsDuplicate": repoScopes,
		"Mutation.lockLockable":           repoScopes,
		"Mutation.unlockLockable":         repoScopes,
		"Mutation.updateIssueIssueType":   repoScopes,
		"Mutation.deleteIssue":            repoScopes,
		"Mutation.transferIssue":          repoScopes,
		// Card 095: the label mutations, as the issue ones (believed).
		"Mutation.createLabel":               repoScopes,
		"Mutation.updateLabel":               repoScopes,
		"Mutation.deleteLabel":               repoScopes,
		"Mutation.addLabelsToLabelable":      repoScopes,
		"Mutation.removeLabelsFromLabelable": repoScopes,
		"Mutation.clearLabelsFromLabelable":  repoScopes,
		// Card 096: the assignee and reaction mutations, as the issue ones
		// (believed).
		"Mutation.addAssigneesToAssignable":      repoScopes,
		"Mutation.removeAssigneesFromAssignable": repoScopes,
		"Mutation.replaceActorsForAssignable":    repoScopes,
		"Mutation.addReaction":                   repoScopes,
		"Mutation.removeReaction":                repoScopes,
	}
}

// withScopes is m with the gates of more added.
func withScopes(m map[string][]orgdomain.Scope, more ...map[string][]orgdomain.Scope) map[string][]orgdomain.Scope {
	for _, gates := range more {
		maps.Copy(m, gates)
	}
	return m
}

// issueLinkAndDraftScopes are card 097's issue link mutations, the pull
// request draft pair, card 122's review mutations and card 123's lifecycle
// and review request mutations; they need what issue
// writes do (believed).
func issueLinkAndDraftScopes() map[string][]orgdomain.Scope {
	return map[string][]orgdomain.Scope{
		"Mutation.convertPullRequestToDraft":       repoScopes,
		"Mutation.markPullRequestReadyForReview":   repoScopes,
		"Mutation.addSubIssue":                     repoScopes,
		"Mutation.removeSubIssue":                  repoScopes,
		"Mutation.reprioritizeSubIssue":            repoScopes,
		"Mutation.addBlockedBy":                    repoScopes,
		"Mutation.removeBlockedBy":                 repoScopes,
		"Mutation.pinIssue":                        repoScopes,
		"Mutation.unpinIssue":                      repoScopes,
		"Mutation.addPullRequestReview":            repoScopes,
		"Mutation.submitPullRequestReview":         repoScopes,
		"Mutation.deletePullRequestReview":         repoScopes,
		"Mutation.dismissPullRequestReview":        repoScopes,
		"Mutation.updatePullRequestReview":         repoScopes,
		"Mutation.addPullRequestReviewThread":      repoScopes,
		"Mutation.addPullRequestReviewThreadReply": repoScopes,
		"Mutation.addPullRequestReviewComment":     repoScopes,
		"Mutation.createPullRequest":               repoScopes,
		"Mutation.updatePullRequest":               repoScopes,
		"Mutation.closePullRequest":                repoScopes,
		"Mutation.reopenPullRequest":               repoScopes,
		"Mutation.requestReviews":                  repoScopes,
		"Mutation.requestReviewsByLogin":           repoScopes,
		"Mutation.rerequestReviews":                repoScopes,
		"Mutation.mergePullRequest":                repoScopes,
		"Mutation.updatePullRequestBranch":         repoScopes,
		"Mutation.revertPullRequest":               repoScopes,
		"Mutation.enablePullRequestAutoMerge":      repoScopes,
		// Card 125: resolve and unresolve captured (x-accepted-oauth-scopes:
		// repo, pr-bumps 287 and 295); the rest believed alike.
		"Mutation.resolveReviewThread":            repoScopes,
		"Mutation.unresolveReviewThread":          repoScopes,
		"Mutation.updatePullRequestReviewComment": repoScopes,
		"Mutation.deletePullRequestReviewComment": repoScopes,
		"Mutation.markFileAsViewed":               repoScopes,
		"Mutation.unmarkFileAsViewed":             repoScopes,
		"Mutation.archivePullRequest":             repoScopes,
		"Mutation.unarchivePullRequest":           repoScopes,
		"Mutation.disablePullRequestAutoMerge":    repoScopes,
	}
}

// argScopes narrows what a field needs by its arguments, resolved against
// the operation's variables. createRepository needs repo for a repository
// that isn't public, as REST's create does (believed: public_repo reaches
// public repositories only), so a public_repo token asking for a private
// one gets the same INSUFFICIENT_SCOPES, naming repo alone.
func argScopes(coord string, f *ast.Field, vars map[string]any, need []orgdomain.Scope) []orgdomain.Scope {
	if coord != "Mutation.createRepository" {
		return need
	}
	if input, ok := f.ArgumentMap(vars)["input"].(map[string]any); ok && input["visibility"] != "PUBLIC" {
		return []orgdomain.Scope{"repo"}
	}
	return need
}

// setScopeHeaders adds GitHub's OAuth headers for a user's token. /graphql
// accepts repo, whatever the query (captured on every GraphQL answer).
func setScopeHeaders(h http.Header, c auth.Credential) {
	if !c.OAuth {
		return
	}
	h.Set("X-OAuth-Scopes", strings.Join(c.Scopes, ", ")) //nolint:canonicalheader // GitHub's spelling, as it sends it
	h.Set("X-Accepted-OAuth-Scopes", "repo")              //nolint:canonicalheader // GitHub's spelling
	if c.ClientID != "" {
		h.Set("X-OAuth-Client-Id", c.ClientID) //nolint:canonicalheader // GitHub's spelling
	}
}

// scopeErrors checks the operation against the token's scopes before it
// runs, as GitHub does (captured): a query that selects a field its token
// can't reach gets one INSUFFICIENT_SCOPES error for each place the document
// selects one (viewer { email } user { email } is two), in document order,
// with no path and no data at all, even beside fields it could read. The
// check is by the type a selection is written on, so a
// fragment on its own type (viewer { ...on User { email } }) is checked, but
// one that narrows an interface or union (repositoryOwner { ... on User {
// email } }, node(id:)) is not, and GitHub resolves the field. Believed: that
// everything under such a fragment goes unchecked, not just its own fields.
//
// An App's bot has no scopes to check (it has permissions, not modelled).
func scopeErrors(oc *gqlgen.OperationContext, c auth.Credential) gqlerror.List {
	if !c.OAuth {
		return nil
	}
	gated := fieldScopes()
	var errs gqlerror.List
	var walk func(set ast.SelectionSet)
	walk = func(set ast.SelectionSet) {
		for _, sel := range set {
			switch s := sel.(type) {
			case *ast.Field:
				if s.ObjectDefinition != nil {
					coord := s.ObjectDefinition.Name + "." + s.Name
					if need, ok := gated[coord]; ok {
						if need = argScopes(coord, s, oc.Variables, need); !granted(c.Scopes, need) {
							errs = append(errs, insufficientScopes(s, need, c.Scopes))
						}
					}
				}
				walk(s.SelectionSet)
			case *ast.InlineFragment:
				if concrete(s.ObjectDefinition) {
					walk(s.SelectionSet)
				}
			case *ast.FragmentSpread:
				if concrete(s.ObjectDefinition) && s.Definition != nil {
					walk(s.Definition.SelectionSet)
				}
			}
		}
	}
	walk(oc.Operation.SelectionSet)
	return errs
}

// scopeGate checks the token's scopes from inside a resolver, for an object
// that scopeErrors can miss: one reached only through node(id:) or under a
// fragment narrowing an abstract type (OrganizationInvitation,
// RepositoryInvitation, Team.invitations; card 085's review). It answers
// GitHub's INSUFFICIENT_SCOPES for the field being resolved, as a field
// error with the rest of the data. Believed, all of it: GitHub resolved
// User.email under such a fragment (captured), so whether it checks these
// at all is unknown; the twin refuses rather than show what REST asks a
// scope for.
func scopeGate(ctx context.Context, need []orgdomain.Scope) error {
	c := auth.CredentialFrom(ctx)
	if !c.OAuth || granted(c.Scopes, need) {
		return nil
	}
	f := &ast.Field{Name: "node"}
	if fc := gqlgen.GetFieldContext(ctx); fc != nil && fc.Field.Field != nil {
		f = fc.Field.Field
	}
	return insufficientScopes(f, need, c.Scopes)
}

func concrete(d *ast.Definition) bool { return d != nil && d.Kind == ast.Object }

func granted(have []string, need []orgdomain.Scope) bool {
	for _, s := range need {
		if orgdomain.Grants(have, s) {
			return true
		}
	}
	return false
}

// insufficientScopes is GitHub's error, word for word (captured).
func insufficientScopes(f *ast.Field, need []orgdomain.Scope, have []string) *gqlerror.Error {
	var loc []gqlerror.Location
	if f.Position != nil {
		loc = []gqlerror.Location{{Line: f.Position.Line, Column: f.Position.Column}}
	}
	return &gqlerror.Error{
		Message: fmt.Sprintf("Your token has not been granted the required scopes to execute this query. "+
			"The '%s' field requires one of the following scopes: [%s], but your token has only been granted the: [%s] scopes. "+
			"Please modify your token's scopes at: https://github.com/settings/tokens.",
			f.Name, quoted(need), quoted(have)),
		Locations:  loc,
		Extensions: map[string]any{extType: typeInsufficientScopes},
	}
}

func quoted[S ~string](list []S) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = "'" + string(s) + "'"
	}
	return strings.Join(q, ", ")
}
