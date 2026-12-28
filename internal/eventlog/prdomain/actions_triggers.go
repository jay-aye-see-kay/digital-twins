package prdomain

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// The triggers of an event (card 324, docs/actions.md#what-a-workflow-file-starts): which
// refs it pushed, what it did to which pull requests, which merge groups it built.

// GitHub's limits on what is pushed and compared.
const (
	// "Events will not be created if more than 5,000 branches are pushed at once. Events
	// will not be created for tags when more than three tags are pushed at once."
	maxPushedBranches = 5000
	maxPushedTags     = 3
	// "If a push contains more than 1,000 commits, the workflow will always run."
	maxFilteredCommits = 1000
	// "If the generated diff contains more than 3,000 files and the files the workflow
	// filter matches are not in the first 3,000 returned by the filter, the workflow will
	// not run."
	maxFilteredFiles = 3000
)

// Why the twin can't say what GitHub starts, or can't make it.
const (
	unknownRename    = "event-unclear: what renaming a branch starts isn't documented (W54, W23)"
	unknownNewRepo   = "event-unclear: whether the branches of a new repository beside its default one are pushed isn't documented (W55)"
	unknownRetarget  = "event-unclear: whether the automatic change of a deleted base branch is an `edited` isn't documented (W7)"
	unknownAutoMerge = "event-unclear: whether GitHub's own disabling of auto-merge is an `auto_merge_disabled` isn't documented (W72, Q83)"
	unknownFacet     = "event-unclear: whether deleting a label or a milestone is an activity of each pull request that has it isn't documented (W25)"
	unknownMilestone = "event-unclear: whether going from one milestone to another is a `demilestoned` too isn't documented (W100)"
	unknownReopened  = "event-unclear: whether a pull request reopened with another head is a `synchronize` too isn't documented (W22)"
	unknownApproval  = "approval-needed: GitHub makes the run and it waits for somebody with write to approve it, which isn't modelled: "
)

// errRenameUnclear is a change that a path filter lets in, or doesn't, by a file's old name.
var errRenameUnclear = errors.New("rename-unclear")

// causedByAJob says that what an event did, a job did with its own token, which acts as
// GitHub Actions' bot: "events triggered by the GITHUB_TOKEN will not create a new workflow
// run", but for a pull request that it opens, reopens or pushes to.
func causedByAJob(actor string) bool { return orgdomain.IsActions(actor) }

// pushTriggers are the branches and tags the event pushed: a push, a merge, a write of
// contents, a ref made or moved, whichever way. One that is deleted starts nothing
// (believed, A47).
func (d *Domain) pushTriggers(ev eventlog.Event, was runsBefore) []trigger {
	if causedByAJob(ev.Actor) || len(was.refs) == 0 {
		return nil
	}
	var out []trigger
	for _, rs := range byRepo(was.refs) {
		if d.current(rs.fullName) != rs || !d.org.StartsRuns(rs.fullName) {
			continue
		}
		out = append(out, d.pushesTo(ev, rs, was.refs[rs])...)
	}
	return out
}

// byRepo are the repositories of a map, the oldest first.
func byRepo[V any](of map[*repoState]V) []*repoState {
	return slices.SortedFunc(maps.Keys(of), func(a, b *repoState) int { return cmp.Compare(a.repoID, b.repoID) })
}

func (d *Domain) pushesTo(ev eventlog.Event, rs *repoState, was map[string]string) []trigger {
	g := d.git(rs)
	now := g.RefMap()
	var own, groups []trigger
	for _, ref := range slices.Sorted(maps.Keys(now)) {
		if now[ref] == was[ref] {
			continue
		}
		branch, isBranch := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
		tag, isTag := strings.CutPrefix(ref, gitmodel.TagsPrefix)
		if !isBranch && !isTag || tooManyTogether(ev.Payload, isTag) {
			continue
		}
		c, ok := commitAt(g, now[ref])
		if !ok {
			continue // a tag of something else, which has no files
		}
		name := branch
		if isTag {
			name = tag
		}
		p := pushed{d: d, rs: rs, ref: ref, before: was[ref], after: now[ref], commit: c, was: was, actor: ev.Actor}
		t := trigger{
			rs: rs, event: workflowfile.EventPush, actor: ev.Actor, sha: c.SHA, branch: name, message: c.Message, from: c, ref: ref,
			admits: p.admits, known: p.known, title: subjectOf(c),
		}
		if _, renamed := ev.Payload.(BranchRenamed); renamed {
			t.unknown = unknownRename
		}
		if IsQueueBranch(branch) {
			t.actor, p.actor = orgdomain.MergeQueueBot, orgdomain.MergeQueueBot
			t.known = p.known
			groups = append(groups, t)
			continue
		}
		own = append(own, t)
	}
	return append(own, groups...)
}

