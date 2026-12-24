package prdomain

import (
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What rulesets do to a tag (card 236, docs/rulesets.md#tags). No protection rule is
// about one, so rulesets are all its layers, and Violations says what they refuse as
// it does for a branch. All of it is believed.

// TagChange is the change moving a tag from one object of the store to another, ""
// for one that isn't there: a tag made or deleted. branches are the tips of the
// repository's branches before the write.
//
// An annotated tag stands for the commit it names, and its own signature is nothing
// to a rule about commits (R155). A tag of a tree or a blob brings no commits. A new
// tag's are those no branch reaches, whatever other tags do (R154).
func TagChange(store *gitmodel.Store, from, to string, branches []string) BranchChange {
	if to == "" {
		return BranchChange{Kind: BranchDeletion}
	}
	tip, named := store.Peel(to)
	is := named && tip.Kind == gitmodel.KindCommit
	if from == "" {
		c := BranchChange{Kind: BranchCreation}
		if is {
			c = c.Starts(store, tip.SHA, branches)
		}
		return c
	}
	c := BranchChange{Kind: BranchUpdate}
	if !is {
		return c
	}
	old, _ := store.Peel(from)
	c = c.Brings(store, old.SHA, tip.SHA)
	if annotated := old.SHA != from || tip.SHA != to; annotated && c.FastForward {
		c.FastForward, c.MaybeForced = false, true
	}
	return c
}

// checkTag refuses the making, the move or the deletion of a tag that a ruleset
// keeps the event's actor from. from and to are TagChange's, and store has the
// objects the event brings. Any other ref is nobody's to hold.
func (d *Domain) checkTag(ev eventlog.Event, a access, store *gitmodel.Store, ref, from, to string) error {
	if !strings.HasPrefix(ref, gitmodel.TagsPrefix) {
		return nil
	}
	layers := d.rulesetLayers(a.rs, ref)
	if len(layers) == 0 {
		return nil
	}
	return d.refuseChange(ev, a, ref, layers, TagChange(store, from, to, a.rs.tipsBefore(ev, store)))
}
