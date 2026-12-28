package prdomain

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// The triggers beside a push, a pull request and a merge group (card 346,
// docs/actions.md#other-events): what an event did that the files of the default branch are
// for, but for a created ref's, which has its own, and a review's, which has its pull
// request's. What each has as `github.event` is in actions_payloads.go.

// The events that workflows run for, by the webhooks' names.
const (
	eventIssues        = "issues"
	eventIssueComment  = "issue_comment"
	eventReview        = "pull_request_review"
	eventReviewComment = "pull_request_review_comment"
	eventLabel         = "label"
	eventMilestone     = "milestone"
	eventStatus        = "status"
	eventCheckRun      = "check_run"
	eventCheckSuite    = "check_suite"
	eventRule          = "branch_protection_rule"
	eventCreate        = "create"
	eventDelete        = "delete"
	eventWorkflowRun   = "workflow_run"
	eventWatch         = "watch"
	eventFork          = "fork"
	eventPublic        = "public"
	eventPackage       = "registry_package"
)

// Activities that several events have.
const (
	doneCreated       = "created"
	doneEdited        = "edited"
	doneDeleted       = "deleted"
	doneCompleted     = "completed"
	doneOpened        = "opened"
	doneStatusChanged = "status_changed"
)

// Why the twin can't say what GitHub starts.
const (
	unknownFirstFacets = "event-unclear: whether what an issue is opened with is an activity besides `opened` isn't documented (W80)"
	unknownStone       = "event-unclear: whether going from one milestone to another is a `demilestoned` too isn't documented (W81)"
	unknownType        = "event-unclear: whether another type for an issue that has one is `typed`, `untyped` or both isn't documented (W81)"
	unknownReason      = "event-unclear: what giving a closed issue another reason is isn't documented (W83)"
	unknownMoved       = "event-unclear: what a transferred issue is where it goes isn't documented (W82)"
	unknownOverAgain   = "event-unclear: what one that is completed again is isn't documented (W35)"
	unknownConflict    = "event-unclear: which commit a review is run for of a pull request that conflicts with its base isn't documented"
	unknownPackage     = "event-unbuilt: which commit a published package is of isn't known here"
)

// maxChained is "You can't use workflow_run to chain together more than three levels of
// workflows."
const maxChained = 3

// otherActivity is something an event did in a repository, one of the events above.
type otherActivity struct {
	event, activity string
	title           string // "" for the workflow's name
	unknown         string
	payload         func() []workflowplan.Field
}

// otherTriggers are what the event did that such workflows are for. What a job does with
// its own token starts none.
func (d *Domain) otherTriggers(ev eventlog.Event, was runsBefore) []trigger {
	out := d.runTriggers(ev, was)
	if causedByAJob(ev.Actor) {
		return out
	}
	if repo, ok := repoOfActivity(ev.Payload); ok {
		for _, a := range d.activitiesOf(ev, was, repo) {
			out = append(out, d.otherTrigger(d.state(repo), a, ev.Actor)...)
		}
	}
	if p, ok := ev.Payload.(IssueTransferred); ok {
		out = append(out, d.otherTrigger(d.state(p.To), otherActivity{event: eventIssues, activity: doneOpened, unknown: unknownMoved}, ev.Actor)...)
	}
	out = append(out, d.reviewTriggers(ev)...)
	out = append(out, d.releaseTriggers(ev, was)...)
	out = append(out, d.refTriggers(ev, was)...)
	return append(out, d.targetTriggers(ev, was)...)
}

