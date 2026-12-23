package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// The conversations block (card 170,
// docs/domain-branch-protection.md#what-a-rule-does-to-a-merge): a rule that
// requires conversations resolved holds a merge while a review thread isn't.
// One rule, ConversationsOpen, which the domain's merge check (PRMerged) and
// the projection's gate system both call, as Gate is for the checks. All of
// it is believed: no capture has such a rule.

// ErrConversationsOpen means the base branch's rule requires conversations
// resolved and a review thread isn't. It is wrapped with
// eventlog.ErrNotAllowed.
var ErrConversationsOpen = errors.New("a review thread is not resolved")

// MsgConversationsOpen is the merge's refusal for it, REST's 405 and
// GraphQL's UNPROCESSABLE alike. The outcome is documented and the words are
// a guess (B1).
const MsgConversationsOpen = "All comments must be resolved."

// GateThread is one of a pull request's review threads, as the conversations
// block reads it. Whether it is outdated, on a line or a file, and who
// started it don't come into it (believed, B10).
type GateThread struct {
	Resolved bool
	// Pending is a thread of a review not yet submitted, which only its
	// author sees.
	Pending bool
}

// ConversationsOpen says whether the conversations block holds a merge:
// required is the base branch's rule asking for it.
func ConversationsOpen(required bool, threads []GateThread) bool {
	if !required {
		return false
	}
	for _, t := range threads {
		if !t.Resolved && !t.Pending {
			return true
		}
	}
	return false
}

// conversationsOpen is the block on the pull request now, under these layers.
func (*repoState) conversationsOpen(pr *pull, layers []Layer) bool {
	threads := make([]GateThread, 0, len(pr.threads))
	for id, t := range pr.threads { // a thread's ID is its first comment's
		threads = append(threads, GateThread{Resolved: t.resolved, Pending: pr.pendingComment(id)})
	}
	return ConversationsOpen(AsksOf(layers).Conversations, threads)
}

// conversationsGate refuses a merge the conversations block holds, unless the
// merger gets past it (held).
func (d *Domain) conversationsGate(ev eventlog.Event, a access, pr *pull, layers []Layer) error {
	return d.held(ev, a, layers, BlockConversations, func(ls []Layer) error {
		if !a.rs.conversationsOpen(pr, ls) {
			return nil
		}
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, ErrConversationsOpen, pr.number)
	})
}
