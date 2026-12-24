package pullwrite

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// AppendAll is the one append function as an API's write reaches it, behind
// that API's own gates (REST's service.appender, GraphQL's
// Resolver.appender): all the payloads or none. failed is the index of the
// payload the domain refused, err its refusal; it is -1 for any other
// error, which is the write's answer as it is.
type AppendAll func(ps ...eventlog.Payload) (evs []eventlog.Event, failed int, err error)

// MergeResult is what came of a merge: Merged, or why not. Every way of
// merging switches on all of them.
type MergeResult int

// The results, in the order they are decided. Everything after Merged
// appended nothing.
const (
	// Merged is the merge made: MergeOutcome.Event is its pr_merged.
	Merged MergeResult = iota + 1
	// MergeWithoutWrite is a caller without write.
	MergeWithoutWrite
	// MergedAlready is a pull request merged before, by someone with write.
	MergedAlready
	// MergeClosed is a pull request closed unmerged.
	MergeClosed
	// MergeDraft is a draft.
	MergeDraft
	// MergeUnsupported is a merge the twin can't make or can't say GitHub's
	// answer to, which MergeOutcome.Unsupported names.
	MergeUnsupported
	// MergeMethodUnknown is a method that is none of the three.
	MergeMethodUnknown
	// MergeMethodOff is a method the repository's settings turn off.
	MergeMethodOff
	// MergeHeadModified is a head that isn't the SHA asked for.
	MergeHeadModified
	// MergeConflicts is a conflict with the base.
	MergeConflicts
	// MergeNotRebaseable is a rebase that can't be made.
	MergeNotRebaseable
	// MergeQueued is a pull request in a merge queue, whose rule holds the merger.
	MergeQueued
	// MergeUnderRuleset is a base branch whose layers hold the merge, a ruleset
	// among them: the message names all they hold it for.
	MergeUnderRuleset
	// MergeBaseLocked is a base branch its rule locks.
	MergeBaseLocked
	// MergeRestricted is a base branch whose rule doesn't let the merger push.
	MergeRestricted
	// MergeReviewRequired is the base branch's review rule unmet: too few
	// approvals, or none by a code owner or since the last push.
	MergeReviewRequired
	// MergeReviewUnmodelled is a review rule that turns on something that
	// isn't known, MergeOutcome.Unknown (reviewwrite.WhyUnknown).
	MergeReviewUnmodelled
	// MergeConversationsOpen is a review thread left unresolved where the
	// base branch's rule asks for them resolved.
	MergeConversationsOpen
	// MergeChecksRequired is a required check that hasn't passed.
	MergeChecksRequired
	// MergeUnsigned is an unsigned commit where the base branch's rule asks
	// for verified signatures.
	MergeUnsigned
	// MergeBehind is a strict checks rule's head without the base's tip.
	MergeBehind
	// MergeNotLinear is a merge commit where the base branch's rule asks for a
	// linear history.
	MergeNotLinear
	// MergeHeadGone, MergeInvalid and MergeNotAllowed are the domain's
	// refusals for none of the reasons above, by kind
	// (orgdomain.RefusalOf): what is decided before them leaves none the
	// APIs can reach.
	MergeHeadGone
	MergeInvalid
	MergeNotAllowed
)

// mergeReasons are the domain's own reasons to refuse a merge.
var mergeReasons = []struct { //nolint:gochecknoglobals // a constant table
	err    error
	result MergeResult
}{
	{prdomain.ErrMergeMethod, MergeMethodUnknown},
	{prdomain.ErrMethodNotAllowed, MergeMethodOff},
	{prdomain.ErrHeadModified, MergeHeadModified},
	{prdomain.ErrMergeConflicts, MergeConflicts},
	{prdomain.ErrNotRebaseable, MergeNotRebaseable},
	{prdomain.ErrInMergeQueue, MergeQueued},
	{prdomain.ErrBranchProtected, MergeUnderRuleset},
	{prdomain.ErrBaseLocked, MergeBaseLocked},
	{prdomain.ErrMergeRestricted, MergeRestricted},
	{prdomain.ErrReviewRequired, MergeReviewRequired},
	{prdomain.ErrOwnerReview, MergeReviewRequired},
	{prdomain.ErrLastPushApproval, MergeReviewRequired},
	{prdomain.ErrReviewUnmodelled, MergeReviewUnmodelled},
	{prdomain.ErrConversationsOpen, MergeConversationsOpen},
	{prdomain.ErrChecksRequired, MergeChecksRequired},
	{prdomain.ErrUnsignedCommits, MergeUnsigned},
	{prdomain.ErrBehind, MergeBehind},
	{prdomain.ErrMergeCommitRefused, MergeNotLinear},
}

