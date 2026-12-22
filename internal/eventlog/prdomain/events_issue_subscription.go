package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TypeIssueSubscriptionSet is a user setting their subscription to an
// issue's thread: watching it, ignoring it, or removing the subscription
// (updateSubscription on an Issue, card 101).
const TypeIssueSubscriptionSet eventlog.Type = "issue_subscription_set"

func issueSubscriptionPayloads() []eventlog.Payload {
	return []eventlog.Payload{IssueSubscriptionSet{}}
}

// IssueSubscriptionSet is a user subscribing to or ignoring an issue's or a
// pull request's conversation, or removing their subscription, on an issue
// they can read.
//
// The subscriptions the causes make (the author of an issue, a commenter,
// an assignee and a user a body mentions are subscribed, believed from
// GitHub's docs on notifications) aren't events, and the domain keeps no
// subscription state: who is subscribed is the projection's, which alone
// reads the mentions that subscribe a user. So the domain can't tell a set
// that changes nothing from one that does, and a handler that wants to
// append nothing for one asks the projection first (as updateSubscription
// does). Applied twice, an event leaves the same subscription.
type IssueSubscriptionSet struct {
	Repo   string                 `json:"repo"`
	Number int                    `json:"number"`
	State  orgdomain.Subscription `json:"state"`
}

// Issue implements IssueEvent.
func (p IssueSubscriptionSet) Issue() (string, int) { return p.Repo, p.Number }

// EventType implements eventlog.Payload.
func (IssueSubscriptionSet) EventType() eventlog.Type { return TypeIssueSubscriptionSet }

func (p IssueSubscriptionSet) check(d *Domain, ev eventlog.Event) error {
	switch p.State {
	case orgdomain.Subscribed, orgdomain.Ignored, orgdomain.Unsubscribed:
	default:
		return fmt.Errorf("%w: subscription state %q (want subscribed, ignored or removed)", eventlog.ErrInvalid, p.State)
	}
	if !d.org.ActorExists(ev.Actor) || d.org.IsBot(ev.Actor) {
		return fmt.Errorf("%w: user actor %q", eventlog.ErrReference, ev.Actor)
	}
	_, _, err := d.issueAccess(ev, p.Repo, p.Number, orgdomain.Read)
	return err
}

// apply changes nothing the domain keeps.
func (IssueSubscriptionSet) apply(*Domain, eventlog.Event) {}

var _ IssueEvent = IssueSubscriptionSet{}
