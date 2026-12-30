package prdomain

import (
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Domain is the pull request domain: it implements eventlog.Domain and keeps
// the index its rules read. Create one with New, giving it the organisation
// domain the same log runs.
type Domain struct {
	org   *orgdomain.Domain
	blobs blob.Source           // the logs and artifacts of jobs (events_actions_log.go)
	repos map[string]*repoState // by lowercase "owner/name"
	// waiting are the open pull requests with auto-merge enabled, in the order
	// it was (auto_merge.go).
	waiting []waitingPull
	// running are the workflow runs that aren't over, in the order they were
	// requested (events_actions.go).
	running []runningRun
	// deletions are the head branches still to be deleted after a landing
	// (queue_landing.go).
	deletions landedHeads
	// starting are the workflow runs that the last event started, and that aren't requested
	// yet (actions_starts.go), and over those whose last job it ended.
	starting []eventlog.Draft
	over     []runningRun
	// handing is what the twin knows of each run that it starts, for the runner of its jobs
	// (actions_handoff.go).
	handing []handing
	// later are the runs that come later, by the events they are of (actions_held.go).
	later []heldRuns
	// onSchedule are the repositories with schedules.
	onSchedule map[*repoState]bool
	// workflowsAt are the workflow files of the commits asked about, by commit, and
	// filesRead each file that was read, by its text.
	workflowsAt map[string][]workflowAt
	filesRead   map[string]*readFile
	// runners are the runner rules, which are told of the jobs in offered until they are over
	// (actions_runners.go), and last when the domain's last event was.
	runners *runners.Domain[JobOutcome]
	offered map[int64]runningRun
	last    time.Time
	// inactivating are the deployments that a successful status of a later one
	// makes inactive, in the order they were made (events_deployment.go).
	inactivating []inactivation
}

// repoState is what the domain knows of one repository. It is created the
// first time a pull request event names the repository.
type repoState struct {
	fullName string
	repoID   int64 // the repository's ID when this was made (orgdomain.RepoInfo.ID)
	// nextNumber is the number the next issue or pull request takes: one
	// counter for both (docs/domain-issues.md).
	nextNumber int
	// issues are every number: a plain issue, or a pull request's issue
	// facet. prs are the pull requests among them, sharing the issue.
	issues     map[int]*issue
	prs        map[int]*pull
	labels     map[string]*label // by lowercase name
	milestones map[int]*milestone
	// nextMilestone is the last milestone number given: it only rises, so a
	// deleted milestone's number isn't used again.
	nextMilestone int
	// rules are the branch protection rules, one per pattern, in the order
	// they were made (card 166, events_rule.go).
	rules []*protection
	// rulesets are its rulesets, by ID (events_ruleset.go).
	rulesets []*ruleset
	// pins are the pinned issues, in the order they were pinned (card 097).
	pins  []*issue
	store *gitmodel.Store // built on first use
	// commitComments are the repository's commit comments, by ID (card 354).
	commitComments map[int64]*commitComment
	// statuses counts the commit statuses of each commit and case-folded
	// context (statusKey), for the limit (card 139).
	statuses map[string]int
	// latestStatus is each commit's latest status of each case-folded
	// context, by SHA, for the checks merge gate (card 145, gate.go).
	latestStatus map[string]map[string]statusReport
	// movers are who last moved each branch (heads.go).
	movers map[string]mover
	// writing is the write of several refs whose events are being applied, nil
	// for none (writing.go).
	writing *refsWrite
	// queue are the pull requests in its merge queues, of every branch, in the
	// order they were added (queue.go).
	queue []*pull
	// notStarted are the workflow runs that the twin couldn't start (actions_starts.go).
	notStarted []NotStarted
	// schedules are those of its default branch's workflow files that are on (actions_schedules.go).
	schedules []*schedule
	// standing are the dismissals of those to come, in the order they were told.
	standing []StandingDismissal
	// check is the repository's check runs and suites (card 140), nil
	// until the first.
	check *checkState
	// deployments are its deployments, oldest first (card 370).
	deployments []*deployment
	// environments are its environments, in the order they were made (card 371).
	environments []*environment
	// releases are its releases (events_release.go), nil until the first.
	releases *releaseState
	// releaseReactions are who reacted to each release with what, by the
	// release's ID (card 356, events_release_reaction.go).
	releaseReactions map[int64]map[commitReaction]bool
}

type label struct{ name string }

type milestone struct {
	title string
	state MilestoneState
}

// issue is one number of a repository: a plain issue, or the issue facet of
// a pull request (pull set). What GitHub's issue has is here, so a facet
// event (a label, a milestone, an assignee, the lock, a comment, a reaction)
// is checked and applied once, whichever it is.
type issue struct {
	number int
	author string
	// state is open or closed, and merged for a merged pull request.
	state  State
	locked bool
	title  string
	body   string

	// reason and duplicateOf are a plain issue's state_reason and the
	// number it duplicates (card 091), and typeID its issue type's ID (0
	// for none). Read typeID through Domain.typeOf: it keeps a deleted
	// type's ID.
	reason      StateReason
	duplicateOf int
	typeID      int64

	labels    map[string]bool // lowercase names
	milestone int
	assignees map[string]bool
	issueCmts map[int64]*issueComment
	// pinned is the ID of the comment pinned to the issue (card 094), 0 for
	// none.
	pinned int64

	// Card 097: the issue's parent and sub-issues (in priority order), the
	// issues that block it and those it blocks (in the order they were
	// added). Only plain issues are linked.
	// home is the repository state a plain issue is in, which tells whether
	// the repository has since been deleted (alive).
	home                *repoState
	parent              *issue
	subs                []*issue
	blockedBy, blocking []*issue
	// reactions are on the issue and everything on it (its comments, and a
	// pull request's reviews and review comments).
	reactions map[reactionKey]bool

	pull *pull // nil for a plain issue
}

func newIssue(number int, author, title, body string) *issue {
	return &issue{
		number: number, author: author, state: Open, title: title, body: body,
		labels: map[string]bool{}, assignees: map[string]bool{},
		issueCmts: map[int64]*issueComment{}, reactions: map[reactionKey]bool{},
	}
}

// pull is one pull request in the index: its issue facet, and what only a
// pull request has.
type pull struct {
	*issue
	draft bool
	base  string
	head  string
	// headRepo is the fork the head branch is in, "owner/name" as it was
	// spelled then, for a pull request from a fork, and "" for one from its
	// own repository. headRepoID is the fork's ID: the fork is gone once no
	// repository of that name has it (it was deleted). headOwner is the
	// fork's owner, which the head's label keeps after the fork is gone
	// (captured 2026-12-02, forks 047).
	headRepo   string
	headRepoID int64
	headOwner  string
	// crossHead is a fork head's tip the last time it moved (its push, the
	// open or a reopen), which the base repository's store has fetched: the
	// head a pull request from a fork spans while open, and keeps when the
	// fork is deleted.
	crossHead           string
	maintainerCanModify bool
	// frozenHead and frozenMergeBase pin the commits the pull request spans
	// once it is closed or its head branch is deleted (gitmodel.PullRange).
	frozenHead, frozenMergeBase string
	headDeleted                 bool
	// moves are the commits it has spanned while open, oldest first (heads.go).
	moves []HeadMove
	// auto is the auto-merge enabled, nil for none.
	auto *autoMerge
	// queued is its entry in its base's merge queue, nil for none.
	queued *queued

	requested map[string]bool
	// requestedTeams are the teams asked to review, by ID.
	requestedTeams map[int64]bool
	// ownerAsked are the users and teams ever asked because they own a file,
	// asOwner those whose last request was, and withdrawn those whose last
	// request someone withdrew (codeowners.go).
	ownerAsked, asOwner, withdrawn map[ownerKey]bool

	reviews    map[int64]*review
	reviewCmts map[int64]*reviewComment
	threads    map[int64]*thread
}

type issueComment struct {
	author    string
	minimized bool // card 094
}

// review is a review; a pending one (review_started, not yet submitted) has
// no state, and only its author can see it.
type review struct {
	author    string
	state     ReviewState
	body      string
	dismissed bool
	pending   bool
	// submitted is the sequence of its submission, and commit the commit it is
	// of.
	submitted int64
	commit    string
}

type reviewComment struct {
	author string
	thread int64
	review int64
}

type thread struct {
	path     string
	comments []int64
	resolved bool
}

type reactionKey struct {
	actor   string
	subject Subject
	id      int64
	content Content
}

// New returns an empty pull request domain over org. It copies a fork's
// branches from its source when org applies the fork (orgdomain.OnForked),
// unassigns a removed collaborator and someone blocked (orgdomain.OnUnassigned),
// and tells org which branches exist (orgdomain.KnowBranches) and which
// repositories have protection rules (orgdomain.KnowRules) and pull requests
// waiting to be merged (orgdomain.KnowAutoMerges, orgdomain.KnowQueues).
func New(org *orgdomain.Domain) *Domain {
	d := (&Domain{org: org, repos: map[string]*repoState{}, workflowsAt: map[string][]workflowAt{}, filesRead: map[string]*readFile{}, onSchedule: map[*repoState]bool{}, offered: map[int64]runningRun{}}).WithBlobs(blob.InlineOnly{})
	org.OnRepoDeleted(d.repoDeleted)
	org.OnForked(d.forked)
	org.OnGenerated(d.generated)
	org.OnApplied(d.orgApplied)
	org.KnowRunsNotStarted(d.checkRunsDismissal, d.dismissRuns)
	org.OnUnassigned(d.unassigned)
	org.KnowBranches(d.hasBranch)
	org.KnowRules(func(repo string) bool {
		return len(d.Rules(repo)) > 0 || d.anyRuleset(repo, func(Ruleset) bool { return true })
	}, func(repo string) bool {
		return slices.ContainsFunc(d.Rules(repo), func(r RuleInfo) bool { return r.Rule.LinearHistory }) ||
			d.anyRuleset(repo, func(r Ruleset) bool { return r.Rules.LinearHistory })
	})
	org.KnowAutoMerges(d.strandsAutoMerge)
	org.KnowQueues(func(repo string) bool {
		return d.anyRuleset(repo, func(r Ruleset) bool { return r.Rules.MergeQueue != nil }) ||
			slices.ContainsFunc(d.Rules(repo), func(r RuleInfo) bool { return r.Rule.MergeQueue != nil })
	}, func(repo, branch string) bool {
		rs := d.current(repo)
		if rs == nil {
			return false
		}
		if _, err := QueueOf(d.layersWith(rs, branch, branch)); err != nil {
			return true
		}
		return len(rs.queue) > 0 || // or an auto-merge could come to wait beside a queue
			slices.ContainsFunc(d.waiting, func(w waitingPull) bool { return w.rs == rs }) && d.anyRuleset(repo, func(r Ruleset) bool { return r.Rules.MergeQueue != nil })
	})
	return d
}

// hasBranch says whether a repository has the branch, for the organisation
// domain's check of a new default branch (orgdomain.KnowBranches).
func (d *Domain) hasBranch(repo, branch string) bool {
	if _, ok := d.org.Repo(repo); !ok {
		return false
	}
	_, ok := d.git(d.state(repo)).Tip(branch)
	return ok
}

// unassigned takes a user off the assignees of the repository's issues and pull
// requests, open or closed: a removed collaborator ("Unassigns the user from any
// issues", remove-collaborator's description; believed, card 272), or someone its
// owner blocked ("The user's stars and issue assignments are removed from your
// repositories", GitHub's docs on blocking; believed).
func (d *Domain) unassigned(repo, user string) {
	rs := d.current(repo)
	if rs == nil {
		return // nothing has happened there
	}
	for _, is := range rs.issues {
		delete(is.assignees, fold(user))
	}
}

// forked gives a new fork its source's branches as they are now (or the
// default branch alone), with their history: GitHub's fork is a copy of the
// source at that moment, which then diverges.
func (d *Domain) forked(p orgdomain.RepoForked) {
	src := d.git(d.state(p.Source))
	info, _ := d.org.Repo(p.Source)
	fork := gitmodel.NewStore()
	for _, b := range src.Branches() {
		if p.DefaultBranchOnly && b != info.DefaultBranch {
			continue
		}
		tip, _ := src.Tip(b)
		fork.Fetch(src, tip.SHA)
		fork.SetBranch(b, tip.SHA)
	}
	d.state(p.Owner + "/" + p.Name).store = fork
}

// cross reports whether the pull request's head is in a fork.
func (pr *pull) cross() bool { return pr.headRepo != "" }

// headState is the fork a pull request's head is in, and false if it is
// from its own repository or the fork is gone.
func (d *Domain) headState(pr *pull) (*repoState, bool) {
	if !pr.cross() {
		return nil, false
	}
	info, ok := d.org.Repo(pr.headRepo)
	if !ok || info.ID != pr.headRepoID {
		return nil, false
	}
	return d.state(pr.headRepo), true
}

// liveHead is the commit the pull request's head branch points at now, where
// the branch is: its own repository's, or its fork's. ok is false if the
// branch, or the fork, is gone.
func (d *Domain) liveHead(rs *repoState, pr *pull) (*gitmodel.Commit, bool) {
	if !pr.cross() {
		return d.git(rs).Tip(pr.head)
	}
	hrs, ok := d.headState(pr)
	if !ok {
		return nil, false
	}
	return d.git(hrs).Tip(pr.head)
}

// fetchHead brings a fork head's tip into the base repository's store, as
// GitHub fetches it into refs/pull/N/head, and records it as the head.
func (d *Domain) fetchHead(rs *repoState, pr *pull) {
	hrs, ok := d.headState(pr)
	if !ok {
		return
	}
	tip, ok := d.git(hrs).Tip(pr.head)
	if !ok {
		return
	}
	d.git(rs).Fetch(d.git(hrs), tip.SHA)
	pr.crossHead = tip.SHA
}

var _ eventlog.Domain = (*Domain)(nil)

// payload is a pull request domain payload: an event type that validates and
// applies itself.
type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain, ev eventlog.Event)
}