// MergeOutcome is a merge's result, with what an API needs to answer it.
type MergeOutcome struct {
	Result MergeResult
	// Event is the pr_merged appended, when Merged.
	Event eventlog.Event
	// Unsupported names the case, in the words pulls/merge and
	// mergePullRequest share, of MergeWithoutWrite, MergeClosed, MergeDraft
	// and MergeUnsupported.
	Unsupported *reviewwrite.Unsupported
	// Unknown is what a MergeReviewUnmodelled turns on.
	Unknown prdomain.Unknown

	refusal  error                // the domain's
	method   gitmodel.MergeMethod // asked for
	required int                  // approvals asked of this merger (approvalsAsked)
}

// RESTAnswer is GitHub's status and message over REST for a refusal of the
// domain's that has them (prdomain.MergeRefusal): MergeMethodUnknown to
// MergeNotLinear, but for MergeReviewUnmodelled. GraphQL borrows some messages.
func (o MergeOutcome) RESTAnswer() (status int, message string) {
	status, message, _ = prdomain.MergeRefusal(o.refusal, o.method, o.required)
	return status, message
}

// errMergeUnmapped means the domain refused a merge in a way that is no
// MergeResult: a twin bug.
var errMergeUnmapped = errors.New("the domain refused a merge for no reason a merge has")

// Merge merges p, a pull request the viewer has read, as ask says: every
// way of merging is this command (REST's pulls/merge and pulls/merge-async,
// GraphQL's mergePullRequest), which decides whether the merge is made and
// makes it. ask's Repo and Number are p's, and its Method a merge commit
// when it names none. The caller has checked who may write at all, and that
// the repository isn't archived.
//
// The order is what a caller sees of a merge refused for several reasons:
// the caller's permission and the pull request's state; for an asynchronous
// merge, asyncBypass; the head branch's deletion (MergeDeletion); then the
// domain's own checks, in PRMerged's order, and the deletion's.
func Merge(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, ask prdomain.PRMerged, appendAll AppendAll) (MergeOutcome, error) {
	ask.Repo, ask.Number = p.Repository.FullName(), p.Number
	if ask.Method == "" {
		ask.Method = gitmodel.MergeCommit
	}
	if out, refused := unmergeable(p); refused {
		return out, nil
	}
	u, err := asyncBypass(ctx, reader, v, p, ask)
	if err != nil {
		return MergeOutcome{}, err
	}
	var causes []eventlog.Payload
	if u == nil {
		if causes, u, err = mergeCauses(ctx, reader, v, p, ask); err != nil {
			return MergeOutcome{}, fmt.Errorf("the merge's causes: %w", err)
		}
	}
	if u != nil {
		return MergeOutcome{Result: MergeUnsupported, Unsupported: u}, nil
	}
	evs, failed, err := appendAll(causes...)
	switch {
	case err == nil:
		return MergeOutcome{Result: Merged, Event: evs[0]}, nil
	case failed < 0:
		return MergeOutcome{}, err
	case failed > 0 && errors.Is(err, prdomain.ErrRefUnmodelled):
		// The deletion's retarget; mergeCauses checked the rest of it.
		return MergeOutcome{Result: MergeUnsupported, Unsupported: &reviewwrite.Unsupported{What: MergeRetargetUnmodelled}}, nil
	case failed == 0:
		if errors.Is(err, prdomain.ErrProtectionUnmodelled) {
			// Whether the merger gets past the base branch's rule isn't known.
			return MergeOutcome{Result: MergeUnsupported, Unsupported: &reviewwrite.Unsupported{What: prdomain.ProtectionCase(err)}}, nil
		}
		if result, ok := mergeRefused(err); ok {
			required, ruleErr := approvalsAsked(ctx, reader, v, p)
			if ruleErr != nil {
				return MergeOutcome{}, ruleErr
			}
			out := MergeOutcome{Result: result, refusal: err, method: ask.Method, required: required}
			if result == MergeReviewUnmodelled {
				out.Unknown = prdomain.UnknownOf(err)
			}
			return out, nil
		}
	}
	return MergeOutcome{}, fmt.Errorf("%w: %w", errMergeUnmapped, err)
}

