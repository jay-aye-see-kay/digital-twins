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
