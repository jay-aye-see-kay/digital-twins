// Package rulewrite is what REST's and GraphQL's branch protection writes share
// (docs/domain-branch-protection.md#reading-and-writing-rules): what the two
// ways of naming the required checks come to, and which event, if any, leaves
// a rule as a write asks. Each API reads its own input into a whole rule,
// refuses what only it can be sent, and words the refusals.
package rulewrite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Check is a status check a write asks a rule to require.
type Check struct {
	Context string
	// AppID is the App that must report it, nil for any source.
	AppID *int64
	// Unsaid is that the write names no App and doesn't ask for any source
	// either, so GitHub picks (Pin).
	Unsaid bool
}

// Pin settles the App of each check given without one, in their order:
// prproj.Reader.PinChecks, with the API's answer to what that can't settle.
type Pin func(names []string) ([]prdomain.RequiredCheck, error)

// ErrListsDiffer is a write whose contexts and checks name different ones. No
// document says which GitHub takes.
var ErrListsDiffer = errors.New("contexts and checks that name different ones")

// Required is the whole list of required checks a write asks for: its checks,
// or its contexts, which are checks that don't say an App. nil is a list left
// out, and one of the two is there. Contexts beside checks must name the same
// ones, or none.
func Required(contexts []string, checks []Check, pin Pin) ([]prdomain.RequiredCheck, error) {
	if checks == nil {
		return pin(contexts)
	}
	named := make([]string, len(checks))
	for i, c := range checks {
		named[i] = c.Context
	}
	if len(contexts) > 0 && !slices.Equal(slices.Sorted(slices.Values(contexts)), slices.Sorted(slices.Values(named))) {
		return nil, ErrListsDiffer
	}
	out := make([]prdomain.RequiredCheck, len(checks))
	for i, c := range checks {
		out[i] = prdomain.RequiredCheck{Context: c.Context, AppID: c.AppID}
		if c.Unsaid {
			pinned, err := pin([]string{c.Context})
			if err != nil {
				return nil, err
			}
			out[i] = pinned[0]
		}
	}
	return out, nil
}

// Edit is the event that leaves a rule of repo with these settings and this
// pattern, or nil when it is so already: a write that changes nothing appends
// nothing, as for the other writes that restate a resource. An event that
// changed nothing would owe an App a delivery GitHub may not send.
//
// It is prdomain.ErrProtectionUnmodelled for any write of a rule that has a merge queue,
// which neither API can name: whether GitHub keeps it isn't known (docs/merge-queue.md
// Q4).
func Edit(repo string, was prproj.Protection, pattern string, rule prdomain.ProtectionRule) (eventlog.Payload, error) {
	if was.Rule.MergeQueue != nil {
		return nil, fmt.Errorf("%w: a write over an API of a rule with a merge queue, which the API can't name (Q4)", prdomain.ErrProtectionUnmodelled)
	}
	rule = rule.Kept()
	p := prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: was.Pattern, Rule: rule}
	if pattern != was.Pattern {
		p.NewPattern = pattern
		return p, nil
	}
	switch same, err := same(was.Rule, rule); {
	case err != nil:
		return nil, err
	case same:
		return nil, nil //nolint:nilnil // no event and no error: nothing changes
	}
	return p, nil
}

// same compares two rules as an event would record them.
func same(a, b prdomain.ProtectionRule) (bool, error) {
	x, err := json.Marshal(a)
	if err != nil {
		return false, fmt.Errorf("rule: %w", err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		return false, fmt.Errorf("rule: %w", err)
	}
	return bytes.Equal(x, y), nil
}
