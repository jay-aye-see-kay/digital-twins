package prdomain

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Commit comments (card 354, docs/domain-git.md#commit-comments): a comment on
// a commit of a repository, edited and deleted. Every rule is believed, from
// GitHub's pinned description and its docs: no capture has one.
const (
	TypeCommitCommentPosted  eventlog.Type = "commit_comment_posted"
	TypeCommitCommentEdited  eventlog.Type = "commit_comment_edited"
	TypeCommitCommentDeleted eventlog.Type = "commit_comment_deleted"
	// TypeCommitCommentReactionAdded and TypeCommitCommentReactionRemoved are a
	// reaction to a commit comment, made and taken back (card 355).
	TypeCommitCommentReactionAdded   eventlog.Type = "commit_comment_reaction_added"
	TypeCommitCommentReactionRemoved eventlog.Type = "commit_comment_reaction_removed"
)

// OnCommitComment is a reaction's subject that is a commit comment: what the
// projection and the APIs call it. The reaction events of an issue don't take
// it (Subject.valid): a commit comment is on no issue, and has its own two.
const OnCommitComment Subject = "commit_comment"

func commitCommentPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		CommitCommentPosted{}, CommitCommentEdited{}, CommitCommentDeleted{},
		CommitCommentReactionAdded{}, CommitCommentReactionRemoved{},
	}
}

// CommitCommentPosted is someone who can read a repository commenting on one
// of its commits, as a whole: the comment's database ID is the event's
// sequence. A comment on a file or on a line of the commit's diff (REST's
// path, position and line) isn't modelled: what GitHub derives of one from
// the other isn't known, so the event has none and the APIs refuse them by
// name. An organisation's setting that turns commit comments off isn't
// modelled either.
type CommitCommentPosted struct {
	Repo string `json:"repo"`
	SHA  string `json:"sha"`
	Body string `json:"body"`
}

// EventType implements eventlog.Payload.
func (CommitCommentPosted) EventType() eventlog.Type { return TypeCommitCommentPosted }

// CommitCommentEdited is the comment's author, or an admin, giving it a new
// body.
type CommitCommentEdited struct {
	Repo    string `json:"repo"`
	Comment int64  `json:"comment"`
	Body    string `json:"body"`
}

// EventType implements eventlog.Payload.
func (CommitCommentEdited) EventType() eventlog.Type { return TypeCommitCommentEdited }

// CommitCommentDeleted is the comment's author, or someone with write,
// removing it.
type CommitCommentDeleted struct {
	Repo    string `json:"repo"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (CommitCommentDeleted) EventType() eventlog.Type { return TypeCommitCommentDeleted }

// CommitCommentReactionAdded is someone who reads the repository adding an
// emoji to a commit comment (card 355; believed, as a reaction to an issue
// comment): one per actor and content, and the reaction's database ID is the
// event's sequence. A comment's reactions go with it.
type CommitCommentReactionAdded struct {
	Repo    string  `json:"repo"`
	Comment int64   `json:"comment"`
	Content Content `json:"content"`
}

// EventType implements eventlog.Payload.
func (CommitCommentReactionAdded) EventType() eventlog.Type { return TypeCommitCommentReactionAdded }

// CommitCommentReactionRemoved is an actor taking back their own reaction.
type CommitCommentReactionRemoved struct {
	Repo    string  `json:"repo"`
	Comment int64   `json:"comment"`
	Content Content `json:"content"`
}

// EventType implements eventlog.Payload.
func (CommitCommentReactionRemoved) EventType() eventlog.Type {
	return TypeCommitCommentReactionRemoved
}
