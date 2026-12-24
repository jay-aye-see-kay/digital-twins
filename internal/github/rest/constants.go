package rest

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/typetable"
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

// The guard on the constants is the event type table
// (internal/eventlog/typetable): a row per event type, saying it was reviewed
// and known not to change them, and TestConstantsNameTheirLimit fails on any
// event type without one: a new cause (commits pushed, a pull request opened,
// a comment posted, a review submitted, a file written) could silently make
// language, size, open_issues or a count wrong, and an unknown name can't be
// judged by a keyword. Whoever adds an event type reads this file, decides
// whether it changes a constant (then the field must read the projection) and
// adds its row, under a comment that says why it is safe.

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
func accountSafe() []string { return tableSafe() }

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
func repoSafe() []string { return tableSafe() }

// tableSafe is every event type the table has: a row says the type is safe
// for both groups, which have never differed, and can say nothing else. The
// guard is a test's, so a table that doesn't load fails it.
func tableSafe() []string {
	types := typetable.Must().ConstantsSafe()
	out := make([]string, 0, len(types))
	for _, typ := range types {
		out = append(out, string(typ))
	}
	return out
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

// issueStatus is a plain issue's planning status (prproj.PlanningOf says how
// sure that is).
func issueStatus(is prproj.Issue, assignees int) *obj {
	st := prproj.PlanningOf(is.State, is.StateReason, assignees)
	return newObj().set("id", st.ID).set("name", st.Name).set("category", st.Category)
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
