package prdomain

import (
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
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
	prs        map[int]*pull
	// rules are the branch protection rules, one per pattern, in the order
	// they were made (card 166, events_rule.go).
	rules []*protection
	// rulesets are its rulesets, by ID (events_ruleset.go).
	rulesets []*ruleset
	store    *gitmodel.Store // built on first use
	// statuses counts the commit statuses of each commit and case-folded
	// context (statusKey), for the limit (card 139).
	statuses map[string]int
	// latestStatus is each commit's latest status of each case-folded
	// context, by SHA, for the checks merge gate (card 145, gate.go).
	latestStatus map[string]map[string]statusReport
	// movers are who last moved each branch (heads.go).
	movers map[string]mover
	// queue are the pull requests in its merge queues, of every branch, in the
	// order they were added (queue.go).
	queue []*pull
	// check is the repository's check runs and suites (card 140), nil
	// until the first.
	check *checkState
	// deployments are its deployments, oldest first (card 370).
	deployments []*deployment
	// environments are its environments, in the order they were made (card 371).
	environments []*environment
}

// pull is one pull request in the index, as far as the commits of its repository, the merges that
// wait and the merge queues need it.
type pull struct {
	number      int
	author      string
	state       State
	title, body string
	base        string
	head        string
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
	crossHead string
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
}

// New returns an empty pull request domain over org. It copies a fork's
// branches from its source when org applies the fork (orgdomain.OnForked),
// and tells org which branches exist (orgdomain.KnowBranches) and which
// repositories have protection rules (orgdomain.KnowRules) and pull requests
// waiting to be merged (orgdomain.KnowAutoMerges, orgdomain.KnowQueues).
func New(org *orgdomain.Domain) *Domain {
	d := (&Domain{org: org, repos: map[string]*repoState{}}).WithBlobs(nil)
	org.OnForked(d.forked)
	org.OnGenerated(d.generated)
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
// state (internal/projection/prproj), and one that isn't told of is there alone.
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
	if !ok {
		return nil // whose check is prproj's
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
// (pushSuites), in the same tick, and the merge queues run last.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(applies); ok {
		p.apply(d, ev)
		d.mergeReached(ev)
		d.trackHeads(ev)
		d.autoMergeEnded(ev)
		d.pushSuites(ev)
		d.runQueues(ev)
	}
}

// ActorIdentity is the git identity of an account that pushes without naming
// an author: its login and its noreply address, which carries its database ID
// (docs/test-org.md "Actors"). The projection uses it too, so both compute the
// same commit SHAs.
func ActorIdentity(login string, accountID int64) gitmodel.Identity {
	return gitmodel.Identity{Name: login, Email: gitmodel.NoReplyEmail(accountID, login)}
}

// state returns the index entry for a repository, creating it on first use.
// An entry left by a repository of the same name that was deleted is replaced.
// Creating an entry changes nothing the rules can see, so Check may.
func (d *Domain) state(fullName string) *repoState {
	key := fold(fullName)
	info, _ := d.org.Repo(fullName)
	rs := d.repos[key]
	if rs == nil || rs.repoID != info.ID {
		rs = &repoState{fullName: fullName, repoID: info.ID, nextNumber: 1, prs: map[int]*pull{}, movers: map[string]mover{}}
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

// isAuthor reports whether login wrote the issue or pull request.

// span returns the head and merge base of a pull request now. A head in a
// fork is the one last fetched (crossHead), which the base's store has.
func (d *Domain) span(rs *repoState, pr *pull) (head, mergeBase string, ok bool) {
	frozen := pr.frozenHead
	if frozen == "" && pr.cross() {
		frozen = pr.crossHead
	}
	return d.git(rs).PullRange(pr.base, pr.head, frozen, pr.frozenMergeBase)
}

// freeze pins a pull request to the commits it spans now.
func (d *Domain) freeze(rs *repoState, pr *pull) {
	if head, mb, ok := d.span(rs, pr); ok {
		pr.frozenHead, pr.frozenMergeBase = head, mb
	}
}

// Git returns a repository's commits and branches as the index has them. The
// store must not be changed.
func (d *Domain) Git(repo string) *gitmodel.Store {
	if _, ok := d.org.Repo(repo); !ok {
		return gitmodel.NewStore()
	}
	return d.git(d.state(repo))
}

// requireWholeSecond checks a time given in an event.
func requireWholeSecond(t *time.Time, what string) error {
	if t == nil {
		return nil
	}
	return wholeSeconds(*t, what)
}
