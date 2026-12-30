package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A pull request's auto-merge (card 222,
// docs/domain-pull-requests.md#auto-merge): someone with write asks for the
// merge its base branch's rule holds, and GitHub makes it, as them, once nothing
// holds it. Asking and withdrawing are causes; so is the merge, which the twin
// appends itself (Domain.Follow). That a push, a close or a draft ends the
// asking is an effect of each (autoMergeEnded).

// Event types for auto-merge.
const (
	TypeAutoMergeEnabled  eventlog.Type = "auto_merge_enabled"
	TypeAutoMergeDisabled eventlog.Type = "auto_merge_disabled"
)

func autoMergePayloads() []eventlog.Payload {
	return []eventlog.Payload{AutoMergeEnabled{}, AutoMergeDisabled{}}
}

// Why auto-merge can't be enabled or disabled, each wrapped with an eventlog
// kind. A pull request that conflicts, a method the settings turn off or the
// branch's list of who may push have the merge's own reasons.
var (
	// ErrAutoMergeOff means the repository doesn't allow auto-merge.
	ErrAutoMergeOff = errors.New("the repository doesn't allow auto-merge")
	// ErrAutoMergeNoRule means the base branch has no protection rule.
	ErrAutoMergeNoRule = errors.New("the base branch has no protection rule to wait for")
	// ErrAutoMergeReady means nothing holds the merge, or keeps it out of its
	// base's merge queue, so there is nothing to wait for.
	ErrAutoMergeReady = errors.New("the pull request can be merged now")
	// ErrAutoMergeOn means it is enabled already: GitHub answers with what is
	// there, so a command handler appends nothing.
	ErrAutoMergeOn = errors.New("auto-merge is already enabled")
	// ErrAutoMergeNone means there is none to disable.
	ErrAutoMergeNone = errors.New("auto-merge isn't enabled")
	// ErrAutoMergeUnmodelled is a case no source settles: the twin's refusal,
	// not GitHub's.
	ErrAutoMergeUnmodelled = errors.New("auto-merge not modelled")
)

// UnmodelledAutoMerge refuses a case of auto-merge that no source settles, and says which.
func UnmodelledAutoMerge(what string) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrAutoMergeUnmodelled, what)
}

// AutoMergeCase is what an ErrAutoMergeUnmodelled is about, in the words of
// whoever refused it: what an API names in its own refusal.
func AutoMergeCase(err error) string {
	_, named, _ := strings.Cut(err.Error(), ErrAutoMergeUnmodelled.Error()+": ")
	return "auto-merge: " + named
}

// AutoMergeEnabled is a person with write asking for a pull request to be merged,
// as them, once its base branch's rule holds it no more. The merge made then is a
// PRMerged with the method, title and message given here; without a title or a
// message it has the ones a merge at that moment would. Where the base has a merge
// queue, it is a PREnqueued instead, and none of the three counts: the queue has its own
// method and words.
//
// It is refused where GitHub refuses it, or isn't known to take it: a repository
// that doesn't allow auto-merge or the method; a pull request that isn't open, is
// a draft, conflicts or could be merged now; a base without a rule, or whose rule
// doesn't let them push, or has a ruleset they are exempt from.
type AutoMergeEnabled struct {
	Repo          string               `json:"repo"`
	Number        int                  `json:"number"`
	Method        gitmodel.MergeMethod `json:"method"`
	CommitTitle   string               `json:"commit_title,omitempty"`
	CommitMessage *string              `json:"commit_message,omitempty"`
}

// AutoMergeDisabled is the author, or a person with write, withdrawing it.
type AutoMergeDisabled struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// EventType implements eventlog.Payload.
func (AutoMergeEnabled) EventType() eventlog.Type { return TypeAutoMergeEnabled }

// EventType implements eventlog.Payload.
func (AutoMergeDisabled) EventType() eventlog.Type { return TypeAutoMergeDisabled }

// autoMerge is the merge asked for of a pull request, and by whom. A merged
// pull request keeps it.
type autoMerge struct {
	enabler string
	merge   PRMerged
}

// waitingPull is an open pull request with auto-merge enabled.
type waitingPull struct {
	rs *repoState
	pr *pull
}

// Merge is the merge asked for, which GitHub makes once nothing holds it.
func (p AutoMergeEnabled) Merge() PRMerged {
	return PRMerged{Repo: p.Repo, Number: p.Number, Method: p.Method, CommitTitle: p.CommitTitle, CommitMessage: p.CommitMessage, Auto: true}
}

