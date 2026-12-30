package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// A pull request's auto-merge (card 222,
// docs/domain-pull-requests.md#auto-merge): someone with write asks for the
// merge its base branch's rule holds, and GitHub makes it, as them, once nothing
// holds it. Asking and withdrawing are causes; so is the merge, which the twin
// makes itself (prproj's followAutoMerges). That a push, a close or a draft ends the
// asking is an effect of each (prproj's runAutoMerge).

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

// apply records nothing: auto-merges are in the rows.
func (AutoMergeEnabled) apply(*Domain, eventlog.Event)  {}
func (AutoMergeDisabled) apply(*Domain, eventlog.Event) {}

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