// applies is a payload that the index is told of. One without a check here has it on the one
// state (internal/projection/prproj).
type applies interface {
	eventlog.Payload
	apply(d *Domain, ev eventlog.Event)
}

// Payloads implements eventlog.Domain. Each list is beside its event types.
func (*Domain) Payloads() []eventlog.Payload {
	return slices.Concat(
		repoPayloads(),
		rulePayloads(),
		rulesetPayloads(),
		refPayloads(),
		branchPayloads(),
		syncPayloads(),
		revertPayloads(),
		contentsPayloads(),
		gitObjectPayloads(),
		issuePayloads(),
		issueLifecyclePayloads(),
		issueMovePayloads(),
		issueSubscriptionPayloads(),
		prPayloads(),
		autoMergePayloads(),
		actionsPayloads(),
		queuePayloads(),
		commentPayloads(),
		issueCommentPayloads(),
		pendingPayloads(),
		viewedPayloads(),
		statusPayloads(),
		commitCommentPayloads(),
		checkPayloads(),
		checkSuitePayloads(),
		issueLinksPayloads(),
		deploymentPayloads(),
		environmentPayloads(),
		actionsEnvironmentPayloads(),
		releasePayloads(),
		releaseAssetPayloads(),
		releaseReactionPayloads(),
	)
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	p, ok := ev.Payload.(payload)
	if _, applies := ev.Payload.(applies); !ok && applies {
		return nil // whose check is prproj's
	} else if !ok {
		return fmt.Errorf("%w: %T is not a pull request event", eventlog.ErrInvalid, ev.Payload)
	}
	if dl, ok := p.(ReleaseAssetDownloaded); ok {
		return dl.check(d, ev) // the one event that nobody is known to have caused
	}
	if ev.Actor == orgdomain.HarnessActor {
		// Every event here is something an account does, GitHub's own included
		// (Actions', the merge queue's), and shows who did it.
		return fmt.Errorf("%w: %q is the harness, not an account, and %s needs one as its actor", eventlog.ErrNotAllowed, ev.Actor, ev.Type())
	}
	if err := d.org.CheckActing(ev); err != nil {
		return fmt.Errorf("acting installation: %w", err)
	}
	return p.check(d, ev)
}

