package orgdomain

import (
	"fmt"
	"maps"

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

// starKey is one user's star or subscription on one repository, by the
// repository's ID, so a repository deleted and made again under its name
// starts with none.
type starKey struct {
	repo int64
	user string // lowercase login
}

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

func (p RepoStarred) check(d *Domain, ev eventlog.Event) error {
	r, err := d.readableByUser(p.Repo, ev)
	if err != nil {
		return err
	}
	if err := d.blockedFromRepoOf(r, ev.Actor); err != nil {
		return err
	}
	if d.stars[starKey{r.id, fold(ev.Actor)}] {
		return fmt.Errorf("%w: %q has already starred %s", eventlog.ErrExists, ev.Actor, r.fullName())
	}
	return nil
}

func (p RepoStarred) apply(d *Domain, ev eventlog.Event) {
	d.stars[starKey{d.repos[fold(p.Repo)].id, fold(ev.Actor)}] = true
}

// RepoUnstarred is a user removing their star.
type RepoUnstarred struct {
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (RepoUnstarred) EventType() eventlog.Type { return TypeRepoUnstarred }

func (p RepoUnstarred) check(d *Domain, ev eventlog.Event) error {
	if err := d.requireUserActor(ev); err != nil {
		return err
	}
	r, err := d.repo(p.Repo)
	if err != nil {
		return err
	}
	if !d.stars[starKey{r.id, fold(ev.Actor)}] {
		return fmt.Errorf("%w: %q has not starred %s", eventlog.ErrReference, ev.Actor, r.fullName())
	}
	return nil
}

func (p RepoUnstarred) apply(d *Domain, ev eventlog.Event) {
	delete(d.stars, starKey{d.repos[fold(p.Repo)].id, fold(ev.Actor)})
}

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

func (p RepoSubscriptionSet) check(d *Domain, ev eventlog.Event) error {
	switch p.State {
	case Subscribed, Ignored, Unsubscribed:
	default:
		return fmt.Errorf("%w: subscription state %q (want subscribed, ignored or removed)", eventlog.ErrInvalid, p.State)
	}
	var (
		r   *repo
		err error
	)
	if p.State == Unsubscribed {
		// Removing one needs no access: a user who lost it can still drop it.
		if err := d.requireUserActor(ev); err != nil {
			return err
		}
		r, err = d.repo(p.Repo)
	} else {
		r, err = d.readableByUser(p.Repo, ev)
	}
	if err != nil {
		return err
	}
	if p.State != Unsubscribed {
		if err := d.blockedFromRepoOf(r, ev.Actor); err != nil {
			return err
		}
	}
	now, ok := d.subscriptions[starKey{r.id, fold(ev.Actor)}]
	if !ok {
		now = Unsubscribed
	}
	if now == p.State {
		return fmt.Errorf("%w: %q's subscription to %s is already %s", eventlog.ErrInvalid, ev.Actor, r.fullName(), p.State)
	}
	return nil
}

func (p RepoSubscriptionSet) apply(d *Domain, ev eventlog.Event) {
	k := starKey{d.repos[fold(p.Repo)].id, fold(ev.Actor)}
	if p.State == Unsubscribed {
		delete(d.subscriptions, k)
		return
	}
	d.subscriptions[k] = p.State
}

// blockedFromRepoOf is the rule for a star, a watch or a fork (believed, from
// GitHub's docs on blocking: they can't "Fork, watch, pin, or star" the
// blocker's repositories): refused if the repository's owner, an
// organisation or a user, has blocked the user. Taking a star back or
// removing a subscription stays allowed (the block took them anyway).
func (d *Domain) blockedFromRepoOf(r *repo, login string) error {
	if d.Blocked(r.owner, login) {
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, ErrBlocked, r.owner, login)
	}
	return nil
}

// dropStars is what a block does to the blocked user's stars and
// subscriptions: those on the blocker's own repositories (an organisation's,
// or a user's) go (believed, docs/domain.md Blocks).
func (d *Domain) dropStars(blocker, user string) {
	for _, r := range d.repos {
		if fold(r.owner) != blocker {
			continue
		}
		k := starKey{r.id, user}
		delete(d.stars, k)
		delete(d.subscriptions, k)
	}
}

// eraseStars is what going private does to a public repository's stars and
// watchers: all of them go, for good, whoever could still read it (believed,
// from GitHub's docs, Setting repository visibility: docs/domain.md Stars and
// watching). Someone who ignores it is no watcher, so that stays.
func (d *Domain) eraseStars(r *repo) {
	maps.DeleteFunc(d.stars, func(k starKey, _ bool) bool { return k.repo == r.id })
	maps.DeleteFunc(d.subscriptions, func(k starKey, s Subscription) bool { return k.repo == r.id && s == Subscribed })
}

// readableByUser returns the repository if ev's actor is a user who can read
// it. A repository the user can't see is ErrReference, as a missing one: the
// API answers 404 for both.
func (d *Domain) readableByUser(fullName string, ev eventlog.Event) (*repo, error) {
	if err := d.requireUserActor(ev); err != nil {
		return nil, err
	}
	r, err := d.repo(fullName)
	if err != nil {
		return nil, err
	}
	if !d.acting(ev, r).AtLeast(Read) {
		return nil, fmt.Errorf("%w: %q can't read %s", eventlog.ErrReference, ev.Actor, r.fullName())
	}
	return r, nil
}
