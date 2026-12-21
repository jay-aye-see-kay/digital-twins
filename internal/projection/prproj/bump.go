package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
)

// bump is one statement that moves updated_at to the event's time: a fixed
// query (never built from an event) and its arguments after the time. later,
// for a pull request's bump, is the statement that delays it instead: its
// arguments are the time, when it becomes readable, then args. lagged, for a
// push's, is the statement that sends it with the push when the push lag is
// on (lag.go): its arguments are the moment the push arrives, then args.
type bump struct {
	query  string
	args   []any
	later  string
	lagged string
}

const (
	// A bump at once supersedes a pending one that is no later than it (a
	// delayed bump), so the readable updatedAt never goes back. A push's on
	// its way (later than it) stays pending.
	bumpPull = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE number = ?2 AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?3)`
	// A delayed bump while one is pending is dropped (captured).
	bumpPullLater = `UPDATE issues SET pending_updated_at = ?, pending_visible_at = ? WHERE pending_visible_at IS NULL AND number = ?
		AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	bumpHeadPulls = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE state = 'open' AND pull_id IN (SELECT id FROM pulls WHERE head_branch = ?2 AND head_repo_id = (SELECT id FROM repos WHERE full_name_key = ?3))`
	// A push's bump on its way is pending until it arrives, at that moment,
	// superseding a delayed bump pending (which is earlier).
	bumpHeadPullsLagged = `UPDATE issues SET pending_updated_at = ?1, pending_visible_at = ?1 WHERE state = 'open'
		AND pull_id IN (SELECT id FROM pulls WHERE head_branch = ?2 AND head_repo_id = (SELECT id FROM repos WHERE full_name_key = ?3))`
	// settlePending makes the pending bumps the event's time has reached
	// plain ones, so a delayed bump after one has become readable is kept.
	settlePending = `UPDATE issues SET updated_at = pending_updated_at, pending_updated_at = NULL, pending_visible_at = NULL
		WHERE pending_visible_at <= ?`
	bumpLabel = `UPDATE labels SET updated_at = ? WHERE name_key = ?
		AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	bumpMilestone = `UPDATE milestones SET updated_at = ? WHERE number = ?
		AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`
	// bumpRetargeted bumps the pull requests the head_ref_deleted of the
	// pull request numbered retargeted (apply_retarget.go): its row's
	// events, as a head is deleted once.
	bumpRetargeted = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE id IN (SELECT e.issue_id FROM issue_events e WHERE e.kind = '` + evAutoBaseChanged + `' AND e.seq = (
			SELECT MAX(h.seq) FROM issue_events h JOIN issues i ON i.id = h.issue_id
			WHERE h.kind = '` + evHeadRefDeleted + `' AND i.number = ?2 AND i.repo_id = (SELECT id FROM repos WHERE full_name_key = ?3)))`
	// bumpBasePulls bumps the open pull requests based on a branch: after a
	// rename, those it retargeted, as no open pull request is based on a
	// name that wasn't a branch.
	bumpBasePulls = `UPDATE issues SET updated_at = ?1,
		pending_updated_at = CASE WHEN pending_updated_at > ?1 THEN pending_updated_at END,
		pending_visible_at = CASE WHEN pending_updated_at > ?1 THEN pending_visible_at END
		WHERE state = 'open' AND pull_id IN (SELECT id FROM pulls WHERE base_branch = ?2 AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?3))`
	bumpIssueComment  = `UPDATE issue_comments SET updated_at = ? WHERE id = ?`
	bumpReviewComment = `UPDATE review_comments SET updated_at = ? WHERE id = ?`
	bumpReview        = `UPDATE reviews SET updated_at = ? WHERE id = ?`
)

func pullBump(repo string, number int) bump {
	return bump{query: bumpPull, args: []any{number, key(repo)}, later: bumpPullLater}
}

// headPullsBump is every open pull request whose head is the branch: what a
// push to it bumps, a fork's pull requests into their bases included.
func headPullsBump(repo, branch string) bump {
	return bump{query: bumpHeadPulls, args: []any{branch, key(repo)}}
}

// pushedPullsBump is a push's bump of the open pull requests whose head is
// the branch, which the push lag delays.
func pushedPullsBump(repo, branch string) bump {
	b := headPullsBump(repo, branch)
	b.lagged = bumpHeadPullsLagged
	return b
}

// rule is a bump rule and the rows it names. rows is nil for a rule that
// bumps nothing. rows runs after the event is applied, so it sees the new
// state (a renamed label by its new name).
type rule struct {
	projection.BumpRule
	rows func(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error)
}

// bumpRules is the one table from event type to what its updated_at bumps
// (card 013): docs/domain-pull-requests.md "updatedAt", row by row, for the
// pull request and for the children with an updatedAt of their own (labels,
// milestones, comments and reviews; each child is a separate rule). Every
// prdomain event type has a row (TestEveryEventTypeHasABumpRule), and
// TestUpdatedAtFollowsTheDoc checks this table against a second copy written
// from the doc.
//
// A bump sets updated_at to the event's time, a whole second in UTC; the log
// keeps timestamps from decreasing as the sequence rises, so it never goes
// backwards. Creating something sets its updated_at to created_at, without a
// bump. Rows marked Delayed are GitHub's delayed path: it makes the pull
// request's bump readable about 10 s late and drops a second one while one is
// pending. The twin bumps them at once unless the consistency setting
// updated_at_delay is on (card 023), when the pull request's bump waits that
// long and coalesces the same way; a child's own bump in the same rule (a
// dismissed review's) is at once either way, as captured.
func bumpRules() map[eventlog.Type]rule {
	rules := repoBumpRules()
	maps.Copy(rules, issueBumpRules())
	maps.Copy(rules, pullBumpRules())
	maps.Copy(rules, commentBumpRules())
	maps.Copy(rules, issueMoveBumpRules())
	maps.Copy(rules, linkBumpRules())
	maps.Copy(rules, subscriptionBumpRules())
	maps.Copy(rules, fileViewBumpRules())
	maps.Copy(rules, statusBumpRules())
	maps.Copy(rules, checkBumpRules())
	maps.Copy(rules, checkSuiteBumpRules())
	maps.Copy(rules, ruleBumpRules())
	return rules
}

// repoBumpRules are the rules for the repository's labels, milestones, rules
// and pushes.
func repoBumpRules() map[eventlog.Type]rule {
	rules := map[eventlog.Type]rule{
		prdomain.TypeLabelCreated: none(projection.Believed, "creation sets it"),
		prdomain.TypeLabelChanged: {
			Bumps: "the label, not the pull requests that carry it", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: a label renamed (no bump, 14 s); the label's own is believed",
			rows: rowsOf(func(p prdomain.LabelChanged) []bump {
				name := p.Label
				if p.Name != nil {
					name = *p.Name
				}
				return []bump{{query: bumpLabel, args: []any{key(name), key(p.Repo)}}}
			}),
		},
		prdomain.TypeLabelDeleted: {
			Bumps: "the issues and pull requests that carried it", Delayed: true, Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: a label on the PR deleted from the repository; a plain issue's is captured too (new-repos: #1's updated_at moved to the deletion's 04:04:49)",
			rows: func(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error) {
				d, ok := p.(prdomain.LabelDeleted)
				if !ok {
					return nil, fmt.Errorf("%w: %T", ErrPayload, p)
				}
				// The label is still there, marked deleted, until the
				// deleted_labels system runs after this one.
				numbers, err := queryAll(ctx, tx, func(r *sql.Rows) (int, error) {
					var n int
					return n, scanErr(r.Scan(&n))
				}, `SELECT i.number FROM issue_labels il JOIN issues i ON i.id = il.issue_id JOIN labels l ON l.id = il.label_id
					WHERE l.deleted = 1 AND l.name_key = ? AND l.repo_id = (SELECT id FROM repos WHERE full_name_key = ?)
					ORDER BY i.number`, key(d.Label), key(d.Repo))
				if err != nil {
					return nil, err
				}
				out := make([]bump, len(numbers))
				for i, n := range numbers {
					out[i] = pullBump(d.Repo, n)
				}
				return out, nil
			},
		},
		prdomain.TypeMilestoneCreated: none(projection.Believed, "creation sets it"),
		prdomain.TypeMilestoneDeleted: milestoneDeletedRule(),
		prdomain.TypeMilestoneChanged: {
			Bumps: "the milestone, not its pull requests", Status: projection.Believed,
			Source: "domain-pull-requests.md updatedAt: children (a milestone's own is its last change)",
			rows: rowsOf(func(p prdomain.MilestoneChanged) []bump {
				return []bump{{query: bumpMilestone, args: []any{p.Number, key(p.Repo)}}}
			}),
		},
		prdomain.TypeReviewRuleSet: none(projection.Captured, "domain-pull-requests.md updatedAt: a branch protection change"),

		prdomain.TypeCommitsPushed: {
			Bumps: "the open pull requests whose head is the branch, at the push's time (not the commits' dates)", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: commits_pushed and a force push; a push to the base is believed not to bump",
			rows:   rowsOf(func(p prdomain.CommitsPushed) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
	}
	maps.Copy(rules, refBumpRules())
	return rules
}

// pushedHeadBumps is what a push to a branch bumps.
const pushedHeadBumps = "the open pull requests whose head is the branch, as commits_pushed"

// refBumpRules are the rules for refs written directly (card 107): a
// branch's ref moved is a push without new commits.
func refBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeRefCreated: none(projection.Believed, "domain-git.md refs: no pull request is from a branch that doesn't exist yet"),
		prdomain.TypeRefUpdated: {
			Bumps: pushedHeadBumps, Status: projection.Believed,
			Source: "domain-git.md refs: a branch's ref moved is a push",
			rows: rowsOf(func(p prdomain.RefUpdated) []bump {
				if repo, branch, ok := prdomain.MovedBranchOf(p); ok {
					return []bump{pushedPullsBump(repo, branch)}
				}
				return nil
			}),
		},
		prdomain.TypeBranchRenamed: {
			Bumps: "the open pull requests it retargeted (based on it), not those whose head it is", Status: projection.Believed,
			Source: "domain-pull-requests.md retargets: a retarget by a rename is a base change (card 135); a head renamed records nothing",
			rows: rowsOf(func(p prdomain.BranchRenamed) []bump {
				return []bump{{query: bumpBasePulls, args: []any{p.NewName, key(p.Repo)}}}
			}),
		},
		prdomain.TypeCommitReverted: none(projection.Believed, "domain-git.md branches: a revert's commit goes on a new branch, which no pull request is from yet"),
		prdomain.TypeBranchesMerged: {
			Bumps: "the open pull requests whose head is the base, as commits_pushed", Status: projection.Believed,
			Source: "domain-git.md branches: a merge moves its base as a push does",
			rows: rowsOf(func(p prdomain.BranchesMerged) []bump {
				return []bump{pushedPullsBump(p.Repo, p.Base)}
			}),
		},
		// A contents write is the push of its one commit (card 111).
		prdomain.TypeFileCommitted: {
			Bumps: pushedHeadBumps, Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: commits_pushed (pr-bumps' pushes are contents API writes)",
			rows:   rowsOf(func(p prdomain.FileCommitted) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
		prdomain.TypeFileDeleted: {
			Bumps: pushedHeadBumps, Status: projection.Believed,
			Source: "domain-git.md contents: a delete is a push of its commit",
			rows:   rowsOf(func(p prdomain.FileDeleted) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
		prdomain.TypeBranchCommitted: {
			Bumps: pushedHeadBumps, Status: projection.Believed,
			Source: "domain-git.md contents: createCommitOnBranch is a push of its commit",
			rows:   rowsOf(func(p prdomain.BranchCommitted) []bump { return []bump{pushedPullsBump(p.Repo, p.Branch)} }),
		},
		prdomain.TypeRefDeleted:    none(projection.Believed, "domain-git.md refs: no pull request names a branch deleted directly"),
		prdomain.TypeBlobCreated:   none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
		prdomain.TypeTreeCreated:   none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
		prdomain.TypeCommitCreated: none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
		prdomain.TypeTagCreated:    none(projection.Believed, "domain-git.md objects: an object no ref names moves no branch"),
	}
}

// milestoneDeletedRule is card 095's. Believed: GitHub gives each issue in a
// deleted milestone a demilestoned event (its timeline shows one), which
// bumps it as issue_demilestoned does; no capture read an issue after its
// milestone was deleted (issues-rest's milestones had none left in them by
// then).
func milestoneDeletedRule() rule {
	return rule{
		Bumps: "the issues and pull requests in it", Status: projection.Believed,
		Source: "domain-issues.md updatedAt: milestone_deleted",
		rows: func(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error) {
			d, ok := p.(prdomain.MilestoneDeleted)
			if !ok {
				return nil, fmt.Errorf("%w: %T", ErrPayload, p)
			}
			// The milestone is still there, marked deleted, until the
			// deleted_milestones system runs after this one.
			numbers, err := queryAll(ctx, tx, func(r *sql.Rows) (int, error) {
				var n int
				return n, scanErr(r.Scan(&n))
			}, `SELECT i.number FROM issues i JOIN milestones m ON m.id = i.milestone_id
				WHERE m.deleted = 1 AND m.repo_id = (SELECT id FROM repos WHERE full_name_key = ?) AND m.number = ?
				ORDER BY i.number`, key(d.Repo), d.Number)
			if err != nil {
				return nil, err
			}
			out := make([]bump, len(numbers))
			for i, n := range numbers {
				out[i] = pullBump(d.Repo, n)
			}
			return out, nil
		},
	}
}

// issueBumpRules are the rules for a plain issue's own life, and for the
// facets an issue and a pull request share: each bumps the issue's
// updated_at, plain issue or pull request alike. The pull request rows are
// captured (domain-pull-requests.md updatedAt, as pr_* events before card
// 089); a plain issue's are captured where issues-rest and new-repos show
// them, believed (the pull request's rule) elsewhere.
func issueBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeIssueOpened:        none(projection.Captured, "domain-issues.md updatedAt: issue_opened sets it to createdAt, labels given included (new-repos 068); a milestone given moves its updated_at (issues-rest 012)"),
		prdomain.TypeIssueEdited:        issue("domain-issues.md updatedAt: issue_edited (issues-rest 031 to 045)"),
		prdomain.TypeIssueClosed:        issue("domain-issues.md updatedAt: issue_closed (issues-rest 054)"),
		prdomain.TypeIssueReopened:      issue("domain-issues.md updatedAt: issue_reopened (issues-rest 065)"),
		prdomain.TypeIssueReasonChanged: issue("domain-issues.md updatedAt: issue_reason_changed (issues-rest 063)"),
		prdomain.TypeIssueTypeChanged:   issue("domain-issues.md updatedAt: issue_type_changed (issues-rest 259 and 263)"),
		prdomain.TypeIssueLabeled:       pull(false, "issue_labeled"),
		prdomain.TypeIssueUnlabeled:     pull(false, "issue_unlabeled"),
		prdomain.TypeIssueMilestoned:    milestoning(pull(false, "issue_milestoned")),
		prdomain.TypeIssueDemilestoned:  milestoning(pull(false, "issue_demilestoned")),
		prdomain.TypeIssueAssigned:      assignment(true),
		prdomain.TypeIssueUnassigned:    assignment(false),
		prdomain.TypeIssueLocked:        pull(false, "issue_locked"),
		prdomain.TypeIssueUnlocked:      pull(false, "issue_unlocked"),
	}
}

// assignment is the rule for an assignee added or taken off (card 096): it
// bumps the issue only when it leaves it with its first assignee or with
// none. Captured: adding two assignees to a closed issue bumped, taking the
// first of the two off did not, and taking the last off did (issues-rest
// 176, 178 and 183, and the second version's 516, 518 and 523); a pull
// request's one assignee, added and taken off, bumped both times
// (pr-bumps 85 and 93). So a second assignee, and the removal of one while
// others stay, bump nothing: believed as a rule about the number of
// assignees (from none to one, one to none); that it is about the first
// assignee changing, which the captures fit as well, isn't told apart.
func assignment(added bool) rule {
	return rule{
		Bumps: "the issue, when it has one assignee after an add or none after a removal", Status: projection.Believed,
		Source: "domain-issues.md updatedAt: issue_assigned and issue_unassigned (issues-rest 176 to 183, 516 to 523; pr-bumps 85, 93)",
		rows: func(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error) {
			pe, ok := p.(prdomain.IssueEvent)
			if !ok {
				return nil, fmt.Errorf("%w: %T is not on an issue", ErrPayload, p)
			}
			repo, number := pe.Issue()
			left, err := one[int](ctx, tx, `SELECT COUNT(*) FROM issue_assignees WHERE issue_id =
				(SELECT id FROM issues WHERE number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?))`, number, key(repo))
			if err != nil {
				return nil, err
			}
			if (added && left != 1) || (!added && left != 0) {
				return nil, nil
			}
			return []bump{pullBump(repo, number)}, nil
		},
	}
}

// milestoning is a rule that also moves the updated_at of the milestone the
// event takes the issue out of and of the one it puts it in, which
// setMilestone does when it applies the event (captured, card 095).
func milestoning(r rule) rule {
	r.Bumps += " and the milestones it leaves and enters"
	return r
}

// pullBumpRules are the rules for what is done to the pull request itself.
func pullBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypePROpened:   none(projection.Captured, "domain-pull-requests.md updatedAt: pr_opened sets it to createdAt"),
		prdomain.TypePREdited:   pull(false, "pr_edited (title, body; a base change is believed)"),
		prdomain.TypePRClosed:   pull(false, "pr_closed"),
		prdomain.TypePRReopened: pull(false, "pr_reopened"),
		prdomain.TypePRMerged: {
			Bumps: "the pull request; and the open pull requests whose head is its base, as a merge is a push to the base", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: pr_merged (squash, captured); the pull requests headed at its base are believed, as for commits_pushed",
			rows: func(ctx context.Context, tx *sql.Tx, p eventlog.Payload) ([]bump, error) {
				m, ok := p.(prdomain.PRMerged)
				if !ok {
					return nil, fmt.Errorf("%w: %T", ErrPayload, p)
				}
				repoID, err := repoIDOf(ctx, tx, m.Repo)
				if err != nil {
					return nil, err
				}
				base, err := one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repoID, m.Number)
				if err != nil {
					return nil, err
				}
				return []bump{pullBump(m.Repo, m.Number), headPullsBump(m.Repo, base)}, nil
			},
		},
		prdomain.TypePRReadyForReview:       pull(false, "pr_ready_for_review"),
		prdomain.TypePRConvertedToDraft:     pull(false, "pr_converted_to_draft"),
		prdomain.TypePRReviewRequested:      pull(false, "pr_review_requested"),
		prdomain.TypePRReviewRequestRemoved: pull(false, "pr_review_request_removed"),
		prdomain.TypeHeadRefDeleted: {
			Bumps: "the pull request; and the open pull requests it retargeted onto its base", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: head_ref_deleted (captured); the pull requests retargeted are believed, as for a base change",
			rows: rowsOf(func(d prdomain.HeadRefDeleted) []bump {
				return []bump{pullBump(d.Repo, d.Number), {query: bumpRetargeted, args: []any{d.Number, key(d.Repo)}}}
			}),
		},
	}
}

// commentBumpRules are the rules for comments, reviews, threads and
// reactions.
func commentBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeIssueCommentPosted: pull(false, "issue_comment_posted, on an open, closed or merged pull request"),
		prdomain.TypeIssueCommentEdited: {
			Bumps: "the pull request and the comment", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: issue_comment_edited; the comment's own is its last edit",
			rows: rowsOf(func(p prdomain.IssueCommentEdited) []bump {
				return []bump{pullBump(p.Repo, p.Number), {query: bumpIssueComment, args: []any{p.Comment}}}
			}),
		},
		prdomain.TypeIssueCommentDeleted: pull(false, "issue_comment_deleted"),
		// Card 094. Believed: nothing bumps the comment or its issue. The
		// capture of a pin (issues-rest 125 and 126) shows the comment's
		// updated_at unmoved; no capture read the issue after one.
		prdomain.TypeIssueCommentPinned:   none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeIssueCommentUnpinned: none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeCommentMinimized:     none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeCommentUnminimized:   none(projection.Believed, "domain-issues.md updatedAt: a pin, an unpin, a minimize"),
		prdomain.TypeReviewSubmitted:      pull(true, "review_submitted, any state, and a reply in a thread"),
		prdomain.TypeReviewStarted:        none(projection.Captured, "domain-pull-requests.md updatedAt: review_started (a pending review, 12 s)"),
		prdomain.TypeReviewDeleted:        none(projection.Captured, "domain-pull-requests.md updatedAt: review_deleted (a pending review, 13 s)"),
		// Card 122b. Believed: a comment added to a pending review bumps
		// nothing, as starting one doesn't (captured); no capture adds one.
		prdomain.TypeReviewCommentDrafted: none(projection.Believed, "domain-pull-requests.md updatedAt: review_comment_drafted (believed, as review_started)"),
		prdomain.TypeReviewDismissed: {
			Bumps: "the pull request (delayed) and the review", Delayed: true, Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: review_dismissed; the review's updatedAt becomes the dismissal's time",
			rows: rowsOf(func(p prdomain.ReviewDismissed) []bump {
				return []bump{pullBump(p.Repo, p.Number), {query: bumpReview, args: []any{p.Review}}}
			}),
		},
		prdomain.TypeReviewEdited: {
			Bumps: "the pull request (delayed) and the review", Delayed: true, Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: review_edited (03:52:04, read at 03:52:10: the review's updatedAt was the edit's; the pull request's moved to it by 03:52:17)",
			rows: rowsOf(func(p prdomain.ReviewEdited) []bump {
				return []bump{pullBump(p.Repo, p.Number), {query: bumpReview, args: []any{p.Review}}}
			}),
		},
		prdomain.TypeReviewThreadResolved:   none(projection.Captured, "domain-pull-requests.md updatedAt: review_thread_resolved (30 s)"),
		prdomain.TypeReviewThreadUnresolved: none(projection.Captured, "domain-pull-requests.md updatedAt: review_thread_unresolved (14 s)"),
		prdomain.TypeReviewCommentEdited: {
			Bumps: "the comment, not the pull request", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: review_comment_edited (no bump, 30 s); the comment's own is its last edit",
			rows: rowsOf(func(p prdomain.ReviewCommentEdited) []bump {
				return []bump{{query: bumpReviewComment, args: []any{p.Comment}}}
			}),
		},
		prdomain.TypeReviewCommentDeleted: pull(true, "review_comment_deleted"),
		prdomain.TypeReactionAdded:        none(projection.Captured, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own"),
		prdomain.TypeReactionRemoved:      none(projection.Captured, "domain-pull-requests.md updatedAt: reactions, on any subject, nor the subject's own"),
	}
}

// none is a rule that bumps nothing.
func none(status projection.Status, why string) rule {
	return rule{Bumps: "nothing", Status: status, Source: why}
}

// pull is a captured rule that bumps only the issue or pull request the
// event is on, from the pull request doc's row named.
func pull(delayed bool, row string) rule {
	r := issue("domain-pull-requests.md updatedAt: " + row)
	r.Bumps, r.Delayed = "the pull request", delayed
	return r
}

// issue is a captured rule that bumps only the issue (or pull request) the
// event is on, at once.
func issue(source string) rule {
	return rule{
		Bumps: "the issue", Status: projection.Captured, Source: source,
		rows: func(_ context.Context, _ *sql.Tx, p eventlog.Payload) ([]bump, error) {
			pe, ok := p.(prdomain.IssueEvent)
			if !ok {
				return nil, fmt.Errorf("%w: %T is not on an issue", ErrPayload, p)
			}
			repo, number := pe.Issue()
			return []bump{pullBump(repo, number)}, nil
		},
	}
}

// rowsOf adapts a typed function that needs only the payload.
func rowsOf[P eventlog.Payload](f func(P) []bump) func(context.Context, *sql.Tx, eventlog.Payload) ([]bump, error) {
	return func(_ context.Context, _ *sql.Tx, p eventlog.Payload) ([]bump, error) {
		typed, ok := p.(P)
		if !ok {
			return nil, fmt.Errorf("%w: %T", ErrPayload, p)
		}
		return f(typed), nil
	}
}

// BumpRules returns the module's table, for the tests that observe each rule
// through the APIs.
func BumpRules() map[eventlog.Type]projection.BumpRule {
	rules := bumpRules()
	out := make(map[eventlog.Type]projection.BumpRule, len(rules))
	for t, r := range rules {
		out[t] = r.BumpRule
	}
	return out
}

// runBumps returns the updated_at system: it sets updated_at to the event's
// time on every row the event's rule in the table names.
func runBumps(table map[eventlog.Type]rule) func(context.Context, *sql.Tx, eventlog.Event) error {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		r, ok := table[ev.Type()]
		if !ok || r.rows == nil {
			return nil // another module's event, or one that bumps nothing
		}
		rows, err := r.rows(ctx, tx, ev.Payload)
		if err != nil {
			return err
		}
		var delay time.Duration
		if r.Delayed {
			s, err := consistproj.Load(ctx, tx)
			if err != nil {
				return fmt.Errorf("delayed bump: %w", err)
			}
			delay = time.Duration(s.UpdatedAtDelay) * time.Second
		}
		lag, err := pushLag(ctx, tx, ev)
		if err != nil {
			return err
		}
		return applyBumps(ctx, tx, ev, rows, delay, lag)
	}
}

// applyBumps runs the bumps a rule named, delaying the pull requests' by
// delay if it isn't 0, and sending a push's with it by lag if that isn't 0.
func applyBumps(ctx context.Context, tx *sql.Tx, ev eventlog.Event, rows []bump, delay, lag time.Duration) error {
	if err := exec(ctx, tx, settlePending, ts(ev)); err != nil {
		return err
	}
	for _, b := range rows {
		query, args := b.query, append([]any{ts(ev)}, b.args...)
		switch {
		case delay > 0 && b.later != "":
			query, args = b.later, append([]any{ts(ev), projection.FormatTime(ev.At.Add(delay))}, b.args...)
		case lag > 0 && b.lagged != "":
			query, args = b.lagged, append([]any{projection.FormatTime(ev.At.Add(lag))}, b.args...)
		}
		if err := exec(ctx, tx, query, args...); err != nil {
			return err
		}
	}
	return nil
}
