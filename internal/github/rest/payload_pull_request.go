package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// pullRequestPayload is the pull request as GET /pulls/{n} answers it, with the
// repository's merge settings, and what the action adds.
func pullRequestPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutPull)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	pr, err := s.pulls.PullByID(ctx, x.viewer, about.Pull)
	if err != nil {
		return nil, fmt.Errorf("payload pull request: %w", err)
	}
	pr = pr.ForAnyone() // a payload has no one who asks (R162)
	pull, err := s.pullObj(ctx, x, x.viewer, pr, true)
	if err != nil {
		return nil, err
	}
	o := newObj().set("number", pr.Number).set("pull_request", pull)
	switch p.Action {
	case "synchronize":
		o.set("before", about.Before).set("after", about.After)
	case actionEdited:
		o.set("changes", pullChanges(about.Changes))
		pullMergeSettings(pull, pr.Repository)
	case "auto_merge_disabled", "dequeued":
		o.set("reason", about.Reason)
	case "labeled", "unlabeled":
		label, err := s.pulls.RepoLabel(ctx, x.viewer, pr.Repo, about.Label)
		if err != nil {
			return nil, fmt.Errorf("payload label: %w", err)
		}
		o.set("label", x.labelObj(label))
	case "assigned", "unassigned":
		a, err := s.reader.User(ctx, about.Assignee)
		if err != nil {
			return nil, fmt.Errorf("payload assignee: %w", err)
		}
		o.set("assignee", x.simpleUser(a.Actor))
	case "milestoned", "demilestoned":
		m, err := s.pulls.RepoMilestone(ctx, x.viewer, pr.Repo, int64(about.Milestone))
		if err != nil {
			return nil, fmt.Errorf("payload milestone: %w", err)
		}
		o.set("milestone", x.milestone(m))
	case "auto_merge_enabled", "locked", "unlocked", "enqueued":
		// Their schemas are written out in full too.
	case "review_requested", "review_request_removed":
		return o, s.payloadReviewer(ctx, x, o, pr.Repository.Owner.Login, about)
	default:
		pullMergeSettings(pull, pr.Repository)
	}
	return o, nil
}

// pullMergeSettings are the settings GitHub's schema has in the pull request
// itself, for every action but the ones whose schema is written out in full
// (synchronize, labels, assignees, milestones, locks, review requests, auto-merge and merge queues). No published sample has them there
// (docs/webhooks.md, open question W26). REST has them on a repository.
func pullMergeSettings(pull *obj, r orgproj.Repo) {
	st := r.Settings
	pull.set("allow_auto_merge", st.AllowAutoMerge).set("allow_update_branch", st.AllowUpdateBranch).
		set("delete_branch_on_merge", st.DeleteBranchOnMerge).
		set(fieldMergeMessage, st.MergeCommitMessage).set(fieldMergeTitle, st.MergeCommitTitle).
		set(fieldSquashMessage, st.SquashMergeCommitMessage).set(fieldSquashTitle, st.SquashMergeCommitTitle).
		set("use_squash_pr_title_as_default", st.UseSquashPRTitleAsDefault())
}

// pullChanges are what an edit changed, each with its old value.
func pullChanges(c webhook.PullChanges) *obj {
	from := func(old string) *obj { return newObj().set("from", old) }
	o := newObj()
	if c.Title != nil {
		o.set("title", from(*c.Title))
	}
	if c.Body != nil {
		o.set("body", from(*c.Body))
	}
	if c.Base != nil {
		o.set("base", newObj().set("ref", from(c.Base.Ref)).set("sha", from(c.Base.SHA)))
	}
	return o
}

// payloadReviewer sets who was asked to review, or no longer is: a person, or a
// team as requested_teams lists it. A team the installation can't see is in no
// list it reads, and what its payload would have isn't documented.
func (s *service) payloadReviewer(ctx context.Context, x *exchange, o *obj, org string, about webhook.AboutPull) error {
	if about.Team == "" {
		a, err := s.reader.User(ctx, about.Reviewer)
		if err != nil {
			return fmt.Errorf("payload reviewer: %w", err)
		}
		o.set("requested_reviewer", x.simpleUser(a.Actor))
		return nil
	}
	t, err := s.reader.Team(ctx, x.viewer, org, about.Team)
	if errors.Is(err, orgproj.ErrNotFound) {
		return x.notImplemented("a review request of a team the installation can't see (open question W27)")
	}
	if err != nil {
		return fmt.Errorf("payload team: %w", err)
	}
	team, err := s.teamInList(ctx, x, x.viewer, t)
	if err != nil {
		return err
	}
	o.set("requested_team", team)
	return nil
}
