package orgdomain

import (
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

func (OrgWebhookCreated) apply(*Domain, eventlog.Event)             {}
func (OrgWebhookEdited) apply(*Domain, eventlog.Event)              {}
func (OrgWebhookDeleted) apply(*Domain, eventlog.Event)             {}
func (OrgWebhookPinged) apply(*Domain, eventlog.Event)              {}
func (OrgWebhookRedeliveryRequested) apply(*Domain, eventlog.Event) {}
