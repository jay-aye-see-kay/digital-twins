package rulewrite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// What REST's and GraphQL's ruleset writes share (card 227,
// docs/rulesets.md#reading-and-writing): a ruleset's rules as the list both APIs
// have, and the event a create or an update comes to. Each API reads its own
// input into a RulesetChange, and words the refusals.

// The types of the rules the twin has a model of, as REST names them. GraphQL's
// RepositoryRuleType is the same in capitals.
const (
	RulePullRequest    = "pull_request"
	RuleChecks         = "required_status_checks"
	RuleDeletion       = "deletion"
	RuleNonFastForward = "non_fast_forward"
	RuleLinearHistory  = "required_linear_history"
	RuleSignatures     = "required_signatures"
	RuleCreation       = "creation"
	RuleUpdate         = "update"
	RuleMergeQueue     = "merge_queue"
)

// Rule is one of a ruleset's rules: its type, and the parameters of a type that
// has them, which are never nil for one of those.
type Rule struct {
	Type        string
	PullRequest *prdomain.PullRequestRule // RulePullRequest's
	Checks      *prdomain.RulesetChecks   // RuleChecks'
	Update      *prdomain.UpdateRule      // RuleUpdate's
	MergeQueue  *prdomain.MergeQueueRule  // RuleMergeQueue's
}

// ErrRuleTwice is a ruleset with two rules of one type. No document says what
// GitHub makes of one (R12).
var ErrRuleTwice = errors.New("two rules of one type in a ruleset")

// Rules is a list of rules as an event has them. A type the twin has no model of
// is kept as Unmodelled, for the domain to refuse by name.
func Rules(list []Rule) (prdomain.RulesetRules, error) {
	var out prdomain.RulesetRules
	seen := map[string]bool{}
	for _, r := range list {
		if seen[r.Type] {
			return prdomain.RulesetRules{}, fmt.Errorf("%w: %s", ErrRuleTwice, r.Type)
		}
		seen[r.Type] = true
		switch r.Type {
		case RulePullRequest:
			out.PullRequest = r.PullRequest
		case RuleChecks:
			out.Checks = r.Checks
		case RuleUpdate:
			out.Update = r.Update
		case RuleMergeQueue:
			out.MergeQueue = r.MergeQueue
		case RuleDeletion:
			out.Deletion = true
		case RuleNonFastForward:
			out.NonFastForward = true
		case RuleLinearHistory:
			out.LinearHistory = true
		case RuleSignatures:
			out.Signatures = true
		case RuleCreation:
			out.Creation = true
		default:
			out.Unmodelled = append(out.Unmodelled, r.Type)
		}
	}
	return out, nil
}

// RuleList is Rules' inverse: a ruleset's rules in the order the APIs show them,
// the event's (R12).
func RuleList(r prdomain.RulesetRules) []Rule {
	out := []Rule{}
	add := func(on bool, rule Rule) {
		if on {
			out = append(out, rule)
		}
	}
	add(r.PullRequest != nil, Rule{Type: RulePullRequest, PullRequest: r.PullRequest})
	add(r.Checks != nil, Rule{Type: RuleChecks, Checks: r.Checks})
	add(r.Deletion, Rule{Type: RuleDeletion})
	add(r.NonFastForward, Rule{Type: RuleNonFastForward})
	add(r.LinearHistory, Rule{Type: RuleLinearHistory})
	add(r.Signatures, Rule{Type: RuleSignatures})
	add(r.Creation, Rule{Type: RuleCreation})
	add(r.Update != nil, Rule{Type: RuleUpdate, Update: r.Update})
	add(r.MergeQueue != nil, Rule{Type: RuleMergeQueue, MergeQueue: r.MergeQueue})
	return out
}

// RulesetChange is what a write says of a ruleset: nil for a part it leaves out.
type RulesetChange struct {
	Name        *string
	Target      *prdomain.RulesetTarget
	Enforcement *prdomain.Enforcement
	Conditions  *RefConditions
	Rules       *prdomain.RulesetRules
	// Bypass is the whole list, a pointer because an empty one takes everyone off.
	Bypass *[]prdomain.BypassActor
}

// RefConditions are a ruleset's conditions on a ref's name. A nil Include is one
// left out, which the domain refuses by name (R1).
type RefConditions struct{ Include, Exclude []string }

// on is a ruleset with the parts the change has replaced, each whole (R15).
func (c RulesetChange) on(r prdomain.Ruleset) prdomain.Ruleset {
	set(&r.Name, c.Name)
	set(&r.Target, c.Target)
	set(&r.Enforcement, c.Enforcement)
	set(&r.Rules, c.Rules)
	set(&r.Bypass, c.Bypass)
	if c.Conditions != nil {
		r.Include, r.Exclude = c.Conditions.Include, c.Conditions.Exclude
	}
	return r.Kept()
}

func set[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

// CreateRuleset is the event that makes a ruleset of repo.
func CreateRuleset(repo string, c RulesetChange) prdomain.RepositoryRulesetCreated {
	return prdomain.RepositoryRulesetCreated{Repo: repo, Ruleset: c.on(prdomain.Ruleset{})}
}

// EditRuleset is the event that changes a ruleset of repo, or nil when that
// leaves it as it is, as Edit has it.
func EditRuleset(repo string, was prproj.Ruleset, c RulesetChange) (eventlog.Payload, error) {
	now := c.on(was.Says)
	x, err := json.Marshal(was.Says.Kept())
	if err != nil {
		return nil, fmt.Errorf("ruleset: %w", err)
	}
	y, err := json.Marshal(now)
	if err != nil {
		return nil, fmt.Errorf("ruleset: %w", err)
	}
	// What isn't modelled isn't in the JSON, and is a change to refuse.
	if len(now.Rules.Unmodelled) == 0 && bytes.Equal(x, y) {
		return nil, nil //nolint:nilnil // no event and no error: nothing changes
	}
	return prdomain.RepositoryRulesetEdited{Repo: repo, ID: was.ID, Ruleset: now}, nil
}

// GitHub's words for a ruleset it refuses, which both APIs answer in.
const (
	MsgRulesetName     = "Name must be unique"                        // T duplicate name, over REST; over GraphQL believed the same
	MsgTooManyRulesets = "A repository can have at most 75 rulesets." // W
	// MsgQueueWildcard is for a merge queue on a pattern (T,
	// docs/merge-queue.md#turning-it-on).
	MsgQueueWildcard = "Invalid rule 'merge_queue': Wildcard ref names are not supported when merge queue is enabled"
	// MsgQueueUnavailable is for one in a repository that can't have it: nothing
	// follows the colon (T).
	MsgQueueUnavailable = "Invalid rule 'merge_queue': "
)

// MsgBypassApp refuses a bypass actor that is an App nobody installed on the
// repository's owner (T orbital). name is the App's.
func MsgBypassApp(name string) string {
	return "Actor " + name + " integration must be part of the ruleset source or owner organization"
}

// BypassAppOf is the slug of the App that a prdomain.ErrBypassAppNotInstalled is
// about, false when it is none of the ruleset's.
func BypassAppOf(err error, set prdomain.Ruleset) (string, bool) {
	i := slices.IndexFunc(set.Bypass, func(b prdomain.BypassActor) bool {
		return b.App != "" && strings.Contains(err.Error(), fmt.Sprintf("%q on ", b.App))
	})
	if i < 0 {
		return "", false
	}
	return set.Bypass[i].App, true
}
