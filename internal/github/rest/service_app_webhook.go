package rest

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// An App's webhook configuration (card 181, docs/webhooks.md#configuration),
// with the App's JWT. Believed: GitHub's description gives each operation its
// 200 and nothing else, so what it doesn't say is a 501 by name.

// insecure_ssl as GitHub sends it, a string (the description's example),
// though it takes a number too.
const (
	sslVerified = "0"
	sslInsecure = "1"
)

// theConfiguration is what these operations ask for.
const theConfiguration = "the webhook configuration"

// appWebhook is the App's webhook, or for an App without one the 501 of what was
// asked for (open question W15).
func (s *service) appWebhook(ctx context.Context, x *exchange, a orgproj.App, what string) (orgproj.Webhook, error) {
	h, err := s.reader.AppWebhook(ctx, a.Slug)
	if errors.Is(err, orgproj.ErrNotFound) {
		return h, x.unrecorded(what + " of an App with no webhook")()
	}
	if err != nil {
		return h, fmt.Errorf("webhook: %w", err)
	}
	return h, nil
}

func (s *service) webhookConfig(ctx context.Context, x *exchange, a orgproj.App) (*oas.WebhookConfig, error) {
	h, err := s.appWebhook(ctx, x, a, theConfiguration)
	if err != nil {
		return nil, err
	}
	return webhookConfigBody(h)
}

func webhookConfigBody(h orgproj.Webhook) (*oas.WebhookConfig, error) {
	var out oas.WebhookConfig
	if err := decodeInto(hookConfigObj(h), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// hookConfigObj is a webhook's configuration as GitHub shows it: here, and in a
// ping's payload.
func hookConfigObj(h orgproj.Webhook) *obj {
	o := newObj().set("url", h.URL).set("content_type", string(h.ContentType))
	if h.Secret != nil { // optional in the schema: left out when there is none
		o.set("secret", orgdomain.HookSecretMask)
	}
	ssl := sslVerified
	if h.InsecureSSL {
		ssl = sslInsecure
	}
	return o.set("insecure_ssl", ssl)
}

// AppsGetWebhookConfigForApp is GET /app/hook/config.
func (s *service) AppsGetWebhookConfigForApp(ctx context.Context) (*oas.WebhookConfig, error) {
	a, err := s.jwtApp(ctx)
	if err != nil {
		return nil, err
	}
	return s.webhookConfig(ctx, exchangeFrom(ctx), a)
}

// AppsUpdateWebhookConfigForApp is PATCH /app/hook/config: the fields given
// change, and the answer is the whole configuration, read back.
func (s *service) AppsUpdateWebhookConfigForApp(ctx context.Context, req *oas.AppsUpdateWebhookConfigForAppReq) (*oas.WebhookConfig, error) {
	x := exchangeFrom(ctx)
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return nil, err
	}
	a, err := s.jwtApp(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.appWebhook(ctx, x, a, theConfiguration); err != nil {
		return nil, err
	}
	p := orgdomain.AppWebhookConfigured{App: a.Slug}
	if req.URL.Set {
		u := (*url.URL)(&req.URL.Value).String()
		p.URL = &u
	}
	if req.ContentType.Set {
		c := orgdomain.HookContentType(req.ContentType.Value)
		p.ContentType = &c
	}
	if req.Secret.Set {
		secret := string(req.Secret.Value)
		p.Secret = &secret
	}
	if req.InsecureSsl.Set {
		insecure, ok := insecureSSL(req.InsecureSsl.Value)
		if !ok {
			return nil, x.unrecorded("a webhook's insecure_ssl other than 0 or 1")()
		}
		p.InsecureSSL = &insecure
	}
	if err := s.command(x, auth.Viewer(a.Slug+orgdomain.BotSuffix), p, refusals{cases: []refusalCase{x.named(eventlog.ErrInvalid)}}); err != nil {
		return nil, err
	}
	return s.webhookConfig(ctx, x, a)
}

// insecureSSL reads GitHub's "string or number"; ok is false for a value it
// doesn't document.
func insecureSSL(v oas.WebhookConfigInsecureSsl) (insecure, ok bool) {
	if v.IsFloat64() {
		return v.Float64 == 1, v.Float64 == 0 || v.Float64 == 1
	}
	return v.String == sslInsecure, v.String == sslVerified || v.String == sslInsecure
}
