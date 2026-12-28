package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Reactions to a release (card 356, docs/domain-releases.md#reactions).
// Believed, from GitHub's pinned description and a look at public
// repositories: no capture has one.
const (
	TypeReleaseReactionAdded   eventlog.Type = "release_reaction_added"
	TypeReleaseReactionRemoved eventlog.Type = "release_reaction_removed"
)

// OnRelease is a reaction's subject that is a release: what the projection
// and the APIs call it. A release is on no issue, and has its own two events.
const OnRelease Subject = "release"

// ErrDraftReaction is a reaction to a draft release, which nothing says
// GitHub takes. It wraps eventlog.ErrInvalid.
var ErrDraftReaction = fmt.Errorf("%w: a draft release takes no reaction", eventlog.ErrInvalid)

func releaseReactionPayloads() []eventlog.Payload {
	return []eventlog.Payload{ReleaseReactionAdded{}, ReleaseReactionRemoved{}}
}

// ReleaseContents are the six emoji a release takes, in the order of the
// create operation's enum (documented: GitHub's description has no -1 and no
// confused for a release).
func ReleaseContents() []Content { return []Content{ThumbsUp, Laugh, Heart, Hooray, Rocket, Eyes} }

// ReleaseReactionAdded is someone who reads the repository adding an emoji to
// a published release: one per actor and content, and the reaction's database
// ID is the event's sequence.
type ReleaseReactionAdded struct {
	Repo    string  `json:"repo"`
	Release int64   `json:"release"`
	Content Content `json:"content"`
}

// EventType implements eventlog.Payload.
func (ReleaseReactionAdded) EventType() eventlog.Type { return TypeReleaseReactionAdded }

// releaseReacted is whether the actor has the reaction to the release a
// reaction event names already.
func (d *Domain) releaseReacted(ev eventlog.Event, repo string, id int64, content Content) (bool, error) {
	a, err := d.repoAccess(ev, repo, orgdomain.Read)
	if err != nil {
		return false, err
	}
	valid := false
	for _, c := range ReleaseContents() {
		valid = valid || c == content
	}
	if !valid {
		return false, fmt.Errorf("%w: reaction %q to a release (want +1, laugh, heart, hooray, rocket or eyes)", eventlog.ErrInvalid, content)
	}
	r := a.rs.rel().all[id]
	if r == nil {
		return false, fmt.Errorf("%w: release %d in %s", eventlog.ErrReference, id, repo)
	}
	if r.draft {
		return false, fmt.Errorf("%w: release %d in %s", ErrDraftReaction, id, repo)
	}
	return a.rs.releaseReactions[id][commitReaction{fold(ev.Actor), content}], nil
}

func (p ReleaseReactionAdded) check(d *Domain, ev eventlog.Event) error {
	has, err := d.releaseReacted(ev, p.Repo, p.Release, p.Content)
	if err != nil {
		return err
	}
	if has {
		return fmt.Errorf("%w: %q already reacted %s", eventlog.ErrExists, ev.Actor, p.Content)
	}
	return nil
}

func (p ReleaseReactionAdded) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	if rs.releaseReactions == nil {
		rs.releaseReactions = map[int64]map[commitReaction]bool{}
	}
	if rs.releaseReactions[p.Release] == nil {
		rs.releaseReactions[p.Release] = map[commitReaction]bool{}
	}
	rs.releaseReactions[p.Release][commitReaction{fold(ev.Actor), p.Content}] = true
}

// ReleaseReactionRemoved is an actor taking back their own reaction.
type ReleaseReactionRemoved struct {
	Repo    string  `json:"repo"`
	Release int64   `json:"release"`
	Content Content `json:"content"`
}

// EventType implements eventlog.Payload.
func (ReleaseReactionRemoved) EventType() eventlog.Type { return TypeReleaseReactionRemoved }

func (p ReleaseReactionRemoved) check(d *Domain, ev eventlog.Event) error {
	has, err := d.releaseReacted(ev, p.Repo, p.Release, p.Content)
	if err != nil {
		return err
	}
	if !has {
		return fmt.Errorf("%w: %q has no %s reaction there", eventlog.ErrReference, ev.Actor, p.Content)
	}
	return nil
}

func (p ReleaseReactionRemoved) apply(d *Domain, ev eventlog.Event) {
	delete(d.state(p.Repo).releaseReactions[p.Release], commitReaction{fold(ev.Actor), p.Content})
}