// Apply implements eventlog.Domain. A push also makes check suites
// (pushSuites), in the same tick, and the merge queues run last; which workflow runs all of it
// starts is worked out after that (startRuns).
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(applies); ok {
		d.last = ev.At
		was := d.beforeRuns(ev)
		d.trackWrite(ev)
		p.apply(d, ev)
		d.mergeReached(ev)
		d.trackHeads(ev)
		d.autoMergeEnded(ev)
		d.trackDeletions(ev)
		d.askMovedOwners(ev)
		d.pushSuites(ev)
		d.runQueues(ev)
		d.startRuns(ev, was)
		d.schedulesMoved(ev)
	}
}

// ActorIdentity is the git identity of an account that pushes without naming
// an author: its login and its noreply address, which carries its database ID
// (docs/test-org.md "Actors"). The projection uses it too, so both compute the
// same commit SHAs.
func ActorIdentity(login string, accountID int64) gitmodel.Identity {
	return gitmodel.Identity{Name: login, Email: gitmodel.NoReplyEmail(accountID, login)}
}

// state returns the index entry for a repository, creating it on first use,
// with GitHub's default labels unless it is a fork. An entry left by a
// repository of the same name that was deleted is replaced. Creating an entry
// changes nothing the rules can see, so Check may.
func (d *Domain) state(fullName string) *repoState {
	key := fold(fullName)
	info, _ := d.org.Repo(fullName)
	rs := d.repos[key]
	if rs == nil || rs.repoID != info.ID {
		rs = &repoState{
			fullName: fullName, repoID: info.ID, nextNumber: 1, issues: map[int]*issue{}, prs: map[int]*pull{}, labels: map[string]*label{},
			milestones: map[int]*milestone{}, movers: map[string]mover{},
		}
		if !info.Fork {
			for _, l := range DefaultLabels() {
				rs.labels[fold(l.Name)] = &label{name: l.Name}
			}
		}
		d.repos[key] = rs
	}
	return rs
}

