package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// rank orders the modes by how much each lets past, "" being nothing.
func (m BypassMode) rank() int {
	return slices.Index([]BypassMode{"", BypassPullRequest, BypassAlways, BypassExempt}, m)
}

// listedMode is what a ruleset's bypass list gives an actor: the most that any
// entry gives (inferred), "" for nothing. Maybe is the most that an entry whose
// reach isn't known would, one for Role.
type listedMode struct {
	Known, Maybe BypassMode
	Role         orgdomain.Permission
}

// bypassOf is what the list gives the actor. A role is given to people who have
// just that one: whether it covers the roles above it (R4), and Apps with as much
// access (R40), isn't known.
func bypassOf(a RuleActor, list []BypassActor) listedMode {
	var out listedMode
	for _, b := range list {
		on := false
		switch {
		case b.Role != "":
			on = !a.Bot && a.Role == b.Role
			if !on && a.Role.AtLeast(b.Role) && b.Mode.rank() > out.Maybe.rank() {
				out.Maybe, out.Role = b.Mode, b.Role
			}
		case b.OrgAdmins:
			on = a.OrgOwner && !a.Bot
		case b.Team != "":
			on = a.on(&ActorList{Teams: []string{b.Team}})
		case b.App != "":
			on = a.on(&ActorList{Apps: []string{b.App}})
		case b.User != "":
			on = a.on(&ActorList{Users: []string{b.User}})
		}
		if on && b.Mode.rank() > out.Known.rank() {
			out.Known = b.Mode
		}
	}
	return out
}

// passes says whether the mode lets its actor past: always, or at the merge of a
// pull request alone.
func (m BypassMode) passes(atMerge bool) bool {
	return m == BypassAlways || m == BypassExempt || atMerge && m == BypassPullRequest
}

// ErrExemptUnknown is a case that turns on whether a bypass actor is exempt, where
// an entry that may not reach them says so (R4, R40). It comes with
// ErrProtectionUnmodelled.
var ErrExemptUnknown = errors.New("whether they are exempt isn't known")

// exempts says whether the layer isn't there for the actor: a ruleset's whose
// bypass exempts them. The error is ErrExemptUnknown where only an entry whose reach
// isn't known does.
func (l Layer) exempts(a RuleActor) (bool, error) {
	if l.Ruleset == nil {
		return false, nil
	}
	m := bypassOf(a, l.Ruleset.Bypass)
	switch {
	case m.Known == BypassExempt:
		return true, nil
	case m.Maybe != BypassExempt:
		return false, nil
	case a.Bot:
		return false, fmt.Errorf("%w: %w: %w: the ruleset %q exempts the role %s, and they are an App with as much access (R40)", eventlog.ErrInvalid, ErrProtectionUnmodelled, ErrExemptUnknown, l.Source.Name, m.Role)
	}
	return false, fmt.Errorf("%w: %w: %w: the ruleset %q exempts the role %s, and theirs is higher (R4)", eventlog.ErrInvalid, ErrProtectionUnmodelled, ErrExemptUnknown, l.Source.Name, m.Role)
}

// Evaluated are the layers that are there for an actor: all but the rulesets they
// are exempt from, whose rules aren't run for them
// (docs/rulesets.md#exempt). atLeast leaves out those too that may exempt them, so
// what the two say alike is known; doubt is ErrExemptUnknown for the first such.
func Evaluated(a RuleActor, layers []Layer) (evaluated, atLeast []Layer, doubt error) {
	for _, l := range layers {
		exempt, err := l.exempts(a)
		if exempt {
			continue
		}
		evaluated = append(evaluated, l)
		if err == nil {
			atLeast = append(atLeast, l)
		} else if doubt == nil {
			doubt = err
		}
	}
	return evaluated, atLeast, doubt
}

// passage is what a ruleset that gives the actor this does to them, whichever of
// its rules holds.
func (m listedMode) passage(a RuleActor, atMerge bool) Passage {
	switch {
	case m.Known.passes(atMerge):
		return Skipped
	case !m.Maybe.passes(atMerge):
		return Applies
	case a.Bot:
		return RoleApp
	}
	return HigherRole
}

// RulesetBypass is how a ruleset's list lets an actor past it, "" for one it
// doesn't (docs/rulesets.md#who-gets-past). Where only an entry whose reach isn't
// known would let them past, or further, it is ErrRulesetUnmodelled, naming the
// question.
func RulesetBypass(a RuleActor, list []BypassActor) (BypassMode, error) {
	m := bypassOf(a, list)
	switch {
	case m.Maybe.rank() <= m.Known.rank():
		return m.Known, nil
	case a.Bot:
		return "", unmodelledRuleset("whether a bypass actor that is the role %s is an App with as much access (R40)", m.Role)
	}
	return "", unmodelledRuleset("whether a bypass actor that is the role %s is someone with a higher one (R4)", m.Role)
}

// RulesetRole is a role as a ruleset's bypass list may name it: its ID in
// GitHub's APIs.
type RulesetRole struct {
	ID   int64
	Role orgdomain.Permission
}

// RulesetRoles are the roles a bypass list may name. The IDs are third parties'
// reports (docs/rulesets.md#who-gets-past).
func RulesetRoles() []RulesetRole {
	return []RulesetRole{{ID: 5, Role: orgdomain.Admin}, {ID: 2, Role: orgdomain.Maintain}, {ID: 4, Role: orgdomain.Write}}
}

// RulesetCase is what an ErrRulesetUnmodelled is about, in the words of whoever
// refused it: what an API names in its own refusal. It takes protection's
// refusals of a ruleset too (CheckPlan's).
func RulesetCase(err error) string {
	if errors.Is(err, ErrProtectionUnmodelled) {
		err = asRuleset(err)
	}
	what := err.Error()
	if _, named, ok := strings.Cut(what, ErrRulesetUnmodelled.Error()+": "); ok {
		what = named
	}
	return "a ruleset: " + what
}
