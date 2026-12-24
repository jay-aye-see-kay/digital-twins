package orgdomain

import (
	"fmt"
	"net/url"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Event types for an App's webhook (docs/webhooks.md#configuration).
const (
	TypeAppWebhookConfigured eventlog.Type = "app_webhook_configured" //nolint:gosec // G101: an event type, not a credential
	TypeAppWebhookChanged    eventlog.Type = "app_webhook_changed"    //nolint:gosec // G101: an event type, not a credential
)

func appWebhookPayloads() []eventlog.Payload {
	return []eventlog.Payload{AppWebhookConfigured{}, AppWebhookChanged{}}
}

// HookContentType is how a webhook's payloads are sent.
type HookContentType string

// GitHub's content types.
const (
	HookJSON HookContentType = "json"
	HookForm HookContentType = "form"
)

// HookSecretMask is what a webhook's secret reads as over the API.
const HookSecretMask = "********"

// AppWebhookID is the database ID of the webhook of the App registered at
// sequence seq: a child of it, so a hook's ID is never its App's.
func AppWebhookID(seq int64) int64 { return ids.Child(seq, 1) }

// Webhook is how a webhook is set up: an App's, or one of a repository's or an
// organisation's own (RepoWebhookCreated, OrgWebhookCreated). An App is registered with one or none, and can
// deactivate it but not delete it.
type Webhook struct {
	// URL is where deliveries go: http or https. GitHub refuses localhost; the
	// twin takes it, as a consumer under test is there.
	URL string `json:"url"`
	// ContentType is always told: GitHub's default is form, which few expect.
	ContentType HookContentType `json:"content_type"`
	// Secret signs the deliveries; "" is none, and they are unsigned.
	Secret string `json:"secret,omitempty"`
	// InsecureSSL skips checking the URL's certificate (GitHub's
	// insecure_ssl "1"; its default is "0").
	InsecureSSL bool `json:"insecure_ssl,omitempty"`
	// Active is true unless told (documented: a manifest's
	// hook_attributes.active "defaults to true").
	Active *bool `json:"active,omitempty"`
}

// IsActive reports whether the webhook is registered active.
func (h Webhook) IsActive() bool { return h.Active == nil || *h.Active }

func (h Webhook) check() error {
	if h.Secret == "" { // none
		return checkHook(&h.URL, &h.ContentType, nil)
	}
	return checkHook(&h.URL, &h.ContentType, &h.Secret)
}

// checkHook refuses a webhook's settings, each nil when not given.
func checkHook(target *string, contentType *HookContentType, secret *string) error {
	if target != nil {
		if u, err := url.Parse(*target); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return fmt.Errorf("%w: a webhook's URL is an http(s) URL, not %q", eventlog.ErrInvalid, *target)
		}
	}
	if contentType != nil && *contentType != HookJSON && *contentType != HookForm {
		return fmt.Errorf("%w: a webhook's content type is json or form, not %q", eventlog.ErrInvalid, *contentType)
	}
	if secret != nil {
		switch *secret {
		case "":
			return fmt.Errorf("%w: a webhook's secret set to empty: GitHub doesn't document what it does", eventlog.ErrInvalid)
		case HookSecretMask:
			return fmt.Errorf("%w: a webhook's secret set to the mask it reads as: GitHub doesn't document whether that keeps it", eventlog.ErrInvalid)
		}
	}
	return nil
}

// AppWebhookConfigured is an App changing its webhook's configuration with its
// JWT (PATCH /app/hook/config), as its bot: the fields given, at least one.
type AppWebhookConfigured struct {
	App         string           `json:"app"`
	URL         *string          `json:"url,omitempty"`
	ContentType *HookContentType `json:"content_type,omitempty"`
	Secret      *string          `json:"secret,omitempty"`
	InsecureSSL *bool            `json:"insecure_ssl,omitempty"`
}

// EventType implements eventlog.Payload.
func (AppWebhookConfigured) EventType() eventlog.Type { return TypeAppWebhookConfigured }

func (p AppWebhookConfigured) check(d *Domain, ev eventlog.Event) error {
	a, err := d.registeredApp(p.App)
	if err != nil {
		return err
	}
	if fold(ev.Actor) != fold(a.slug+BotSuffix) {
		return fmt.Errorf("%w: %q can't configure %s's webhook: the App does, as %s", eventlog.ErrNotAllowed, ev.Actor, a.slug, a.slug+BotSuffix)
	}
	if ev.Installation != 0 {
		return fmt.Errorf("%w: an App configures its webhook as itself, not through an installation", eventlog.ErrNotAllowed)
	}
	if err := a.requireWebhook(); err != nil {
		return err
	}
	if p.URL == nil && p.ContentType == nil && p.Secret == nil && p.InsecureSSL == nil {
		return fmt.Errorf("%w: a webhook's configuration changes something", eventlog.ErrInvalid)
	}
	return checkHook(p.URL, p.ContentType, p.Secret)
}

// apply records nothing: no rule of the domain reads the configuration.
func (AppWebhookConfigured) apply(*Domain, eventlog.Event) {}

// AppWebhookChanged is the App's owner changing, from its settings page (no
// API does), whether its webhook is active and which events it is subscribed
// to: the fields given, at least one. Events replaces them all; an empty list
// is none.
type AppWebhookChanged struct {
	App    string   `json:"app"`
	Active *bool    `json:"active,omitempty"`
	Events []string `json:"events,omitzero"`
}

// EventType implements eventlog.Payload.
func (AppWebhookChanged) EventType() eventlog.Type { return TypeAppWebhookChanged }

func (p AppWebhookChanged) check(d *Domain, ev eventlog.Event) error {
	a, err := d.ownedApp(p.App, ev)
	if err != nil {
		return err
	}
	if err := a.requireWebhook(); err != nil {
		return err
	}
	if p.Active == nil && p.Events == nil {
		return fmt.Errorf("%w: a change to a webhook changes something", eventlog.ErrInvalid)
	}
	return checkSubscriptions(p.Events, a.permissions)
}

func (p AppWebhookChanged) apply(d *Domain, _ eventlog.Event) {
	if p.Events != nil {
		d.apps[fold(p.App)].subscribed = slices.Clone(p.Events)
	}
}

// checkWebhook refuses the webhook and events an App is registered with.
func (p AppRegistered) checkWebhook() error {
	if p.Webhook == nil {
		if len(p.Events) > 0 {
			return fmt.Errorf("%w: %s subscribes to webhook events but has no webhook", eventlog.ErrInvalid, p.Slug)
		}
		return nil
	}
	if err := p.Webhook.check(); err != nil {
		return err
	}
	return checkSubscriptions(p.Events, p.Permissions)
}

// requireWebhook refuses an App with no webhook. GitHub's settings page can
// give it one; the twin takes one only with app_registered.
func (a *app) requireWebhook() error {
	if !a.hasWebhook {
		return fmt.Errorf("%w: %s has no webhook, which only app_registered gives", eventlog.ErrReference, a.slug)
	}
	return nil
}
