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

// The webhooks are in the rows, and so is what a ping or a redelivery is of: none of these
// tells the domain anything.

func (RepoWebhookCreated) apply(*Domain, eventlog.Event)             {}
func (RepoWebhookEdited) apply(*Domain, eventlog.Event)              {}
func (RepoWebhookDeleted) apply(*Domain, eventlog.Event)             {}
func (RepoWebhookPinged) apply(*Domain, eventlog.Event)              {}
func (RepoWebhookTested) apply(*Domain, eventlog.Event)              {}
func (RepoWebhookRedeliveryRequested) apply(*Domain, eventlog.Event) {}

// CausedBefore refuses a webhook delivery that no event before ev can have
// caused.
func CausedBefore(delivery int64, ev eventlog.Event) error {
	if cause := delivery / ids.ChildrenPerSequence; cause < 1 || cause >= ev.Seq {
		return fmt.Errorf("%w: no event before this one caused webhook delivery %d", eventlog.ErrReference, delivery)
	}
	return nil
}

// OwnWebhook is a repository's or an organisation's own webhook as another of theirs is held
// to it.
type OwnWebhook struct {
	Webhook

	Events []string
}

// Check refuses the webhook beside the others of its repository's or organisation's.
// Documented for a repository's: several can share a configuration only if their events don't
// overlap. Whether an organisation's can is open question W132.
func (h OwnWebhook) Check(ofOrg bool, others []OwnWebhook) error {
	what := "a repository's webhook"
	if ofOrg {
		what = "an organisation's webhook"
	}
	if err := h.check(); err != nil {
		return err
	}
	if err := checkOwnSubscriptions(what, ofOrg, h.Events); err != nil {
		return err
	}
	for _, o := range others {
		if o.sameConfig(h.Webhook) && overlap(o.Events, h.Events) {
			return fmt.Errorf("%w: %s with the same configuration as another and an event in common", eventlog.ErrExists, what)
		}
	}
	if event := full(h.Events, others); event != "" {
		return fmt.Errorf("%w: %w: %s subscribed to %q, as %d others are", eventlog.ErrInvalid, ErrWebhookLimit, what, event, MaxWebhooksPerEvent)
	}
	return nil
}

// full is the first of the events that MaxWebhooksPerEvent others are subscribed to, active or
// not (believed), or empty.
func full(events []string, others []OwnWebhook) string {
	if len(others) < MaxWebhooksPerEvent {
		return ""
	}
	subscribed := map[string]int{}
	for _, o := range others {
		for _, name := range named(o.Events) {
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
func checkOwnSubscriptions(what string, ofOrg bool, events []string) error {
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
		case table[i].Unsubscribable, table[i].AppsOnly, table[i].Organizations && !ofOrg:
			return fmt.Errorf("%w: %s can't subscribe to the webhook event %q", eventlog.ErrInvalid, what, name)
		}
		seen[name] = true
	}
	return nil
}
