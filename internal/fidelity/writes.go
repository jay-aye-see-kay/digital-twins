package fidelity

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"
)

// ErrWriteEffects means the table of what the twin's write operations cause
// disagrees with the operations the twin implements.
var ErrWriteEffects = errors.New("write effects")

// WriteEffects names, for each write operation the twin implements, the event
// types its handler appends. The key is the REST operation as operations.txt
// lists it ("issues/create-comment") or the GraphQL mutation as fields.txt
// does ("Mutation.addComment"). It is how the replay and the lab share the
// work (docs/fidelity.md#writes): the replay sends every recorded write, and
// the lab leaves out an act when all its events are claimed by operations
// sent in the recording. Shared review submissions additionally require the
// act's source operation to claim them (see lab/review_sources.go).
//
// A card that implements a write operation adds its line. TestWriteEffects
// fails if an implemented write has no line, or a line has no implemented write.
var WriteEffects = map[string][]eventlog.Type{ //nolint:gochecknoglobals // the table a card edits to implement a write; read-only at run time
	// Card 072: repository create and delete.
	"repos/create-in-org":                 {orgdomain.TypeRepoCreated},
	"repos/create-for-authenticated-user": {orgdomain.TypeRepoCreated},
	"repos/delete":                        {orgdomain.TypeRepoDeleted},
	"Mutation.createRepository":           {orgdomain.TypeRepoCreated},
	// Card 075: collaborators and repository invitations. Adding a
	// collaborator invites, grants or changes a grant, by where the user
	// stands.
	"repos/add-collaborator": {
		orgdomain.TypeCollaboratorInvited, orgdomain.TypeCollaboratorAdded, orgdomain.TypeCollaboratorPermissionChanged,
	},
	"repos/remove-collaborator":                       {orgdomain.TypeCollaboratorRemoved},
	"repos/update-invitation":                         {orgdomain.TypeCollaboratorInvitationChanged},
	"repos/delete-invitation":                         {orgdomain.TypeCollaboratorInvitationRemoved},
	"repos/accept-invitation-for-authenticated-user":  {orgdomain.TypeCollaboratorInvitationAccepted},
	"repos/decline-invitation-for-authenticated-user": {orgdomain.TypeCollaboratorInvitationDeclined},
	// Card 078: blocks, an organisation's and the viewer's.
	"orgs/block-user":   {orgdomain.TypeUserBlocked},
	"orgs/unblock-user": {orgdomain.TypeUserUnblocked},
	"users/block":       {orgdomain.TypeUserBlocked},
	"users/unblock":     {orgdomain.TypeUserUnblocked},

	// Card 079: the viewer's stars, subscriptions and follows.
	"activity/star-repo-for-authenticated-user":   {orgdomain.TypeRepoStarred},
	"activity/unstar-repo-for-authenticated-user": {orgdomain.TypeRepoUnstarred},
	"activity/set-repo-subscription":              {orgdomain.TypeRepoSubscriptionSet},
	"activity/delete-repo-subscription":           {orgdomain.TypeRepoSubscriptionSet},
	"users/follow":                                {orgdomain.TypeUserFollowed},
	"users/unfollow":                              {orgdomain.TypeUserUnfollowed},
	"Mutation.addStar":                            {orgdomain.TypeRepoStarred},
	"Mutation.removeStar":                         {orgdomain.TypeRepoUnstarred},
	// Card 101: updateSubscription watches a repository or an issue's
	// thread, whichever its ID names.
	"Mutation.updateSubscription":   {orgdomain.TypeRepoSubscriptionSet, prdomain.TypeIssueSubscriptionSet},
	"Mutation.followUser":           {orgdomain.TypeUserFollowed},
	"Mutation.unfollowUser":         {orgdomain.TypeUserUnfollowed},
	"Mutation.followOrganization":   {orgdomain.TypeUserFollowed},
	"Mutation.unfollowOrganization": {orgdomain.TypeUserUnfollowed},

	// Card 081: an App's installation tokens, made with its JWT and revoked
	// by themselves.
	"apps/create-installation-access-token": {orgdomain.TypeTokenIssued},
	"apps/revoke-installation-access-token": {orgdomain.TypeTokenRevoked},

	// Card 073: repository and organisation settings.
	"repos/update":                                                    {orgdomain.TypeRepoSettingsChanged, orgdomain.TypeRepoVisibilityChanged, orgdomain.TypeRepoArchived, orgdomain.TypeRepoUnarchived},
	"orgs/update":                                                     {orgdomain.TypeOrgProfileChanged, orgdomain.TypeOrgSettingChanged},
	"Mutation.updateRepository":                                       {orgdomain.TypeRepoSettingsChanged},
	"Mutation.archiveRepository":                                      {orgdomain.TypeRepoArchived},
	"Mutation.unarchiveRepository":                                    {orgdomain.TypeRepoUnarchived},
	"Mutation.updateRepositoryWebCommitSignoffSetting":                {orgdomain.TypeRepoSettingsChanged},
	"Mutation.updateOrganizationWebCommitSignoffSetting":              {orgdomain.TypeOrgSettingChanged},
	"Mutation.updateOrganizationAllowPrivateRepositoryForkingSetting": {orgdomain.TypeOrgSettingChanged},

	// Card 076: organisation membership and invitations. set-membership
	// invites a non-member or changes a member's role; remove-membership
	// removes a member or cancels an invitee's invitation.
	"orgs/create-invitation":                               {orgdomain.TypeMemberInvited},
	"orgs/cancel-invitation":                               {orgdomain.TypeOrgInvitationCancelled},
	"orgs/set-membership-for-user":                         {orgdomain.TypeMemberInvited, orgdomain.TypeMemberRoleChanged},
	"orgs/remove-membership-for-user":                      {orgdomain.TypeMemberRemoved},
	"orgs/remove-member":                                   {orgdomain.TypeMemberRemoved},
	"orgs/update-membership-for-authenticated-user":        {orgdomain.TypeInvitationAccepted},
	"orgs/set-public-membership-for-authenticated-user":    {orgdomain.TypeMembershipPublicised},
	"orgs/remove-public-membership-for-authenticated-user": {orgdomain.TypeMembershipConcealed},
	"orgs/remove-outside-collaborator":                     {orgdomain.TypeOutsideCollaboratorRemoved},
	"orgs/convert-member-to-outside-collaborator":          {orgdomain.TypeMemberConvertedToOutsideCollaborator},
	"Mutation.removeOutsideCollaborator":                   {orgdomain.TypeOutsideCollaboratorRemoved},

	// Card 077: teams. Adding a member adds an organisation member, or
	// invites a non-member with the team.
	"teams/create":        {orgdomain.TypeTeamCreated},
	"teams/update-in-org": {orgdomain.TypeTeamChanged},
	"teams/delete-in-org": {orgdomain.TypeTeamDeleted},
	"teams/add-or-update-membership-for-user-in-org": {orgdomain.TypeTeamMemberAdded, orgdomain.TypeMemberInvited},
	"teams/remove-membership-for-user-in-org":        {orgdomain.TypeTeamMemberRemoved},
	"teams/add-or-update-repo-permissions-in-org":    {orgdomain.TypeTeamRepoAdded},
	"teams/remove-repo-in-org":                       {orgdomain.TypeTeamRepoRemoved},
	"Mutation.updateTeamsRepository":                 {orgdomain.TypeTeamsRepoGranted},
	"Mutation.updateTeamReviewAssignment":            {orgdomain.TypeTeamReviewAssignmentChanged},

	// Card 074: topics.
	"repos/replace-all-topics": {orgdomain.TypeRepoTopicsReplaced},
	"Mutation.updateTopics":    {orgdomain.TypeRepoTopicsReplaced},

	// Card 080: the viewer's profile, email visibility, keys, social
	// accounts and status.
	"users/update-authenticated":                                {orgdomain.TypeUserProfileChanged},
	"users/set-primary-email-visibility-for-authenticated-user": {orgdomain.TypeUserEmailVisibilitySet},
	"users/create-public-ssh-key-for-authenticated-user":        {orgdomain.TypeSSHKeyAdded},
	"users/delete-public-ssh-key-for-authenticated-user":        {orgdomain.TypeSSHKeyRemoved},
	"users/create-ssh-signing-key-for-authenticated-user":       {orgdomain.TypeSSHKeyAdded},
	"users/delete-ssh-signing-key-for-authenticated-user":       {orgdomain.TypeSSHKeyRemoved},
	"users/add-social-account-for-authenticated-user":           {orgdomain.TypeSocialAccountAdded},
	"users/delete-social-account-for-authenticated-user":        {orgdomain.TypeSocialAccountRemoved},
	"Mutation.changeUserStatus":                                 {orgdomain.TypeUserStatusChanged},

	// Card 090: an organisation's issue types. No lab act told one (the
	// twin had no event for them), so the issue captures' writes now
	// make them.
	"orgs/create-issue-type":   {orgdomain.TypeIssueTypeCreated},
	"orgs/update-issue-type":   {orgdomain.TypeIssueTypeUpdated},
	"orgs/delete-issue-type":   {orgdomain.TypeIssueTypeDeleted},
	"Mutation.createIssueType": {orgdomain.TypeIssueTypeCreated},
	"Mutation.updateIssueType": {orgdomain.TypeIssueTypeUpdated},
	"Mutation.deleteIssueType": {orgdomain.TypeIssueTypeDeleted},

	// Card 091: an issue's create, update and lock over REST. The update
	// also labels, assigns and edits, closes and reopens a pull request, but
	// the lab tells those through writes the twin doesn't make yet
	// (issues/add-labels, issues/add-assignees, pulls/update), whose acts
	// would be left out of the replay if their types were claimed here; so
	// the update claims only the types no other write's act makes. The
	// create's new labels are the same (label_created is labels' own).
	"issues/create": {prdomain.TypeIssueOpened},
	"issues/update": {
		prdomain.TypeIssueEdited, prdomain.TypeIssueClosed, prdomain.TypeIssueReopened, prdomain.TypeIssueReasonChanged,
		prdomain.TypeIssueTypeChanged, prdomain.TypeIssueMilestoned, prdomain.TypeIssueDemilestoned,
	},
	"issues/lock":   {prdomain.TypeIssueLocked},
	"issues/unlock": {prdomain.TypeIssueUnlocked},
	// Card 092: the issue mutations. updateIssue appends one event per
	// cause its input sets.
	"Mutation.createIssue": {prdomain.TypeIssueOpened},
	"Mutation.updateIssue": {
		prdomain.TypeIssueEdited, prdomain.TypeIssueLabeled, prdomain.TypeIssueUnlabeled, prdomain.TypeIssueAssigned,
		prdomain.TypeIssueUnassigned, prdomain.TypeIssueMilestoned, prdomain.TypeIssueDemilestoned, prdomain.TypeIssueClosed,
		prdomain.TypeIssueReopened, prdomain.TypeIssueTypeChanged,
	},
	"Mutation.closeIssue":             {prdomain.TypeIssueClosed, prdomain.TypeIssueReasonChanged},
	"Mutation.reopenIssue":            {prdomain.TypeIssueReopened},
	"Mutation.unmarkIssueAsDuplicate": {prdomain.TypeIssueReasonChanged},
	"Mutation.lockLockable":           {prdomain.TypeIssueLocked},
	"Mutation.unlockLockable":         {prdomain.TypeIssueUnlocked},
	"Mutation.updateIssueIssueType":   {prdomain.TypeIssueTypeChanged},
	"Mutation.deleteIssue":            {prdomain.TypeIssueDeleted},
	"Mutation.transferIssue":          {prdomain.TypeIssueTransferred},

	// Card 094: an issue comment posted, edited, deleted, pinned, unpinned,
	// minimized and shown again, over REST and GraphQL.
	"issues/create-comment":       {prdomain.TypeIssueCommentPosted},
	"issues/update-comment":       {prdomain.TypeIssueCommentEdited},
	"issues/delete-comment":       {prdomain.TypeIssueCommentDeleted},
	"issues/pin-comment":          {prdomain.TypeIssueCommentPinned},
	"issues/unpin-comment":        {prdomain.TypeIssueCommentUnpinned},
	"Mutation.addComment":         {prdomain.TypeIssueCommentPosted},
	"Mutation.updateIssueComment": {prdomain.TypeIssueCommentEdited},
	"Mutation.deleteIssueComment": {prdomain.TypeIssueCommentDeleted},
	"Mutation.pinIssueComment":    {prdomain.TypeIssueCommentPinned},
	"Mutation.unpinIssueComment":  {prdomain.TypeIssueCommentUnpinned},
	"Mutation.minimizeComment":    {prdomain.TypeCommentMinimized},
	"Mutation.unminimizeComment":  {prdomain.TypeCommentUnminimized},

	// Card 095: a repository's labels and milestones, and an issue's labels,
	// over REST. add-labels and set-labels also make the labels the
	// repository lacks (as an issue's create does).
	"issues/create-label":      {prdomain.TypeLabelCreated},
	"issues/update-label":      {prdomain.TypeLabelChanged},
	"issues/delete-label":      {prdomain.TypeLabelDeleted},
	"issues/add-labels":        {prdomain.TypeLabelCreated, prdomain.TypeIssueLabeled},
	"issues/set-labels":        {prdomain.TypeLabelCreated, prdomain.TypeIssueLabeled, prdomain.TypeIssueUnlabeled},
	"issues/remove-label":      {prdomain.TypeIssueUnlabeled},
	"issues/remove-all-labels": {prdomain.TypeIssueUnlabeled},
	"issues/create-milestone":  {prdomain.TypeMilestoneCreated, prdomain.TypeMilestoneChanged},
	"issues/update-milestone":  {prdomain.TypeMilestoneChanged},
	"issues/delete-milestone":  {prdomain.TypeMilestoneDeleted},
	// The mutations: addLabelsToLabelable and the others make the issue
	// facets' events.
	"Mutation.createLabel":               {prdomain.TypeLabelCreated},
	"Mutation.updateLabel":               {prdomain.TypeLabelChanged},
	"Mutation.deleteLabel":               {prdomain.TypeLabelDeleted},
	"Mutation.addLabelsToLabelable":      {prdomain.TypeIssueLabeled},
	"Mutation.removeLabelsFromLabelable": {prdomain.TypeIssueUnlabeled},
	"Mutation.clearLabelsFromLabelable":  {prdomain.TypeIssueUnlabeled},

	// Card 096: an issue's or pull request's assignees and its reactions and
	// its comments', over REST and GraphQL. The mutations' reactions also
	// reach a review's and a review comment's (addReaction on a review,
	// pr-bumps 327), which claims the type for the whole of that capture.
	"issues/add-assignees":               {prdomain.TypeIssueAssigned},
	"issues/remove-assignees":            {prdomain.TypeIssueUnassigned},
	"reactions/create-for-issue":         {prdomain.TypeReactionAdded},
	"reactions/create-for-issue-comment": {prdomain.TypeReactionAdded},
	"reactions/delete-for-issue":         {prdomain.TypeReactionRemoved},
	"reactions/delete-for-issue-comment": {prdomain.TypeReactionRemoved},
	// Pulled forward from milestone 4: the lab's review comment reaction
	// shares its event type with the others, so a replay that claimed the
	// type without these would lose its act (and shift every sequence
	// number after it).
	"reactions/create-for-pull-request-review-comment": {prdomain.TypeReactionAdded},
	"reactions/delete-for-pull-request-comment":        {prdomain.TypeReactionRemoved},
	"Mutation.addAssigneesToAssignable":                {prdomain.TypeIssueAssigned},
	"Mutation.removeAssigneesFromAssignable":           {prdomain.TypeIssueUnassigned},
	"Mutation.replaceActorsForAssignable":              {prdomain.TypeIssueAssigned, prdomain.TypeIssueUnassigned},
	"Mutation.addReaction":                             {prdomain.TypeReactionAdded},
	"Mutation.removeReaction":                          {prdomain.TypeReactionRemoved},

	// Card 097: an issue's sub-issues and dependencies over REST and
	// GraphQL, and pins (GraphQL only). The lab tells none of them.
	"issues/add-sub-issue":                {prdomain.TypeSubIssueAdded},
	"issues/remove-sub-issue":             {prdomain.TypeSubIssueRemoved},
	"issues/reprioritize-sub-issue":       {prdomain.TypeSubIssueReprioritized},
	"issues/add-blocked-by-dependency":    {prdomain.TypeBlockedByAdded},
	"issues/remove-dependency-blocked-by": {prdomain.TypeBlockedByRemoved},
	"Mutation.addSubIssue":                {prdomain.TypeSubIssueAdded},
	"Mutation.removeSubIssue":             {prdomain.TypeSubIssueRemoved},
	"Mutation.reprioritizeSubIssue":       {prdomain.TypeSubIssueReprioritized},
	"Mutation.addBlockedBy":               {prdomain.TypeBlockedByAdded},
	"Mutation.removeBlockedBy":            {prdomain.TypeBlockedByRemoved},
	"Mutation.pinIssue":                   {prdomain.TypeIssuePinned},
	"Mutation.unpinIssue":                 {prdomain.TypeIssueUnpinned},

	// Card 107: refs made, moved and deleted directly.
	"git/create-ref": {prdomain.TypeRefCreated},
	"git/update-ref": {prdomain.TypeRefUpdated},
	// A branch that heads only closed pull requests is a head_ref_deleted.
	"git/delete-ref":      {prdomain.TypeRefDeleted, prdomain.TypeHeadRefDeleted},
	"Mutation.createRef":  {prdomain.TypeRefCreated},
	"Mutation.updateRef":  {prdomain.TypeRefUpdated},
	"Mutation.updateRefs": {prdomain.TypeRefCreated, prdomain.TypeRefUpdated, prdomain.TypeRefDeleted},
	"Mutation.deleteRef":  {prdomain.TypeRefDeleted, prdomain.TypeHeadRefDeleted},

	// Card 108: git objects made directly.
	"git/create-blob":   {prdomain.TypeBlobCreated},
	"git/create-tree":   {prdomain.TypeTreeCreated},
	"git/create-commit": {prdomain.TypeCommitCreated},
	"git/create-tag":    {prdomain.TypeTagCreated},

	// Card 110: a branch renamed, and one merged into another.
	"repos/rename-branch": {prdomain.TypeBranchRenamed},
	"repos/merge":         {prdomain.TypeBranchesMerged},
	// Card 111: a contents write is one commit on a branch.
	"repos/create-or-update-file-contents": {prdomain.TypeFileCommitted},
	"repos/delete-file":                    {prdomain.TypeFileDeleted},
	"Mutation.mergeBranch":                 {prdomain.TypeBranchesMerged},
	"Mutation.createCommitOnBranch":        {prdomain.TypeBranchCommitted},
	// Card 112: a fork.
	"repos/create-fork":           {orgdomain.TypeRepoForked},
	"repos/create-using-template": {orgdomain.TypeRepoGenerated},

	// Milestone 4: a pull request edited, closed and reopened. The lab's
	// acts of these types are each a pulls/update PATCH in every recording
	// that sends one (pr-bumps, ties, edges, diffs, diff-lines, merge-gate,
	// push-lag, review-extras, review-decision, forks, graphql-shape).
	"pulls/update": {prdomain.TypePREdited, prdomain.TypePRClosed, prdomain.TypePRReopened},
	// A pull request opened: every lab act of the type in a recording that
	// sends one is one of its POSTs (graphql-shape's unrecorded earlier runs
	// are told in the setup chapter, which always stays).
	"pulls/create": {prdomain.TypePROpened},
	// The draft pair: every lab act of these types is pr-bumps' 117 and
	// 125, which send the mutations (no other chapter toggles a draft).
	"Mutation.convertPullRequestToDraft":     {prdomain.TypePRConvertedToDraft},
	"Mutation.markPullRequestReadyForReview": {prdomain.TypePRReadyForReview},
	// Review requests asked and taken back: pr-bumps' are alpha's POST and
	// DELETE for bravo; graphql-shape's POST asks bravo and a team together.
	"pulls/request-reviewers":          {prdomain.TypePRReviewRequested},
	"pulls/remove-requested-reviewers": {prdomain.TypePRReviewRequestRemoved},
	// A review asked again (card 127): no recording sends it; the type is
	// claimed already by pulls/request-reviewers.
	"pulls/rerequest-reviewers": {prdomain.TypePRReviewRequested},
	// A review created: submitted with an event, pending without one.
	// review_submitted is shared with replies, standalone comments and
	// pending submissions, so it claims only the acts lab/review_sources.go
	// attributes to pulls/create-review (claimed); every lab review_started
	// act is review-extras' two POSTs without an event (007 and 066).
	"pulls/create-review": {prdomain.TypeReviewSubmitted, prdomain.TypeReviewStarted},
	// A pending review submitted: review_submitted naming it, claimed only
	// for the acts lab/review_sources.go attributes to pulls/submit-review
	// (review-extras 024).
	"pulls/submit-review": {prdomain.TypeReviewSubmitted},
	// A review dismissed: every lab review_dismissed act in a recording that
	// sends one is its PUT (pr-bumps 351, review-decision 088, review-extras
	// 106); bump-timing's dismissal isn't replayed.
	"pulls/dismiss-review": {prdomain.TypeReviewDismissed},
	// A pending review deleted: the lab's one review_deleted act is
	// review-extras' DELETE (079), of the pending review 066 started.
	"pulls/delete-pending-review": {prdomain.TypeReviewDeleted},
	// A review comment on its own: review_submitted with one comment, claimed
	// only for the acts lab/review_sources.go attributes to
	// pulls/create-review-comment (review-extras 038 and 052).
	"pulls/create-review-comment": {prdomain.TypeReviewSubmitted},
	// A reply in a review comment's thread: review_submitted with one
	// comment answering it, claimed only for the acts lab/review_sources.go
	// attributes to pulls/create-reply-for-review-comment (pr-bumps 247;
	// bump-timing's 082 isn't replayed).
	"pulls/create-reply-for-review-comment": {prdomain.TypeReviewSubmitted},
	// Card 126: a review comment edited and deleted, and a review's body
	// edited. Each lab act of these types in a recording that sends the
	// operation is its request: review_comment_edited is pr-bumps' PATCH
	// (271), review_edited its PUT (279) and review_comment_deleted its
	// DELETE of alpha's reply (303); bump-timing's edit (117) isn't replayed.
	"pulls/update-review-comment": {prdomain.TypeReviewCommentEdited},
	"pulls/delete-review-comment": {prdomain.TypeReviewCommentDeleted},
	"pulls/update-review":         {prdomain.TypeReviewEdited},
	// Card 122: the review mutations, on the same events as REST's review
	// writes. No recording sends one, so they claim no lab act.
	"Mutation.addPullRequestReview":     {prdomain.TypeReviewSubmitted, prdomain.TypeReviewStarted},
	"Mutation.submitPullRequestReview":  {prdomain.TypeReviewSubmitted},
	"Mutation.deletePullRequestReview":  {prdomain.TypeReviewDeleted},
	"Mutation.dismissPullRequestReview": {prdomain.TypeReviewDismissed},
	"Mutation.updatePullRequestReview":  {prdomain.TypeReviewEdited},
	// Card 122b: a thread or reply added to a pending review.
	"Mutation.addPullRequestReviewThread":      {prdomain.TypeReviewStarted, prdomain.TypeReviewCommentDrafted},
	"Mutation.addPullRequestReviewThreadReply": {prdomain.TypeReviewSubmitted, prdomain.TypeReviewCommentDrafted},
	"Mutation.addPullRequestReviewComment":     {prdomain.TypeReviewSubmitted, prdomain.TypeReviewCommentDrafted},
	// Card 123: the lifecycle and review request mutations, on the events
	// REST's pulls/create, pulls/update and reviewer writes and updateIssue
	// append. No recording sends one, so they claim no lab act (each type is
	// claimed already by the REST operation or updateIssue).
	"Mutation.createPullRequest": {prdomain.TypePROpened},
	"Mutation.updatePullRequest": {
		prdomain.TypePREdited, prdomain.TypePRClosed, prdomain.TypePRReopened, prdomain.TypeIssueLabeled,
		prdomain.TypeIssueUnlabeled, prdomain.TypeIssueAssigned, prdomain.TypeIssueUnassigned,
		prdomain.TypeIssueMilestoned, prdomain.TypeIssueDemilestoned,
	},
	"Mutation.closePullRequest":      {prdomain.TypePRClosed},
	"Mutation.reopenPullRequest":     {prdomain.TypePRReopened},
	"Mutation.requestReviews":        {prdomain.TypePRReviewRequested, prdomain.TypePRReviewRequestRemoved},
	"Mutation.requestReviewsByLogin": {prdomain.TypePRReviewRequested, prdomain.TypePRReviewRequestRemoved},
	"Mutation.rerequestReviews":      {prdomain.TypePRReviewRequested},
	// Card 124: the merge mutations, on the events REST's pulls/merge and
	// pulls/update-branch append, and a revert's commit_reverted with the
	// pull request it opens. No recording sends one.
	// Card 133b: under delete_branch_on_merge a merge appends the head
	// branch's head_ref_deleted after it (no lab repository turns it on).
	"Mutation.mergePullRequest":        {prdomain.TypePRMerged, prdomain.TypeHeadRefDeleted},
	"Mutation.updatePullRequestBranch": {prdomain.TypeBranchesMerged},
	"Mutation.revertPullRequest":       {prdomain.TypeCommitReverted, prdomain.TypePROpened},
	// Card 125: thread resolution, review comment edits and deletes, and
	// files marked viewed. Every lab review_thread_resolved and
	// review_thread_unresolved act is a mutation's (no REST operation
	// resolves a thread): pr-bumps 287 and 295; bump-timing's 152 isn't
	// replayed. The review comment mutations' types are claimed also by REST
	// (pulls/update-review-comment, pulls/delete-review-comment, card 126);
	// no recording sends these mutations.
	"Mutation.resolveReviewThread":            {prdomain.TypeReviewThreadResolved},
	"Mutation.unresolveReviewThread":          {prdomain.TypeReviewThreadUnresolved},
	"Mutation.updatePullRequestReviewComment": {prdomain.TypeReviewCommentEdited},
	"Mutation.deletePullRequestReviewComment": {prdomain.TypeReviewCommentDeleted},
	"Mutation.markFileAsViewed":               {prdomain.TypePRFileViewed},
	"Mutation.unmarkFileAsViewed":             {prdomain.TypePRFileUnviewed},
	// A pull request merged: every lab pr_merged act in a recording that
	// sends the PUT is one (merge-ok 021, 046 and 064, pr-bumps 388);
	// merge-gate's merges are all refused, and merge-ok 034's second merge
	// appends nothing. The lab's merges stand at the responses' Dates, where
	// the replay sends them, so the twin's merge commits have the SHAs later
	// lab acts name.
	// Under delete_branch_on_merge, the head branch's head_ref_deleted
	// after it (card 133b); no lab repository turns it on.
	"pulls/merge": {prdomain.TypePRMerged, prdomain.TypeHeadRefDeleted},
	// A pull request's branch updated with its base, and the asynchronous
	// merge (card 121): no recording sends either.
	"pulls/update-branch": {prdomain.TypeBranchesMerged},
	"pulls/merge-async":   {prdomain.TypePRMerged, prdomain.TypeHeadRefDeleted},
	// Card 139.
	"repos/create-commit-status": {prdomain.TypeStatusPosted},

	// Check runs (card 140). The implicit suite is an effect of creation,
	// not a separate cause.
	"checks/create": {prdomain.TypeCheckRunCreated},
	"checks/update": {prdomain.TypeCheckRunUpdated},
	// Card 141: existing-suite 200 is a read, not another creation.
	"checks/create-suite":           {prdomain.TypeCheckSuiteCreated},
	"checks/rerequest-suite":        {prdomain.TypeCheckSuiteRerequested},
	"checks/rerequest-run":          {prdomain.TypeCheckRunRerequested},
	"checks/set-suites-preferences": {prdomain.TypeCheckSuitePreferencesSet},
	// Card 143: the same events over GraphQL.
	"Mutation.createCheckRun":              {prdomain.TypeCheckRunCreated},
	"Mutation.updateCheckRun":              {prdomain.TypeCheckRunUpdated},
	"Mutation.createCheckSuite":            {prdomain.TypeCheckSuiteCreated},
	"Mutation.rerequestCheckSuite":         {prdomain.TypeCheckSuiteRerequested},
	"Mutation.updateCheckSuitePreferences": {prdomain.TypeCheckSuitePreferencesSet},
}