// tooManyTogether says that a ref came with too many others for its events to be created.
func tooManyTogether(p eventlog.Payload, tag bool) bool {
	t := WrittenTogether(p)
	return t != nil && (t.Branches > maxPushedBranches || tag && t.Tags > maxPushedTags)
}

// commitAt is the commit that a ref points at, by an annotated tag too.
func commitAt(g *gitmodel.Store, sha string) (*gitmodel.Commit, bool) {
	if c, ok := g.Commit(sha); ok {
		return c, true
	}
	o, ok := g.Peel(sha)
	if !ok {
		return nil, false
	}
	return g.Commit(o.SHA)
}

func subjectOf(c *gitmodel.Commit) string {
	subject, _, _ := strings.Cut(c.Message, "\n")
	return subject
}

// startGenerated starts the runs of a repository made from a template: its default branch
// is pushed ("or when you create a repository from a template").
func (d *Domain) startGenerated(ev eventlog.Event, rs *repoState, defaultBranch string) {
	d.starting = nil
	if !d.org.StartsRuns(rs.fullName) {
		return
	}
	for _, t := range d.pushesTo(ev, rs, map[string]string{}) {
		if t.branch != defaultBranch {
			t.unknown = unknownNewRepo
		}
		d.start(ev, t)
	}
}

// pushed is one ref that was pushed.
type pushed struct {
	d             *Domain
	rs            *repoState
	ref           string
	before, after string // "" for a ref that is made
	commit        *gitmodel.Commit
	was           map[string]string // every ref before
	actor         string
}

func (p pushed) admits(t workflowfile.Trigger) (bool, error) {
	if tag, ok := strings.CutPrefix(p.ref, gitmodel.TagsPrefix); ok {
		return t.Tag(tag) //nolint:wrapcheck // it names the pattern
	}
	if ok, err := t.Branch(strings.TrimPrefix(p.ref, gitmodel.HeadsPrefix)); !ok || err != nil || !t.FiltersPaths() {
		return ok, err //nolint:wrapcheck // as above
	}
	g := p.d.git(p.rs)
	brought := p.brought()
	if len(brought) > maxFilteredCommits {
		return true, nil
	}
	base := p.before
	if base == "" {
		if len(brought) == 0 {
			return false, nil // nothing was pushed with the branch, so no file changed (believed)
		}
		// "Pushes to new branches: A two-dot diff against the parent of the ancestor of
		// the deepest commit pushed": along the first parents (believed).
		for sha := p.commit.SHA; brought[sha]; sha = base {
			if base = ""; len(mustCommit(g, sha).Parents) > 0 {
				base = mustCommit(g, sha).Parents[0]
			}
		}
	}
	return changedAdmits(t, g.DiffRange(base, p.commit.SHA))
}

func mustCommit(g *gitmodel.Store, sha string) *gitmodel.Commit {
	if c, ok := g.Commit(sha); ok {
		return c
	}
	return &gitmodel.Commit{}
}

// brought are the commits the push brought: to the branch, or for a new one to the
// repository.
func (p pushed) brought() map[string]bool {
	have := []string{p.before}
	if p.before == "" {
		have = nil
		for _, sha := range p.was {
			if c, ok := commitAt(p.d.git(p.rs), sha); ok {
				have = append(have, c.SHA)
			}
		}
		slices.Sort(have)
		have = slices.Compact(have)
	}
	return p.d.git(p.rs).Missing(p.commit.SHA, have)
}