// current is the index entry of a repository that exists now, or nil: not one
// left by a deleted repository of the same name.
func (d *Domain) current(fullName string) *repoState {
	info, ok := d.org.Repo(fullName)
	rs := d.repos[fold(fullName)]
	if !ok || rs == nil || rs.repoID != info.ID {
		return nil
	}
	return rs
}

// git is the repository's commits and branches, with the initial commit of an
// auto-initialised repository in place (built on first use from the
// organisation domain's facts).
func (d *Domain) git(rs *repoState) *gitmodel.Store {
	if rs.store != nil {
		return rs.store
	}
	rs.store = gitmodel.NewStore()
	if info, ok := d.org.Repo(rs.fullName); ok && info.Origin != nil {
		o := info.Origin
		id, _ := d.org.AccountID(o.Creator)
		root := gitmodel.RootCommit(o.Name, o.Description, gitmodel.Signature{Identity: ActorIdentity(o.Creator, id), When: o.CommittedAt})
		rs.store.Add(root)
		rs.store.SetBranch(o.Branch, root.SHA)
	}
	return rs.store
}

// access is what an event needs to know before it can act on a repository.
type access struct {
	rs   *repoState
	perm orgdomain.Permission
	info orgdomain.RepoInfo
}

// repoAccess finds the repository for an event and checks the actor may act
// on it at level need: the actor exists, can see the repository (one they
// can't is reported as unknown, as GitHub does), has at least need, and the
// repository isn't archived.
func (d *Domain) repoAccess(ev eventlog.Event, repo string, need orgdomain.Permission) (access, error) {
	if !d.org.ActorExists(ev.Actor) {
		return access{}, fmt.Errorf("%w: actor %q", eventlog.ErrReference, ev.Actor)
	}
	if _, _, err := orgdomain.SplitRepo(repo); err != nil {
		return access{}, fmt.Errorf("repository: %w", err)
	}
	info, ok := d.org.Repo(repo)
	perm, _ := d.org.PermissionOf(ev, repo)
	if !ok || !perm.AtLeast(orgdomain.Read) {
		return access{}, fmt.Errorf("%w: repository %q", eventlog.ErrReference, repo)
	}
	if !perm.AtLeast(need) {
		return access{}, fmt.Errorf("%w: %q has %s on %s, which is less than the %s this needs", eventlog.ErrNotAllowed, ev.Actor, perm, repo, need)
	}
	if info.Archived {
		return access{}, fmt.Errorf("%w: %s is archived", eventlog.ErrNotAllowed, repo)
	}
	return access{rs: d.state(repo), perm: perm, info: info}, nil
}

