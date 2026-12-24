package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// An organisation's own webhooks (card 263,
// docs/webhooks.md#an-organisations-own-webhooks): made, changed and removed by
// one of its owners, who can also have one pinged or a delivery of it sent again.
// They follow a repository's (events_repo_webhook.go), which has the rules of a
// webhook itself. They are types of their own, as the owner of one is another
// kind of thing, with other rules on who may.

// The organisation webhook event types.
const (
	TypeOrgWebhookCreated             eventlog.Type = "organization_webhook_created"
	TypeOrgWebhookEdited              eventlog.Type = "organization_webhook_edited"
	TypeOrgWebhookDeleted             eventlog.Type = "organization_webhook_deleted"
	TypeOrgWebhookPinged              eventlog.Type = "organization_webhook_pinged"
	TypeOrgWebhookRedeliveryRequested eventlog.Type = "organization_webhook_redelivery_requested"
)

func orgWebhookPayloads() []eventlog.Payload {
	return []eventlog.Payload{OrgWebhookCreated{}, OrgWebhookEdited{}, OrgWebhookDeleted{}, OrgWebhookPinged{}, OrgWebhookRedeliveryRequested{}}
}

// orgWebhookKind is what its refusals call one.
const orgWebhookKind = "an organisation's webhook"

// OrgWebhookID is the database ID of the organisation webhook made at sequence
// seq: a child, as every webhook's is, so that no two share an ID.
func OrgWebhookID(seq int64) int64 { return ids.Child(seq, 1) }

// OrgWebhookCreated is an owner giving an organisation a webhook.
type OrgWebhookCreated struct {
	Org     string  `json:"org"`
	Webhook Webhook `json:"webhook"`
	// Events are what it is subscribed to, at least one, or AnyWebhookEvent
	// alone.
	Events []string `json:"events"`
}

// OrgWebhookEdited is an owner changing a webhook, which keeps its ID.
type OrgWebhookEdited struct {
	Org string `json:"org"`
	ID  int64  `json:"id"`
	// Webhook and Events are all of it as it stands after, not what changes.
	Webhook Webhook  `json:"webhook"`
	Events  []string `json:"events"`
}

// OrgWebhookDeleted is an owner removing a webhook.
type OrgWebhookDeleted struct {
	Org string `json:"org"`
	ID  int64  `json:"id"`
}

// OrgWebhookPinged is an owner asking for a webhook to be sent a ping.
type OrgWebhookPinged struct {
	Org string `json:"org"`
	ID  int64  `json:"id"`
}

// OrgWebhookRedeliveryRequested is an owner asking for one of a webhook's
// deliveries to be sent again, which makes a new one.
type OrgWebhookRedeliveryRequested struct {
	Org string `json:"org"`
	ID  int64  `json:"id"`
	// Delivery is the ID of the one to send again, itself a redelivery or not.
	// The webhook outbox checks that it is this webhook's.
	Delivery int64 `json:"delivery"`
}

// EventType implements eventlog.Payload.
func (OrgWebhookCreated) EventType() eventlog.Type { return TypeOrgWebhookCreated }

// EventType implements eventlog.Payload.
func (OrgWebhookEdited) EventType() eventlog.Type { return TypeOrgWebhookEdited }

// EventType implements eventlog.Payload.
func (OrgWebhookDeleted) EventType() eventlog.Type { return TypeOrgWebhookDeleted }

// EventType implements eventlog.Payload.
func (OrgWebhookPinged) EventType() eventlog.Type { return TypeOrgWebhookPinged }

// EventType implements eventlog.Payload.
func (OrgWebhookRedeliveryRequested) EventType() eventlog.Type {
	return TypeOrgWebhookRedeliveryRequested
}

// Unscheduled implements eventlog.Unscheduled, as for a repository's.
func (OrgWebhookRedeliveryRequested) Unscheduled() {}

func (p OrgWebhookCreated) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOrgWebhooks(p.Org, ev)
	if err != nil {
		return err
	}
	return o.webhooks.check(orgWebhookKind, 0, p.Webhook, p.Events)
}

func (p OrgWebhookCreated) apply(d *Domain, ev eventlog.Event) {
	d.orgs[fold(p.Org)].webhooks.set(OrgWebhookID(ev.Seq), p.Webhook, p.Events)
}

func (p OrgWebhookEdited) check(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOrgWebhook(p.Org, p.ID, ev)
	if err != nil {
		return err
	}
	return o.webhooks.check(orgWebhookKind, p.ID, p.Webhook, p.Events)
}

func (p OrgWebhookEdited) apply(d *Domain, _ eventlog.Event) {
	d.orgs[fold(p.Org)].webhooks.set(p.ID, p.Webhook, p.Events)
}

func (p OrgWebhookDeleted) check(d *Domain, ev eventlog.Event) error {
	_, err := d.requireOrgWebhook(p.Org, p.ID, ev)
	return err
}

func (p OrgWebhookDeleted) apply(d *Domain, _ eventlog.Event) {
	delete(d.orgs[fold(p.Org)].webhooks, p.ID)
}

func (p OrgWebhookPinged) check(d *Domain, ev eventlog.Event) error {
	_, err := d.requireOrgWebhook(p.Org, p.ID, ev)
	return err
}

// apply records nothing: no rule of the domain reads a ping.
func (OrgWebhookPinged) apply(*Domain, eventlog.Event) {}

func (p OrgWebhookRedeliveryRequested) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.requireOrgWebhook(p.Org, p.ID, ev); err != nil {
		return err
	}
	return CausedBefore(p.Delivery, ev)
}

// apply records nothing: the webhook outbox makes the delivery.
func (OrgWebhookRedeliveryRequested) apply(*Domain, eventlog.Event) {}

// requireOrgWebhooks returns the organisation, if ev's actor may change its
// webhooks: an owner (documented), or an App whose installation there has
// organization_hooks: write (believed).
func (d *Domain) requireOrgWebhooks(orgLogin string, ev eventlog.Event) (*org, error) {
	if !d.isBot(ev.Actor) {
		return d.requireOwner(orgLogin, ev)
	}
	o, err := d.org(orgLogin)
	if err != nil {
		return nil, err
	}
	if LevelRank(d.OrgGrant(ev, orgLogin, "organization_hooks")) < LevelRank("write") {
		return nil, fmt.Errorf("%w: %q has no organization_hooks: write on %s", eventlog.ErrNotAllowed, ev.Actor, o.login)
	}
	return o, nil
}

// requireOrgWebhook is requireOrgWebhooks for the webhook with the ID.
func (d *Domain) requireOrgWebhook(orgLogin string, id int64, ev eventlog.Event) (*org, error) {
	o, err := d.requireOrgWebhooks(orgLogin, ev)
	if err != nil {
		return nil, err
	}
	if _, ok := o.webhooks[id]; !ok {
		return nil, fmt.Errorf("%w: webhook %d of %s", eventlog.ErrReference, id, o.login)
	}
	return o, nil
}