// changedAdmits asks a trigger's path filters about a change. Whether a renamed file counts
// under its old name too isn't documented, so where that decides it is refused.
func changedAdmits(t workflowfile.Trigger, files []gitmodel.FileDiff) (bool, error) {
	files = files[:min(len(files), maxFilteredFiles)]
	now, both := make([]string, 0, len(files)), make([]string, 0, len(files))
	for _, f := range files {
		now = append(now, f.Path)
		both = append(both, f.Path)
		if f.PreviousPath != "" {
			both = append(both, f.PreviousPath)
		}
	}
	byNew, err := t.Changed(now)
	if err != nil {
		return false, err //nolint:wrapcheck // it names the pattern
	}
	byBoth, err := t.Changed(both)
	if err != nil {
		return false, err //nolint:wrapcheck // as above
	}
	if byNew != byBoth {
		return false, fmt.Errorf("%w: whether a renamed file counts under its old name too isn't documented, and here that decides", errRenameUnclear)
	}
	return byNew, nil
}

// groupTriggers are the merge groups an event had a queue build, by the queue's bot.
func (d *Domain) groupTriggers(was runsBefore) []trigger {
	var out []trigger
	for _, q := range d.standingQueues() {
		if _, asked := was.refs[q.rs]; !asked || !d.org.StartsRuns(q.rs.fullName) {
			continue
		}
		for _, e := range q.entries {
			if e.Group == nil || was.pulls[q.rs.prs[e.Number]].group == e.Group.Commit {
				continue
			}
			c, ok := d.git(q.rs).Commit(e.Group.Commit)
			if !ok {
				continue
			}
			branch := QueueBranch(q.base, e.Number, e.Group.Parent)
			base := q.base
			t := trigger{
				rs: q.rs, event: workflowfile.EventMergeGroup, activity: "checks_requested", actor: orgdomain.MergeQueueBot, sha: c.SHA, branch: branch,
				from: c, title: subjectOf(c), ref: gitmodel.HeadsPrefix + branch,
				admits: func(t workflowfile.Trigger) (bool, error) { return t.Branch(base) },
			}
			t.known = func() map[string]workflowplan.Value {
				return d.withEvent(q.rs, t.event, t.actor, map[string]workflowplan.Value{
					ctxSHA: workflowplan.Text(c.SHA), ctxRefType: workflowplan.Text(refBranch),
				}, t.activity, workflowplan.Field{Name: "merge_group", Value: workflowplan.Part(
					field("head_sha", workflowplan.Text(c.SHA)), field("head_ref", workflowplan.Text(t.ref)),
					field("base_sha", workflowplan.Text(e.Group.Parent)), field(ctxBaseRef, workflowplan.Text(gitmodel.HeadsPrefix+base)),
					field("head_commit", commitValue(c)),
				)})
			}
			out = append(out, t)
		}
	}
	return out
}

// pullActivity is what an event did to a pull request.
type pullActivity struct {
	pullIn

	activity string
	unknown  string
	// more is what the activity adds to the event's payload.
	more []workflowplan.Field
}

// pullActivities are what the event did to pull requests, by repository and number, as the
// pull_request webhook has it (webhook.pullRequest).
func (d *Domain) pullActivities(ev eventlog.Event, was runsBefore) []pullActivity {
	var out []pullActivity
	add := func(in pullIn, activity, unknown string, more ...workflowplan.Field) {
		out = append(out, pullActivity{in, activity, unknown, more})
	}
	switch p := ev.Payload.(type) {
	case PROpened:
		rs := d.state(p.Repo)
		add(pullIn{rs, rs.prs[rs.nextNumber-1]}, "opened", "")
	case MergeGroupMerged:
		rs := d.state(p.Repo)
		for _, n := range p.Numbers {
			add(pullIn{rs, rs.prs[n]}, string(Closed), "")
		}
	case IssueEvent:
		repo, number := p.Issue()
		if rs := d.state(repo); rs.prs[number] != nil {
			in := pullIn{rs, rs.prs[number]}
			d.namedActivity(p, in, was.pulls[in.pr], func(activity, unknown string, more ...workflowplan.Field) { add(in, activity, unknown, more...) })
		}
	}
	for _, in := range was.losing {
		activity := "unlabeled"
		if _, ok := ev.Payload.(MilestoneDeleted); ok {
			activity = "demilestoned"
		}
		add(in, activity, unknownFacet)
	}
	for pr, before := range was.pulls {
		in := pullIn{before.rs, pr}
		d.movedActivity(ev, in, before, func(activity, unknown string, more ...workflowplan.Field) { add(in, activity, unknown, more...) })
	}
	slices.SortStableFunc(out, func(a, b pullActivity) int {
		return cmp.Or(cmp.Compare(a.rs.repoID, b.rs.repoID), cmp.Compare(a.pr.number, b.pr.number))
	})
	return out
}

