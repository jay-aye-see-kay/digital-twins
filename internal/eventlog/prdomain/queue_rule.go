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

// The merge_queue rule: what it says, and which ruleset or protection rule may have it
// (cards 255 and 262, docs/merge-queue.md#turning-it-on). What the queue does is queue.go's. All of
// it is believed.

// GroupingStrategy is whether an entry has to pass itself to land.
type GroupingStrategy string

// The strategies GitHub has.
const (
	AllGreen  GroupingStrategy = "ALLGREEN"
	HeadGreen GroupingStrategy = "HEADGREEN"
)

// MergeQueueRule is the merge_queue rule's parameters, all of which GitHub
// requires of a ruleset; protection's own queue has the same. Two are the same queue when they are equal.
type MergeQueueRule struct {
	Method   gitmodel.MergeMethod `json:"method"`
	Grouping GroupingStrategy     `json:"grouping"`
	// MaxBuild is how many entries have a group at once, MinMerge how many must
	// be ready before any lands, for MinMergeWait minutes at most, and MaxMerge
	// how many land together at most.
	MaxBuild     int `json:"max_build"`
	MinMerge     int `json:"min_merge"`
	MinMergeWait int `json:"min_merge_wait"`
	MaxMerge     int `json:"max_merge"`
	// CheckTimeout is how many minutes a group's checks may take.
	CheckTimeout int `json:"check_timeout"`
}

// The ranges of GitHub's descriptions.
const (
	maxQueueEntries      = 100
	maxQueueWait         = 360
	minQueueCheckTimeout = 1
)

// Why GitHub refuses a rule for its merge queue. Each is wrapped with
// eventlog.ErrInvalid.
var (
	// ErrQueueWildcard is a merge queue for a pattern, which can name several
	// branches.
	ErrQueueWildcard = errors.New("a merge queue on a pattern with a wildcard")
	// ErrQueueUnavailable is a merge queue in a repository that can't have one: a
	// user's, or a private one whose organisation isn't on Enterprise Cloud.
	ErrQueueUnavailable = errors.New("a merge queue where the repository can't have one")
)

// checkMergeQueue checks the merge_queue rule: its parameters, the repository and
// the condition.
func (r Ruleset) checkMergeQueue(info orgdomain.RepoInfo) error {
	q := r.Rules.MergeQueue
	if q == nil {
		return nil
	}
	if err := q.check(info); err != nil {
		return asRuleset(err)
	}
	for _, p := range r.Include {
		switch {
		case p == RefAll:
			return unmodelledRuleset("the rule merge_queue for %s (Q2)", RefAll)
		case p != RefDefaultBranch && strings.ContainsAny(p, "*?["):
			return fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrQueueWildcard, p)
		}
	}
	return nil
}

// check checks a queue's parameters, and that the repository can have one. What isn't
// modelled is ErrProtectionUnmodelled, which a ruleset says as its own (asRuleset).
func (q MergeQueueRule) check(info orgdomain.RepoInfo) error {
	if !q.Method.Valid() {
		return fmt.Errorf("%w: a merge queue's merge method %q", eventlog.ErrInvalid, q.Method)
	}
	if q.Grouping != AllGreen && q.Grouping != HeadGreen {
		return fmt.Errorf("%w: a merge queue's grouping strategy %q", eventlog.ErrInvalid, q.Grouping)
	}
	for _, n := range []struct {
		name          string
		got, min, max int
	}{
		{"max_entries_to_build", q.MaxBuild, 0, maxQueueEntries},
		{"min_entries_to_merge", q.MinMerge, 0, maxQueueEntries},
		{"min_entries_to_merge_wait_minutes", q.MinMergeWait, 0, maxQueueWait},
		{"max_entries_to_merge", q.MaxMerge, 0, maxQueueEntries},
		{"check_response_timeout_minutes", q.CheckTimeout, minQueueCheckTimeout, maxQueueWait},
	} {
		if n.got < n.min || n.got > n.max {
			return fmt.Errorf("%w: a merge queue's %s %d (want %d to %d)", eventlog.ErrInvalid, n.name, n.got, n.min, n.max)
		}
	}
	if q.MaxBuild == 0 || q.MaxMerge == 0 {
		return unmodelledRule("the rule merge_queue with a maximum of 0 (Q1)")
	}
	if !info.OwnerIsOrg || info.Private && !orgdomain.PlanQueuesPrivate(info.Plan) {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrQueueUnavailable, info.FullName)
	}
	return nil
}

