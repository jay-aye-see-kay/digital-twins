package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// CheckRulesetModel checks a new ruleset beneath the gate that refuses what no
// card has built.
func (d *Domain) CheckRulesetModel(repo string, r Ruleset) error {
	info, ok := d.org.Repo(repo)
	if !ok {
		return fmt.Errorf("%w: %s", eventlog.ErrReference, repo)
	}
	return d.checkRulesetModel(info, r, nil)
}

// GatesUnder asks a merge's gates with these layers on the base, which no event
// can put there yet.
func (d *Domain) GatesUnder(ev eventlog.Event, layers []Layer) error {
	p, _ := ev.Payload.(PRMerged)
	a, pr, err := d.pullPushAccess(ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return d.mergeRules(ev, a, pr, layers, p)
}