// RefusingWrites are implemented writes that never append: they answer
// only refusals (GitHub's words where the docs settle them, NOT_IMPLEMENTED
// otherwise), so they have no line in WriteEffects: there is no event of
// theirs for the lab to leave out. Each says why.
var RefusingWrites = map[string]string{ //nolint:gochecknoglobals // a constant table
	// Card 124: the twin has no auto-merge to enable (backlog: auto-merge.md).
	"Mutation.enablePullRequestAutoMerge": "refuses where the docs settle it; enabling isn't modelled",
	// Card 125: nothing reads a pull request's archive (no schema field),
	// and auto-merge is never enabled, so there is none to disable.
	"Mutation.archivePullRequest":          "refuses below triage (documented); archiving isn't modelled",
	"Mutation.unarchivePullRequest":        "refuses below triage (documented); no pull request is ever archived",
	"Mutation.disablePullRequestAutoMerge": "the twin never enables auto-merge, so there is none to disable",
}

// sent is effects narrowed to the write operations a recording sends: a REST
// write by its operation, a GraphQL write by its mutations' root fields. A
// GraphQL write whose query doesn't parse keeps every mutation's line, as
// before the narrowing (card 092: an event type a mutation makes, like
// issue_locked, is also told by captures that lock with REST, which the twin
// may not implement).
func sent(rec *Recording, effects map[string][]eventlog.Type, m *scope.Matcher) map[string][]eventlog.Type {
	out := map[string][]eventlog.Type{}
	keep := func(op string) {
		if types, ok := effects[op]; ok {
			out[op] = types
		}
	}
	for _, st := range rec.Steps {
		if st.Kind != KindWrite {
			continue
		}
		if !strings.HasPrefix(st.Request.Path, "/graphql") {
			if o, ok := m.Match(st.Request.Method, st.Request.Path); ok {
				keep(o.ID)
			}
			continue
		}
		fields, ok := mutationFields(st.Request.Body)
		if !ok {
			for op := range effects {
				if strings.HasPrefix(op, "Mutation.") {
					keep(op)
				}
			}
			continue
		}
		for _, f := range fields {
			keep("Mutation." + f)
		}
	}
	return out
}

