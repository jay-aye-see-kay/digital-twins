package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for stars and watching (card 069). Each is a user acting on a
// repository they can read; the counts (stargazers_count, subscribers_count)
// and when a star was made are the projection's, never the event's.
const (
	TypeRepoStarred         eventlog.Type = "repo_starred"
	TypeRepoUnstarred       eventlog.Type = "repo_unstarred"
	TypeRepoSubscriptionSet eventlog.Type = "repo_subscription_set"
)

func starPayloads() []eventlog.Payload {
	return []eventlog.Payload{RepoStarred{}, RepoUnstarred{}, RepoSubscriptionSet{}}
}

// Subscription is a user's watch on a repository: watching it (all
// activity), ignoring it, or neither (the subscription removed). GitHub's
// notification settings also have "participating" (no subscription) and
// custom event lists, which the twin doesn't model.
type Subscription string

// Subscription states. With no subscription event a user neither watches nor
// ignores a repository.
const (
	Subscribed   Subscription = "subscribed"
	Ignored      Subscription = "ignored"
	Unsubscribed Subscription = "removed"
)

// RepoStarred is a user starring a repository they can read
// (activity/star-repo-for-authenticated-user, addStar). A repository already
// starred is refused, so that each star is one event; GitHub's PUT answers 204
// either way, which the write handler decides (card 079).
//
// believed: only a user stars (an App's bot can't: the endpoints are the
// authenticated user's), and an archived repository can be starred. Not
// modelled: what becomes of a star when its user loses read access in a way
// GitHub's docs don't describe (docs/domain.md, Stars and watching).
type RepoStarred struct {
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (RepoStarred) EventType() eventlog.Type { return TypeRepoStarred }

// RepoUnstarred is a user removing their star.
type RepoUnstarred struct {
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (RepoUnstarred) EventType() eventlog.Type { return TypeRepoUnstarred }

// RepoSubscriptionSet is a user watching or ignoring a repository they can
// read, or removing their subscription (activity/set-repo-subscription,
// delete-repo-subscription, updateSubscription). Setting the state a user
// already has is refused, so each event changes something.
//
// Automatic subscriptions (GitHub's "automatically watch repositories" for
// a repository a user creates or is given push to) are not events: none of
// the lab's personas was subscribed to anything, creators and members with
// push included (captured 2026-12-03, org-users; 2026-12-02, new-repos), so
// the twin makes none (docs/domain.md, Stars and watching).
type RepoSubscriptionSet struct {
	Repo  string       `json:"repo"`
	State Subscription `json:"state"`
}

// EventType implements eventlog.Payload.
func (RepoSubscriptionSet) EventType() eventlog.Type { return TypeRepoSubscriptionSet }

// Valid refuses any other state.
func (p RepoSubscriptionSet) Valid() error {
	switch p.State {
	case Subscribed, Ignored, Unsubscribed:
		return nil
	}
	return fmt.Errorf("%w: subscription state %q (want subscribed, ignored or removed)", eventlog.ErrInvalid, p.State)
}

// Stars and subscriptions are in the rows: none of these tells the domain anything.

func (RepoStarred) apply(*Domain, eventlog.Event)         {}
func (RepoUnstarred) apply(*Domain, eventlog.Event)       {}
func (RepoSubscriptionSet) apply(*Domain, eventlog.Event) {}