// pullAccess is repoAccess for an event on a pull request.
func (d *Domain) pullAccess(ev eventlog.Event, repo string, number int, need orgdomain.Permission) (access, *pull, error) {
	a, err := d.repoAccess(ev, repo, need)
	if err != nil {
		return access{}, nil, err
	}
	pr, err := a.rs.pull(number)
	return a, pr, err
}

func (rs *repoState) pull(number int) (*pull, error) {
	pr := rs.prs[number]
	if pr == nil {
		return nil, fmt.Errorf("%w: pull request #%d in %s", eventlog.ErrReference, number, rs.fullName)
	}
	return pr, nil
}

// issueAccess is repoAccess for an event on an issue: a plain issue or a pull
// request's issue facet.
func (d *Domain) issueAccess(ev eventlog.Event, repo string, number int, need orgdomain.Permission) (access, *issue, error) {
	a, err := d.repoAccess(ev, repo, need)
	if err != nil {
		return access{}, nil, err
	}
	is, err := a.rs.issue(number)
	return a, is, err
}

func (rs *repoState) issue(number int) (*issue, error) {
	is := rs.issues[number]
	if is == nil {
		return nil, fmt.Errorf("%w: issue #%d in %s", eventlog.ErrReference, number, rs.fullName)
	}
	return is, nil
}