// AutoMergeExempt is auto-merge asked for by someone exempt: the merge GitHub makes
// is theirs, and whether it waits for rules that aren't run for them isn't known.
const AutoMergeExempt = "enabling it as someone who is, or may be, exempt from a ruleset of the base branch (R160)"

// ExemptFromMerge says whether the actor is exempt, or may be, from a layer that can
// ask something of a merge.
func ExemptFromMerge(a RuleActor, layers []Layer) bool {
	asking := slices.DeleteFunc(slices.Clone(layers), func(l Layer) bool { return !l.AsksOfMerge() })
	_, atLeast, _ := Evaluated(a, asking)
	return len(atLeast) < len(asking)
}

// CanWait says a merge refused with err is one auto-merge waits for: something
// the rule holds it for, which a review, a check or a push can meet. ErrBranchProtected
// is that of a ruleset (Merging.LayersRefuse).
func CanWait(err error) bool {
	return slices.ContainsFunc([]error{
		ErrBaseLocked, ErrReviewRequired, ErrOwnerReview, ErrLastPushApproval, ErrConversationsOpen, ErrChecksRequired, ErrUnsignedCommits, ErrBehind, ErrBranchProtected,
	}, func(held error) bool { return errors.Is(err, held) })
}

func (p AutoMergeEnabled) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	pr := rs.prs[p.Number]
	pr.auto = &autoMerge{enabler: ev.Actor, merge: p.Merge()}
	d.waiting = append(d.waiting, waitingPull{rs, pr})
}

func (AutoMergeDisabled) apply(*Domain, eventlog.Event) {} // autoMergeEnded

// 405: a landing's checks ask prproj's undeletableHead, and this goes.
//
// undeletableHead says why merging the pull request couldn't delete its head branch
// as the repository asks, "" where it could or doesn't have to: a rule keeps it, or
// another open pull request needs it.
func (d *Domain) undeletableHead(ev eventlog.Event, a access, pr *pull) string {
	if !d.deletesHead(a.info, pr) {
		return ""
	}
	const where = "where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch "
	if err := d.refuseChange(ev, a, pr.head, d.layers(a.rs, pr.head), BranchChange{Kind: BranchDeletion}); err != nil {
		return where + "a rule keeps from deletion"
	}
	for _, other := range d.branchPulls(a.rs.fullName, pr.head) {
		if other != pr && other.state == Open && !other.headDeleted {
			return where + "another open pull request also heads"
		}
	}
	const based = "is the base of an open pull request that can't be retargeted onto its base (GitHub's automatic_base_change_failed)"
	if err := d.checkRetarget(a, pr.head, pr.base); err != nil {
		return where + based
	}
	// Once merged, the new base has all of this head's commits.
	head, _ := d.liveHead(a.rs, pr)
	for _, other := range a.rs.prs {
		if other.state != Open || other.base != pr.head {
			continue
		}
		if tip, _, ok := d.span(a.rs, other); ok && len(d.git(a.rs).Between(head.SHA, tip)) == 0 {
			return where + based
		}
	}
	return ""
}

// deletesHead says merging the pull request deletes its head branch, as
// pullwrite.MergeDeletion does for a merge by hand.
func (*Domain) deletesHead(info orgdomain.RepoInfo, pr *pull) bool {
	return info.Settings.DeleteBranchOnMerge && !pr.cross() && !pr.headDeleted && pr.head != info.DefaultBranch
}

var _ eventlog.Follower = (*Domain)(nil)

// Follow implements eventlog.Follower: the merge of the pull request whose
// auto-merge was enabled first, of those nothing holds any more, by its enabler, or
// its adding to its base's merge queue; and after such a merge, the deletion of its
// head branch where the repository
// asks for it, as after a merge by hand. The workflow runs that the last event starts come
// before all (startRuns), at the numbers they were planned with. GitHub Actions' jobs come before a merge
// (followRuns). Who can merge, and what holds it, is
// PRMerged's check, asked of the enabler; whoever caused last doesn't matter. What
// the merge queues do comes after (followQueues).
func (d *Domain) Follow(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	for _, start := range d.starting {
		if !skip(last.At, start) {
			return start, true
		}
	}
	if next, ok := d.landedDeletion(last, skip); ok {
		return next, true
	}
	if next, ok := d.followRuns(last, skip); ok {
		return next, true
	}
	for _, w := range d.waiting {
		if d.current(w.rs.fullName) != w.rs {
			continue // deleted
		}
		if next, ok := d.allowed(last, w.pr.auto.enabler, d.awaited(w)); ok && !skip(last.At, next) {
			return next, true
		}
	}
	if next, ok := d.followQueues(last, skip); ok {
		return next, true
	}
	return d.followDeployments(last, skip)
}

