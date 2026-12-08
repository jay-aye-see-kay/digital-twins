package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// PullRequestCreationPolicy is who may open a pull request in a repository.
type PullRequestCreationPolicy string

// The pull request creation policies, as REST spells them (GraphQL's enum is
// the same in capitals).
const (
	PullRequestsByAll           PullRequestCreationPolicy = "all"
	PullRequestsByCollaborators PullRequestCreationPolicy = "collaborators_only"
)

// The default commit title and message choices for a merge commit and a
// squash merge, as REST and GraphQL both spell them.
const (
	CommitPRTitle          = "PR_TITLE"
	CommitPRBody           = "PR_BODY"
	CommitBlank            = "BLANK"
	CommitMergeMessage     = "MERGE_MESSAGE"
	CommitOrPRTitle        = "COMMIT_OR_PR_TITLE"
	CommitMessagesOfSquash = "COMMIT_MESSAGES"
)

// RepoSettings are a repository's settings beyond its profile and features:
// forking, sign-off, who may open pull requests, auto-merge, branch deletion
// and updates, and the default merge commit titles and messages. A
// repository starts with DefaultRepoSettings; RepoSettingsChanged changes
// them. The projection stores the struct as JSON.
type RepoSettings struct {
	// AllowForking is the repository's own setting. For a private
	// repository in an organisation it applies only if the organisation
	// lets members fork private repositories, and a public repository can
	// always be forked (Effective).
	AllowForking              bool                      `json:"allow_forking"`
	WebCommitSignoffRequired  bool                      `json:"web_commit_signoff_required"`
	PullRequestCreationPolicy PullRequestCreationPolicy `json:"pull_request_creation_policy"`
	AllowAutoMerge            bool                      `json:"allow_auto_merge"`
	DeleteBranchOnMerge       bool                      `json:"delete_branch_on_merge"`
	AllowUpdateBranch         bool                      `json:"allow_update_branch"`
	SquashMergeCommitTitle    string                    `json:"squash_merge_commit_title"`
	SquashMergeCommitMessage  string                    `json:"squash_merge_commit_message"`
	MergeCommitTitle          string                    `json:"merge_commit_title"`
	MergeCommitMessage        string                    `json:"merge_commit_message"`
}

// DefaultRepoSettings are a new repository's settings, a fork's included:
// what every repository of the test org showed (captured 2026-11-29 to
// 2026-12-03: allow_auto_merge, delete_branch_on_merge and
// allow_update_branch false, pull_request_creation_policy all, the squash
// merge's commit title COMMIT_OR_PR_TITLE and message COMMIT_MESSAGES, the
// merge commit's title MERGE_MESSAGE and message PR_TITLE, sign-off not
// required). AllowForking true is believed: the test org's private
// repositories read false, which the organisation's setting explains.
func DefaultRepoSettings() RepoSettings {
	return RepoSettings{
		AllowForking:              true,
		PullRequestCreationPolicy: PullRequestsByAll,
		SquashMergeCommitTitle:    CommitOrPRTitle, SquashMergeCommitMessage: CommitMessagesOfSquash,
		MergeCommitTitle: CommitMergeMessage, MergeCommitMessage: CommitPRTitle,
	}
}

// UseSquashPRTitleAsDefault is REST's closing-down
// use_squash_pr_title_as_default: whether a squash merge's title is the pull
// request's (believed: GitHub's description says it is superseded by
// squash_merge_commit_title).
func (s RepoSettings) UseSquashPRTitleAsDefault() bool {
	return s.SquashMergeCommitTitle == CommitPRTitle
}

// valid checks the settings as GitHub's repository settings page offers
// them (believed: its choices, and GitHub's description of PATCH
// /repos/{owner}/{repo}). A merge commit's MERGE_MESSAGE title goes only with
// the PR_TITLE message (GitHub's "default message"), and a squash's
// COMMIT_OR_PR_TITLE only with COMMIT_MESSAGES.
func (s RepoSettings) valid() error {
	switch s.PullRequestCreationPolicy {
	case PullRequestsByAll, PullRequestsByCollaborators:
	default:
		return fmt.Errorf("%w: pull request creation policy %q (want all or collaborators_only)", eventlog.ErrInvalid, s.PullRequestCreationPolicy)
	}
	choices := []struct {
		what, value string
		want        []string
	}{
		{"squash merge commit title", s.SquashMergeCommitTitle, []string{CommitPRTitle, CommitOrPRTitle}},
		{"squash merge commit message", s.SquashMergeCommitMessage, []string{CommitPRBody, CommitMessagesOfSquash, CommitBlank}},
		{"merge commit title", s.MergeCommitTitle, []string{CommitPRTitle, CommitMergeMessage}},
		{"merge commit message", s.MergeCommitMessage, []string{CommitPRBody, CommitPRTitle, CommitBlank}},
	}
	for _, c := range choices {
		ok := false
		for _, w := range c.want {
			ok = ok || c.value == w
		}
		if !ok {
			return fmt.Errorf("%w: %s %q (want one of %v)", eventlog.ErrInvalid, c.what, c.value, c.want)
		}
	}
	if s.MergeCommitTitle == CommitMergeMessage && s.MergeCommitMessage != CommitPRTitle {
		return fmt.Errorf("%w: merge commit title MERGE_MESSAGE goes only with the message PR_TITLE, not %s", eventlog.ErrInvalid, s.MergeCommitMessage)
	}
	if s.SquashMergeCommitTitle == CommitOrPRTitle && s.SquashMergeCommitMessage != CommitMessagesOfSquash {
		return fmt.Errorf("%w: squash merge commit title COMMIT_OR_PR_TITLE goes only with the message COMMIT_MESSAGES, not %s", eventlog.ErrInvalid, s.SquashMergeCommitMessage)
	}
	return nil
}

// Effective are the settings as reads show them. allow_forking is true for a public
// repository (GitHub can't stop a public repository being forked), and for a
// private one its own setting, in an organisation only if the organisation
// lets members fork private repositories (captured: the test org's private
// repositories read false, its setting off; believed beyond that). org is nil
// for a user's repository.
func (s RepoSettings) Effective(vis Visibility, org *Settings) RepoSettings {
	e := s
	switch {
	case vis == Public:
		e.AllowForking = true
	case org != nil:
		e.AllowForking = s.AllowForking && org.MembersCanForkPrivateRepos
	}
	// An organisation that requires sign-off requires it on every
	// repository (believed: GitHub's organisation setting).
	if org != nil && org.WebCommitSignoffRequired {
		e.WebCommitSignoffRequired = true
	}
	return e
}