// approvalsAsked is the number of approvals the base branch's layers ask of a
// merge by the viewer: the highest of those they don't get past.
func approvalsAsked(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull) (int, error) {
	by, layers, err := reader.LayersFor(ctx, v, p.Repository, p.BaseBranch)
	if err != nil {
		return 0, fmt.Errorf("the review rule on %s: %w", p.BaseBranch, err)
	}
	holding, _ := prdomain.Holding(by, layers, prdomain.BlockReviews, true)
	return prdomain.AsksOf(holding).Approvals, nil
}

// unmergeable is why p isn't merged before anything else is looked at: the
// cases the domain refuses too, but no capture shows GitHub's answer to, and
// a pull request merged already, which GitHub does answer.
func unmergeable(p prproj.Pull) (out MergeOutcome, refused bool) {
	unrecorded := func(r MergeResult, what string) (MergeOutcome, bool) {
		return MergeOutcome{Result: r, Unsupported: &reviewwrite.Unsupported{What: what, Unrecorded: true}}, true
	}
	switch {
	case !p.Repository.Permission.AtLeast(orgdomain.Write):
		return unrecorded(MergeWithoutWrite, "merging without write")
	case p.State == prdomain.Merged:
		return MergeOutcome{Result: MergedAlready}, true
	case p.State != prdomain.Open:
		return unrecorded(MergeClosed, "merging a closed pull request")
	case p.IsDraft:
		return unrecorded(MergeDraft, "merging a draft")
	}
	return MergeOutcome{}, false
}

// mergeRefused is the result of a merge the domain refused with err: its
// own reason, else its kind.
func mergeRefused(err error) (MergeResult, bool) {
	for _, r := range mergeReasons {
		if errors.Is(err, r.err) {
			return r.result, true
		}
	}
	switch orgdomain.RefusalOf(err) {
	case orgdomain.RefusedNotAllowed, orgdomain.RefusedFlagged:
		return MergeNotAllowed, true
	case orgdomain.RefusedInvalid, orgdomain.RefusedBlocked:
		return MergeInvalid, true
	case orgdomain.RefusedReference:
		return MergeHeadGone, true
	case orgdomain.RefusedExists, orgdomain.NotRefused:
	}
	return 0, false
}

// asyncBypass refuses an asynchronous merge that doesn't ask for a direct one where the
// base has a merge queue, and one without bypass_rules past
// anything the base branch's layers hold it for (cards 145, 170, 174 and 232) by
// someone that layer lets past it (prdomain.WhoPasses: an admin, a bypasser of
// the reviews, or a ruleset's bypass actor): the domain lets them past, as
// pulls/merge does, but whether GitHub's background run does unasked isn't known.
// Each layer is asked for itself, though another may hold them too. nil for any
// other merge.
func asyncBypass(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, ask prdomain.PRMerged) (*reviewwrite.Unsupported, error) {
	if ask.Async == nil {
		return nil, nil //nolint:nilnil // not refused
	}
	by, layers, err := reader.LayersFor(ctx, v, p.Repository, p.BaseBranch)
	if err != nil {
		return nil, fmt.Errorf("the rule on %s: %w", p.BaseBranch, err)
	}
	if u, err := asyncQueued(layers, ask); u != nil || err != nil {
		return u, err
	}
	if ask.Async.BypassRules {
		return nil, nil //nolint:nilnil // not refused
	}
	return asyncUnasked(ctx, reader, v, p, ask, by, layers)
}

