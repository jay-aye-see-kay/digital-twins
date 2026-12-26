package prdomain

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// The events that workflows run for on GitHub and that the twin starts nothing for yet: a
// file that listens for one that happens is listed by name (NotStarted), as a list without
// its run would be another list. Those of an organisation, a schedule and what no event here
// causes aren't among them (docs/actions.md#other-events).

func unbuilt(event string) string {
	return fmt.Sprintf("event-unbuilt: the twin doesn't start runs for `%s`", event)
}

// otherTriggers are what the event did that only such workflows are for. What a job does
// with its own token starts none.
func (d *Domain) otherTriggers(ev eventlog.Event, was runsBefore) []trigger {
	over := d.over
	d.over = nil
	var out unbuiltTriggers
	// A run's own events come of its jobs' reports, which GitHub Actions makes.
	if p, ok := ev.Payload.(WorkflowRunRequested); ok {
		out.run(d, d.state(p.Repo), "requested", ev.Actor, p.Name, p.Branch)
	}
	for _, r := range over {
		if s := r.rs.check.suite[r.suite]; s != nil {
			out.run(d, r.rs, "completed", s.triggerActor, s.name, s.branch)
		}
	}
	if causedByAJob(ev.Actor) {
		return out
	}
	if repo, event, activity, ok := unbuiltActivity(ev.Payload); ok && !d.isPulls(ev.Payload, event) {
		if t, ok := out.add(d, d.state(repo), event, activity, ev.Actor); ok {
			d.ofReviewed(ev.Payload, t)
		}
	}
	out.refs(d, ev, was)
	out.pullTargets(d, ev, was)
	return out
}

// isPulls says an `issues` activity is a pull request's, which pullTriggers has.
func (d *Domain) isPulls(p eventlog.Payload, event string) bool {
	named, ok := p.(IssueEvent)
	if !ok || event != "issues" {
		return false
	}
	repo, number := named.Issue()
	return d.state(repo).prs[number] != nil
}

// ofReviewed gives a review's trigger the pull request's head and the files of its test
// merge, where it has one.
func (d *Domain) ofReviewed(p eventlog.Payload, t *trigger) {
	named, ok := p.(IssueEvent)
	if !ok || t.event != "pull_request_review" && t.event != "pull_request_review_comment" {
		return
	}
	_, number := named.Issue()
	if of, ok := d.pullTrigger(pullActivity{pullIn: pullIn{t.rs, t.rs.prs[number]}, activity: t.activity}, t.actor); ok {
		t.sha, t.branch, t.from = of.sha, of.branch, of.from
	}
}

type unbuiltTriggers []trigger

// add adds a trigger that the files of the default branch are asked about. ok is false
// where none can start.
func (out *unbuiltTriggers) add(d *Domain, rs *repoState, event, activity, actor string) (t *trigger, ok bool) {
	info, _ := d.org.Repo(rs.fullName)
	tip, there := d.git(rs).Tip(info.DefaultBranch)
	if !there || !d.org.StartsRuns(rs.fullName) {
		return nil, false
	}
	*out = append(*out, trigger{
		rs: rs, event: event, activity: activity, actor: actor, sha: tip.SHA, branch: info.DefaultBranch, from: tip,
		admits: func(workflowfile.Trigger) (bool, error) { return true, nil }, unknown: unbuilt(event),
	})
	return &(*out)[len(*out)-1], true
}

// run adds a workflow run's own.
func (out *unbuiltTriggers) run(d *Domain, rs *repoState, activity, actor, name, branch string) {
	t, ok := out.add(d, rs, "workflow_run", activity, actor)
	if !ok {
		return
	}
	t.admits = func(on workflowfile.Trigger) (bool, error) {
		if ok, err := on.Workflow(name); !ok || err != nil {
			return ok, err //nolint:wrapcheck // it names the pattern
		}
		return on.Branch(branch)
	}
}

// refs adds the branches and tags made, each with its own files, and those deleted.
func (out *unbuiltTriggers) refs(d *Domain, ev eventlog.Event, was runsBefore) {
	for rs, before := range was.refs {
		if d.current(rs.fullName) != rs {
			continue
		}
		now := d.git(rs).RefMap()
		for _, ref := range slices.Sorted(maps.Keys(now)) {
			c, ok := commitAt(d.git(rs), now[ref])
			if before[ref] != "" || !isBranchOrTag(ref) || !ok || tooManyTogether(ev.Payload, strings.HasPrefix(ref, gitmodel.TagsPrefix)) {
				continue
			}
			if t, ok := out.add(d, rs, "create", "", ev.Actor); ok {
				t.from, t.sha, t.branch = c, c.SHA, strings.TrimPrefix(strings.TrimPrefix(ref, gitmodel.HeadsPrefix), gitmodel.TagsPrefix)
			}
		}
		for ref := range before {
			if now[ref] == "" && isBranchOrTag(ref) && !tooManyTogether(ev.Payload, strings.HasPrefix(ref, gitmodel.TagsPrefix)) {
				out.add(d, rs, "delete", "", ev.Actor)
				break
			}
		}
	}
}

