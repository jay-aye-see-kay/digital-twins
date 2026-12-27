package orgdomain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// A repository's own webhooks (card 251,
// docs/webhooks.md#a-repositorys-own-webhooks): made, changed and removed by
// someone who administers the repository, who can also have one pinged, tested
// with the latest push or a delivery of it sent again.

// The repository webhook event types.
const (
	TypeRepoWebhookCreated             eventlog.Type = "repository_webhook_created"
	TypeRepoWebhookEdited              eventlog.Type = "repository_webhook_edited"
	TypeRepoWebhookDeleted             eventlog.Type = "repository_webhook_deleted"
	TypeRepoWebhookPinged              eventlog.Type = "repository_webhook_pinged"
	TypeRepoWebhookTested              eventlog.Type = "repository_webhook_tested"
	TypeRepoWebhookRedeliveryRequested eventlog.Type = "repository_webhook_redelivery_requested"
)

func repoWebhookPayloads() []eventlog.Payload {
	return []eventlog.Payload{RepoWebhookCreated{}, RepoWebhookEdited{}, RepoWebhookDeleted{}, RepoWebhookPinged{}, RepoWebhookTested{}, RepoWebhookRedeliveryRequested{}}
}

// AnyWebhookEvent subscribes a repository's or an organisation's webhook to every
// event.
const AnyWebhookEvent = "*"

// DefaultWebhookEvent is what a repository's or an organisation's webhook is
// subscribed to unless told (documented).
const DefaultWebhookEvent = "push"

// ErrWebhookArchived means a webhook of an archived repository was to change
// (open question W96).
var ErrWebhookArchived = errors.New("a webhook of an archived repository (open question W96)")

// MaxWebhooksPerEvent is how many webhooks of one repository, or of one organisation, can
// subscribe to an event: "you can only create up to 20 webhooks that subscribe to each
// individual event type" (docs/webhooks.md, S17).
const MaxWebhooksPerEvent = 20

// ErrWebhookLimit means a webhook subscribes to an event that MaxWebhooksPerEvent others
// do.
var ErrWebhookLimit = errors.New("too many webhooks for one event")

// RepoWebhookID is the database ID of the repository webhook made at sequence
// seq. It is a child, as an App's is (AppWebhookID), so that no two webhooks
// share an ID.
func RepoWebhookID(seq int64) int64 { return ids.Child(seq, 1) }

// RepoWebhookCreated is an admin giving a repository a webhook.
type RepoWebhookCreated struct {
	Repo    string  `json:"repo"`
	Webhook Webhook `json:"webhook"`
	// Events are what it is subscribed to, at least one, or AnyWebhookEvent
	// alone.
	Events []string `json:"events"`
}

// RepoWebhookEdited is an admin changing a webhook, which keeps its ID.
type RepoWebhookEdited struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
	// Webhook and Events are all of it as it stands after, not what changes.
	Webhook Webhook  `json:"webhook"`
	Events  []string `json:"events"`
}

// RepoWebhookDeleted is an admin removing a webhook.
type RepoWebhookDeleted struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
}

// RepoWebhookPinged is an admin asking for a webhook to be sent a ping.
type RepoWebhookPinged struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
}

// RepoWebhookTested is an admin asking for a webhook to be sent the repository's
// latest push. Which that is, and whether the webhook subscribes to pushes at all,
// is the webhook outbox's to say.
type RepoWebhookTested struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
}

// RepoWebhookRedeliveryRequested is an admin asking for one of a webhook's
// deliveries to be sent again, which makes a new one. An App asks for its own
// with hookdomain.RedeliveryRequested.
type RepoWebhookRedeliveryRequested struct {
	Repo string `json:"repo"`
	ID   int64  `json:"id"`
	// Delivery is the ID of the one to send again, itself a redelivery or not.
	// The webhook outbox checks that it is this webhook's.
	Delivery int64 `json:"delivery"`
}

// EventType implements eventlog.Payload.
func (RepoWebhookCreated) EventType() eventlog.Type { return TypeRepoWebhookCreated }

// EventType implements eventlog.Payload.
func (RepoWebhookEdited) EventType() eventlog.Type { return TypeRepoWebhookEdited }

// EventType implements eventlog.Payload.
func (RepoWebhookDeleted) EventType() eventlog.Type { return TypeRepoWebhookDeleted }

