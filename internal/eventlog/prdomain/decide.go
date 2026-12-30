package prdomain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// The review decision (docs/domain-pull-requests.md "Review decision",
// docs/domain-branch-protection.md#what-a-rule-does-to-a-merge): what a base
// branch's rule asks of a pull request's reviews, and whether they meet it.
// Decide is the one rule for the domain's merge gate and the projection's
// reviews system.

// The values of reviewDecision, GraphQL's PullRequestReviewDecision, with ""
// for its null, and two that are never served: the decision turns on
// something that isn't known (Unknown). With DecisionUnmodelled so does
// whether a review rule is met; with DecisionUnmodelledUnmet it isn't met
// either way.
const (
	DecisionApproved         = "APPROVED"
	DecisionChangesRequested = "CHANGES_REQUESTED"
	DecisionReviewRequired   = "REVIEW_REQUIRED"
	DecisionUnmodelled       = "UNMODELLED"
	DecisionUnmodelledUnmet  = "UNMODELLED_UNMET"
)

// Unknown is what a decision that isn't known turns on.
type Unknown string

// What a decision can turn on.
const (
	// UnknownVerdict is what an App's verdict counts for (Voter.Counts).
	UnknownVerdict Unknown = "verdict"
	// UnknownOwners is who owns a changed file (ErrOwnersUnmodelled).
	UnknownOwners Unknown = "owners"
	// UnknownPush is which push is the last one, or whether an approval is of
	// it (B9, B50).
	UnknownPush Unknown = "last push"
)

// ReviewAsks is what a base branch's rule asks of a pull request's reviews,
// zero for no rule. The code owners' and the last push's approval are asked
// for whatever number of approvals is (for the last push documented, in
// GitHub's changelog of 2022-10-20; for the owners inferred).
type ReviewAsks struct {
	// Approvals is the number it requires.
	Approvals int
	// Owned are the changed files that need an owner's approval, by path.
	Owned []OwnedFile
	// LastPush asks for an approval of the last push by someone other than its
	// pusher. Pushes are those that may be it, oldest first (LastPushes).
	LastPush bool
	Pushes   []HeadMove
}

// any says the rule asks for something of this pull request.
func (a ReviewAsks) any() bool { return a.Approvals > 0 || len(a.Owned) > 0 || a.LastPush }

// OwnedFile is a changed file and its owners who count. Unknown says who they
// are isn't known.
type OwnedFile struct {
	Path    string
	Owners  []CodeOwner
	Unknown bool
}

// OwnedFiles are the changed files that have an owner, by path. c and err are
// what reading the base's CODEOWNERS file gave: where what it does isn't known
// (ErrOwnersUnmodelled), that is the answer, not an error.
func OwnedFiles(c *CodeOwners, err error, paths []string) ([]OwnedFile, error) {
	switch {
	case errors.Is(err, ErrOwnersUnmodelled):
		return []OwnedFile{{Unknown: true}}, nil
	case err != nil:
		return nil, err
	}
	var out []OwnedFile
	for _, p := range slices.Sorted(slices.Values(paths)) {
		owners, err := c.Of(p)
		switch {
		case errors.Is(err, ErrOwnersUnmodelled):
			out = append(out, OwnedFile{Path: p, Unknown: true})
		case err != nil:
			return nil, err
		case len(owners) > 0:
			out = append(out, OwnedFile{Path: p, Owners: owners})
		}
	}
	return out, nil
}

// Vote is a submitted review as reviewDecision counts it: who wrote it (any
// key that tells reviewers apart) and what they may do now, its state and
// whether it is dismissed.
type Vote struct {
	Reviewer  string
	State     ReviewState
	Dismissed bool
	By        Voter
	// ID is the reviewer's account and Teams the slugs of the organisation's
	// teams they are in, for whose files they own.
	ID    int64
	Teams []string
	// Seq is the sequence of its submission and Commit the commit it is of,
	// for which pushes it approves.
	Seq    int64
	Commit string
}

// owns says the reviewer is one of a file's owners.
func (v Vote) owns(f OwnedFile) bool {
	return slices.ContainsFunc(f.Owners, func(o CodeOwner) bool {
		if o.Team {
			return slices.Contains(v.Teams, o.Name)
		}
		return o.ID == v.ID
	})
}