// pullTargets adds what the event did to pull requests, for the base's own files.
func (out *unbuiltTriggers) pullTargets(d *Domain, ev eventlog.Event, was runsBefore) {
	for _, a := range d.pullActivities(ev, was) {
		info, _ := d.org.Repo(a.rs.fullName)
		if a.pr.cross() && info.Private {
			continue
		}
		if t, ok := out.add(d, a.rs, workflowfile.EventPullTarget, a.activity, ev.Actor); ok {
			t.admits, t.sha, t.branch = d.pullAdmits(a.pullIn), d.headSHA(a.rs, a.pr), a.pr.head // observed
		}
	}
}

func isBranchOrTag(ref string) bool {
	return strings.HasPrefix(ref, gitmodel.HeadsPrefix) && !IsQueueBranch(strings.TrimPrefix(ref, gitmodel.HeadsPrefix)) || strings.HasPrefix(ref, gitmodel.TagsPrefix)
}

// unbuiltActivity is the webhook event and activity that an event is, of those that one
// alone causes. An `issues` one is a pull request's own if it is about one.
func unbuiltActivity(p eventlog.Payload) (repo, event, activity string, ok bool) { //nolint:funlen // a row an event
	const (
		issues, comment, review, reviewComment = "issues", "issue_comment", "pull_request_review", "pull_request_review_comment"
		created, edited, deleted               = "created", "edited", "deleted"
	)
	row := func(repo, event, activity string) (string, string, string, bool) { return repo, event, activity, true }
	switch p := p.(type) {
	case IssueOpened:
		return row(p.Repo, issues, "opened")
	case IssueClosed:
		return row(p.Repo, issues, string(Closed))
	case IssueReopened:
		return row(p.Repo, issues, "reopened")
	case IssueEdited:
		return row(p.Repo, issues, edited)
	case IssueLabeled:
		return row(p.Repo, issues, "labeled")
	case IssueUnlabeled:
		return row(p.Repo, issues, "unlabeled")
	case IssueAssigned:
		return row(p.Repo, issues, "assigned")
	case IssueUnassigned:
		return row(p.Repo, issues, "unassigned")
	case IssueMilestoned:
		return row(p.Repo, issues, "milestoned")
	case IssueDemilestoned:
		return row(p.Repo, issues, "demilestoned")
	case IssueLocked:
		return row(p.Repo, issues, "locked")
	case IssueUnlocked:
		return row(p.Repo, issues, "unlocked")
	case IssueCommentPosted:
		return row(p.Repo, comment, created)
	case IssueCommentEdited:
		return row(p.Repo, comment, edited)
	case IssueCommentDeleted:
		return row(p.Repo, comment, deleted)
	case ReviewSubmitted:
		return row(p.Repo, review, "submitted")
	case ReviewEdited:
		return row(p.Repo, review, edited)
	case ReviewDismissed:
		return row(p.Repo, review, "dismissed")
	case ReviewCommentEdited:
		return row(p.Repo, reviewComment, edited)
	case ReviewCommentDeleted:
		return row(p.Repo, reviewComment, deleted)
	case LabelCreated:
		return row(p.Repo, "label", created)
	case LabelChanged:
		return row(p.Repo, "label", edited)
	case LabelDeleted:
		return row(p.Repo, "label", deleted)
	case MilestoneCreated:
		return row(p.Repo, "milestone", created)
	case MilestoneChanged:
		if p.State != nil {
			return row(p.Repo, "milestone", map[MilestoneState]string{MilestoneOpen: "opened", MilestoneClosed: string(Closed)}[*p.State])
		}
		return row(p.Repo, "milestone", edited)
	case MilestoneDeleted:
		return row(p.Repo, "milestone", deleted)
	case StatusPosted:
		return row(p.Repo, "status", "")
	case CheckRunCreated:
		return row(p.Repo, "check_run", created)
	case CheckRunUpdated:
		return p.Repo, "check_run", "completed", p.Conclusion != ""
	case BranchProtectionRuleCreated:
		return row(p.Repo, "branch_protection_rule", created)
	case BranchProtectionRuleEdited:
		return row(p.Repo, "branch_protection_rule", edited)
	case BranchProtectionRuleDeleted:
		return row(p.Repo, "branch_protection_rule", deleted)
	}
	return "", "", "", false
}
