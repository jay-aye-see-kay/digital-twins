package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// An organisation's own webhooks (card 263,
// docs/webhooks.md#an-organisations-own-webhooks), as a repository's
// (service_repo_webhook.go) but for whose they are and who may. Believed, from
// GitHub's description: nothing is captured, and what it doesn't say is a 501 by
// name.

// scopeOrgHooks is the one scope every operation needs, to read too
// (documented). The reads name it; the writes check what their rows in the
// operations table accept, which is the same.
const scopeOrgHooks orgdomain.Scope = "admin:org_hook"

// orgWebhooks finds the organisation for its webhooks, or answers why it can't:
// an App needs the permission (installationGate) and to be installed there. A
// person needs to be an owner, with the scope (scope is the check), and is
// answered the operations' own 404 without (W130).
func (s *service) orgWebhooks(ctx context.Context, x *exchange, login string, scope scopeCheck) (orgproj.Org, error) {
	o, err := s.org(ctx, x, auth.ViewerFrom(ctx), login)
	if err != nil {
		return o, err
	}
	if g := x.cred.Installation; g != nil {
		if !strings.EqualFold(g.Org, o.Login) {
			return o, x.notFound()
		}
		return o, nil
	}
	if !o.ViewerIsOwner {
		return o, x.notFound()
	}
	return o, scope(x.notFound)
}

// writesOrgWebhooks is orgWebhooks for a write.
func (s *service) writesOrgWebhooks(ctx context.Context, x *exchange, login string) (orgproj.Org, error) {
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return orgproj.Org{}, err
	}
	return s.orgWebhooks(ctx, x, login, x.requireAccepted)
}

// orgWebhookOf is an organisation's webhook, or the 404.
func (s *service) orgWebhookOf(ctx context.Context, x *exchange, o orgproj.Org, id int64) (orgproj.OwnWebhook, error) {
	h, err := s.reader.OrgWebhook(ctx, o.ID, id)
	if errors.Is(err, orgproj.ErrNotFound) {
		return h, x.notFound()
	}
	if err != nil {
		return h, fmt.Errorf("webhook: %w", err)
	}
	return h, nil
}

// readsOrgWebhook is orgWebhooks for one of them.
func (s *service) readsOrgWebhook(ctx context.Context, x *exchange, login string, id int) (orgproj.Org, orgproj.OwnWebhook, error) {
	o, err := s.orgWebhooks(ctx, x, login, x.scoped(scopeOrgHooks))
	if err != nil {
		return o, orgproj.OwnWebhook{}, err
	}
	h, err := s.orgWebhookOf(ctx, x, o, int64(id))
	return o, h, err
}

// writesOrgWebhook is writesOrgWebhooks for one of them.
func (s *service) writesOrgWebhook(ctx context.Context, x *exchange, login string, id int) (orgproj.Org, orgproj.OwnWebhook, error) {
	o, err := s.writesOrgWebhooks(ctx, x, login)
	if err != nil {
		return o, orgproj.OwnWebhook{}, err
	}
	h, err := s.orgWebhookOf(ctx, x, o, int64(id))
	return o, h, err
}

// orgWebhookObj is an organisation's own webhook: here, and in its ping's payload.
// It has no test_url, as there is no operation to test one.
func (x *exchange) orgWebhookObj(org orgproj.Account, h orgproj.OwnWebhook) *obj {
	return ownWebhookObj("Organization", x.orgAPI(org.Actor)+webhookPath(h.ID), h)
}