// EventType implements eventlog.Payload.
func (RepoWebhookPinged) EventType() eventlog.Type { return TypeRepoWebhookPinged }

// EventType implements eventlog.Payload.
func (RepoWebhookTested) EventType() eventlog.Type { return TypeRepoWebhookTested }

// EventType implements eventlog.Payload.
func (RepoWebhookRedeliveryRequested) EventType() eventlog.Type {
	return TypeRepoWebhookRedeliveryRequested
}

// Unscheduled implements eventlog.Unscheduled: whether a delivery can be sent
// again depends on what has become of it by then, which the log can't say.
func (RepoWebhookRedeliveryRequested) Unscheduled() {}

// ownWebhooks are a repository's or an organisation's own webhooks, by ID.
type ownWebhooks map[int64]ownWebhook

type ownWebhook struct {
	set    Webhook
	events []string
}

func (p RepoWebhookCreated) check(d *Domain, ev eventlog.Event) error {
	r, err := d.requireWebhookAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	return r.webhooks.check("a repository's webhook", 0, p.Webhook, p.Events)
}

func (p RepoWebhookCreated) apply(d *Domain, ev eventlog.Event) {
	d.repos[fold(p.Repo)].webhooks.set(RepoWebhookID(ev.Seq), p.Webhook, p.Events)
}

func (p RepoWebhookEdited) check(d *Domain, ev eventlog.Event) error {
	r, err := d.requireWebhook(p.Repo, p.ID, ev)
	if err != nil {
		return err
	}
	return r.webhooks.check("a repository's webhook", p.ID, p.Webhook, p.Events)
}

func (p RepoWebhookEdited) apply(d *Domain, _ eventlog.Event) {
	d.repos[fold(p.Repo)].webhooks.set(p.ID, p.Webhook, p.Events)
}

func (p RepoWebhookDeleted) check(d *Domain, ev eventlog.Event) error {
	_, err := d.requireWebhook(p.Repo, p.ID, ev)
	return err
}

func (p RepoWebhookDeleted) apply(d *Domain, _ eventlog.Event) {
	delete(d.repos[fold(p.Repo)].webhooks, p.ID)
}

func (p RepoWebhookPinged) check(d *Domain, ev eventlog.Event) error {
	_, err := d.requireWebhook(p.Repo, p.ID, ev)
	return err
}

// apply records nothing: no rule of the domain reads a ping.
func (RepoWebhookPinged) apply(*Domain, eventlog.Event) {}

func (p RepoWebhookTested) check(d *Domain, ev eventlog.Event) error {
	_, err := d.requireWebhook(p.Repo, p.ID, ev)
	return err
}

// apply records nothing: no rule of the domain reads a test.
func (RepoWebhookTested) apply(*Domain, eventlog.Event) {}

func (p RepoWebhookRedeliveryRequested) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.requireWebhook(p.Repo, p.ID, ev); err != nil {
		return err
	}
	return CausedBefore(p.Delivery, ev)
}

// apply records nothing: the webhook outbox makes the delivery.
func (RepoWebhookRedeliveryRequested) apply(*Domain, eventlog.Event) {}

// CausedBefore refuses a webhook delivery that no event before ev can have
// caused.
func CausedBefore(delivery int64, ev eventlog.Event) error {
	if cause := delivery / ids.ChildrenPerSequence; cause < 1 || cause >= ev.Seq {
		return fmt.Errorf("%w: no event before this one caused webhook delivery %d", eventlog.ErrReference, delivery)
	}
	return nil
}

func (w *ownWebhooks) set(id int64, set Webhook, events []string) {
	if *w == nil {
		*w = ownWebhooks{}
	}
	(*w)[id] = ownWebhook{set: set, events: slices.Clone(events)}
}

// requireWebhookAdmin returns the repository, if ev's actor may change its
// webhooks: a person with admin on it, or an App whose installation has
// repository_hooks: write there (believed).
func (d *Domain) requireWebhookAdmin(fullName string, ev eventlog.Event) (*repo, error) {
	r, err := d.repo(fullName)
	if err != nil {
		return nil, err
	}
	if d.isBot(ev.Actor) {
		if LevelRank(d.BotGrant(ev, fullName, "repository_hooks")) < LevelRank("write") {
			return nil, fmt.Errorf("%w: %q has no repository_hooks: write on %s", eventlog.ErrNotAllowed, ev.Actor, r.fullName())
		}
	} else if _, err := d.requireRepoAdmin(fullName, ev); err != nil {
		return nil, err
	}
	if r.archived {
		return nil, fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrWebhookArchived, r.fullName())
	}
	return r, nil
}

