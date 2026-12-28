package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Commit comments (card 354, docs/domain-git.md#commit-comments): a comment on
// a commit of a repository, edited and deleted. Every rule is believed, from
// GitHub's pinned description and its docs: no capture has one.
const (
	TypeCommitCommentPosted  eventlog.Type = "commit_comment_posted"
	TypeCommitCommentEdited  eventlog.Type = "commit_comment_edited"
	TypeCommitCommentDeleted eventlog.Type = "commit_comment_deleted"
)

func commitCommentPayloads() []eventlog.Payload {
	return []eventlog.Payload{CommitCommentPosted{}, CommitCommentEdited{}, CommitCommentDeleted{}}
}

// commitComment is what the domain keeps of a commit comment: who wrote it.
type commitComment struct {
	author string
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

func (p CommitCommentPosted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	if p.Body == "" {
		return fmt.Errorf("%w: a commit comment with no body", eventlog.ErrInvalid)
	}
	if c, ok := d.git(a.rs).Commit(p.SHA); !ok || c.SHA != p.SHA {
		return fmt.Errorf("%w: commit %s in %s (a commit's full SHA)", eventlog.ErrReference, p.SHA, p.Repo)
	}
	return nil
}

func (p CommitCommentPosted) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	if rs.commitComments == nil {
		rs.commitComments = map[int64]*commitComment{}
	}
	rs.commitComments[ev.Seq] = &commitComment{author: ev.Actor}
}

// commitCommentAccess is repoAccess for an event on a commit comment that is
// there: its author passes, and anyone else with at least need (believed, as
// an issue comment's rules: an admin edits another's, write deletes it).
func (d *Domain) commitCommentAccess(ev eventlog.Event, repo string, id int64, need orgdomain.Permission) error {
	a, err := d.repoAccess(ev, repo, orgdomain.Read)
	if err != nil {
		return err
	}
	c := a.rs.commitComments[id]
	if c == nil {
		return fmt.Errorf("%w: commit comment %d in %s", eventlog.ErrReference, id, repo)
	}
	if fold(c.author) != fold(ev.Actor) && !a.perm.AtLeast(need) {
		return fmt.Errorf("%w: %q didn't write commit comment %d and has less than %s", eventlog.ErrNotAllowed, ev.Actor, id, need)
	}
	return nil
}

// CommitCommentEdited is the comment's author, or an admin, giving it a new
// body.
type CommitCommentEdited struct {
	Repo    string `json:"repo"`
	Comment int64  `json:"comment"`
	Body    string `json:"body"`
}

// EventType implements eventlog.Payload.
func (CommitCommentEdited) EventType() eventlog.Type { return TypeCommitCommentEdited }

func (p CommitCommentEdited) check(d *Domain, ev eventlog.Event) error {
	if err := d.commitCommentAccess(ev, p.Repo, p.Comment, orgdomain.Admin); err != nil {
		return err
	}
	if p.Body == "" {
		return fmt.Errorf("%w: a commit comment with no body", eventlog.ErrInvalid)
	}
	return nil
}

func (CommitCommentEdited) apply(*Domain, eventlog.Event) {}

// CommitCommentDeleted is the comment's author, or someone with write,
// removing it.
type CommitCommentDeleted struct {
	Repo    string `json:"repo"`
	Comment int64  `json:"comment"`
}

// EventType implements eventlog.Payload.
func (CommitCommentDeleted) EventType() eventlog.Type { return TypeCommitCommentDeleted }

func (p CommitCommentDeleted) check(d *Domain, ev eventlog.Event) error {
	return d.commitCommentAccess(ev, p.Repo, p.Comment, orgdomain.Write)
}

func (p CommitCommentDeleted) apply(d *Domain, _ eventlog.Event) {
	delete(d.state(p.Repo).commitComments, p.Comment)
}