// orgWebhookBody is the webhook as an answer.
func (x *exchange) orgWebhookBody(o orgproj.Org, h orgproj.OwnWebhook) (*oas.OrgHook, error) {
	var out oas.OrgHook
	if err := decodeInto(x.orgWebhookObj(o.Account, h), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// orgWebhookRefusals answer the domain refusing an organisation's webhook.
func (x *exchange) orgWebhookRefusals() refusals {
	return x.webhookRefusals("an organisation's webhook with the same config as another and an event in common (open question W132)")
}

// OrgsListWebhooks is GET /orgs/{org}/hooks, in the order they were made
// (believed).
func (s *service) OrgsListWebhooks(ctx context.Context, params oas.OrgsListWebhooksParams) (oas.OrgsListWebhooksRes, error) {
	x := exchangeFrom(ctx)
	o, err := s.orgWebhooks(ctx, x, params.Org, x.scoped(scopeOrgHooks))
	if err != nil {
		return nil, err
	}
	all, err := s.reader.OrgWebhooks(ctx, o.ID)
	if err != nil {
		return nil, fmt.Errorf("webhooks: %w", err)
	}
	page, err := paged(x, all, params.PerPage.Value, params.Page.Value, fmt.Sprintf("/organizations/%d/hooks", o.ID))
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, len(page))
	for i, h := range page {
		objs[i] = x.orgWebhookObj(o.Account, h)
	}
	out, err := decodeAll[oas.OrgHook](objs)
	if err != nil {
		return nil, err
	}
	return &oas.OrgsListWebhooksOKHeaders{Response: out}, nil
}

// OrgsGetWebhook is GET /orgs/{org}/hooks/{hook_id}.
func (s *service) OrgsGetWebhook(ctx context.Context, params oas.OrgsGetWebhookParams) (oas.OrgsGetWebhookRes, error) {
	x := exchangeFrom(ctx)
	o, h, err := s.readsOrgWebhook(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	return x.orgWebhookBody(o, h)
}

// OrgsGetWebhookConfigForOrg is GET /orgs/{org}/hooks/{hook_id}/config.
func (s *service) OrgsGetWebhookConfigForOrg(ctx context.Context, params oas.OrgsGetWebhookConfigForOrgParams) (*oas.WebhookConfig, error) {
	x := exchangeFrom(ctx)
	_, h, err := s.readsOrgWebhook(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	return webhookConfigBody(h.Webhook)
}

// OrgsCreateWebhook is POST /orgs/{org}/hooks: 201 with the webhook, which is sent
// a ping.
func (s *service) OrgsCreateWebhook(ctx context.Context, req *oas.OrgsCreateWebhookReq, params oas.OrgsCreateWebhookParams) (oas.OrgsCreateWebhookRes, error) {
	x := exchangeFrom(ctx)
	o, err := s.writesOrgWebhooks(ctx, x, params.Org)
	if err != nil {
		return nil, err
	}
	c := req.Config
	switch {
	case req.Name != webhookName:
		return nil, x.misnamedWebhook()
	case c.Username.Set, c.Password.Set:
		return nil, x.unrecorded("a webhook's config with a username or a password (open question W131)")()
	}
	h, err := x.configured(newWebhook(), oas.WebhookConfig{URL: oas.NewOptWebhookConfigURL(c.URL), ContentType: c.ContentType, Secret: c.Secret, InsecureSsl: c.InsecureSsl})
	if err != nil {
		return nil, err
	}
	if req.Active.Set {
		h.Active = &req.Active.Value
	}
	ev, err := s.commandEvent(x, auth.ViewerFrom(ctx), orgdomain.OrgWebhookCreated{Org: o.Login, Webhook: h, Events: newWebhookEvents(req.Events)}, x.orgWebhookRefusals())
	if err != nil {
		return nil, err
	}
	made, err := s.orgWebhookOf(ctx, x, o, orgdomain.OrgWebhookID(ev.Seq))
	if err != nil {
		return nil, err
	}
	out, err := x.orgWebhookBody(o, made)
	if err != nil {
		return nil, err
	}
	return &oas.OrgHookHeaders{Location: oas.NewOptString(out.URL), Response: *out}, nil
}

// editOrgWebhook appends the change of a webhook and reads it back.
func (s *service) editOrgWebhook(ctx context.Context, x *exchange, o orgproj.Org, id int64, h orgdomain.Webhook, events []string) (orgproj.OwnWebhook, error) {
	p := orgdomain.OrgWebhookEdited{Org: o.Login, ID: id, Webhook: h, Events: events}
	if err := s.command(x, auth.ViewerFrom(ctx), p, x.orgWebhookRefusals()); err != nil {
		return orgproj.OwnWebhook{}, err
	}
	return s.orgWebhookOf(ctx, x, o, id)
}

// OrgsUpdateWebhook is PATCH /orgs/{org}/hooks/{hook_id}: as ReposUpdateWebhook,
// without its add_events and remove_events.
func (s *service) OrgsUpdateWebhook(ctx context.Context, body oas.OptOrgsUpdateWebhookReq, params oas.OrgsUpdateWebhookParams) (oas.OrgsUpdateWebhookRes, error) {
	x := exchangeFrom(ctx)
	o, was, err := s.writesOrgWebhook(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	req := body.Value
	if req.Name.Set && req.Name.Value != webhookName {
		return nil, x.misnamedWebhook()
	}
	if !req.Config.Set && !req.Active.Set && req.Events == nil {
		return nil, x.idleWebhookChange()
	}
	h, events := asSet(was), was.Events
	if req.Config.Set {
		c := req.Config.Value
		if h, err = x.reconfigured(h, oas.WebhookConfig{URL: oas.NewOptWebhookConfigURL(c.URL), ContentType: c.ContentType, Secret: c.Secret, InsecureSsl: c.InsecureSsl}); err != nil {
			return nil, err
		}
	}
	if req.Active.Set {
		h.Active = &req.Active.Value
	}
	if req.Events != nil {
		events = req.Events
	}
	is, err := s.editOrgWebhook(ctx, x, o, was.ID, h, events)
	if err != nil {
		return nil, err
	}
	return x.orgWebhookBody(o, is)
}

// OrgsUpdateWebhookConfigForOrg is PATCH /orgs/{org}/hooks/{hook_id}/config: the
// settings given change, and the answer is all of them.
func (s *service) OrgsUpdateWebhookConfigForOrg(ctx context.Context, req oas.OptOrgsUpdateWebhookConfigForOrgReq, params oas.OrgsUpdateWebhookConfigForOrgParams) (*oas.WebhookConfig, error) {
	x := exchangeFrom(ctx)
	o, was, err := s.writesOrgWebhook(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	h, err := x.partlyConfigured(asSet(was), oas.WebhookConfig(req.Value))
	if err != nil {
		return nil, err
	}
	is, err := s.editOrgWebhook(ctx, x, o, was.ID, h, was.Events)
	if err != nil {
		return nil, err
	}
	return webhookConfigBody(is.Webhook)
}

// OrgsDeleteWebhook is DELETE /orgs/{org}/hooks/{hook_id}: 204.
func (s *service) OrgsDeleteWebhook(ctx context.Context, params oas.OrgsDeleteWebhookParams) (oas.OrgsDeleteWebhookRes, error) {
	x := exchangeFrom(ctx)
	o, h, err := s.writesOrgWebhook(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, auth.ViewerFrom(ctx), orgdomain.OrgWebhookDeleted{Org: o.Login, ID: h.ID}, x.orgWebhookRefusals()); err != nil {
		return nil, err
	}
	return &oas.OrgsDeleteWebhookNoContent{}, nil
}

// OrgsPingWebhook is POST /orgs/{org}/hooks/{hook_id}/pings: 204, and a ping.
func (s *service) OrgsPingWebhook(ctx context.Context, params oas.OrgsPingWebhookParams) (oas.OrgsPingWebhookRes, error) {
	x := exchangeFrom(ctx)
	o, h, err := s.writesOrgWebhook(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	if !h.Active {
		return nil, x.inactivePinged()
	}
	if err := s.command(x, auth.ViewerFrom(ctx), orgdomain.OrgWebhookPinged{Org: o.Login, ID: h.ID}, x.orgWebhookRefusals()); err != nil {
		return nil, err
	}
	return &oas.OrgsPingWebhookNoContent{}, nil
}

// orgWebhookDeliveries are the deliveries of an organisation's webhook, for a read.
func (s *service) orgWebhookDeliveries(ctx context.Context, x *exchange, login string, id int) (orgproj.Org, []webhook.Delivery, error) {
	o, h, err := s.readsOrgWebhook(ctx, x, login, id)
	if err != nil {
		return o, nil, err
	}
	all, err := s.deliveriesOf(x, h.ID)
	return o, all, err
}

// OrgsListWebhookDeliveries is GET /orgs/{org}/hooks/{hook_id}/deliveries.
func (s *service) OrgsListWebhookDeliveries(ctx context.Context, params oas.OrgsListWebhookDeliveriesParams) (oas.OrgsListWebhookDeliveriesRes, error) {
	x := exchangeFrom(ctx)
	o, all, err := s.orgWebhookDeliveries(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/organizations/%d%s/deliveries", o.ID, webhookPath(int64(params.HookID)))
	items, err := s.deliveryPage(x, all, path, params.PerPage.Value, params.Cursor.Value, params.Status.Value)
	if err != nil {
		return nil, err
	}
	return new(oas.OrgsListWebhookDeliveriesOKApplicationJSON(items)), nil
}

// OrgsGetWebhookDelivery is GET
// /orgs/{org}/hooks/{hook_id}/deliveries/{delivery_id}.
func (s *service) OrgsGetWebhookDelivery(ctx context.Context, params oas.OrgsGetWebhookDeliveryParams) (oas.OrgsGetWebhookDeliveryRes, error) {
	x := exchangeFrom(ctx)
	_, all, err := s.orgWebhookDeliveries(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	return s.wholeDelivery(x, all, params.DeliveryID)
}

// OrgsRedeliverWebhookDelivery is POST
// /orgs/{org}/hooks/{hook_id}/deliveries/{delivery_id}/attempts: a new delivery of
// the same event, which the twin's usual driver sends.
func (s *service) OrgsRedeliverWebhookDelivery(ctx context.Context, params oas.OrgsRedeliverWebhookDeliveryParams) (oas.OrgsRedeliverWebhookDeliveryRes, error) {
	x := exchangeFrom(ctx)
	o, h, err := s.writesOrgWebhook(ctx, x, params.Org, params.HookID)
	if err != nil {
		return nil, err
	}
	if _, err := s.deliveriesOf(x, h.ID); err != nil {
		return nil, err
	}
	p := orgdomain.OrgWebhookRedeliveryRequested{Org: o.Login, ID: h.ID, Delivery: int64(params.DeliveryID)}
	if err := s.command(x, auth.ViewerFrom(ctx), p, x.redeliveryRefusals()); err != nil {
		return nil, err
	}
	return &oas.Accepted{}, nil
}
