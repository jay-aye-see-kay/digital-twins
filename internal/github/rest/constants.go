package rest

import (
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The documented constants of the REST representations: fields GitHub always
// sends whose true value, for every account and repository the model can
// produce, is a fixed one, because the model has no cause that could change
// it. Each is derived here and nowhere else, as GraphQL's isSiteAdmin and
// archivedAt are, and TestConstantsNameTheirLimit fails when a cause that
// could change one is added to a domain, so whoever adds the cause makes it
// read the projection. Every other field is modelled, derived from identity
// (a URL), or not served at all: see fields.txt.

// The guard on the constants is a list of the event types reviewed and known
// not to change them, and TestConstantsNameTheirLimit fails on any event type
// that isn't on it: a new cause (commits pushed, a pull request opened, a
// comment posted, a review submitted, a file written) could silently make
// language, size, open_issues or a count wrong, and an unknown name can't be
// judged by a keyword. Whoever adds an event type reads this file, decides
// whether it changes a constant (then the field must read the projection) and
// adds it to the group it is safe for.

// accountSafe are the event types known not to change the account constants.
// A user's profile (company, blog, Twitter name, bio, hireable flag: card 067)
// is read from the projection, not a constant; nothing here sets a
// notification email, makes a gist, verifies an organisation or makes a site
// administrator, and a user's email addresses (user_email_set) are only GET
// /user/emails'. Follows, keys and social accounts (card 068) are read from
// the projection: the follow counts are counted, not constants. Nothing
// pins an item to a profile, makes a sponsors listing or sponsors anyone, so
// GraphQL's pins and sponsors constants (card 083, graphql's
// resolver_account.go) hold too.
func accountSafe() []string {
	return slices.Concat(orgSafe(), teamSafe(), prSafe(), packageSafe(), faultSafe())
}

// teamSafe are the team events (cards 070 and 077), reviewed for both groups: a team
// sets no account's profile fields, and no repository's stars, topics or
// pages. Nor do they turn off an organisation's projects (team-organization's
// has_organization_projects and has_repository_projects, rep_team.go).
func teamSafe() []string {
	return []string{
		"team_created", "team_changed", "team_deleted", "team_member_added", "team_member_removed",
		"team_repo_added", "team_repo_removed", "team_review_assignment_changed", "teams_repo_granted", // card 077
	}
}

func orgSafe() []string {
	return []string{
		"user_created", "user_profile_changed", "org_created", "org_profile_changed", "org_setting_changed", "org_plan_set",
		"member_invited", "invitation_accepted", "member_role_changed", "membership_publicised", "membership_concealed", "member_removed",
		"repo_created", "repo_settings_changed", "repo_visibility_changed", "repo_archived", "repo_unarchived", "repo_forked", "repo_deleted",
		"repo_topics_replaced",
		// Card 112: a repository from a template is a create, whose language
		// stays null as an auto-initialised one's does.
		"repo_generated",
		"collaborator_added", "collaborator_permission_changed", "collaborator_removed",
		"collaborator_invited", "collaborator_invitation_accepted", "collaborator_invitation_removed",
		"collaborator_invitation_changed", "collaborator_invitation_declined",
		"app_registered", "app_installed", "app_installation_changed", "app_uninstalled", "app_permissions_changed", "token_issued", "token_revoked",
		"user_two_factor_set", "user_email_set", "user_flagged",
		"user_blocked", "user_unblocked", // card 078: they take grants and invitations, which no constant reads
		"user_followed", "user_unfollowed", "ssh_key_added", "ssh_key_removed", "social_account_added", "social_account_removed",
		// Card 069: stars and subscriptions change the star and subscriber
		// counts, which read the projection, and no constant.
		"repo_starred", "repo_unstarred", "repo_subscription_set",
		// Card 076: invitations and membership; an invitation's email,
		// failure and teams read the projection, not a constant.
		"org_invitation_cancelled", "member_converted_to_outside_collaborator", "outside_collaborator_removed",
		"invitation_limits_set",
		// Card 080: the primary address's visibility is GET /user/emails',
		// and a status is GraphQL's alone.
		"user_email_visibility_set", "user_status_changed",
		// Card 090: an organisation's issue types are rows of their own.
		"issue_type_created", "issue_type_updated", "issue_type_deleted",
		// Card 181: an App's webhook is rows of its own, which events reads.
		"app_webhook_configured", "app_webhook_changed",
	}
}

// repoSafe are the event types known not to change the repository constants
// (language, pages, mirror, and GraphQL's in convert.go's repoConstants:
// lock, mirror, social preview, sponsorships, issue creation policy and
// issue fields, card 082): none of them publishes pages, locks or mirrors a
// repository, or sets the rest.
// repo_topics_replaced sets topics, which are modelled (card 074), not a
// constant. repo_forked changes forks_count, and a star or a subscription
// the star and subscriber counts, which are modelled, not constants;
// repo_deleted takes the repository away, with its counts in the owner's.
// An auto-initialised repository stands in for a push without content, so
// language stays null.
//
// The pull request domain's events are on it too, with two reviewed
// decisions: issues and pull requests opened, closed, reopened and merged
// change open_issues, which reads the projection (Repo.OpenIssues) and so isn't a
// constant; and commits_pushed gives the repository content, but language is
// GitHub's guess from file extensions, which the twin does not make, so it
// stays null (a known divergence: docs/domain-pull-requests.md). `size`, which
// a push changes, reads the projection (Repo.Size), so it is no constant.
// license stays null for the same reason as language: GitHub detects it from
// a LICENSE file, which the twin does not do, and no lab repository has one
// (card 066). custom_properties is empty: no event defines a custom property
// (later milestones).
func repoSafe() []string {
	return slices.Concat(orgSafe(), teamSafe(), prSafe(), packageSafe(), faultSafe())
}

// packageSafe are the package domain's events (cards 201, 208 and 212), reviewed for
// both groups: a package is no account's or repository's field, and its link to a
// repository is the package's.
func packageSafe() []string {
	return []string{
		"container_manifest_pushed", "npm_version_published", "npm_tag_set", "npm_tag_removed", "package_linked", "package_unlinked", "package_visibility_changed",
		"package_access_granted", "package_access_removed", "package_inheritance_changed", "org_package_settings_changed",
		"package_deleted", "package_restored", "package_version_deleted", "package_version_restored", "package_downloads_recorded",
	}
}

// faultSafe are the harness's event types that change how the twin answers
// but nothing GitHub stores: the fault domain's rules (card 021) and the
// consistency settings (card 023), which delay only pull request fields; and
// those of webhook deliveries, an App's answer to one (card 183) and its asking
// for one again (card 189), which change no field.
func faultSafe() []string {
	return []string{"fault_scripted", "faults_cleared", "consistency_set", "webhook_delivery_attempted", "webhook_redelivery_requested"}
}

// prSafe are the pull request domain's event types, reviewed for both groups.
func prSafe() []string {
	return []string{
		"label_created", "label_changed", "label_deleted", "milestone_created", "milestone_changed", "commits_pushed",
		"issue_opened", "issue_edited", "issue_closed", "issue_reopened",
		"pr_opened", "pr_edited", "pr_closed", "pr_reopened", "pr_merged", "pr_ready_for_review", "pr_converted_to_draft",
		"issue_labeled", "issue_unlabeled", "issue_milestoned", "issue_demilestoned", "issue_assigned", "issue_unassigned",
		"pr_review_requested", "pr_review_request_removed", "issue_locked", "issue_unlocked", "head_ref_deleted",
		"issue_comment_posted", "issue_comment_edited", "issue_comment_deleted",
		"review_submitted", "review_started", "review_deleted", "review_comment_drafted", "review_dismissed", "review_edited", "review_thread_resolved", "review_thread_unresolved",
		"review_comment_edited", "review_comment_deleted", "reaction_added", "reaction_removed",
		// Card 125: a viewer's mark on a changed file is their own state.
		"pr_file_viewed", "pr_file_unviewed",
		// Card 139: a commit status is the commit's, not the repository's or
		// an account's.
		"status_posted",
		// Card 140: checks change run and suite rows, not account or
		// repository constants.
		"check_run_created", "check_run_updated",
		// Card 186: a check run's button pressed changes nothing.
		"check_run_action_requested",
		// Card 141: suite commands change suites and preference rows.
		"check_suite_created", "check_suite_rerequested", "check_run_rerequested", "check_suite_preferences_set",
		// Card 166: a branch protection rule is rows of its own; which
		// branches it protects reads the projection.
		"branch_protection_rule_created", "branch_protection_rule_edited", "branch_protection_rule_deleted",
		// Card 224: a ruleset is rows of its own, which no repository or
		// account body reads.
		"repository_ruleset_created", "repository_ruleset_edited", "repository_ruleset_deleted",
		// Card 091: a closed issue's reason and an issue's type are the issue's.
		"issue_reason_changed", "issue_type_changed",
		// Card 092: an issue deleted or transferred is the issues' rows;
		// a transfer changes both repositories' open_issues, which read
		// the projection.
		"issue_deleted", "issue_transferred",
		// Card 094: a comment pinned or minimized changes nothing a
		// repository reads.
		"issue_comment_pinned", "issue_comment_unpinned", "comment_minimized", "comment_unminimized",
		// Card 095: a milestone deleted is a row of the projection.
		"milestone_deleted",
		// Card 107: refs are the projection's git rows; a branch's moves
		// are the repository's pushed_at and size, which read it too.
		"ref_created", "ref_updated", "ref_deleted",
		// Card 108: objects made directly are rows no repository or
		// account body reads (a repository's size counts what refs reach).
		"blob_created", "tree_created", "commit_created", "tag_created",
		// Card 110: a branch renamed or merged is the projection's git rows,
		// read as card 107's ref moves are.
		"branch_renamed", "branches_merged",
		// Card 124: a revert is a new branch with one commit, read as card
		// 107's ref moves are.
		"commit_reverted",
		// Card 111: a file committed or deleted is a push, read as card
		// 107's ref moves are (a LICENSE file still detects no license).
		"file_committed", "file_deleted", "branch_committed",
		// Card 097: links and pins are rows between issues, which a
		// repository doesn't read (and none bumps an issue).
		"sub_issue_added", "sub_issue_removed", "sub_issue_reprioritized", "blocked_by_added", "blocked_by_removed",
		"issue_pinned", "issue_unpinned",
		// Card 101: a thread subscription is a row of its own, which no
		// repository or account body reads.
		"issue_subscription_set",
		// Card 222: a pull request's auto-merge is its own.
		"auto_merge_enabled", "auto_merge_disabled",
	}
}

const (
	// gravatarID is "" on every account (observed 2026-11-29 on the
	// personas and the test organisation): GitHub stopped setting it.
	gravatarID = ""
	// userViewType is "public", as observed for every account, the viewer's
	// own to a token without the user scope (privateUser has the other).
	userViewType = "public"
	// userBlog is the blog of a user, and of an organisation read through
	// /users/{user}: "" (observed 2026-11-29). An organisation read through
	// /orgs/{org} has a null blog, which orgFull sets itself.
	userBlog = ""
)

func siteAdmin(orgproj.Actor) bool { return false }

// accountCount is public_gists: nothing makes a gist. followers and
// following are counted from the follows (card 068).
func accountCount(orgproj.Actor) int { return 0 }

// verified is an organisation's is_verified: nothing verifies one.
func verified(orgproj.Account) bool { return false }

// hasPages is false: nothing publishes pages.
func hasPages(orgproj.Repo) bool { return false }

// hasDownloads is the deprecated downloads feature, false for every new
// repository (observed 2026-11-29). It is in the 2022-11-28 version only:
// 2026-03-10 removes the field (REST API versions in docs/domain.md).
func hasDownloads(orgproj.Repo) bool { return false }

// license is null: the twin detects no license (repoSafe).
func license(orgproj.Repo) any { return nil }

// customProperties is {}: no event defines a custom property (repoSafe;
// captured {} on every organisation repository).
func customProperties(orgproj.Repo) *obj { return newObj() }

// The pull request domain's constants (docs/rest-pull-requests.md). prSafe
// lists the events reviewed for them: none adds a
// default label, an archived label, a Copilot review, a commit comment or a
// signature.

// validityChecks is false: the twin has no secret scanning, and an
// organisation without GitHub Advanced Security can't turn the checks on
// (observed false for the lab's owner, org-users 003 and 604).
func validityChecks(orgproj.Org) bool { return false }

// labelArchivedAt and labelArchivedBy are null: nothing archives a label.
func labelArchivedAt(prproj.Label) any { return nil }

func labelArchivedBy(prproj.Label) any { return nil }

// copilotReview is false: no review or comment is Copilot's, so the
// copilot_code_review_* fields are null and [] (observed for a human's).
func copilotReview() bool { return false }

// commitCommentCount is 0: nothing comments on a commit.
func commitCommentCount(prproj.Commit) int { return 0 }

// verification is a commit's signature check: unsigned, as nothing signs a
// commit (observed for an unsigned one: verified false, reason "unsigned",
// the rest null).
func verification(prproj.Commit) *obj {
	return newObj().set("verified", false).set("reason", "unsigned").set("signature", nil).
		set("payload", nil).set("verified_at", nil)
}

// The constants of an issue, a pull request's or a plain one (cards 026 and
// 089, docs/domain-issues.md#rest), and of an issue comment. None of prSafe's
// events sets an issue type, an issue field, a sub-issue, a dependency, a
// pinned comment or a minimised comment.

// stateReason is the plain issue's state reason, null until it is first
// closed (captured 2026-12-03: completed, not_planned or duplicate on close,
// reopened on reopen). GitHub gives a pull request none, closed, merged or
// reopened (observed 2026-11-29 and 2026-12-01 on each).
func stateReason(is prproj.Issue) any {
	if is.Pull != nil || is.StateReason == "" {
		return nil
	}
	return string(is.StateReason)
}

// issueFieldValues is empty: the twin has no issue fields.
func issueFieldValues(prproj.Issue) []any { return []any{} }

// issuePerformedViaApp is null: a pull request is opened by a user (a bot
// can't: opening needs write, docs/pull-request-events.md), and so is every
// plain issue issueObj serves (one a bot opened is not implemented there).
func issuePerformedViaApp(prproj.Issue) any { return nil }

// subIssuesSummary is a plain issue's: how many sub-issues it has and how many
// of them are closed, with the share as a whole percent (captured 2026-12-03:
// 1 of 1 is 100, 1 of 2 is 50, none is 0; how a third rounds is believed).
func subIssuesSummary(l prproj.IssueLinks) *obj {
	return newObj().set("total", l.SubTotal).set("completed", l.SubCompleted).set("percent_completed", l.PercentCompleted())
}

// issueDependenciesSummary is a plain issue's: the open issues that block it
// and that it blocks, and all of both (captured 2026-12-03: an open blocker
// counts in both, a closed issue it blocks counts only in total_blocking).
func issueDependenciesSummary(l prproj.IssueLinks) *obj {
	return newObj().set("blocked_by", l.BlockedBy).set("blocking", l.Blocking).
		set("total_blocked_by", l.TotalBlockedBy).set("total_blocking", l.TotalBlocking)
}

// issueStatus is a plain issue's planning status, the organisation's default
// statuses as the lab's Free-plan organisation has them (captured 2026-12-03,
// issues-rest and new-repos). Closed, it follows the state reason: Done,
// Not planned or Duplicate. Open, it is Todo with an assignee and Backlog
// without: every capture fits that, but which change moves it is believed,
// not known (GitHub may set Todo on the first assignment and leave it).
func issueStatus(is prproj.Issue, assignees int) *obj {
	status := func(id int, name, category string) *obj {
		return newObj().set("id", id).set("name", name).set("category", category)
	}
	switch {
	case is.State != prdomain.Open && is.StateReason == prdomain.NotPlanned:
		return status(6, "Not planned", "not_planned")
	case is.State != prdomain.Open && is.StateReason == prdomain.Duplicate:
		return status(7, "Duplicate", "duplicate")
	case is.State != prdomain.Open:
		return status(5, "Done", "completed")
	case assignees > 0:
		return status(3, "Todo", "planned")
	}
	return status(2, "Backlog", "backlog")
}

// commentMinimized is null for a comment that is shown (captured), and for
// one minimized {reason}: the classifier GraphQL gives, as its minimizedReason
// does (off_topic is "off-topic"; believed, since no capture minimized a
// comment a viewer could read, and the description's example is
// "low-quality").
func commentMinimized(c prproj.IssueComment) any {
	if c.Minimized == "" {
		return nil
	}
	return newObj().set("reason", c.Minimized.Reason())
}