type addActivity func(activity, unknown string, more ...workflowplan.Field)

// namedActivity is what an event does to the pull request it names.
func (d *Domain) namedActivity(p eventlog.Payload, in pullIn, before pullBefore, add addActivity) { //nolint:funlen // a case an event
	switch p := p.(type) {
	case PREdited:
		if before.title != in.pr.title || before.body != in.pr.body || before.base != in.pr.base {
			add("edited", "")
		}
	case PRClosed, PRMerged:
		add(string(Closed), "")
	case PRReopened:
		add("reopened", "")
		if before.head != d.headSHA(in.rs, in.pr) {
			add("synchronize", unknownReopened)
		}
	case PRReadyForReview:
		add("ready_for_review", "")
	case PRConvertedToDraft:
		add("converted_to_draft", "")
	case PRReviewRequested:
		add("review_requested", "", d.reviewerFields(p.Reviewer, p.Team)...)
	case PRReviewRequestRemoved:
		add("review_request_removed", "", d.reviewerFields(p.Reviewer, p.Team)...)
	case AutoMergeEnabled:
		add("auto_merge_enabled", "")
	case AutoMergeDisabled:
		add("auto_merge_disabled", "")
	case IssueLabeled:
		add("labeled", "", field("label", labelValue(in.rs, p.Label)))
	case IssueUnlabeled:
		add("unlabeled", "", field("label", labelValue(in.rs, p.Label)))
	case IssueAssigned:
		add("assigned", "", field("assignee", d.accountValue(p.User)))
	case IssueUnassigned:
		add("unassigned", "", field("assignee", d.accountValue(p.User)))
	case IssueMilestoned:
		if before.milestone != 0 {
			add("demilestoned", unknownMilestone)
		}
		add("milestoned", "", field("milestone", milestoneValue(in.rs, p.Milestone)))
	case IssueDemilestoned:
		add("demilestoned", "", field("milestone", milestoneValue(in.rs, before.milestone)))
	case IssueLocked:
		if !before.locked {
			add("locked", "")
		}
	case IssueUnlocked:
		if before.locked {
			add("unlocked", "")
		}
	case PREnqueued:
		add("enqueued", "")
	}
}

// mergesByName says the event is the merge of that very pull request.
func mergesByName(p eventlog.Payload, in pullIn) bool {
	switch p := p.(type) {
	case PRMerged:
		return fold(p.Repo) == fold(in.rs.fullName) && p.Number == in.pr.number
	case MergeGroupMerged:
		return fold(p.Repo) == fold(in.rs.fullName) && slices.Contains(p.Numbers, in.pr.number)
	}
	return false
}

func (d *Domain) reviewerFields(user, team string) []workflowplan.Field {
	if team != "" {
		return []workflowplan.Field{field("requested_team", workflowplan.Part(field("slug", workflowplan.Text(team))))}
	}
	return []workflowplan.Field{field("requested_reviewer", d.accountValue(user))}
}