// orgApplied is what an event of the organisation domain brings on: the workflows on what it
// did to a repository, and the schedules that begin or end with it.
func (d *Domain) orgApplied(ev eventlog.Event) {
	var (
		repo string
		a    otherActivity
	)
	switch p := ev.Payload.(type) {
	case orgdomain.RepoStarred:
		repo, a = p.Repo, otherActivity{event: eventWatch, activity: "started"} // "when the workflow's repository is starred"
	case orgdomain.RepoForked:
		repo, a = p.Source, otherActivity{event: eventFork, payload: func() []workflowplan.Field {
			return []workflowplan.Field{field("forkee", d.repoValue(p.Owner+"/"+p.Name))}
		}}
	case orgdomain.RepoVisibilityChanged:
		if p.Visibility == orgdomain.Public {
			repo, a = p.Repo, otherActivity{event: eventPublic}
		}
	case orgdomain.RepoSettingsChanged:
		if p.DefaultBranch != nil {
			d.schedulesOf(ev, d.state(p.Repo))
		}
		return
	case orgdomain.RepoArchived:
		d.schedulesOf(ev, d.state(p.Repo))
		return
	case orgdomain.RepoUnarchived:
		d.schedulesOf(ev, d.state(p.Repo))
		return
	case orgdomain.RepoGenerated:
		d.schedulesOf(ev, d.state(p.Owner+"/"+p.Name))
		return
	case orgdomain.WorkflowRunsSet, orgdomain.RepoDeleted:
		d.allSchedules(ev)
		return
	}
	if repo == "" {
		return
	}
	d.starting = nil
	for _, t := range d.otherTrigger(d.state(repo), a, ev.Actor) {
		d.start(ev, t)
	}
}

// Published lists by name the runs for a package that was published for a repository
// (pkgdomain.OnPublished), none if a job did it with its own token.
func (d *Domain) Published(ev eventlog.Event, repo string) {
	d.starting = nil
	if causedByAJob(ev.Actor) {
		return
	}
	for _, t := range d.otherTrigger(d.state(repo), otherActivity{event: eventPackage, activity: "published", unknown: unknownPackage}, ev.Actor) {
		d.start(ev, t)
	}
}

// otherTrigger is an activity as something the files of the default branch are for; none
// where there is no such branch, or the harness tells of the runs.
func (d *Domain) otherTrigger(rs *repoState, a otherActivity, actor string) []trigger {
	info, _ := d.org.Repo(rs.fullName)
	tip, there := d.git(rs).Tip(info.DefaultBranch)
	if !there || !d.org.StartsRuns(rs.fullName) {
		return nil
	}
	payload := a.payload
	if payload == nil {
		payload = func() []workflowplan.Field { return nil }
	}
	t := d.onDefault(rs, tip, info.DefaultBranch, a.event, a.activity, actor, payload)
	t.title, t.unknown = a.title, a.unknown
	return []trigger{t}
}

// repoOfActivity is the repository an event names that such workflows may be for.
func repoOfActivity(p eventlog.Payload) (string, bool) { //nolint:cyclop // a row an event
	switch p := p.(type) {
	case LabelCreated:
		return p.Repo, true
	case LabelChanged:
		return p.Repo, true
	case LabelDeleted:
		return p.Repo, true
	case MilestoneCreated:
		return p.Repo, true
	case MilestoneChanged:
		return p.Repo, true
	case MilestoneDeleted:
		return p.Repo, true
	case StatusPosted:
		return p.Repo, true
	case CheckRunCreated:
		return p.Repo, true
	case CheckRunUpdated:
		return p.Repo, true
	case CheckRunRerequested:
		return p.Repo, true
	case CheckRunActionRequested:
		return p.Repo, true
	case BranchProtectionRuleCreated:
		return p.Repo, true
	case BranchProtectionRuleEdited:
		return p.Repo, true
	case BranchProtectionRuleDeleted:
		return p.Repo, true
	case IssueOpened:
		return p.Repo, true
	case IssueEvent:
		repo, _ := p.Issue()
		return repo, true
	}
	return "", false
}