// awaited is what auto-merge does once nothing holds the pull request.
func (d *Domain) awaited(w waitingPull) eventlog.Payload {
	merge := w.pr.auto.merge
	if queue, err := QueueOf(d.layers(w.rs, w.pr.base)); err != nil || queue != nil {
		return PREnqueued{Repo: merge.Repo, Number: merge.Number, Auto: true}
	}
	return merge
}

// allowed is an event right after the last by an actor, if it can be recorded.
func (d *Domain) allowed(last eventlog.Event, actor string, p eventlog.Payload) (eventlog.Draft, bool) {
	err := d.Check(eventlog.Event{Seq: last.Seq + 1, At: last.At, Actor: actor, Payload: p})
	return eventlog.Draft{Actor: actor, Payload: p}, err == nil
}

// AutoMergeEnd is why a pull request's auto-merge was disabled, in GitHub's words
// (AutoMergeDisabledEvent's reasonCode and reason). Code is "" where no source
// shows it.
type AutoMergeEnd struct{ Code, Reason string }

// AutoMergePushed is the end a push to the head makes, by someone who can't write
// to the base repository.
func AutoMergePushed() AutoMergeEnd {
	return AutoMergeEnd{Reason: "Head branch was pushed to by a user without write access"}
}

// AutoMergeEnds is the end an event makes of the auto-merge of the pull request it
// names, if it does.
func AutoMergeEnds(p eventlog.Payload) (AutoMergeEnd, bool) {
	switch p.(type) {
	case AutoMergeDisabled:
		return AutoMergeEnd{"manually_disabled", "Manually disabled by user"}, true
	case PRClosed:
		return AutoMergeEnd{"closed", "Pull request was closed"}, true
	case PRConvertedToDraft:
		return AutoMergeEnd{Reason: "Pull request was converted to draft"}, true
	}
	return AutoMergeEnd{}, false
}

// autoMergeEnded forgets the auto-merges the event ended, by what it is or by the
// head it pushed, and stops waiting for a pull request merged or enqueued. It follows
// trackHeads, whose moves say who pushed. The projection derives the same
// (prproj's runAutoMerge).
func (d *Domain) autoMergeEnded(ev eventlog.Event) {
	var named *pull
	if _, ends := AutoMergeEnds(ev.Payload); ends {
		repo, number := ev.Payload.(IssueEvent).Issue() //nolint:forcetypeassert // each names its pull request
		named = d.state(repo).prs[number]
	}
	d.waiting = slices.DeleteFunc(d.waiting, func(w waitingPull) bool {
		if w.pr == named || w.pr.state == Open && d.pushedWithoutWrite(ev, w) {
			w.pr.auto = nil
		}
		return w.pr.auto == nil || w.pr.state != Open
	})
}

func (d *Domain) pushedWithoutWrite(ev eventlog.Event, w waitingPull) bool {
	n := len(w.pr.moves)
	if n < 2 || w.pr.moves[n-1].Seq != ev.Seq || w.pr.moves[n-1].Head == w.pr.moves[n-2].Head || d.current(w.rs.fullName) != w.rs {
		return false
	}
	if orgdomain.IsMergeQueue(ev.Actor) {
		return false // the queue landed on the head
	}
	return d.voter(ev.Actor, w.rs.fullName) != VoterWriter
}

// strandsAutoMerge says a repository's new settings would turn off auto-merge, or the
// method asked for, under a pull request that has it enabled
// (orgdomain.KnowAutoMerges). A merge queue has its own method, so one that waits for
// it may have asked for a method that is off already.
func (d *Domain) strandsAutoMerge(repo string, s orgdomain.RepoSettings) bool {
	rs := d.current(repo)
	info, _ := d.org.Repo(repo)
	return rs != nil && slices.ContainsFunc(d.waiting, func(w waitingPull) bool {
		method := w.pr.auto.merge.Method
		return w.rs == rs && (!s.AllowAutoMerge || MethodAllowed(info.Settings, nil, method) && !MethodAllowed(s, nil, method))
	})
}