// Decision is what the reviews of a pull request come to.
type Decision struct {
	// Value is one of the Decision constants, or "" for GraphQL's null.
	Value string
	// Asked says the base's rule asks for an approval, so that anything but
	// DecisionApproved holds a merge.
	Asked bool
	// Unmet is the first thing asked for that isn't there, in the order a merge
	// is refused for them, "" where none is missing or nothing is asked for. A
	// change request is BlockReviews.
	Unmet Block
	// Waiting is the first file waiting for an owner, under BlockCodeOwners.
	Waiting OwnedFile
	// Unknown is what a value that isn't known turns on, else "".
	Unknown Unknown
}

// Decide is reviewDecision. reviews are the submitted reviews, in ID order,
// which is submission order (a reviewer has one pending review and can't
// review beside it, ReviewSubmitted).
//
// Rule 1: each reviewer's latest approval or change request, dismissed or
// not, is their vote; a comment never replaces one, and a dismissed one is no
// vote (rule 3). A standing change request wins (rule 2); under a rule that
// asks for approvals, meeting all it asks approves and anything less leaves it
// REVIEW_REQUIRED (rules 4 and 5); without one it is "" (GraphQL's null) until
// someone gives a verdict, then the verdict (rule 4). It is worked out whatever
// the pull request's state, so it persists after close and merge (rule 8) and a
// rule change applies at once (rule 9). believed: a rule that asks for nothing
// behaves as no rule.
//
// Whose verdict counts is Voter.Counts. Where that isn't known, or an owner or
// the last push isn't, the decision is DecisionUnmodelled, or
// DecisionUnmodelledUnmet, if it depends on it. A change request always wins
// and approvals only add up, so it is enough to count none of those verdicts,
// only the approvals, and only the change requests, and to take everything
// else unknown as met with the first and as unmet otherwise.
func Decide(asks ReviewAsks, reviews []Vote) Decision {
	latest := map[string]Vote{}
	for _, v := range reviews {
		if v.State == Approved || v.State == ChangesRequested {
			latest[v.Reviewer] = v
		}
	}
	var sure, all, unsure tally
	for _, key := range slices.Sorted(maps.Keys(latest)) {
		v := latest[key]
		counts, known := v.By.Counts(v.State, asks.Approvals)
		switch {
		case v.Dismissed:
		case !known:
			all.add(v)
			unsure.add(v)
		case counts:
			all.add(v)
			sure.add(v)
		}
	}
	most := asks.decide(tally{all.approvals, sure.changes}, true)
	none := asks.decide(sure, false)
	least := asks.decide(tally{sure.approvals, sure.changes || unsure.changes}, false)
	if most.Value == none.Value && least.Value == none.Value {
		return most
	}
	// The verdicts, if they matter when everything else is taken as met.
	out := Decision{Value: DecisionUnmodelledUnmet, Asked: most.Asked, Unmet: most.Unmet, Waiting: most.Waiting, Unknown: UnknownVerdict}
	if most.Value == DecisionApproved {
		out.Value, out.Unmet, out.Waiting = DecisionUnmodelled, none.Unmet, none.Waiting
		if out.Unmet == "" && out.Asked {
			out.Unmet = BlockReviews // a change request that may count
		}
	}
	if asks.decide(sure, true).Value == most.Value && least.Value == none.Value {
		out.Unknown = map[Block]Unknown{BlockCodeOwners: UnknownOwners, BlockLastPush: UnknownPush}[none.Unmet]
	}
	return out
}

// tally is the votes that count.
type tally struct {
	approvals []Vote
	changes   bool
}

func (t *tally) add(v Vote) {
	if v.State == Approved {
		t.approvals = append(t.approvals, v)
	} else {
		t.changes = true
	}
}

// decide is Decide once the votes are counted, with what isn't known of the
// owners and the last push taken as met or not.
func (a ReviewAsks) decide(t tally, unknownMet bool) Decision {
	out := Decision{Value: DecisionReviewRequired, Asked: a.any()}
	if t.changes {
		out.Value = DecisionChangesRequested
		if out.Asked {
			out.Unmet = BlockReviews
		}
		return out
	}
	waiting, owned := a.waiting(t.approvals, unknownMet)
	switch {
	case len(t.approvals) < a.Approvals:
		out.Unmet = BlockReviews
	case owned:
		out.Unmet, out.Waiting = BlockCodeOwners, waiting
	case a.LastPush && !a.pushApproved(t.approvals, unknownMet):
		out.Unmet = BlockLastPush
	case out.Asked || len(t.approvals) > 0:
		out.Value = DecisionApproved
	default:
		out.Value = ""
	}
	return out
}

// waiting is the first owned file without an approval from an owner of it.
func (a ReviewAsks) waiting(approvals []Vote, unknownMet bool) (OwnedFile, bool) {
	for _, f := range a.Owned {
		met := f.Unknown && unknownMet || slices.ContainsFunc(approvals, func(v Vote) bool { return v.owns(f) })
		if !met {
			return f, true
		}
	}
	return OwnedFile{}, false
}

