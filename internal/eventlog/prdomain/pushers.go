package prdomain

import (
	"errors"

)

// Who may push to a protected branch, and make one (card 175,
// docs/domain-branch-protection.md#who-gets-past): who a rule's list may name,
// and what the list does at a merge. At any other change of a branch it is
// Violations'. All of it is believed: no capture has such a rule.

// ErrMergeRestricted means the base branch's rule says who may push, and the
// merger isn't one of them. It is wrapped with eventlog.ErrNotAllowed.
var ErrMergeRestricted = errors.New("the merger may not push to the base branch")

// MsgRestricted is GitHub's words for someone the rule doesn't let push, at a
// merge, a push and an API write alike, from a third party's report of a push
// (Wikimedia's T282449).
const MsgRestricted = "You're not authorized to push to this branch."

// MaxPushers is how many users, teams and Apps in all may be let push, or
// dismiss reviews (GitHub's description). What it answers to more isn't
// documented (B31).
const MaxPushers = 100