// movedActivity is what an event does to a pull request by what it does to its branches, its
// merge queue and its code owners.
func (d *Domain) movedActivity(ev eventlog.Event, in pullIn, before pullBefore, add addActivity) {
	pr, stillOpen := in.pr, before.open && in.pr.state == Open
	head := d.headSHA(in.rs, pr)
	if stillOpen && head != before.head && head != "" {
		add("synchronize", "", field("before", workflowplan.Text(before.head)), field("after", workflowplan.Text(head)))
	}
	if before.open && pr.state == Merged && !mergesByName(ev.Payload, in) {
		add(string(Closed), "") // its base took in its head
	}
	if _, own := ev.Payload.(PREdited); stillOpen && !own && pr.base != before.base {
		unknown := unknownRetarget
		if _, renamed := ev.Payload.(BranchRenamed); renamed {
			unknown = unknownRename
		}
		add("edited", unknown)
	}
	if _, own := ev.Payload.(AutoMergeDisabled); before.auto && pr.auto == nil && !own {
		add("auto_merge_disabled", unknownAutoMerge)
	}
	if before.queued && pr.queued == nil {
		add("dequeued", "")
	}
	if _, own := ev.Payload.(PRReviewRequested); !own && stillOpen {
		for _, login := range sortedKeys(pr.requested) {
			if !before.asked[login] {
				add("review_requested", "", d.reviewerFields(login, "")...)
			}
		}
		if len(pr.requestedTeams) > before.teams {
			add("review_requested", "")
		}
	}
}

func losesFacet(p eventlog.Payload) bool {
	switch p.(type) {
	case LabelDeleted, MilestoneDeleted:
		return true
	}
	return false
}

func (d *Domain) losingFacet(p eventlog.Payload) []pullIn {
	var out []pullIn
	switch p := p.(type) {
	case LabelDeleted:
		rs := d.state(p.Repo)
		for _, pr := range rs.prs {
			if pr.labels[fold(p.Label)] {
				out = append(out, pullIn{rs, pr})
			}
		}
	case MilestoneDeleted:
		rs := d.state(p.Repo)
		for _, pr := range rs.prs {
			if pr.milestone == p.Number {
				out = append(out, pullIn{rs, pr})
			}
		}
	}
	return out
}

// pullTriggers are the event's activities of pull requests whose workflows run: those of
// the repository a pull request is into.
func (d *Domain) pullTriggers(ev eventlog.Event, was runsBefore) []trigger {
	var out []trigger
	for _, a := range d.pullActivities(ev, was) {
		if !d.org.StartsRuns(a.rs.fullName) {
			continue
		}
		info, _ := d.org.Repo(a.rs.fullName)
		if a.pr.cross() && info.Private {
			continue // "workflows only run when they are enabled", which they aren't by default
		}
		actor := ev.Actor
		if a.activity == "dequeued" && !isDequeuing(ev.Payload) {
			actor = orgdomain.MergeQueueBot
		}
		if causedByAJob(actor) {
			if !slices.Contains([]string{"opened", "synchronize", "reopened"}, a.activity) {
				continue
			}
			a.unknown = unknownApproval + "a job did it with its own token"
		}
		if why := d.needsApproval(a.pullIn, actor); why != "" && a.unknown == "" {
			a.unknown = unknownApproval + why
		}
		if t, ok := d.pullTrigger(a, workflowfile.EventPull, actor); ok {
			out = append(out, t)
		}
	}
	return out
}

func isDequeuing(p eventlog.Payload) bool {
	_, ok := p.(PRDequeued)
	return ok
}

// pullTrigger is an activity as something workflows run for. ok is false where none does:
// no workflow file is there, or "the pull request has a merge conflict".
func (d *Domain) pullTrigger(a pullActivity, event, actor string) (trigger, bool) {
	g := d.git(a.rs)
	base, ok := g.Tip(a.pr.base)
	head, isCommit := g.Commit(d.headSHA(a.rs, a.pr))
	if !ok || !isCommit || len(workflowPaths(base)) == 0 && len(workflowPaths(head)) == 0 {
		return trigger{}, false
	}
	from, merged := base, a.pr.state == Merged
	ref := gitmodel.HeadsPrefix + a.pr.base // "the fully qualified ref of the branch it was merged into"
	if !merged {
		// The files of the test merge. Its own commit is the projection's.
		test, conflicts, err := g.TestMergeCommit(base.SHA, head.SHA, GitHubIdentity(), GitHubIdentity(), head.Committer.When)
		if err != nil || len(conflicts) > 0 {
			return trigger{}, false
		}
		from, ref = test, fmt.Sprintf("refs/pull/%d/merge", a.pr.number)
	}
	t := trigger{
		rs: a.rs, event: event, activity: a.activity, actor: actor, sha: head.SHA, branch: a.pr.head, message: head.Message,
		from: from, title: a.pr.title, ref: ref, unknown: a.unknown,
	}
	t.admits = d.pullAdmits(a.pullIn)
	t.known = func() map[string]workflowplan.Value {
		known := map[string]workflowplan.Value{ctxRefType: workflowplan.Text(refBranch)}
		if merged {
			known["sha"] = workflowplan.Text(base.SHA)
		}
		return d.pullKnown(a, t.event, actor, known, base.SHA, head.SHA)
	}
	return t, true
}