// activitiesOf are what an event did in the repository it names, but for pull requests and
// their reviews.
func (d *Domain) activitiesOf(ev eventlog.Event, was runsBefore, repo string) []otherActivity {
	rs := d.state(repo)
	one := func(event, activity string, payload ...workflowplan.Field) []otherActivity {
		return []otherActivity{{event: event, activity: activity, payload: func() []workflowplan.Field { return payload }}}
	}
	switch p := ev.Payload.(type) {
	case LabelCreated:
		return one(eventLabel, doneCreated, field("label", labelNamed(p.Name)))
	case LabelChanged:
		name := p.Label
		if p.Name != nil {
			name = *p.Name
		}
		return one(eventLabel, doneEdited, field("label", labelValue(rs, name)))
	case LabelDeleted:
		return one(eventLabel, doneDeleted, field("label", labelNamed(p.Label)))
	case MilestoneCreated:
		return one(eventMilestone, doneCreated, field("milestone", milestoneValue(rs, rs.nextMilestone)))
	case MilestoneChanged:
		return milestoneActivities(rs, p)
	case MilestoneDeleted:
		return one(eventMilestone, doneDeleted, field("milestone", workflowplan.Part(field("number", workflowplan.Number(float64(p.Number))))))
	case StatusPosted:
		return []otherActivity{{event: eventStatus, payload: func() []workflowplan.Field { return statusFields(p) }}}
	case BranchProtectionRuleCreated:
		return one(eventRule, doneCreated, field("rule", workflowplan.Part(field("name", workflowplan.Text(p.Pattern)))))
	case BranchProtectionRuleEdited:
		return one(eventRule, doneEdited, field("rule", workflowplan.Part(field("name", workflowplan.Text(cmp.Or(p.NewPattern, p.Pattern))))))
	case BranchProtectionRuleDeleted:
		return one(eventRule, doneDeleted, field("rule", workflowplan.Part(field("name", workflowplan.Text(p.Pattern)))))
	case CheckRunCreated, CheckRunUpdated, CheckRunRerequested, CheckRunActionRequested:
		return checkActivities(rs, ev, was)
	case IssueCommentPosted, IssueCommentEdited, IssueCommentDeleted:
		return d.commentActivities(rs, ev)
	}
	return d.issueActivities(rs, ev, was)
}

func milestoneActivities(rs *repoState, p MilestoneChanged) []otherActivity {
	payload := func() []workflowplan.Field {
		return []workflowplan.Field{field("milestone", milestoneValue(rs, p.Number))}
	}
	var out []otherActivity
	if p.Title != nil || p.Description != nil || p.DueOn != nil {
		out = append(out, otherActivity{event: eventMilestone, activity: doneEdited, payload: payload})
	}
	if p.State != nil {
		activity := map[MilestoneState]string{MilestoneOpen: doneOpened, MilestoneClosed: string(Closed)}[*p.State]
		out = append(out, otherActivity{event: eventMilestone, activity: activity, payload: payload})
	}
	return out
}

// checkActivities are what an event did to another App's check run, and to its suite. "To
// prevent recursive workflows, this event does not trigger workflows if the check run's check
// suite was created by GitHub Actions or if the check suite's head SHA is associated with
// GitHub Actions": a commit that a workflow run is of (believed, for the last words).
func checkActivities(rs *repoState, ev eventlog.Event, was runsBefore) []otherActivity {
	cs := rs.checks()
	id := ev.Seq // of one that is made
	switch p := ev.Payload.(type) {
	case CheckRunUpdated:
		id = p.Run
	case CheckRunRerequested:
		id = p.Run
	case CheckRunActionRequested:
		id = p.Run
	}
	run := cs.runs[id]
	if run == nil || run.job != 0 || cs.suite[run.suite] == nil || cs.ofActions(cs.suite[run.suite].sha) {
		return nil
	}
	suite := cs.suite[run.suite]
	payload := func() []workflowplan.Field {
		return []workflowplan.Field{field("check_run", checkRunValue(id, run, suite))}
	}
	add := func(out []otherActivity, activity, unknown string) []otherActivity {
		return append(out, otherActivity{event: eventCheckRun, activity: activity, unknown: unknown, payload: payload})
	}
	var out []otherActivity
	switch p := ev.Payload.(type) {
	case CheckRunCreated:
		out = add(out, doneCreated, "")
		if p.Conclusion != "" {
			out = add(out, doneCompleted, "") // as its webhook (W6)
		}
	case CheckRunUpdated:
		if p.Conclusion != "" {
			unknown := ""
			if was.runOver {
				unknown = unknownOverAgain
			}
			out = add(out, doneCompleted, unknown)
		}
	case CheckRunRerequested:
		out = add(out, "rerequested", "")
	case CheckRunActionRequested:
		out = add(out, "requested_action", "")
	}
	if cs.suiteOver(run.suite) && !was.suiteOver {
		out = append(out, otherActivity{event: eventCheckSuite, activity: doneCompleted, payload: func() []workflowplan.Field {
			return []workflowplan.Field{field("check_suite", workflowplan.Part(
				field("id", workflowplan.Number(float64(run.suite))), field("head_sha", workflowplan.Text(suite.sha)), field("status", workflowplan.Text(string(CheckCompleted))),
			))}
		}})
	}
	return out
}

