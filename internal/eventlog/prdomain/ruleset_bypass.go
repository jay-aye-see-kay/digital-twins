package prdomain

import (
	"errors"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// rank orders the modes by how much each lets past, "" being nothing.
func (m BypassMode) rank() int {
	return slices.Index([]BypassMode{"", BypassPullRequest, BypassAlways, BypassExempt}, m)
}

// RulesetBypass is how a ruleset's list lets an actor past it, "" for one it
// doesn't (docs/rulesets.md#who-gets-past). Someone listed several ways gets the
// most any gives (inferred). orgOwner says they own the repository's
// organisation. Where only an entry whose reach isn't known would let them past,
// or further, it is ErrRulesetUnmodelled, naming the question.
func RulesetBypass(a RuleActor, orgOwner bool, list []BypassActor) (BypassMode, error) {
	var known, maybe BypassMode
	var question string
	for _, b := range list {
		on := false
		switch {
		case b.Role != "":
			switch {
			case !a.Role.AtLeast(b.Role):
			case !a.Bot && a.Role == b.Role:
				on = true
			case b.Mode.rank() > maybe.rank():
				maybe, question = b.Mode, "whether a bypass actor that is the role "+string(b.Role)+" is someone with a higher one (R4)"
				if a.Bot {
					question = "whether a bypass actor that is the role " + string(b.Role) + " is an App with as much access (R40)"
				}
			}
		case b.OrgAdmins:
			on = orgOwner && !a.Bot
		case b.Team != "":
			on = a.on(&ActorList{Teams: []string{b.Team}})
		case b.App != "":
			on = a.on(&ActorList{Apps: []string{b.App}})
		case b.User != "":
			on = a.on(&ActorList{Users: []string{b.User}})
		}
		if on && b.Mode.rank() > known.rank() {
			known = b.Mode
		}
	}
	if maybe.rank() > known.rank() {
		return "", unmodelledRuleset("%s", question)
	}
	return known, nil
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
