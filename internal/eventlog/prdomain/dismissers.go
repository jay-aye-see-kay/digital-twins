package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Who may dismiss a review (card 179,
// docs/domain-branch-protection.md#what-a-rule-does-to-a-merge). Believed: no
// capture has a rule that says.

// MayDismiss says whether the base branch's layers let someone with write
// dismiss a review: every one that names who may has to. A refusal by name is
// for where only layers that may or may not let them make the difference. A
// ruleset they are exempt from isn't asked.
func MayDismiss(a RuleActor, layers []Layer) (bool, error) {
	var doubt error
	layers, _, _ = Evaluated(a, layers)
	for _, l := range layers {
		may, err := l.mayDismiss(a)
		switch {
		case err != nil && doubt == nil:
			doubt = err
		case err == nil && !may:
			return false, nil
		}
	}
	return doubt == nil, doubt
}

// mayDismiss is MayDismiss for one layer. A protection rule lets anyone, unless
// it names who may; then those it names and admins ("you must be a repository administrator or be included in the list",
// the operation's description). What the rule's enforce_admins makes of an
// admin it doesn't name isn't known (B24), nor whether an App with
// administration:write is one (B13): ErrProtectionUnmodelled, naming it.
// A ruleset holds an admin like anyone, and whether its bypass lets someone
// dismiss isn't known (R30).
func (l Layer) mayDismiss(a RuleActor) (bool, error) {
	r := l.Rule
	list := r.reviews().Dismissers
	switch {
	case list == nil, a.on(list):
		return true, nil
	case l.Ruleset != nil:
		if bypassOf(a, l.Ruleset.Bypass) != (listedMode{}) {
			return false, unmodelledRule("dismissing a review as a bypass actor the ruleset doesn't let dismiss (R30)")
		}
		return false, nil
	case !a.Role.AtLeast(orgdomain.Admin):
		return false, nil
	case a.Bot:
		return false, unmodelledRule("dismissing a review as an App with administration:write that the rule doesn't name")
	case r.EnforceAdmins:
		return false, unmodelledRule("dismissing a review as an admin the rule doesn't name, with admins included (enforce_admins)")
	}
	return true, nil
}

// checkDismissal refuses a dismissal the base's rule doesn't let the event's
// actor make, by name: no document gives GitHub's answer (B24).
func (d *Domain) checkDismissal(ev eventlog.Event, a access, pr *pull) error {
	may, err := MayDismiss(d.ruleActor(ev, a), d.layers(a.rs, pr.base))
	if err == nil && !may {
		err = unmodelledRule("GitHub's answer to dismissing a review without being one of those the rule lets")
	}
	return err
}