// ofActions says a commit has a workflow run.
func (cs *checkState) ofActions(sha string) bool {
	for _, s := range cs.suite {
		if s.sha == sha && s.isActions() {
			return true
		}
	}
	return false
}

// suiteOver says every check run of an App's suite is over, of one that has any.
func (cs *checkState) suiteOver(id int64) bool {
	s := cs.suite[id]
	return s != nil && len(s.runs) > 0 && !s.rerequested &&
		!slices.ContainsFunc(s.runs, func(run int64) bool { return cs.runs[run] != nil && cs.runs[run].status != CheckCompleted })
}

func (d *Domain) commentActivities(rs *repoState, ev eventlog.Event) []otherActivity {
	var (
		number   int
		id       int64
		body     *string
		activity string
	)
	switch p := ev.Payload.(type) {
	case IssueCommentPosted:
		number, id, body, activity = p.Number, ev.Seq, &p.Body, doneCreated
	case IssueCommentEdited:
		number, id, body, activity = p.Number, p.Comment, &p.Body, doneEdited
	case IssueCommentDeleted:
		number, id, activity = p.Number, p.Comment, doneDeleted
	}
	is := rs.issues[number]
	return []otherActivity{{event: eventIssueComment, activity: activity, title: is.title, payload: func() []workflowplan.Field {
		comment := []workflowplan.Field{field("id", workflowplan.Number(float64(id)))}
		if body != nil {
			comment = append(comment, field("body", workflowplan.Text(*body)))
		}
		if c := is.issueCmts[id]; c != nil {
			comment = append(comment, field("user", d.accountValue(c.author)))
		}
		return []workflowplan.Field{field("issue", d.issueValue(rs, is)), field("comment", workflowplan.Part(comment...))}
	}}}
}

