package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// silent are the event types that cause none of the webhook events the twin
// serves, each with why. Believed, from the list on GitHub's "Webhook events
// and payloads" (docs/webhooks.md, [S1]). One whose reason names another
// webhook event moves to that event's family when the twin serves it.
func silent() map[eventlog.Type]string { //nolint:funlen // a table
	const outside = "announced by an event Apps can't subscribe to here yet: "
	out := map[eventlog.Type]string{}
	for _, g := range []struct {
		reason string
		types  []eventlog.Type
	}{
		{outside + "`issues`", []eventlog.Type{
			prdomain.TypeIssueOpened,
			prdomain.TypeIssueEdited,
			prdomain.TypeIssueClosed,
			prdomain.TypeIssueReopened,
			prdomain.TypeIssueDeleted,
			prdomain.TypeIssueTransferred,
			prdomain.TypeIssueTypeChanged,
			prdomain.TypeIssueReasonChanged,
			prdomain.TypeIssuePinned,
			prdomain.TypeIssueUnpinned,
		}},
		{outside + "`sub_issues`", []eventlog.Type{
			prdomain.TypeSubIssueAdded,
			prdomain.TypeSubIssueRemoved,
			prdomain.TypeSubIssueReprioritized,
		}},
		{outside + "`issue_dependencies`", []eventlog.Type{
			prdomain.TypeBlockedByAdded,
			prdomain.TypeBlockedByRemoved,
		}},
		{outside + "`label`", []eventlog.Type{
			prdomain.TypeLabelCreated,
			prdomain.TypeLabelChanged,
		}},
		{outside + "`milestone`", []eventlog.Type{
			prdomain.TypeMilestoneCreated,
			prdomain.TypeMilestoneChanged,
		}},
		{outside + "`repository`", []eventlog.Type{
			orgdomain.TypeRepoSettingsChanged,
			orgdomain.TypeRepoTopicsReplaced,
			orgdomain.TypeRepoArchived,
			orgdomain.TypeRepoUnarchived,
			orgdomain.TypeRepoVisibilityChanged,
		}},
		{outside + "`repository_ruleset`", []eventlog.Type{
			prdomain.TypeRepositoryRulesetCreated,
			prdomain.TypeRepositoryRulesetEdited,
			prdomain.TypeRepositoryRulesetDeleted,
		}},
		{outside + "`star`", []eventlog.Type{
			orgdomain.TypeRepoStarred,
			orgdomain.TypeRepoUnstarred,
		}},
		{outside + "`member`", []eventlog.Type{
			orgdomain.TypeCollaboratorAdded,
			orgdomain.TypeCollaboratorRemoved,
			orgdomain.TypeCollaboratorPermissionChanged,
			orgdomain.TypeCollaboratorInvitationAccepted,
			orgdomain.TypeOutsideCollaboratorRemoved,
		}},
		{outside + "`organization`", []eventlog.Type{
			orgdomain.TypeMemberInvited,
			orgdomain.TypeInvitationAccepted,
			orgdomain.TypeMemberRemoved,
			orgdomain.TypeMemberRoleChanged,
			orgdomain.TypeMemberConvertedToOutsideCollaborator,
			orgdomain.TypeOrgInvitationCancelled,
		}},
		{outside + "`membership`", []eventlog.Type{
			orgdomain.TypeTeamMemberAdded,
			orgdomain.TypeTeamMemberRemoved,
		}},
		{outside + "`team`", []eventlog.Type{
			orgdomain.TypeTeamCreated,
			orgdomain.TypeTeamChanged,
			orgdomain.TypeTeamDeleted,
			orgdomain.TypeTeamRepoAdded,
			orgdomain.TypeTeamRepoRemoved,
			orgdomain.TypeTeamsRepoGranted,
		}},
		{outside + "`org_block`", []eventlog.Type{
			orgdomain.TypeUserBlocked,
			orgdomain.TypeUserUnblocked,
		}},
		{"whether a dist-tag moved or removed sends `registry_package`'s `updated` isn't documented (open question K17 in docs/packages.md)", []eventlog.Type{
			pkgdomain.TypeNPMTagSet,
			pkgdomain.TypeNPMTagRemoved,
		}},
		{"a pending review is seen by its author alone; its comments are announced when it is submitted", []eventlog.Type{
			prdomain.TypeReviewStarted,
			prdomain.TypeReviewDeleted,
			prdomain.TypeReviewCommentDrafted,
		}},
		{"an App hears of new permissions as each installation accepts them", []eventlog.Type{
			orgdomain.TypeAppPermissionsChanged,
		}},
		{"an object no ref reaches yet", []eventlog.Type{
			prdomain.TypeBlobCreated,
			prdomain.TypeTreeCreated,
			prdomain.TypeCommitCreated,
			prdomain.TypeTagCreated,
		}},
		{"GitHub documents no webhook for it", []eventlog.Type{
			prdomain.TypeReactionAdded,
			prdomain.TypeReactionRemoved,
			prdomain.TypeCommentMinimized,
			prdomain.TypeCommentUnminimized,
			prdomain.TypePRFileViewed,
			prdomain.TypePRFileUnviewed,
			prdomain.TypeIssueSubscriptionSet,
			orgdomain.TypeRepoSubscriptionSet,
			prdomain.TypeCheckSuitePreferencesSet,
			orgdomain.TypeCollaboratorInvited,
			orgdomain.TypeCollaboratorInvitationChanged,
			orgdomain.TypeCollaboratorInvitationDeclined,
			orgdomain.TypeCollaboratorInvitationRemoved,
			orgdomain.TypeMembershipConcealed,
			orgdomain.TypeMembershipPublicised,
			orgdomain.TypeOrgCreated,
			orgdomain.TypeOrgPlanSet,
			orgdomain.TypeOrgProfileChanged,
			orgdomain.TypeOrgSettingChanged,
			orgdomain.TypeTeamReviewAssignmentChanged,
			orgdomain.TypeIssueTypeCreated,
			orgdomain.TypeIssueTypeUpdated,
			orgdomain.TypeIssueTypeDeleted,
			orgdomain.TypeTokenIssued,
			orgdomain.TypeTokenRevoked,
			orgdomain.TypeSSHKeyAdded,
			orgdomain.TypeSSHKeyRemoved,
			orgdomain.TypeSocialAccountAdded,
			orgdomain.TypeSocialAccountRemoved,
			orgdomain.TypeUserCreated,
			orgdomain.TypeUserEmailSet,
			orgdomain.TypeUserEmailVisibilitySet,
			orgdomain.TypeUserFlagged,
			orgdomain.TypeUserFollowed,
			orgdomain.TypeUserUnfollowed,
			orgdomain.TypeUserProfileChanged,
			orgdomain.TypeUserStatusChanged,
			orgdomain.TypeUserTwoFactorSet,
			pkgdomain.TypePackageLinked,
			pkgdomain.TypePackageUnlinked,
			pkgdomain.TypePackageVisibilityChanged,
			pkgdomain.TypePackageAccessGranted,
			pkgdomain.TypePackageAccessRemoved,
			pkgdomain.TypePackageInheritanceChanged,
			pkgdomain.TypeOrgPackageSettingsChanged,
			pkgdomain.TypePackageDeleted, // a package is only `published` or `updated`
			pkgdomain.TypePackageRestored,
			pkgdomain.TypePackageVersionDeleted,
			pkgdomain.TypePackageVersionRestored,
		}},
		{"the harness's own, nothing on GitHub", []eventlog.Type{
			faultdomain.TypeFaultScripted,
			faultdomain.TypeFaultsCleared,
			consistdomain.TypeConsistencySet,
			orgdomain.TypeInvitationLimitsSet,
			pkgdomain.TypePackageDownloadsRecorded,
		}},
		{"what an App answered to a delivery: GitHub keeps it in the deliveries API and announces it to nobody", []eventlog.Type{
			hookdomain.TypeDeliveryAttempted,
		}},
		{"it makes a delivery of its own, of the event it names, and is announced to nobody", []eventlog.Type{
			hookdomain.TypeRedeliveryRequested,
		}},
	} {
		for _, typ := range g.types {
			out[typ] = g.reason
		}
	}
	return out
}
