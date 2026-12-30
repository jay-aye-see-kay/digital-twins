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
	m := d.merging(ev, a, pr, layers, p.Method)
	m.Auto = p.Auto
	return m.LayersRefuse(layers)
}

// CheckQueueRule checks what a merge queue's rule in a ruleset for main says.
func (d *Domain) CheckQueueRule(repo string, q MergeQueueRule) error {
	return d.CheckRulesetModel(repo, Ruleset{Name: "queue", Enforcement: EnforcementActive, Include: []string{"refs/heads/main"}, Rules: RulesetRules{MergeQueue: &q}})
}

// PayloadUnknown are the members of `github.event` that nobody here knows, for an event.
func PayloadUnknown(event string) []string { return payloadUnknown(event) }