// issueActivities are what an event did to a plain issue, as the issues webhook has it. A
// status of it that moved is one of its own: the run is started "an extra time when an issue
// is created, closed, or reopened, and when assigning an issue changes its status".
func (d *Domain) issueActivities(rs *repoState, ev eventlog.Event, was runsBefore) []otherActivity { //nolint:funlen,cyclop,gocognit // a case an event
	var is *issue
	before := was.issue
	if _, ok := ev.Payload.(IssueOpened); ok {
		is = rs.issues[rs.nextNumber-1]
	} else if p, ok := ev.Payload.(IssueEvent); ok {
		_, number := p.Issue()
		if is = rs.issues[number]; is == nil {
			is = before.of // gone, or somewhere else
		}
	}
	if is == nil || is.pull != nil {
		return nil // a pull request's is pullTriggers'
	}
	var out []otherActivity
	add := func(activity, unknown string, more ...workflowplan.Field) {
		out = append(out, otherActivity{event: eventIssues, activity: activity, unknown: unknown, title: is.title, payload: func() []workflowplan.Field {
			return append([]workflowplan.Field{field("issue", d.issueValue(rs, is))}, more...)
		}})
	}
	moves := false // its status with it
	switch p := ev.Payload.(type) {
	case IssueOpened:
		add(doneOpened, "")
		moves = true
		if p.Milestone != 0 {
			add("milestoned", unknownFirstFacets)
		}
		if len(p.Assignees) > 0 {
			add("assigned", unknownFirstFacets)
		}
		if len(p.Labels) > 0 {
			add("labeled", unknownFirstFacets)
		}
		if p.Type != "" {
			add("typed", unknownFirstFacets)
		}
	case IssueClosed:
		add(string(Closed), "")
		moves = true
	case IssueReopened:
		add("reopened", "")
		moves = true
	case IssueReasonChanged:
		add(doneStatusChanged, unknownReason)
	case IssueEdited:
		if before.title != is.title || before.body != is.body {
			add(doneEdited, "")
		}
	case IssueLabeled:
		add("labeled", "", field("label", labelValue(rs, p.Label)))
	case IssueUnlabeled:
		add("unlabeled", "", field("label", labelValue(rs, p.Label)))
	case IssueAssigned:
		add("assigned", "", field("assignee", d.accountValue(p.User)))
		moves = true
	case IssueUnassigned:
		add("unassigned", "", field("assignee", d.accountValue(p.User)))
		moves = true
	case IssueMilestoned:
		if before.milestone != 0 {
			add("demilestoned", unknownStone)
		}
		add("milestoned", "", field("milestone", milestoneValue(rs, p.Milestone)))
	case IssueDemilestoned:
		add("demilestoned", "", field("milestone", milestoneValue(rs, before.milestone)))
	case IssueLocked:
		if !before.locked {
			add("locked", "")
		}
	case IssueUnlocked:
		if before.locked {
			add("unlocked", "")
		}
	case IssueTypeChanged:
		switch {
		case before.typeID != 0 && is.typeID != 0:
			add("typed", unknownType)
		case is.typeID != 0:
			add("typed", "")
		default:
			add("untyped", "")
		}
	case IssuePinned:
		add("pinned", "")
	case IssueUnpinned:
		add("unpinned", "")
	case IssueDeleted:
		add(doneDeleted, "")
	case IssueTransferred:
		add("transferred", "")
	}
	if now := planningOf(is); moves && now != before.planning {
		from := workflowplan.Null()
		if before.planning != (PlanningStatus{}) {
			from = before.planning.value()
		}
		add(doneStatusChanged, "", field("status", now.value()), field(payloadChanges, workflowplan.Map(field("status", workflowplan.Map(field("from", from))))))
	}
	return out
}

// reviewActivities are what an event did to a review of a pull request, and to its comments,
// with the pull request it names; named is nil for any other.
func (d *Domain) reviewActivities(ev eventlog.Event) (named IssueEvent, activities []otherActivity) {
	add := func(event, activity string, payload ...workflowplan.Field) {
		activities = append(activities, otherActivity{event: event, activity: activity, payload: func() []workflowplan.Field { return payload }})
	}
	review := func(id int64, body *string) workflowplan.Field {
		return field("review", d.reviewValue(ev.Payload, id, body))
	}
	comment := func(id int64, body *string) workflowplan.Field {
		fields := []workflowplan.Field{field("id", workflowplan.Number(float64(id)))}
		if body != nil {
			fields = append(fields, field("body", workflowplan.Text(*body)))
		}
		return field("comment", workflowplan.Part(fields...))
	}
	switch p := ev.Payload.(type) {
	case ReviewSubmitted:
		named = p
		id := p.Review
		if id == 0 {
			id = ev.Seq
		}
		add(eventReview, "submitted", review(id, &p.Body))
		for _, id := range d.commentsOf(p.Repo, p.Number, id) {
			add(eventReviewComment, doneCreated, field("comment", workflowplan.Part(field("id", workflowplan.Number(float64(id))))))
		}
	case ReviewEdited:
		named = p
		add(eventReview, doneEdited, review(p.Review, &p.Body))
	case ReviewDismissed:
		named = p
		add(eventReview, "dismissed", review(p.Review, nil))
	case ReviewCommentEdited:
		named = p
		add(eventReviewComment, doneEdited, comment(p.Comment, &p.Body))
	case ReviewCommentDeleted:
		named = p
		add(eventReviewComment, doneDeleted, comment(p.Comment, nil))
	}
	return named, activities
}

