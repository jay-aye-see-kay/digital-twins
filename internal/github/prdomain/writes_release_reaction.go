package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Reactions to a release (card 356, docs/domain-releases.md#reactions).
// Believed, from GitHub's pinned description and a look at public
// repositories: no capture has one.
const (
	TypeReleaseReactionAdded   write.Type = "release_reaction_added"
	TypeReleaseReactionRemoved write.Type = "release_reaction_removed"
)

// OnRelease is a reaction's subject that is a release: what the state
// and the APIs call it. A release is on no issue, and has its own two writes.
const OnRelease Subject = "release"

// ErrDraftReaction is a reaction to a draft release, which nothing says
// GitHub takes. It wraps write.ErrInvalid.
var ErrDraftReaction = fmt.Errorf("%w: a draft release takes no reaction", write.ErrInvalid)

func releaseReactionPayloads() []write.Payload {
	return []write.Payload{ReleaseReactionAdded{}, ReleaseReactionRemoved{}}
}

// ReleaseContents are the six emoji a release takes, in the order of the
// create operation's enum (documented: GitHub's description has no -1 and no
// confused for a release).
func ReleaseContents() []Content { return []Content{ThumbsUp, Laugh, Heart, Hooray, Rocket, Eyes} }

// ReleaseReactionAdded is someone who reads the repository adding an emoji to
// a published release: one per actor and content, and the reaction's database
// ID is the write's sequence.
type ReleaseReactionAdded struct {
	Repo    string  `json:"repo"`
	Release int64   `json:"release"`
	Content Content `json:"content"`
}

// WriteType implements write.Payload.
func (ReleaseReactionAdded) WriteType() write.Type { return TypeReleaseReactionAdded }

// ReleaseReactionRemoved is an actor taking back their own reaction.
type ReleaseReactionRemoved struct {
	Repo    string  `json:"repo"`
	Release int64   `json:"release"`
	Content Content `json:"content"`
}

// WriteType implements write.Payload.
func (ReleaseReactionRemoved) WriteType() write.Type { return TypeReleaseReactionRemoved }