// QueueOf is the merge queue a branch's layers ask for, nil for none. Layers that
// ask for the same are one queue; for two that differ it is refused by name.
func QueueOf(layers []Layer) (*MergeQueueRule, error) {
	var out *MergeQueueRule
	for _, l := range layers {
		if l.Rule.MergeQueue == nil {
			continue
		}
		if out != nil && *out != *l.Rule.MergeQueue {
			return nil, unmodelledQueue("two queues with different parameters on one branch (Q3)")
		}
		out = l.Rule.MergeQueue
	}
	return out, nil
}

// checkQueues is checkQueue for each branch a ruleset names. was is the ruleset it
// changes, nil for a new one. A queue's condition names each of its branches, for a
// wildcard is refused.
func (d *Domain) checkQueues(rs *repoState, info orgdomain.RepoInfo, r Ruleset, was *ruleset) error {
	queue := func(set Ruleset, branch string) *MergeQueueRule {
		if !set.Holds(info.DefaultBranch, gitmodel.HeadsPrefix+branch) {
			return nil
		}
		return set.Rules.MergeQueue
	}
	for _, name := range r.Include {
		branch := strings.TrimPrefix(name, gitmodel.HeadsPrefix)
		if name == RefDefaultBranch {
			branch = info.DefaultBranch
		}
		var had *MergeQueueRule
		if was != nil {
			had = queue(was.set, branch)
		}
		mine := func(s RuleSource) bool { return was != nil && s.Kind == SourceRuleset && s.ID == was.id }
		if err := d.checkQueue(rs, branch, queue(r, branch), had, mine); err != nil {
			return asRuleset(err)
		}
	}
	return nil
}

// checkRuleQueue checks the merge queue that a protection rule gives the branch its
// pattern names, nil for none: a pattern that could name several has none. was is the
// queue the rule gave that branch until now.
func (d *Domain) checkRuleQueue(rs *repoState, pattern string, now, was *MergeQueueRule) error {
	if now != nil && validBranch(pattern) != nil {
		return fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrQueueWildcard, pattern)
	}
	// The one rule of the branch is this one, whichever it was.
	return d.checkQueue(rs, pattern, now, was, func(s RuleSource) bool { return s.Kind == SourceProtection })
}

// checkQueue is QueueFits of the branch as it is.
func (d *Domain) checkQueue(rs *repoState, branch string, now, was *MergeQueueRule, mine func(RuleSource) bool) error {
	entries := slices.ContainsFunc(rs.queue, func(pr *pull) bool { return pr.base == branch })
	return QueueFits(branch, d.layers(rs, branch), now, was, mine, d.awaitsAutoMerge(rs, branch), entries)
}

// QueueFits refuses by name to give a branch, whose layers these are, a second queue, or one to
// a branch that auto-merge waits to merge into (awaited), or to change the parameters of one
// with entries. now is the queue a rule is to ask for there and was the one it did, nil for
// none; mine says which of the layers is that rule's.
func QueueFits(branch string, layers []Layer, now, was *MergeQueueRule, mine func(RuleSource) bool, awaited, entries bool) error {
	if now == nil {
		return nil
	}
	for _, l := range layers {
		if q := l.Rule.MergeQueue; !mine(l.Source) && q != nil && *q != *now {
			return unmodelledRule("the rule merge_queue on %q, which the %s %q gives a queue with other parameters (Q3)", branch, l.Source.Kind, l.Source.Name)
		}
	}
	if had, _ := QueueOf(layers); had == nil && awaited {
		return unmodelledRule("the rule merge_queue on %q while a pull request into it has auto-merge enabled (Q52)", branch)
	}
	if was != nil && *was != *now && entries {
		return unmodelledRule("other parameters for the merge queue of %q while pull requests are in it (Q13)", branch)
	}
	return nil
}

// awaitsAutoMerge says a pull request into the branch has auto-merge enabled.
func (d *Domain) awaitsAutoMerge(rs *repoState, branch string) bool {
	return slices.ContainsFunc(d.waiting, func(w waitingPull) bool { return w.rs == rs && w.pr.base == branch })
}

// noAutoMergeInto refuses by name to bring a pull request that has auto-merge enabled
// to a branch with a merge queue. One enabled there is added to the queue
// (Domain.Follow); whether one enabled before is too isn't known.
func (d *Domain) noAutoMergeInto(rs *repoState, branch string) error {
	if q, err := QueueOf(d.layers(rs, branch)); err != nil || q != nil {
		return UnmodelledAutoMerge("moving a pull request that has it enabled onto a branch with a merge queue (Q52)")
	}
	return nil
}