// reviewTriggers are the reviews of a pull request, and their comments, which run the files
// of its test merge: "Last merge commit on the GITHUB_REF branch".
func (d *Domain) reviewTriggers(ev eventlog.Event) []trigger {
	named, activities := d.reviewActivities(ev)
	if named == nil {
		return nil
	}
	repo, number := named.Issue()
	in := pullIn{d.state(repo), d.state(repo).prs[number]}
	info, _ := d.org.Repo(repo)
	if !d.org.StartsRuns(repo) || in.pr.cross() && info.Private {
		return nil
	}
	var out []trigger
	for _, a := range activities {
		payload := a.payload()
		t, ok := d.pullTrigger(pullActivity{pullIn: in, activity: a.activity, more: payload}, a.event, ev.Actor)
		if !ok {
			for _, t := range d.otherTrigger(in.rs, otherActivity{event: a.event, activity: a.activity, unknown: unknownConflict}, ev.Actor) {
				t.sha, t.branch = cmp.Or(d.headSHA(in.rs, in.pr), t.sha), in.pr.head
				out = append(out, t)
			}
			continue
		}
		t.admits, t.message = anyDispatch, ""
		if why := d.needsApproval(in, ev.Actor); why != "" {
			t.unknown = unknownApproval + why
		}
		out = append(out, t)
	}
	return out
}