// requireWebhook is requireWebhookAdmin for the webhook with the ID.
func (d *Domain) requireWebhook(fullName string, id int64, ev eventlog.Event) (*repo, error) {
	r, err := d.requireWebhookAdmin(fullName, ev)
	if err != nil {
		return nil, err
	}
	if _, ok := r.webhooks[id]; !ok {
		return nil, fmt.Errorf("%w: webhook %d of %s", eventlog.ErrReference, id, r.fullName())
	}
	return r, nil
}

// check refuses a webhook as it is to stand beside the others, its ID 0 for a new
// one. what is the kind, as "a repository's webhook". Documented for a
// repository's: several can share a configuration only if their events don't
// overlap. Whether an organisation's can is open question W132.
func (w *ownWebhooks) check(what string, id int64, set Webhook, events []string) error {
	if err := set.check(); err != nil {
		return err
	}
	if err := checkOwnSubscriptions(what, events); err != nil {
		return err
	}
	for other, h := range *w {
		if other != id && h.set.sameConfig(set) && overlap(h.events, events) {
			return fmt.Errorf("%w: %s with the same configuration as another and an event in common", eventlog.ErrExists, what)
		}
	}
	if event := w.full(id, events); event != "" {
		return fmt.Errorf("%w: %w: %s subscribed to %q, as %d others are", eventlog.ErrInvalid, ErrWebhookLimit, what, event, MaxWebhooksPerEvent)
	}
	return nil
}

// full is the first event of those given that MaxWebhooksPerEvent others than the webhook
// with the ID are subscribed to, active or not (believed), or empty.
func (w *ownWebhooks) full(id int64, events []string) string {
	if len(*w) < MaxWebhooksPerEvent {
		return ""
	}
	subscribed := map[string]int{}
	for other, h := range *w {
		if other == id {
			continue
		}
		for _, name := range named(h.events) {
			subscribed[name]++
		}
	}
	for _, name := range named(events) {
		if subscribed[name] >= MaxWebhooksPerEvent {
			return name
		}
	}
	return ""
}

// named are the events that a subscription is to, by name: all of them for
// AnyWebhookEvent.
func named(events []string) []string {
	if !slices.Contains(events, AnyWebhookEvent) {
		return events
	}
	var all []string
	for _, e := range WebhookEvents() {
		all = append(all, e.Name)
	}
	return all
}

// sameConfig reports whether two webhooks send the same request to the same
// place, active or not.
func (h Webhook) sameConfig(o Webhook) bool {
	h.Active, o.Active = nil, nil
	return h == o
}

func overlap(a, b []string) bool {
	return slices.Contains(a, AnyWebhookEvent) || slices.Contains(b, AnyWebhookEvent) ||
		slices.ContainsFunc(a, func(name string) bool { return slices.Contains(b, name) })
}

// checkOwnSubscriptions refuses, by name, what a repository's or an organisation's
// webhook can't be subscribed to.
func checkOwnSubscriptions(what string, events []string) error {
	if len(events) == 0 {
		return fmt.Errorf("%w: %s subscribed to no event (open question W92)", eventlog.ErrInvalid, what)
	}
	if slices.Equal(events, []string{AnyWebhookEvent}) {
		return nil
	}
	table, seen := WebhookEvents(), map[string]bool{}
	for _, name := range events {
		i := slices.IndexFunc(table, func(e WebhookEvent) bool { return e.Name == name })
		switch {
		case seen[name]:
			return fmt.Errorf("%w: webhook event %q listed twice (open question W92)", eventlog.ErrInvalid, name)
		case name == AnyWebhookEvent:
			return fmt.Errorf("%w: a webhook subscribed to %q and to others too (open question W92)", eventlog.ErrInvalid, name)
		case i < 0:
			return fmt.Errorf("%w: the twin doesn't send the webhook event %q", eventlog.ErrInvalid, name)
		case table[i].Unsubscribable, table[i].AppsOnly, table[i].Organizations && what != orgWebhookKind:
			return fmt.Errorf("%w: %s can't subscribe to the webhook event %q", eventlog.ErrInvalid, what, name)
		}
		seen[name] = true
	}
	return nil
}