// asyncUnasked is asyncBypass once the layers are read.
func asyncUnasked(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, ask prdomain.PRMerged, by prdomain.RuleActor, layers []prdomain.Layer) (*reviewwrite.Unsupported, error) {
	layers, _, _ = prdomain.Evaluated(by, layers) // of the rest there is nothing to bypass
	// passed is the first layer that asks for this, unmet, and that the viewer gets
	// past.
	passed := func(b prdomain.Block, unmet func(prdomain.Layer, prdomain.Asks) bool) *prdomain.Layer {
		i := slices.IndexFunc(layers, func(l prdomain.Layer) bool {
			return prdomain.WhoPasses(by, l, b, true) == prdomain.Skipped && unmet(l, prdomain.AsksOf([]prdomain.Layer{l}))
		})
		if i < 0 {
			return nil
		}
		return &layers[i]
	}
	for _, always := range []struct {
		block prdomain.Block
		asks  func(prdomain.Layer, prdomain.Asks) bool
		what  string
	}{
		{prdomain.BlockMergeQueue, func(l prdomain.Layer, _ prdomain.Asks) bool { return l.Ruleset != nil && l.Ruleset.MergeQueue != nil }, "a merge queue"},
		{prdomain.BlockLock, func(_ prdomain.Layer, a prdomain.Asks) bool { return a.Lock }, "a locked base branch"},
		{prdomain.BlockUpdate, func(_ prdomain.Layer, a prdomain.Asks) bool { return a.Update }, "a ruleset that lets nobody update the base branch"},
	} {
		if l := passed(always.block, always.asks); l != nil {
			return asyncPast(l, always.what), nil
		}
	}
	if u, err := asyncReviews(ctx, reader, v, p, by, layers); u != nil || err != nil {
		return u, err
	}
	open, err := reader.ConversationsOpen(ctx, v, p)
	if err != nil {
		return nil, fmt.Errorf("the conversations rule on %s: %w", p.BaseBranch, err)
	}
	if l := passed(prdomain.BlockConversations, func(_ prdomain.Layer, a prdomain.Asks) bool { return open && a.Conversations }); l != nil {
		return asyncPast(l, "an unresolved review thread"), nil
	}
	checks, err := reader.MergeChecks(ctx, v, p, layers)
	if err != nil {
		return nil, fmt.Errorf("the checks rule on %s: %w", p.BaseBranch, err)
	}
	unmet := passed(prdomain.BlockChecks, func(l prdomain.Layer, _ prdomain.Asks) bool { return checks.Gates[l.Source].Blocked() })
	if unmet == nil {
		unmet = passed(prdomain.BlockBehind, func(_ prdomain.Layer, a prdomain.Asks) bool { return checks.Behind && a.Strict })
	}
	if unmet != nil {
		return asyncPast(unmet, "an unmet checks rule"), nil
	}
	if l := passed(prdomain.BlockSignatures, func(_ prdomain.Layer, a prdomain.Asks) bool { return a.Signatures }); l != nil {
		signatures, err := reader.PullSignatures(ctx, v, p)
		if err != nil {
			return nil, fmt.Errorf("the signatures rule on %s: %w", p.BaseBranch, err)
		}
		if prdomain.SignaturesHold(signatures, ask.Method) {
			return asyncPast(l, "required signatures"), nil
		}
	}
	if l := passed(prdomain.BlockLinearHistory, func(_ prdomain.Layer, a prdomain.Asks) bool {
		return a.LinearHistory && ask.Method == gitmodel.MergeCommit
	}); l != nil {
		return asyncPast(l, "a required linear history"), nil
	}
	return nil, nil //nolint:nilnil // not refused
}

// asyncQueued refuses an asynchronous merge that would add the pull request to its
// base's merge queue.
func asyncQueued(layers []prdomain.Layer, ask prdomain.PRMerged) (*reviewwrite.Unsupported, error) {
	q, err := prdomain.QueueOf(layers)
	if err != nil {
		return nil, fmt.Errorf("the merge queue: %w", err)
	}
	if q == nil || ask.Async.Action != prdomain.AsyncDefault {
		return nil, nil //nolint:nilnil // not refused
	}
	return &reviewwrite.Unsupported{What: "an asynchronous merge into a branch with a merge queue, which adds the pull request to it"}, nil
}

// asyncPast is asyncBypass's refusal of a merge past what a layer asks for.
func asyncPast(l *prdomain.Layer, what string) *reviewwrite.Unsupported {
	who := "an admin's"
	if l.Ruleset != nil {
		who = "a ruleset's bypass actor's"
	}
	return &reviewwrite.Unsupported{What: who + " asynchronous merge past " + what + " without bypass_rules", Unrecorded: true}
}

// asyncReviews is asyncBypass for what the layers ask of the reviews.
func asyncReviews(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, by prdomain.RuleActor, layers []prdomain.Layer) (*reviewwrite.Unsupported, error) {
	if !p.RequiresReview || p.Decision == prdomain.DecisionApproved {
		return nil, nil //nolint:nilnil // not refused
	}
	for _, l := range layers {
		if prdomain.WhoPasses(by, l, prdomain.BlockReviews, true) != prdomain.Skipped {
			continue
		}
		d, err := reader.LayerDecision(ctx, v, p, l)
		if err != nil {
			return nil, fmt.Errorf("the review rule on %s: %w", p.BaseBranch, err)
		}
		if !d.Asked || d.Value == prdomain.DecisionApproved {
			continue
		}
		who := "an admin's"
		switch {
		case l.Ruleset != nil:
			who = "a ruleset's bypass actor's"
		case !p.Repository.Permission.AtLeast(orgdomain.Admin):
			who = "a bypasser's"
		}
		if d.Value == prdomain.DecisionUnmodelled {
			return &reviewwrite.Unsupported{What: who + " asynchronous merge " + reviewwrite.WhyUnknown(d.Unknown)}, nil
		}
		return &reviewwrite.Unsupported{What: who + " asynchronous merge past an unmet review rule without bypass_rules", Unrecorded: true}, nil
	}
	return nil, nil //nolint:nilnil // not refused
}