// commentsOf are the comments a review has, by their IDs.
func (d *Domain) commentsOf(repo string, number int, review int64) []int64 {
	var out []int64
	for id, c := range d.state(repo).prs[number].reviewCmts {
		if c.review == review {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// refTriggers are the branches and tags made, each with its own files, and those deleted, by
// repository and name.
func (d *Domain) refTriggers(ev eventlog.Event, was runsBefore) []trigger {
	var out []trigger
	for _, rs := range byRepo(was.refs) {
		if d.current(rs.fullName) != rs {
			continue
		}
		info, _ := d.org.Repo(rs.fullName)
		now := d.git(rs).RefMap()
		for _, m := range madeAndGone(was.refs[rs], now) {
			short, kind := strings.TrimPrefix(m.ref, gitmodel.HeadsPrefix), refBranch
			if tag, ok := strings.CutPrefix(m.ref, gitmodel.TagsPrefix); ok {
				short, kind = tag, refTag
			}
			c, ok := commitAt(d.git(rs), now[m.ref])
			if tooManyTogether(ev.Payload, kind == refTag) || m.made && !ok {
				continue
			}
			a := otherActivity{event: eventDelete, payload: func() []workflowplan.Field {
				out := []workflowplan.Field{field("ref", workflowplan.Text(short)), field(ctxRefType, workflowplan.Text(kind))}
				if m.made {
					out = append(out, field("master_branch", workflowplan.Text(info.DefaultBranch)))
				}
				return out
			}}
			if m.made {
				a.event = eventCreate
			}
			if _, renamed := ev.Payload.(BranchRenamed); renamed {
				a.unknown = unknownRename
			}
			for _, t := range d.otherTrigger(rs, a, ev.Actor) {
				if m.made { // "Last commit on the created branch or tag"
					t.from, t.sha, t.branch, t.ref = c, c.SHA, short, m.ref
					t.known = func() map[string]workflowplan.Value {
						return d.withEvent(rs, eventCreate, ev.Actor, d.knownOf(rs, c, short, kind), "", a.payload()...)
					}
				}
				out = append(out, t)
			}
		}
	}
	return out
}

// refMade is a ref that was made, or that is gone.
type refMade struct {
	ref  string
	made bool
}

func madeAndGone(was, now map[string]string) []refMade {
	var out []refMade
	for ref := range now {
		if was[ref] == "" && isBranchOrTag(ref) {
			out = append(out, refMade{ref, true})
		}
	}
	for ref := range was {
		if now[ref] == "" && isBranchOrTag(ref) {
			out = append(out, refMade{ref, false})
		}
	}
	slices.SortFunc(out, func(a, b refMade) int { return cmp.Compare(a.ref, b.ref) })
	return out
}

func isBranchOrTag(ref string) bool {
	return strings.HasPrefix(ref, gitmodel.HeadsPrefix) && !IsQueueBranch(strings.TrimPrefix(ref, gitmodel.HeadsPrefix)) || strings.HasPrefix(ref, gitmodel.TagsPrefix)
}

// targetTriggers are what the event did to pull requests, for the workflows of the default
// branch: "This event runs in the context of the default branch of the base repository,
// rather than in the context of the merge commit", with a conflict too, and whoever
// contributes ("Workflows triggered by pull_request_target events are run in the context of
// the base branch and will always run, regardless of approval settings").
func (d *Domain) targetTriggers(ev eventlog.Event, was runsBefore) []trigger {
	var out []trigger
	for _, a := range d.pullActivities(ev, was) {
		info, _ := d.org.Repo(a.rs.fullName)
		if a.pr.cross() && info.Private {
			continue
		}
		actor := ev.Actor
		if a.activity == "dequeued" && !isDequeuing(ev.Payload) {
			actor = orgdomain.MergeQueueBot
		}
		head := d.headSHA(a.rs, a.pr)
		base, there := d.git(a.rs).Tip(a.pr.base)
		if head == "" || !there {
			continue
		}
		for _, t := range d.otherTrigger(a.rs, otherActivity{event: workflowfile.EventPullTarget, activity: a.activity, title: a.pr.title, unknown: a.unknown}, actor) {
			tip, branch := t.from, t.branch
			t.known = func() map[string]workflowplan.Value {
				return d.pullKnown(a, workflowfile.EventPullTarget, actor, d.knownOf(a.rs, tip, branch, refBranch), base.SHA, head)
			}
			t.admits, t.sha, t.branch = d.pullAdmits(a.pullIn), head, a.pr.head // observed
			out = append(out, t)
		}
	}
	return out
}

// runTriggers are a workflow run's own, for the workflows that name it: requested, which "does
// not occur when a workflow is re-run", in progress as the first of its jobs starts, and
// completed.
func (d *Domain) runTriggers(ev eventlog.Event, was runsBefore) []trigger {
	over := d.over
	d.over = nil
	var out []trigger
	add := func(rs *repoState, suite int64, activity string) {
		s := rs.checks().suite[suite]
		if s == nil || s.chained >= maxChained {
			return
		}
		for _, t := range d.otherTrigger(rs, otherActivity{event: eventWorkflowRun, activity: activity, payload: func() []workflowplan.Field {
			return d.runFields(rs, suite)
		}}, s.by) {
			t.admits = func(on workflowfile.Trigger) (bool, error) {
				if ok, err := on.Workflow(s.name); !ok || err != nil {
					return ok, err //nolint:wrapcheck // it names the pattern
				}
				return on.Branch(s.branch)
			}
			t.byRun = s.run
			out = append(out, t)
		}
	}
	switch p := ev.Payload.(type) {
	case WorkflowRunRequested:
		rs := d.state(p.Repo)
		for id, s := range rs.checks().suite {
			if s.run == ids.Child(ev.Seq, 2) {
				add(rs, id, "requested")
			}
		}
	case CheckRunUpdated:
		rs := d.state(p.Repo)
		if run := rs.checks().runs[p.Run]; run != nil && run.job != 0 && !was.runBegan && rs.checks().began(run.suite) {
			add(rs, run.suite, "in_progress")
		}
	}
	for _, r := range over {
		if r.rs.checks().suite[r.suite] != nil {
			add(r.rs, r.suite, doneCompleted)
		}
	}
	return out
}

// began says a runner has taken a job of a workflow run's latest attempt.
func (cs *checkState) began(suite int64) bool {
	s := cs.suite[suite]
	if s == nil {
		return false
	}
	for _, id := range s.jobs {
		if r := cs.runs[id]; r != nil && r.attempt == s.attempt && !r.copied && !r.started.IsZero() {
			return true
		}
	}
	return false
}

// spelled is a login as its account has it, of one the index keeps folded.
func (d *Domain) spelled(login string) string {
	if u, ok := d.org.OwnerByLogin("", login); ok {
		return u.Login
	}
	return login
}