// pullKnown adds to what is known what every event of a pull request has.
func (d *Domain) pullKnown(a pullActivity, event, actor string, known map[string]workflowplan.Value, base, head string) map[string]workflowplan.Value {
	known[ctxBaseRef], known["head_ref"] = workflowplan.Text(a.pr.base), workflowplan.Text(a.pr.head)
	payload := []workflowplan.Field{field("pull_request", d.pullValue(a.rs, a.pr, base, head))}
	if event != eventReview && event != eventReviewComment {
		payload = append(payload, field("number", workflowplan.Number(float64(a.pr.number))))
	}
	return d.withEvent(a.rs, event, actor, known, a.activity, append(payload, a.more...)...)
}

// pullAdmits asks a trigger's filters about a pull request: the branch it is into, and the
// files it changes.
func (d *Domain) pullAdmits(in pullIn) func(workflowfile.Trigger) (bool, error) {
	base := in.pr.base
	return func(on workflowfile.Trigger) (bool, error) {
		if ok, err := on.Branch(base); !ok || err != nil || !on.FiltersPaths() {
			return ok, err //nolint:wrapcheck // it names the pattern
		}
		return changedAdmits(on, d.diff(in.rs, in.pr))
	}
}

// needsApproval says why a pull request from a fork of a public repository waits for
// somebody to approve its runs, "" for one that doesn't: "By default, all first-time
// contributors require approval", those "who have never had a commit or pull request merged
// into this repository", and "Both the pull request author and the actor of the pull request
// event triggering the workflow will be checked". Members and those who can write aren't
// "outside contributors" (believed).
func (d *Domain) needsApproval(in pullIn, actor string) string {
	if !in.pr.cross() {
		return ""
	}
	// The repository's policy (docs/actions-config.md#fork-pull-requests-that-wait-for-approval):
	// with all_external_contributors, "all users that are not a member or owner of this
	// repository".
	all := d.org.ForkApproval(in.rs.fullName) == orgdomain.ApproveAllExternal
	for _, login := range []string{in.pr.author, actor} {
		switch {
		case all && !d.isInside(in.rs, login):
			return fmt.Sprintf("%s is no member or collaborator of %s, whose policy has all external contributors wait, and the pull request is from a fork", login, in.rs.fullName)
		case !all && !d.hasContributed(in.rs, login):
			return fmt.Sprintf("%s has never had a commit or a pull request merged into %s, and the pull request is from a fork", login, in.rs.fullName)
		}
	}
	return ""
}

// isInside says that somebody is no outside contributor of a repository: who can write to
// it, a member of its organisation, or the merge queue.
func (d *Domain) isInside(rs *repoState, login string) bool {
	owner, _, _ := orgdomain.SplitRepo(rs.fullName)
	perm, _ := d.org.Permission(login, rs.fullName)
	return perm.AtLeast(orgdomain.Write) || d.org.IsActiveMember(owner, login) || orgdomain.IsMergeQueue(login)
}

func (d *Domain) hasContributed(rs *repoState, login string) bool {
	if d.isInside(rs, login) {
		return true
	}
	for _, pr := range rs.prs {
		if pr.state == Merged && pr.isAuthor(login) {
			return true
		}
	}
	info, _ := d.org.Repo(rs.fullName)
	g := d.git(rs)
	tip, ok := g.Tip(info.DefaultBranch)
	if !ok {
		return false
	}
	id, _ := d.org.AccountID(login)
	noReply := ActorIdentity(login, id).Email
	for sha := range g.Missing(tip.SHA, nil) {
		email := mustCommit(g, sha).Author.Email
		if u, ok := d.org.OwnerByEmail(rs.fullName, email); fold(email) == fold(noReply) || ok && fold(u.Login) == fold(login) {
			return true
		}
	}
	return false
}
