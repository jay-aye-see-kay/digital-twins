package prdomain

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"

// Standing is what the issue write rules conclude about a viewer on an
// issue (card 101): GraphQL's Issue.viewerCan* fields and
// viewerCannotUpdateReasons read it, and the causes' checks are the same
// rules (prproj's authorOrWrite, changedIssueIn and canComment call it), so a flag
// never says yes to a write the domain would refuse. Each method is the
// permission its cause needs, believed from GitHub's docs where no capture
// shows a refusal (docs/domain-issues.md#what-the-viewer-can-do).
type Standing struct {
	// Perm is the viewer's permission on the issue's repository.
	Perm orgdomain.Permission
	// Author says the viewer wrote the issue.
	Author bool
	// Archived says the repository is archived, which makes it read-only.
	Archived bool
	// Locked says the conversation is locked.
	Locked bool
	// SignedIn is false for an anonymous viewer.
	SignedIn bool
}

func (s Standing) writable() bool { return s.SignedIn && !s.Archived }

// Edit is the rule for editing an issue's title and body, or a comment's
// body as an admin would: the author, or write (captured: charlie retitled
// its own issue and was refused another's; issues-rest 046 and 047).
func (s Standing) Edit() bool { return s.writable() && (s.Author || s.Perm.AtLeast(orgdomain.Write)) }

// ChangeState is the rule for closing and reopening a plain issue: its
// author, or triage.
func (s Standing) ChangeState() bool {
	return s.writable() && (s.Author || s.Perm.AtLeast(orgdomain.Triage))
}

// Metadata is the rule for an issue's labels, assignees, milestone and type:
// triage.
func (s Standing) Metadata() bool { return s.writable() && s.Perm.AtLeast(orgdomain.Triage) }

// Lock is the rule for locking and unlocking a conversation: write.
func (s Standing) Lock() bool { return s.writable() && s.Perm.AtLeast(orgdomain.Write) }

// Delete is the rule for deleting an issue: admin (captured: anyone less is
// refused as for an issue they can't see; issues-graphql 166 and 167).
func (s Standing) Delete() bool { return s.writable() && s.Perm.AtLeast(orgdomain.Admin) }

// Comment is the rule for adding a comment to the conversation: anyone
// signed in, unless the repository is archived or the conversation is locked
// and the viewer lacks write (captured: charlie's comment on a locked issue
// was refused, bravo's accepted; issues-rest 077 and 078).
func (s Standing) Comment() bool {
	return s.writable() && (!s.Locked || s.Perm.AtLeast(orgdomain.Write))
}

// React is the rule for a reaction: anyone signed in, unless the repository
// is archived or the conversation is locked, for whoever it is (documented:
// "Reactions and votes in a locked conversation are disabled for all users",
// GitHub's "Locking conversations", read 2026-12-28; no capture). The causes
// don't check the lock: what GitHub answers isn't known, so the APIs refuse
// the write by name before it is appended (card 352).
func (s Standing) React() bool { return s.writable() && !s.Locked }