// plainIssue is an issue that isn't a pull request, for the causes only a
// plain issue has (a pull request has its own: pr_closed, pr_edited, ...).
func (rs *repoState) plainIssue(number int) (*issue, error) {
	is, err := rs.issue(number)
	if err != nil {
		return nil, err
	}
	if is.pull != nil {
		return nil, fmt.Errorf("%w: #%d in %s is a pull request", eventlog.ErrInvalid, number, rs.fullName)
	}
	return is, nil
}

// isAuthor reports whether login wrote the issue or pull request.
func (is *issue) isAuthor(login string) bool { return fold(is.author) == fold(login) }

// authorOrWrite is the common rule for changing a pull request: its author,
// or someone with write (docs/domain-pull-requests.md, believed).
func (a access) authorOrWrite(is *issue, ev eventlog.Event, what string) error {
	if a.standing(is, ev).Edit() {
		return nil
	}
	return fmt.Errorf("%w: %q is neither the author of #%d nor has write, so can't %s", eventlog.ErrNotAllowed, ev.Actor, is.number, what)
}

// authorOrTriage is the rule for changing a plain issue: its author, or
// someone with triage (believed: GitHub's docs on triage, "close, reopen
// and assign all issues").
func (a access) authorOrTriage(is *issue, ev eventlog.Event, what string) error {
	if a.standing(is, ev).ChangeState() {
		return nil
	}
	return fmt.Errorf("%w: %q is neither the author of #%d nor has triage, so can't %s", eventlog.ErrNotAllowed, ev.Actor, is.number, what)
}

// canComment reports whether the actor may add to the conversation: a locked
// issue or pull request takes comments only from write (believed: the doc's
// rule for comments, applied to reviews and their comments too).
func (a access) canComment(is *issue, ev eventlog.Event) error {
	if !a.standing(is, ev).Comment() {
		return fmt.Errorf("%w: #%d is locked and %q doesn't have write", eventlog.ErrNotAllowed, is.number, ev.Actor)
	}
	return nil
}