// MergeDeletion is the deletion a merge of p appends right after its
// pr_merged, in one batch, when the repository deletes head branches on
// merge (delete_branch_on_merge, card 133b): the domain's head_ref_deleted,
// by the merger, or nil when the branch stays. use is what else uses the
// head branch (prproj.Reader.HeadBranchUse). A non-nil Unsupported is a
// merge refused before appending.
//
// The deletion is its own cause, not an effect the projection derives from
// the merge: GitHub's timeline shows it as its own event by an actor
// (head_ref_deleted, the same item the "Delete branch" button leaves), the
// setting is a policy the button and the API follow rather than a rule of
// the merge, and the domain already models what deleting a head branch does
// (prdomain.HeadRefDeleted freezes every pull request from the branch).
// So a seed tells a merge under the setting as two events, and the twin's
// handlers append both.
//
// Believed, from GitHub's docs ("Managing the automatic deletion of
// branches") and not captured: the actor is the merger; a head in a fork and
// the default branch are not deleted, and the merge goes ahead. An open pull
// request based on the head branch is retargeted onto this one's base by the
// deletion itself, which the domain decides (prdomain.HeadRefDeleted, card
// 133c): a retarget it can't make is refused as MergeRetargetUnmodelled. Not
// implemented, as GitHub's answer isn't known: a head branch whose rule
// doesn't allow deletions (B11), and one another open pull request also heads
// (whether GitHub deletes it from under that one, closing it, or keeps it).
func MergeDeletion(p prproj.Pull, use prproj.HeadBranchUse) (*prdomain.HeadRefDeleted, *reviewwrite.Unsupported) {
	switch {
	case !p.Repository.Settings.DeleteBranchOnMerge, p.IsCrossRepository, p.HeadDeleted,
		p.HeadBranch == p.Repository.DefaultBranch:
		return nil, nil
	case use.Undeletable:
		return nil, &reviewwrite.Unsupported{What: MergeDeletesProtectedHead, Unrecorded: true}
	case use.OtherHeads > 0:
		return nil, &reviewwrite.Unsupported{What: MergeDeletesSharedHead, Unrecorded: true}
	}
	return &prdomain.HeadRefDeleted{Repo: p.Repository.FullName(), Number: p.Number}, nil
}

// mergeCauses is what a merge of p appends, in one batch: merge, and the
// head branch's deletion when the repository deletes it on merge
// (MergeDeletion). A non-nil Unsupported refuses the merge before
// appending.
func mergeCauses(ctx context.Context, reader *prproj.Reader, v prproj.Viewer, p prproj.Pull, merge prdomain.PRMerged) ([]eventlog.Payload, *reviewwrite.Unsupported, error) {
	if !p.Repository.Settings.DeleteBranchOnMerge {
		return []eventlog.Payload{merge}, nil, nil
	}
	use, err := reader.HeadBranchUse(ctx, v, p)
	if err != nil {
		return nil, nil, fmt.Errorf("what else uses %s: %w", p.HeadBranch, err)
	}
	del, u := MergeDeletion(p, use)
	switch {
	case u != nil:
		return nil, u, nil
	case del == nil:
		return []eventlog.Payload{merge}, nil, nil
	}
	return []eventlog.Payload{merge, *del}, nil, nil
}

// What a merge that deletes its head branch (MergeDeletion) refuses by name:
// before appending, a head branch that its protection rule keeps from
// deletion, or that another open pull request also heads; and the deletion's
// retarget of an open pull request based on the head branch that the domain
// can't make (prdomain.ErrRefUnmodelled on the head_ref_deleted: it has no
// commits the new base lacks, another open pull request from its head is
// already into the new base, or a stale-approval rule might dismiss its
// approval), GitHub's automatic_base_change_failed, whose effects aren't
// known.
const (
	MergeDeletesProtectedHead = "merging, where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch a rule keeps from deletion"
	MergeDeletesSharedHead    = "merging, where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch another open pull request also heads"
	MergeRetargetUnmodelled   = "merging, where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch is the base of an open pull request that can't be retargeted onto its base (GitHub's automatic_base_change_failed)"
)
