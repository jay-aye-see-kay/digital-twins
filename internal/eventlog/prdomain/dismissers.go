package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Who may dismiss a review (card 179,
// docs/domain-branch-protection.md#what-a-rule-does-to-a-merge). Believed: no
// capture has a rule that says.

// MayDismiss says whether the base branch's rule lets someone with write
// dismiss a review: anyone, unless it names who may; then those it names and
// admins ("you must be a repository administrator or be included in the list",
// the operation's description). What the rule's enforce_admins makes of an
// admin it doesn't name isn't known (B24), nor whether an App with
// administration:write is one (B13): ErrProtectionUnmodelled, naming it.
func MayDismiss(a RuleActor, r ProtectionRule) (bool, error) {
	list := r.reviews().Dismissers
	switch {
	case list == nil, a.on(list):
		return true, nil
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
	r := a.rs.effectiveRule(pr.base)
	if r == nil {
		return nil
	}
	may, err := MayDismiss(d.ruleActor(ev, a), d.ruleInfo(r).Rule)
	if err == nil && !may {
		err = unmodelledRule("GitHub's answer to dismissing a review without being one of those the rule lets")
	}
	return err
}
