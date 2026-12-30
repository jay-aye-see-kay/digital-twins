package prproj

import (
	"cmp"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The triggers beside a push, a pull request and a merge group (card 346,
// docs/actions.md#other-events): what a write did that the files of the default branch are
// for, but for a created ref's and a release's, which have their own, and a review's, which has its
// pull request's.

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
	eventRelease       = "release"
)

// Activities that several events have.
const (
	doneClosed        = "closed"
	doneCreated       = "created"
	doneEdited        = "edited"
	doneDeleted       = "deleted"
	doneDequeued      = "dequeued"
	doneCompleted     = "completed"
	doneOpened        = "opened"
	doneStatusChanged = "status_changed"
	donePublished     = "published"
	doneReleased      = "released"
	donePrereleased   = "prereleased"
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
	unknownPrerelease  = "event-unclear: whether a release that is changed into a pre-release is `prereleased` isn't documented (A78)"
)

// maxChained is "You can't use workflow_run to chain together more than three levels of
// workflows."
const maxChained = 3

// otherActivity is something a write did in a repository, one of the events above.
type otherActivity struct {
	event, activity string
	title           string // "" for the workflow's name
	unknown         string
	payload         []workflowplan.Field
}

// other is an activity as something the files of the default branch are for, with a run at its last
// commit: "Last commit on default branch". ok is false where there is no such file, or the harness
// tells of the runs.
func (h happened) other(repo orgproj.RepoAccess, a otherActivity, actor string) (t trigger, ok bool) {
	var tip string
	if !h.db.Get(`SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, []any{repo.ID, repo.DefaultBranch}, &tip) || !orgproj.StartsRuns(h.db, repo.ID) {
		return t, false
	}
	t = trigger{
		repo: repo, event: a.event, activity: a.activity, actor: actor, sha: tip, branch: repo.DefaultBranch, ref: gitmodel.HeadsPrefix + repo.DefaultBranch,
		files: workflowsAt(h.db, repo.ID, tip), from: tip, title: a.title, unknown: a.unknown,
	}
	t.known = func() map[string]workflowplan.Value {
		return withEvent(h.db, repo, a.event, actor, refKnown(h.db, repo, tip, repo.DefaultBranch, refBranch), a.activity, a.payload...)
	}
	return t, len(t.files) > 0
}

// listening is a repository by its name, if a workflow file is on its default branch.
func (h happened) listening(name string) (repo orgproj.RepoAccess, ok bool) {
	if !h.db.Has(`SELECT 1 FROM repos r JOIN git_branches b ON b.repo_id = r.id AND b.name = r.default_branch JOIN git_files f ON f.repo_id = r.id AND f.sha = b.tip_sha
		WHERE r.full_name_key = ? AND f.path > ? AND f.path < ?`, key(name), workflowDir, workflowDir+"\U0010FFFF") {
		return repo, false
	}
	repo, err := orgproj.InRepo(h.db, eventlog.Event{Actor: orgdomain.HarnessActor}, name)
	return repo, err == nil
}

func (h happened) allOf(name string, activities func(repo orgproj.RepoAccess) []otherActivity) (out []trigger) {
	repo, ok := h.listening(name)
	if !ok {
		return nil
	}
	for _, a := range activities(repo) {
		if t, ok := h.other(repo, a, h.ev.Actor); ok {
			out = append(out, t)
		}
	}
	return out
}

func activity(event, done string, payload ...workflowplan.Field) func(orgproj.RepoAccess) []otherActivity {
	return func(orgproj.RepoAccess) []otherActivity {
		return []otherActivity{{event: event, activity: done, payload: payload}}
	}
}

// others are what the write did to the repository that it names, but for refs, releases, pull
// requests and their reviews.
func (h happened) others() ([]trigger, error) { //nolint:cyclop,funlen // a case a write
	text := workflowplan.Text
	rule := func(repo, done, pattern string) []trigger {
		return h.allOf(repo, activity(eventRule, done, field("rule", workflowplan.Part(field("name", text(pattern))))))
	}
	label := func(repo, done, name string) []trigger {
		return h.allOf(repo, activity(eventLabel, done, field("label", labelNamed(name))))
	}
	checks := func(repo string, run int64) []trigger {
		return h.allOf(repo, func(orgproj.RepoAccess) []otherActivity { return h.onCheck(run) })
	}
	switch p := h.ev.Payload.(type) {
	case prdomain.LabelCreated:
		return label(p.Repo, doneCreated, p.Name), nil
	case prdomain.LabelChanged:
		name := p.Label
		if p.Name != nil {
			name = *p.Name
		}
		return h.allOf(p.Repo, activity(eventLabel, doneEdited, field("label", labelValue(h.db, p.Repo, name)))), nil
	case prdomain.LabelDeleted:
		return label(p.Repo, doneDeleted, p.Label), nil
	case prdomain.MilestoneCreated:
		return h.allOf(p.Repo, func(repo orgproj.RepoAccess) []otherActivity {
			var number int
			h.db.Get(`SELECT max(number) FROM milestones WHERE repo_id = ?`, []any{repo.ID}, &number)
			return []otherActivity{{event: eventMilestone, activity: doneCreated, payload: []workflowplan.Field{field("milestone", milestoneValue(h.db, p.Repo, number))}}}
		}), nil
	case prdomain.MilestoneChanged:
		return h.allOf(p.Repo, func(orgproj.RepoAccess) []otherActivity { return h.onMilestone(p) }), nil
	case prdomain.MilestoneDeleted:
		return h.allOf(p.Repo, activity(eventMilestone, doneDeleted, field("milestone", workflowplan.Part(field("number", workflowplan.Number(float64(p.Number))))))), nil
	case prdomain.StatusPosted:
		return h.allOf(p.Repo, activity(eventStatus, "", statusFields(p)...)), nil
	case prdomain.BranchProtectionRuleCreated:
		return rule(p.Repo, doneCreated, p.Pattern), nil
	case prdomain.BranchProtectionRuleEdited:
		return rule(p.Repo, doneEdited, cmp.Or(p.NewPattern, p.Pattern)), nil
	case prdomain.BranchProtectionRuleDeleted:
		return rule(p.Repo, doneDeleted, p.Pattern), nil
	case prdomain.CheckRunCreated:
		return checks(p.Repo, h.ev.Seq), nil
	case prdomain.CheckRunUpdated:
		return checks(p.Repo, p.Run), nil
	case prdomain.CheckRunRerequested:
		return checks(p.Repo, p.Run), nil
	case prdomain.CheckRunActionRequested:
		return checks(p.Repo, p.Run), nil
	case prdomain.IssueCommentPosted:
		return h.commented(p.Repo, p.Number, doneCreated, h.ev.Seq, &p.Body), nil
	case prdomain.IssueCommentEdited:
		return h.commented(p.Repo, p.Number, doneEdited, p.Comment, &p.Body), nil
	case prdomain.IssueCommentDeleted:
		return h.commented(p.Repo, p.Number, doneDeleted, p.Comment, nil), nil
	case prdomain.IssueOpened:
		return h.allOf(p.Repo, func(orgproj.RepoAccess) []otherActivity { return h.onIssue(`i.id = ?`, ids.Child(h.ev.Seq, 1)) }), nil
	case prdomain.IssueTransferred:
		return append(
			h.allOf(p.Repo, func(orgproj.RepoAccess) []otherActivity { return h.onIssue(``) }),
			h.allOf(p.To, func(orgproj.RepoAccess) []otherActivity {
				return []otherActivity{{event: eventIssues, activity: doneOpened, unknown: unknownMoved}}
			})...), nil
	case prdomain.IssueEvent:
		repo, number := p.Issue()
		return h.allOf(repo, func(a orgproj.RepoAccess) []otherActivity {
			return h.onIssue(`i.repo_id = ? AND i.number = ?`, a.ID, number)
		}), nil
	case orgdomain.RepoStarred: // "when the workflow's repository is starred"
		return h.allOf(p.Repo, activity(eventWatch, "started")), nil
	case orgdomain.RepoForked:
		return h.allOf(p.Source, func(orgproj.RepoAccess) []otherActivity {
			forkee, _ := orgproj.InRepo(h.db, eventlog.Event{Actor: orgdomain.HarnessActor}, p.Owner+"/"+p.Name)
			return []otherActivity{{event: eventFork, payload: []workflowplan.Field{field("forkee", repoValue(forkee))}}}
		}), nil
	case orgdomain.RepoVisibilityChanged:
		if p.Visibility == orgdomain.Public {
			return h.allOf(p.Repo, activity(eventPublic, "")), nil
		}
	case pkgdomain.ContainerManifestPushed, pkgdomain.NPMVersionPublished:
		return h.published(), nil
	}
	return nil, nil
}

// published lists by name the runs for a package's new version, if a repository is linked to it.
func (h happened) published() []trigger {
	var repo string
	if !h.db.Get(`SELECT o.login || '/' || r.name FROM package_versions v JOIN packages p ON p.id = v.package_id JOIN repos r ON r.id = p.repo_id JOIN actors o ON o.id = r.owner_id WHERE v.id = ?`, []any{h.ev.Seq}, &repo) {
		return nil
	}
	return h.allOf(repo, func(orgproj.RepoAccess) []otherActivity {
		return []otherActivity{{event: eventPackage, activity: donePublished, unknown: unknownPackage}}
	})
}

func (h happened) onMilestone(p prdomain.MilestoneChanged) (out []otherActivity) {
	payload := []workflowplan.Field{field("milestone", milestoneValue(h.db, p.Repo, p.Number))}
	if p.Title != nil || p.Description != nil || p.DueOn != nil {
		out = append(out, otherActivity{event: eventMilestone, activity: doneEdited, payload: payload})
	}
	if p.State != nil {
		done := map[prdomain.MilestoneState]string{prdomain.MilestoneOpen: doneOpened, prdomain.MilestoneClosed: doneClosed}[*p.State]
		out = append(out, otherActivity{event: eventMilestone, activity: done, payload: payload})
	}
	return out
}

// suiteOver says every check run of an App's suite is over, of one that has any.
func suiteOver(db projection.DB, suite int64) bool {
	return db.Has(`SELECT 1 FROM check_suites s WHERE s.id = ? AND NOT s.rerequested AND EXISTS (SELECT 1 FROM check_runs c WHERE c.suite_id = s.id)
		AND NOT EXISTS (SELECT 1 FROM check_runs c WHERE c.suite_id = s.id AND c.status <> 'completed')`, suite)
}

// onCheck are what the write did to another App's check run, and to its suite. "To
// prevent recursive workflows, this event does not trigger workflows if the check run's check
// suite was created by GitHub Actions or if the check suite's head SHA is associated with
// GitHub Actions": a commit that a workflow run is of (believed, for the last words).
func (h happened) onCheck(run int64) (out []otherActivity) {
	var (
		suite            int64
		name, status     string
		conclusion, slug string
		sha              string
	)
	if !h.db.Get(`SELECT c.suite_id, c.name, c.status, COALESCE(c.conclusion, ''), a.slug, s.head_sha FROM check_runs c JOIN check_suites s ON s.id = c.suite_id JOIN apps a ON a.id = c.app_id
		WHERE c.id = ? AND c.job IS NULL AND NOT EXISTS (SELECT 1 FROM check_suites o WHERE o.repo_id = s.repo_id AND o.head_sha = s.head_sha AND o.app_id = ?)`, []any{run, orgdomain.ActionsAppID},
		&suite, &name, &status, &conclusion, &slug, &sha) {
		return nil
	}
	text := workflowplan.Text
	end := workflowplan.Null()
	if conclusion != "" {
		end = text(conclusion)
	}
	payload := []workflowplan.Field{field("check_run", workflowplan.Part(
		field("id", workflowplan.Number(float64(run))), field("name", text(name)), field("status", text(status)),
		field("conclusion", end), field("head_sha", text(sha)), field("app", workflowplan.Part(field("slug", text(key(slug))))),
	))}
	add := func(done, unknown string) {
		out = append(out, otherActivity{event: eventCheckRun, activity: done, unknown: unknown, payload: payload})
	}
	switch p := h.ev.Payload.(type) {
	case prdomain.CheckRunCreated:
		add(doneCreated, "")
		if p.Conclusion != "" {
			add(doneCompleted, "") // as its webhook (W6)
		}
	case prdomain.CheckRunUpdated:
		if p.Conclusion != "" {
			unknown := ""
			if h.was.RunOver {
				unknown = unknownOverAgain
			}
			add(doneCompleted, unknown)
		}
	case prdomain.CheckRunRerequested:
		add("rerequested", "")
	case prdomain.CheckRunActionRequested:
		add("requested_action", "")
	}
	if !h.was.SuiteOver && suiteOver(h.db, suite) {
		out = append(out, otherActivity{event: eventCheckSuite, activity: doneCompleted, payload: []workflowplan.Field{field("check_suite", workflowplan.Part(
			field("id", workflowplan.Number(float64(suite))), field("head_sha", text(sha)), field("status", text(string(prdomain.CheckCompleted))),
		))}})
	}
	return out
}

// commented is what the write did to a comment of an issue, or of a pull request. body is nil for
// one that is gone.
func (h happened) commented(repo string, number int, done string, id int64, body *string) []trigger {
	return h.allOf(repo, func(a orgproj.RepoAccess) []otherActivity {
		is, _ := issueNow(h.db, `i.repo_id = ? AND i.number = ?`, a.ID, number)
		comment := []workflowplan.Field{field("id", workflowplan.Number(float64(id)))}
		if body != nil {
			comment = append(comment, field("body", workflowplan.Text(*body)))
		}
		var author string
		if h.db.Get(`SELECT a.login FROM issue_comments c JOIN actors a ON a.id = c.author_id WHERE c.id = ?`, []any{id}, &author) {
			comment = append(comment, field("user", accountValue(h.db, author)))
		}
		return []otherActivity{{event: eventIssueComment, activity: done, title: is.title, payload: []workflowplan.Field{field("issue", issueValue(h.db, is)), field("comment", workflowplan.Part(comment...))}}}
	})
}

// onIssue are what the write did to a plain issue, as the issues webhook has it: the one that a
// query finds, or if that is "" one that is gone. A status of it that moved is one of its own: the
// run is started "an extra time when an issue is created, closed, or reopened, and when assigning an
// issue changes its status".
func (h happened) onIssue(where string, args ...any) (out []otherActivity) { //nolint:cyclop,funlen,gocognit // a case a write
	var is issueFacts
	there := false
	if where != "" {
		is, there = issueNow(h.db, where, args...)
	}
	value := h.was.Issue
	if value == nil {
		if !there {
			return nil
		}
		value = new(issueValue(h.db, is))
	}
	if is.pull != 0 {
		return nil // a pull request's is pullTriggers'
	}
	title := is.title
	if !there {
		title = h.was.Title
	}
	add := func(done, unknown string, more ...workflowplan.Field) {
		out = append(out, otherActivity{event: eventIssues, activity: done, unknown: unknown, title: title, payload: append([]workflowplan.Field{field("issue", *value)}, more...)})
	}
	moves := false // its status with it
	switch p := h.ev.Payload.(type) {
	case prdomain.IssueOpened:
		add(doneOpened, "")
		moves = true
		if p.Milestone != 0 {
			add(evMilestoned, unknownFirstFacets)
		}
		if len(p.Assignees) > 0 {
			add(evAssigned, unknownFirstFacets)
		}
		if len(p.Labels) > 0 {
			add(evLabeled, unknownFirstFacets)
		}
		if p.Type != "" {
			add("typed", unknownFirstFacets)
		}
	case prdomain.IssueClosed:
		add(doneClosed, "")
		moves = true
	case prdomain.IssueReopened:
		add("reopened", "")
		moves = true
	case prdomain.IssueReasonChanged:
		add(doneStatusChanged, unknownReason)
	case prdomain.IssueEdited:
		if h.was.Title != is.title || h.was.Body != is.body {
			add(doneEdited, "")
		}
	case prdomain.IssueLabeled:
		add(evLabeled, "", field("label", labelValue(h.db, p.Repo, p.Label)))
	case prdomain.IssueUnlabeled:
		add(evUnlabeled, "", field("label", labelValue(h.db, p.Repo, p.Label)))
	case prdomain.IssueAssigned:
		add(evAssigned, "", field("assignee", accountValue(h.db, p.User)))
		moves = true
	case prdomain.IssueUnassigned:
		add(evUnassigned, "", field("assignee", accountValue(h.db, p.User)))
		moves = true
	case prdomain.IssueMilestoned:
		if h.was.Milestone != 0 {
			add(evDemilestoned, unknownStone)
		}
		add(evMilestoned, "", field("milestone", milestoneValue(h.db, p.Repo, p.Milestone)))
	case prdomain.IssueDemilestoned:
		add(evDemilestoned, "", field("milestone", milestoneValue(h.db, p.Repo, h.was.Milestone)))
	case prdomain.IssueLocked:
		if !h.was.Locked {
			add(evLocked, "")
		}
	case prdomain.IssueUnlocked:
		if h.was.Locked {
			add(evUnlocked, "")
		}
	case prdomain.IssueTypeChanged:
		switch {
		case h.was.Type != 0 && is.typeID != 0:
			add("typed", unknownType)
		case is.typeID != 0:
			add("typed", "")
		default:
			add("untyped", "")
		}
	case prdomain.IssuePinned:
		add(evPinned, "")
	case prdomain.IssueUnpinned:
		add(evUnpinned, "")
	case prdomain.IssueDeleted:
		add(doneDeleted, "")
	case prdomain.IssueTransferred:
		add(evTransferred, "")
	}
	if now := is.planning(); moves && now != h.was.Planning {
		from := workflowplan.Null()
		if h.was.Planning != (prdomain.PlanningStatus{}) {
			from = statusValue(h.was.Planning)
		}
		add(doneStatusChanged, "", field("status", statusValue(now)), field("changes", workflowplan.Map(field("status", workflowplan.Map(field("from", from))))))
	}
	return out
}

// onReview are what the write did to a review of a pull request, and to its comments,
// with the pull request it names; named is nil for any other.
func (h happened) onReview() (named prdomain.IssueEvent, activities []otherActivity) {
	number := func(id int64) workflowplan.Field { return field("id", workflowplan.Number(float64(id))) }
	add := func(event, done string, payload workflowplan.Field) {
		activities = append(activities, otherActivity{event: event, activity: done, payload: []workflowplan.Field{payload}})
	}
	switch p := h.ev.Payload.(type) {
	case prdomain.ReviewSubmitted:
		named = p
		id := cmp.Or(p.Review, h.ev.Seq)
		add(eventReview, "submitted", field("review", reviewValue(h.db, id, &p.Body)))
		for _, comment := range projection.All(h.db, scanOne[int64], `SELECT id FROM review_comments WHERE review_id = ? ORDER BY id`, id) {
			add(eventReviewComment, doneCreated, field("comment", workflowplan.Part(number(comment))))
		}
	case prdomain.ReviewEdited:
		named = p
		add(eventReview, doneEdited, field("review", reviewValue(h.db, p.Review, &p.Body)))
	case prdomain.ReviewDismissed:
		named = p
		add(eventReview, "dismissed", field("review", reviewValue(h.db, p.Review, nil)))
	case prdomain.ReviewCommentEdited:
		named = p
		add(eventReviewComment, doneEdited, field("comment", workflowplan.Part(number(p.Comment), field("body", workflowplan.Text(p.Body)))))
	case prdomain.ReviewCommentDeleted:
		named = p
		add(eventReviewComment, doneDeleted, field("comment", workflowplan.Part(number(p.Comment))))
	}
	return named, activities
}

// reviews are the reviews of a pull request, and their comments, which run the files
// of its test merge: "Last merge commit on the GITHUB_REF branch".
func (h happened) reviews() ([]trigger, error) {
	named, activities := h.onReview()
	if named == nil {
		return nil, nil
	}
	name, number := named.Issue()
	var pull int64
	h.db.Get(`SELECT p.id FROM pulls p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`, []any{key(name), number}, &pull)
	pr, repo, ok, err := h.runsOf(pull)
	if err != nil || !ok {
		return nil, err
	}
	var out []trigger
	for _, a := range activities {
		t, ok, err := h.pullTrigger(pr, repo, pullActivity{pull: pull, activity: a.activity, more: a.payload}, a.event, h.ev.Actor)
		if err != nil {
			return nil, err
		}
		if !ok {
			if t, ok = h.other(repo, otherActivity{event: a.event, activity: a.activity, unknown: unknownConflict}, h.ev.Actor); ok {
				t.sha, t.branch = pr.headSHA, pr.head
				out = append(out, t)
			}
			continue
		}
		t.admits, t.message = nil, ""
		if t.unknown, err = h.needsApproval(pr, repo, h.ev.Actor); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// refs are the branches and tags made, each with its own files, and those deleted, by
// repository and name.
func (h happened) refs() ([]trigger, error) {
	switch h.ev.Payload.(type) {
	case orgdomain.RepoCreated, orgdomain.RepoForked, orgdomain.RepoGenerated:
		return nil, nil
	}
	var out []trigger
	for _, m := range h.moves() {
		short, kind := m.short()
		if m.before != "" && m.after != "" || kind == refBranch && prdomain.IsQueueBranch(short) {
			continue
		}
		repo, err := repoAt(h.db, m.repo)
		if err != nil {
			return nil, err
		}
		payload := []workflowplan.Field{field("ref", workflowplan.Text(short)), field("ref_type", workflowplan.Text(kind))}
		a := otherActivity{event: eventDelete, payload: payload}
		if m.after != "" {
			a = otherActivity{event: eventCreate, payload: append(payload, field("master_branch", workflowplan.Text(repo.DefaultBranch)))}
		}
		if _, renamed := h.ev.Payload.(prdomain.BranchRenamed); renamed {
			a.unknown = unknownRename
		}
		t, ok := h.other(repo, a, h.ev.Actor)
		if m.after != "" { // "Last commit on the created branch or tag"
			if !m.tag && len(workflowsAt(h.db, m.repo, m.after)) == 0 {
				continue
			}
			if t, ok, err = h.at(repo, a, m.after, m.name, short, kind); err != nil {
				return nil, err
			}
		}
		if ok {
			out = append(out, t)
		}
	}
	return out, nil
}

// at is an activity as something the files of a branch's or a tag's own commit are for.
func (h happened) at(repo orgproj.RepoAccess, a otherActivity, sha, ref, short, kind string) (t trigger, ok bool, err error) {
	store, err := loadStore(h.db.Context(), h.db, repo.ID)
	if err != nil {
		return t, false, err
	}
	c, there := commitAt(store, sha)
	if !there || !orgproj.StartsRuns(h.db, repo.ID) || !h.db.Has(`SELECT 1 FROM git_branches WHERE repo_id = ? AND name = ?`, repo.ID, repo.DefaultBranch) {
		return t, false, nil
	}
	t = trigger{
		repo: repo, event: a.event, activity: a.activity, actor: h.ev.Actor, sha: c.SHA, branch: short, ref: ref,
		files: workflowsAt(h.db, repo.ID, c.SHA), from: c.SHA, title: a.title, unknown: a.unknown,
	}
	t.known = func() map[string]workflowplan.Value {
		return withEvent(h.db, repo, a.event, h.ev.Actor, refKnown(h.db, repo, c.SHA, short, kind), a.activity, a.payload...)
	}
	return t, len(t.files) > 0, nil
}

// releaseNow is a release, for the runs of its events.
type releaseNow struct {
	Repo              int64
	ID                int64
	Tag, Commit       string
	Draft, Prerelease bool
}

func releaseAt(db projection.DB, id int64) *releaseNow {
	r := &releaseNow{ID: id}
	if !db.Get(`SELECT repo_id, tag_name, commit_sha, draft, prerelease FROM releases WHERE id = ?`, []any{id}, &r.Repo, &r.Tag, &r.Commit, &r.Draft, &r.Prerelease) {
		return nil
	}
	return r
}

// onRelease are what the write did to a release, for workflows: none for a draft, as
// "workflows are not triggered for the created, edited, or deleted activity types for draft
// releases" (documented). is is the release after it, or as it was if it is gone.
//
//   - Made, published: `created` ("a release or pre-release was published without
//     previously being saved as a draft"), `published`, and `released` or `prereleased`.
//   - A draft published: `published`, and `released` unless it is a pre-release: "the
//     prereleased type will not trigger for pre-releases published from draft releases".
//   - Edited: `edited`, and `released` for "a pre-release [that] was changed to a release".
//   - Deleted: `deleted`.
func (h happened) onRelease() (is *releaseNow, done []otherActivity) {
	add := func(names ...string) {
		for _, name := range names {
			done = append(done, otherActivity{event: eventRelease, activity: name})
		}
	}
	was := h.was.Release
	switch p := h.ev.Payload.(type) {
	case prdomain.ReleaseCreated:
		is = releaseAt(h.db, h.ev.Seq)
		switch {
		case p.Draft:
		case p.Prerelease:
			add(doneCreated, donePublished, donePrereleased)
		default:
			add(doneCreated, donePublished, doneReleased)
		}
	case prdomain.ReleasePublished:
		if is = releaseAt(h.db, p.Release); was != nil && was.Draft {
			if add(donePublished); !was.Prerelease {
				add(doneReleased)
			}
		}
	case prdomain.ReleaseEdited:
		if is = releaseAt(h.db, p.Release); was == nil || was.Draft {
			break
		}
		switch add(doneEdited); {
		case p.Prerelease == nil || *p.Prerelease == was.Prerelease:
		case was.Prerelease:
			add(doneReleased)
		default:
			done = append(done, otherActivity{event: eventRelease, activity: donePrereleased, unknown: unknownPrerelease})
		}
	case prdomain.ReleaseDeleted:
		if is = was; was != nil && !was.Draft {
			add(doneDeleted)
		}
	}
	return is, done
}

// releases are the runs that a write about a release starts: of the workflow files of
// the release's commit, with "Last commit in the tagged release" as their commit and "Tag
// ref of release refs/tags/<tag_name>" as their ref (documented).
func (h happened) releases() ([]trigger, error) {
	is, done := h.onRelease()
	if is == nil || len(done) == 0 {
		return nil, nil
	}
	repo, err := repoAt(h.db, is.Repo)
	if err != nil {
		return nil, err
	}
	var out []trigger
	for _, a := range done {
		a.title = is.Tag
		a.payload = []workflowplan.Field{field(eventRelease, workflowplan.Part(
			field("id", workflowplan.Number(float64(is.ID))), field("tag_name", workflowplan.Text(is.Tag)),
			field("draft", workflowplan.Bool(is.Draft)), field("prerelease", workflowplan.Bool(is.Prerelease)),
		))}
		t, ok, err := h.at(repo, a, is.Commit, gitmodel.TagsPrefix+is.Tag, is.Tag, refTag)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, t)
		}
	}
	return out, nil
}

// runs are a workflow run's own, for the workflows that name it: requested, which "does
// not occur when a workflow is re-run", in progress as the first of its jobs starts, and
// completed. Nobody does those, so whose write it was doesn't matter.
func (h happened) runs() ([]trigger, error) {
	var out []trigger
	add := func(suite int64, done string) error {
		r, ok := runAt(h.db, suite)
		if !ok || r.chained >= maxChained {
			return nil
		}
		repo, err := repoAt(h.db, r.repo)
		if err != nil {
			return err
		}
		t, ok := h.other(repo, otherActivity{event: eventWorkflowRun, activity: done, payload: runFields(h.db, repo, r)}, r.by)
		if !ok {
			return nil
		}
		t.admits = func(on workflowfile.Trigger) (bool, error) {
			if ok, err := on.Workflow(r.name); !ok || err != nil {
				return ok, err //nolint:wrapcheck // it names the pattern
			}
			return on.Branch(r.branch) //nolint:wrapcheck // as above
		}
		t.byRun = r.id
		out = append(out, t)
		return nil
	}
	switch p := h.ev.Payload.(type) {
	case prdomain.WorkflowRunRequested:
		if err := add(ids.Child(h.ev.Seq, 1), "requested"); err != nil {
			return nil, err
		}
	case prdomain.CheckRunUpdated:
		var suite int64
		if p.Runner != nil && h.db.Get(`SELECT c.suite_id FROM check_runs c JOIN workflow_runs r ON r.suite_id = c.suite_id WHERE c.id = ?1
			AND NOT EXISTS (SELECT 1 FROM check_runs o WHERE o.suite_id = c.suite_id AND o.attempt = r.run_attempt AND o.copy_of IS NULL AND o.began_at IS NOT NULL AND o.id <> c.id)`, []any{p.Run}, &suite) {
			if err := add(suite, "in_progress"); err != nil {
				return nil, err
			}
		}
	}
	for _, suite := range h.over {
		if err := add(suite, doneCompleted); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ranNow is a workflow run as its own event has it.
type ranNow struct {
	suite, id, repo        int64
	name, path, event      string
	branch, sha, title, by string
	first                  string // who triggered it
	number, attempt        int
	chained                int
	stop                   prdomain.Stop
	waits                  bool
}

func runAt(db projection.DB, suite int64) (r ranNow, ok bool) {
	r.suite = suite
	return r, db.Get(`SELECT wr.run_id, s.repo_id, wr.workflow_name, w.path, wr.event, COALESCE(s.head_branch, ''), s.head_sha, wr.display_title, b.login, f.login, wr.run_number, wr.run_attempt, wr.chained, a.stop, a.waits
		FROM workflow_runs wr JOIN check_suites s ON s.id = wr.suite_id JOIN workflows w ON w.id = wr.workflow_id JOIN workflow_attempts a ON a.suite_id = wr.suite_id AND a.attempt = wr.run_attempt
			JOIN actors b ON b.id = a.actor_id JOIN actors f ON f.id = s.trigger_actor_id WHERE wr.suite_id = ?`, []any{suite},
		&r.id, &r.repo, &r.name, &r.path, &r.event, &r.branch, &r.sha, &r.title, &r.by, &r.first, &r.number, &r.attempt, &r.chained, &r.stop, &r.waits)
}

// runFields are the workflow run of a workflow_run, and its workflow.
func runFields(db projection.DB, repo orgproj.RepoAccess, r ranNow) []workflowplan.Field {
	text, number := workflowplan.Text, func(n int64) workflowplan.Value { return workflowplan.Number(float64(n)) }
	jobs, err := runJobs(db.Context(), db, r.suite)
	if err != nil {
		panic(err) // as DB's own do
	}
	plan, err := workflowPlan(db.Context(), db, r.suite)
	if err != nil {
		panic(err)
	}
	status, end := plan.State(jobs, r.stop, r.waits)
	conclusion := workflowplan.Null()
	if end != "" {
		conclusion = text(string(end))
	}
	run := []workflowplan.Field{
		field("id", number(r.id)), field("check_suite_id", number(r.suite)), field("name", text(r.name)), field("path", text(r.path)),
		field("event", text(r.event)), field("status", text(string(status))), field("conclusion", conclusion),
		field("head_branch", text(r.branch)), field("head_sha", text(r.sha)), field("run_attempt", number(int64(r.attempt))), field("run_number", number(int64(r.number))),
		field("display_title", text(r.title)), field("html_url", text(webURL(repo, "actions/runs", r.id))),
		field("actor", accountValue(db, r.first)), field("triggering_actor", accountValue(db, r.by)), field("repository", repoValue(repo)),
	}
	if store, err := loadStore(db.Context(), db, repo.ID); err == nil {
		if c, ok := store.Commit(r.sha); ok {
			run = append(run, field("head_commit", commitValue(c)))
		}
	}
	return []workflowplan.Field{
		field("workflow_run", workflowplan.Part(run...)),
		field("workflow", workflowplan.Part(field("name", text(r.name)), field("path", text(r.path)))),
	}
}

func webURL(repo orgproj.RepoAccess, kind string, number int64) string {
	return fmt.Sprintf("https://github.com/%s/%s/%d", repo.FullName, kind, number)
}

// issueFacts are an issue, or a pull request's side that is one.
type issueFacts struct {
	id, pull    int64 // pull is 0 for a plain issue
	repo        int64
	fullName    string
	number      int
	title, body string
	author      string
	state       prdomain.State
	reason      prdomain.StateReason
	locked      bool
	milestone   int
	typeID      int64
	assignees   int
}

func issueNow(db projection.DB, where string, args ...any) (is issueFacts, ok bool) {
	return is, db.Get(`SELECT i.id, COALESCE(i.pull_id, 0), i.repo_id, o.login || '/' || r.name, i.number, i.title, COALESCE(i.body, ''), a.login, i.state, COALESCE(i.state_reason, ''), i.locked,
			COALESCE((SELECT m.number FROM milestones m WHERE m.id = i.milestone_id), 0), COALESCE(i.type_id, 0), (SELECT count(*) FROM issue_assignees s WHERE s.issue_id = i.id)
		FROM issues i JOIN repos r ON r.id = i.repo_id JOIN actors o ON o.id = r.owner_id JOIN actors a ON a.id = i.author_id WHERE `+where, args,
		&is.id, &is.pull, &is.repo, &is.fullName, &is.number, &is.title, &is.body, &is.author, &is.state, &is.reason, &is.locked, &is.milestone, &is.typeID, &is.assignees)
}

func (is issueFacts) planning() prdomain.PlanningStatus {
	return prdomain.PlanningOf(is.state, is.reason, is.assignees)
}

// pullNow is a pull request.
type pullNow struct {
	issueFacts

	id                  int64
	draft, cross        bool // cross is that its head is a fork's
	base, head, headSHA string
	headRepo            int64 // 0 for one that is gone
	headOwner           string
}

func pullAt(db projection.DB, id int64) (pr pullNow, ok bool) {
	var there bool
	pr.issueFacts, there = issueNow(db, `i.pull_id = ?`, id)
	return pr, there && db.Get(`SELECT p.id, p.is_draft, p.head_repo_id IS NOT p.repo_id, p.base_branch, p.head_branch, COALESCE(p.head_sha, ''), COALESCE(p.head_repo_id, 0), a.login
		FROM pulls p JOIN actors a ON a.id = p.head_owner_id WHERE p.id = ?`, []any{id}, &pr.id, &pr.draft, &pr.cross, &pr.base, &pr.head, &pr.headSHA, &pr.headRepo, &pr.headOwner)
}

// valuesOf is a payload's list, of the values that a query names.
func valuesOf(db projection.DB, of func(string) workflowplan.Value, query string, args ...any) workflowplan.Value {
	names := projection.All(db, scanOne[string], query, args...)
	out := make([]workflowplan.Value, len(names))
	for i, name := range names {
		out[i] = of(name)
	}
	return workflowplan.List(out...)
}