// standing is the acting user's standing for a cause's check: the domain's
// events are all by a signed-in actor (its logs have no anonymous one) on a
// repository repoAccess has already checked isn't archived.
func (a access) standing(is *issue, ev eventlog.Event) Standing {
	return Standing{Perm: a.perm, Author: is.isAuthor(ev.Actor), SignedIn: true, Archived: false, Locked: is.locked}
}

// span returns the head and merge base of a pull request now. A head in a
// fork is the one last fetched (crossHead), which the base's store has.
func (d *Domain) span(rs *repoState, pr *pull) (head, mergeBase string, ok bool) {
	frozen := pr.frozenHead
	if frozen == "" && pr.cross() {
		frozen = pr.crossHead
	}
	return d.git(rs).PullRange(pr.base, pr.head, frozen, pr.frozenMergeBase)
}

// diff is the pull request's changed files now.
func (d *Domain) diff(rs *repoState, pr *pull) []gitmodel.FileDiff {
	head, mb, ok := d.span(rs, pr)
	if !ok {
		return nil
	}
	return d.git(rs).DiffRange(mb, head)
}

// diffTo is the pull request's changed files as of commit, one of its
// commits (its head if ""): from its merge base now to that commit.
func (d *Domain) diffTo(rs *repoState, pr *pull, commit string) []gitmodel.FileDiff {
	if commit == "" {
		return d.diff(rs, pr)
	}
	_, mb, ok := d.span(rs, pr)
	if !ok {
		return nil
	}
	return d.git(rs).DiffRange(mb, commit)
}

// freeze pins a pull request to the commits it spans now.
func (d *Domain) freeze(rs *repoState, pr *pull) {
	if head, mb, ok := d.span(rs, pr); ok {
		pr.frozenHead, pr.frozenMergeBase = head, mb
	}
}

// PullInfo is what the index says of a pull request, for tests and tools that
// compare it with the projection. It is not served.
type PullInfo struct {
	Number     int
	Author     string
	State      State
	Draft      bool
	Locked     bool
	Base, Head string
	// HeadRepo is the fork the head is in, "" for the pull request's own
	// repository.
	HeadRepo  string
	Labels    []string
	Milestone int
	Assignees []string
	Requested []string
	// RequestedTeams are the teams asked, "@slug", and CodeOwners those of
	// both asked as code owners.
	RequestedTeams, CodeOwners []string
	// Commits are the SHAs between the base and the head, oldest first, and
	// Files the paths changed.
	Commits []string
	Files   []string
	// AutoMerge is who enabled auto-merge and the method asked for, "" for none.
	AutoMerge string
	// HeadSHA is the head commit the pull request spans, and HeadDeleted
	// whether its head branch was deleted since it was opened.
	HeadSHA     string
	HeadDeleted bool
	// Decision is reviewDecision as the merge gate counts it (one of the
	// Decision constants, "" for null), and Conflicts the paths its test
	// merge into the base's tip conflicts on now (merge.go), or
	// TestMergeErr why that test merge failed.
	Decision     Decision
	Conflicts    []string
	TestMergeErr error
	// ChecksGate is the checks merge gate's verdict on the head (gate.go,
	// ChecksGate.GateKind: "blocked", "unstable" or ""), and BaseInHead
	// whether the head contains the base branch's tip (card 145).
	ChecksGate string
	BaseInHead bool
	// ConversationsOpen is whether the conversations block holds a merge
	// (conversations.go).
	ConversationsOpen bool
	// BaseLocked is whether the base is locked, or a ruleset lets nobody update
	// it, and Signatures what the
	// commits are to a base that asks for verified ones (signatures.go).
	BaseLocked bool
	Signatures Signatures
}

// Pull returns what the index says of pull request number in a repository.
func (d *Domain) Pull(repo string, number int) (PullInfo, bool) {
	rs := d.current(repo)
	if rs == nil || rs.prs[number] == nil {
		return PullInfo{}, false
	}
	return d.PullUnder(repo, number, d.layers(rs, rs.prs[number].base))
}