// pushApproved says someone other than the last pusher approved the last push,
// whichever of a.Pushes it is.
func (a ReviewAsks) pushApproved(approvals []Vote, unknownMet bool) bool {
	every, some := true, false
	for i, p := range a.Pushes {
		best := notOfPush
		for _, v := range approvals {
			best = max(best, v.approves(p, a.Pushes[i:]))
		}
		every, some = every && best == ofPush, some || best != notOfPush
	}
	switch {
	case !some:
		return false
	case every:
		return true
	}
	return unknownMet
}

// ofAPush is whether an approval is one of a push.
type ofAPush int

const (
	notOfPush ofAPush = iota
	maybeOfPush
	ofPush
)

// approves says whether an approval is one of a push: made after it, by
// someone else, of the commit it left or of a later one. since are the push and
// those after it. An approval sent after a push for a commit from before it,
// and one of a push nobody is known to have made, may be or not (B50, B51).
func (v Vote) approves(p HeadMove, since []HeadMove) ofAPush {
	switch {
	case v.Seq < p.Seq, v.Reviewer == p.By:
		return notOfPush
	case p.By == "", !slices.ContainsFunc(since, func(m HeadMove) bool { return m.Head == v.Commit }):
		return maybeOfPush
	}
	return ofPush
}

// decision is the pull request's reviewDecision under some layers from the index, by Decide, as
// the projection's reviews system computes it from its tables. The merge gate
// reads it here because a command can't read the projection; a test checks the
// two agree after every event.
func (d *Domain) decision(rs *repoState, pr *pull, repo string, layers []Layer) Decision {
	var votes []Vote
	owner, _, _ := orgdomain.SplitRepo(rs.fullName)
	for _, id := range slices.Sorted(maps.Keys(pr.reviews)) {
		r := pr.reviews[id]
		if r.pending {
			continue
		}
		account, _ := d.org.AccountID(r.author)
		votes = append(votes, Vote{
			Reviewer: fold(r.author), State: r.state, Dismissed: r.dismissed, By: d.voter(r.author, repo),
			ID: account, Teams: d.org.TeamsOf(owner, r.author), Seq: r.submitted, Commit: r.commit,
		})
	}
	return Decide(d.reviewAsks(rs, pr, layers), votes)
}

// reviewAsks is what layers of the pull request's base ask of its reviews
// together.
func (d *Domain) reviewAsks(rs *repoState, pr *pull, layers []Layer) ReviewAsks {
	rule := AsksOf(layers)
	asks := ReviewAsks{Approvals: rule.Approvals, LastPush: rule.LastPush}
	if rule.CodeOwners {
		c, err := d.codeOwners(rs, d.git(rs), pr.base)
		// The index gives no other error than ErrOwnersUnmodelled.
		asks.Owned, _ = OwnedFiles(c, err, ChangedPaths(d.diff(rs, pr)))
	}
	if rule.LastPush {
		asks.Pushes = LastPushes(pr.moves, func(was, now HeadMove) bool { return SameDiff(d.git(rs), was, now) })
	}
	return asks
}

// refusal is why a merge is held by a decision that isn't an approval.
func (d Decision) refusal(m Merging) error {
	switch {
	case d.Value == DecisionUnmodelled:
		return fmt.Errorf("%w: %s", ErrReviewUnmodelled, d.Unknown)
	case d.Unmet == BlockCodeOwners:
		return fmt.Errorf("%w: %s", ErrOwnerReview, d.Waiting.names(m.owner()))
	case d.Unmet == BlockLastPush:
		return fmt.Errorf("%w: #%d", ErrLastPushApproval, m.Number)
	}
	return fmt.Errorf("%w: #%d is %s under %s's rule", ErrReviewRequired, m.Number, d.Value, m.Base)
}

func (m Merging) owner() string {
	owner, _, _ := orgdomain.SplitRepo(m.Repo)
	return owner
}

// names are the file's owners, as a merge that waits for them names them: a
// team is the repository owner's, and named with it.
func (f OwnedFile) names(org string) string {
	names := make([]string, len(f.Owners))
	for i, o := range f.Owners {
		names[i] = o.Name
		if o.Team {
			names[i] = org + "/" + o.Name
		}
	}
	return strings.Join(names, ", ")
}

// UnknownOf is what a merge refused with ErrReviewUnmodelled turns on.
func UnknownOf(err error) Unknown { return Unknown(caseOf(err, ErrReviewUnmodelled)) }