// mutationFields is the root fields of a GraphQL request body's mutations.
func mutationFields(body any) ([]string, bool) {
	b, ok := body.(map[string]any)
	if !ok {
		return nil, false
	}
	q, ok := b["query"].(string)
	if !ok {
		return nil, false
	}
	doc, err := parser.ParseQuery(&ast.Source{Input: q})
	if err != nil {
		return nil, false
	}
	var out []string
	for _, op := range doc.Operations {
		if op.Operation != ast.Mutation {
			continue
		}
		for _, sel := range op.SelectionSet {
			if f, ok := sel.(*ast.Field); ok {
				out = append(out, f.Name)
			}
		}
	}
	return out, true
}

// claimed uses explicit provenance for shared review submissions. Other event
// types retain their existing type-wide ownership until they need attribution.
func claimed(effects map[string][]eventlog.Type) func(eventlog.Type, string) bool {
	set := map[eventlog.Type]bool{}
	for _, types := range effects {
		for _, t := range types {
			set[t] = true
		}
	}
	return func(t eventlog.Type, source string) bool {
		if t == prdomain.TypeReviewSubmitted {
			return source != "" && slices.Contains(effects[source], t)
		}
		return set[t]
	}
}

// CheckWriteEffects fails if effects and the implemented write operations
// (the non-GET lines of operations.txt and the Mutation lines of fields.txt)
// aren't the same set, or an operation lists no event.
func CheckWriteEffects(root string, effects map[string][]eventlog.Type) error {
	sf, err := loadScope(root)
	if err != nil {
		return err
	}
	implemented := map[string]bool{}
	for _, o := range sf.ops {
		if o.Method != http.MethodGet && sf.opsDone[o.ID] {
			implemented[o.ID] = true
		}
	}
	for coord := range sf.fieldsDone {
		if strings.HasPrefix(coord, "Mutation.") {
			implemented[coord] = true
		}
	}
	var errs []error
	for op := range implemented {
		if _, ok := RefusingWrites[op]; ok {
			if len(effects[op]) != 0 {
				errs = append(errs, fmt.Errorf("%w: %s lists events but is a refusing write", ErrWriteEffects, op))
			}
			continue
		}
		if len(effects[op]) == 0 {
			errs = append(errs, fmt.Errorf("%w: %s is implemented but lists no event it appends, so the lab would tell it as well (doubling it)", ErrWriteEffects, op))
		}
	}
	for op, types := range effects {
		if !implemented[op] {
			errs = append(errs, fmt.Errorf("%w: %s lists events but isn't an implemented write operation, so the lab would leave out acts nothing replaces", ErrWriteEffects, op))
		}
		if len(types) == 0 {
			errs = append(errs, fmt.Errorf("%w: %s lists no event", ErrWriteEffects, op))
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}