// PullUnder is Pull with other layers on the base than it has.
func (d *Domain) PullUnder(repo string, number int, layers []Layer) (PullInfo, bool) {
	rs := d.current(repo)
	if rs == nil || rs.prs[number] == nil {
		return PullInfo{}, false
	}
	pr := rs.prs[number]
	info := PullInfo{
		Number: pr.number, Author: pr.author, State: pr.state, Draft: pr.draft, Locked: pr.locked,
		Base: pr.base, Head: pr.head, HeadRepo: pr.headRepo, HeadDeleted: pr.headDeleted, Milestone: pr.milestone,
		Labels: sortedKeys(pr.labels), Assignees: sortedKeys(pr.assignees), Requested: sortedKeys(pr.requested),
	}
	if pr.auto != nil {
		info.AutoMerge = pr.auto.enabler + " " + string(pr.auto.merge.Method)
	}
	if head, mb, ok := d.span(rs, pr); ok {
		info.HeadSHA = head
		info.Commits = d.git(rs).Between(mb, head)
		for _, f := range d.git(rs).DiffRange(mb, head) {
			info.Files = append(info.Files, f.Path)
		}
	}
	info.RequestedTeams, info.CodeOwners = d.requestInfo(pr)
	info.Decision = d.decision(rs, pr, repo, layers)
	info.Conflicts, info.TestMergeErr = d.conflicts(rs, pr)
	// Read with no run stale: a stale run fails where an incomplete one
	// waits, which doesn't change the kind (RunGateState).
	info.ChecksGate = d.checksGate(rs, pr, layers, time.Time{}).GateKind()
	info.BaseInHead = d.baseInHead(rs, pr)
	info.ConversationsOpen = rs.conversationsOpen(pr, layers)
	asks := AsksOf(layers)
	info.BaseLocked, info.Signatures = asks.Lock || asks.Update, d.pullSignatures(rs, pr, layers)
	return info, true
}

// PullNumbers lists a repository's pull request numbers, ascending.
func (d *Domain) PullNumbers(repo string) []int {
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	nums := make([]int, 0, len(rs.prs))
	for n := range rs.prs {
		nums = append(nums, n)
	}
	slices.Sort(nums)
	return nums
}

// IssueInfo is what the index says of an issue (a plain one or a pull
// request's facet), for tests and tools that compare it with the
// projection. It is not served.
type IssueInfo struct {
	Number    int
	Author    string
	State     State
	Locked    bool
	IsPull    bool
	Labels    []string
	Milestone int
	Assignees []string
}

// Issue returns what the index says of issue number in a repository.
func (d *Domain) Issue(repo string, number int) (IssueInfo, bool) {
	rs := d.current(repo)
	if rs == nil || rs.issues[number] == nil {
		return IssueInfo{}, false
	}
	is := rs.issues[number]
	return IssueInfo{
		Number: is.number, Author: is.author, State: is.state, Locked: is.locked, IsPull: is.pull != nil,
		Labels: sortedKeys(is.labels), Milestone: is.milestone, Assignees: sortedKeys(is.assignees),
	}, true
}

// IssueNumbers lists a repository's issue numbers, plain issues and pull
// requests together, ascending.
func (d *Domain) IssueNumbers(repo string) []int {
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	nums := make([]int, 0, len(rs.issues))
	for n := range rs.issues {
		nums = append(nums, n)
	}
	slices.Sort(nums)
	return nums
}

// Git returns a repository's commits and branches as the index has them. The
// store must not be changed.
func (d *Domain) Git(repo string) *gitmodel.Store {
	if _, ok := d.org.Repo(repo); !ok {
		return gitmodel.NewStore()
	}
	return d.git(d.state(repo))
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// requireWholeSecond checks a time given in an event.
func requireWholeSecond(t *time.Time, what string) error {
	if t == nil {
		return nil
	}
	return wholeSeconds(*t, what)
}
