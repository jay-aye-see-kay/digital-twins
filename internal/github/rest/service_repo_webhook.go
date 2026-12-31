package rest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A repository's own webhooks (card 251,
// docs/webhooks.md#a-repositorys-own-webhooks). Believed, from GitHub's
// description: nothing is captured, and what it doesn't say is a 501 by name.

const (
	// scopeReadHooks is the reads' scope beside repo; the writes check what
	// their rows in the operations table accept, write:repo_hook or repo.
	scopeReadHooks orgdomain.Scope = "read:repo_hook"
	// webhookName is the only name a webhook can have (documented).
	webhookName = "web"
)

// readsWebhooks finds the repository for a read of its webhooks, or answers why
// it can't: an App needs the permission (installationGate) and an installation
// that covers it. A person needs to administer it and a scope for it (scope
// is the check), and is answered the operations' own 404 without (W97).
func (s *service) readsWebhooks(ctx context.Context, x *exchange, owner, name string, scope scopeCheck) (orgdb.Repo, error) {
	r, err := s.repo(ctx, x, auth.ViewerFrom(ctx), owner, name)
	if err != nil {
		return orgdb.Repo{}, err
	}
	if x.cred.Installation != nil {
		return r, s.covers(ctx, x, r, x.cred.Installation)
	}
	if !r.Permission.AtLeast(orgdomain.Admin) {
		return orgdb.Repo{}, x.notFound()
	}
	return r, scope(x.notFound)
}

// writesWebhooks is readsWebhooks for a write, whose scopes are its row's in
// the operations table.
func (s *service) writesWebhooks(ctx context.Context, x *exchange, owner, name string) (orgdb.Repo, error) {
	return s.readsWebhooks(ctx, x, owner, name, x.requireAccepted)
}

// webhookOf is a repository's webhook, or the 404.
func (s *service) webhookOf(ctx context.Context, x *exchange, r orgdb.Repo, id int64) (orgdb.OwnWebhook, error) {
	h, err := s.reader.RepoWebhook(ctx, r.ID, id)
	if errors.Is(err, orgdb.ErrNotFound) {
		return h, x.notFound()
	}
	if err != nil {
		return h, fmt.Errorf("webhook: %w", err)
	}
	return h, nil
}

// readsWebhook is readsWebhooks for one of them.
func (s *service) readsWebhook(ctx context.Context, x *exchange, owner, name string, id int) (orgdb.Repo, orgdb.OwnWebhook, error) {
	r, err := s.readsWebhooks(ctx, x, owner, name, x.scoped(scopeRepo, scopeReadHooks))
	if err != nil {
		return r, orgdb.OwnWebhook{}, err
	}
	h, err := s.webhookOf(ctx, x, r, int64(id))
	return r, h, err
}

// writesWebhook is writesWebhooks for one of them.
func (s *service) writesWebhook(ctx context.Context, x *exchange, owner, name string, id int) (orgdb.Repo, orgdb.OwnWebhook, error) {
	r, err := s.writesWebhooks(ctx, x, owner, name)
	if err != nil {
		return r, orgdb.OwnWebhook{}, err
	}
	h, err := s.webhookOf(ctx, x, r, int64(id))
	return r, h, err
}

// repoWebhookObj is a repository's own webhook: here, and in its ping's payload.
// last_response is left out (W91).
func (x *exchange) repoWebhookObj(r orgdb.Repo, h orgdb.OwnWebhook) *obj {
	api := x.repoAPI(r.FullName()) + webhookPath(h.ID)
	return ownWebhookObj("Repository", api, h).set("test_url", api+"/test")
}

// ownWebhookObj is what a repository's and an organisation's webhook have alike.
// api is its URL.
func ownWebhookObj(kind, api string, h orgdb.OwnWebhook) *obj {
	return newObj().
		set("type", kind).set("id", h.ID).set("name", webhookName).set("active", h.Active).
		set("events", h.Events).set("config", hookConfigObj(h.Webhook)).
		set("updated_at", timestamp(h.UpdatedAt)).set("created_at", timestamp(h.CreatedAt)).
		set("url", api).set("ping_url", api+"/pings").set("deliveries_url", api+"/deliveries")
}

func webhookPath(id int64) string { return fmt.Sprintf("/hooks/%d", id) }

// repoWebhookBody is the webhook as an answer.
func (x *exchange) repoWebhookBody(r orgdb.Repo, h orgdb.OwnWebhook) (*oas.Hook, error) {
	var out oas.Hook
	if err := decodeInto(x.repoWebhookObj(r, h), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReposListWebhooks is GET /repos/{owner}/{repo}/hooks, in the order they were
// made (believed).
func (s *service) ReposListWebhooks(ctx context.Context, params oas.ReposListWebhooksParams) (oas.ReposListWebhooksRes, error) {
	x := exchangeFrom(ctx)
	r, err := s.readsWebhooks(ctx, x, params.Owner, params.Repo, x.scoped(scopeRepo, scopeReadHooks))
	if err != nil {
		return nil, err
	}
	all, err := s.reader.RepoWebhooks(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("webhooks: %w", err)
	}
	page, err := paged(x, all, params.PerPage.Value, params.Page.Value, fmt.Sprintf("/repositories/%d/hooks", r.ID))
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, len(page))
	for i, h := range page {
		objs[i] = x.repoWebhookObj(r, h)
	}
	out, err := decodeAll[oas.Hook](objs)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListWebhooksOKHeaders{Response: out}, nil
}

// ReposGetWebhook is GET /repos/{owner}/{repo}/hooks/{hook_id}.
func (s *service) ReposGetWebhook(ctx context.Context, params oas.ReposGetWebhookParams) (oas.ReposGetWebhookRes, error) {
	x := exchangeFrom(ctx)
	r, h, err := s.readsWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	return x.repoWebhookBody(r, h)
}

// ReposGetWebhookConfigForRepo is GET
// /repos/{owner}/{repo}/hooks/{hook_id}/config.
func (s *service) ReposGetWebhookConfigForRepo(ctx context.Context, params oas.ReposGetWebhookConfigForRepoParams) (*oas.WebhookConfig, error) {
	x := exchangeFrom(ctx)
	_, h, err := s.readsWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	return webhookConfigBody(h.Webhook)
}

// configured is a webhook with the settings a body gives changed.
func (x *exchange) configured(h orgdomain.Webhook, c oas.WebhookConfig) (orgdomain.Webhook, error) {
	if c.URL.Set {
		h.URL = (*url.URL)(&c.URL.Value).String()
	}
	if c.ContentType.Set {
		h.ContentType = orgdomain.HookContentType(c.ContentType.Value)
	}
	if c.Secret.Set {
		if h.Secret = string(c.Secret.Value); h.Secret == "" { // which the event has for none
			return h, x.unrecorded("a webhook's secret set to empty (open question W92)")()
		}
	}
	if c.InsecureSsl.Set {
		insecure, ok := insecureSSL(c.InsecureSsl.Value)
		if !ok {
			return h, x.unrecorded("a webhook's insecure_ssl other than 0 or 1 (open question W92)")()
		}
		h.InsecureSSL = insecure
	}
	return h, nil
}

// msgWebhookLimit is what GitHub's troubleshooting page says that the error for one webhook
// too many says (docs/webhooks.md, S4).
const msgWebhookLimit = "You cannot have more than 20 webhooks"

// webhookLimit is GitHub's 422 for a webhook subscribed to an event that 20 others are
// (believed: the words are the page's, and what is around them GitHub's usual).
func (x *exchange) webhookLimit() error {
	return x.validationFailed(msgValidationFailed, fieldError{Resource: "Hook", Code: codeCustom, Field: "events", Message: msgWebhookLimit})
}

// webhookRefusals answer the check refusing a webhook: with its own words, as no
// document gives GitHub's, but for one too many; alike is one like another. Who, where and which webhook
// are answered before.
func (x *exchange) webhookRefusals(alike string) refusals {
	return refusals{cases: []refusalCase{
		{err: write.ErrExists, answer: x.unrecorded(alike)},
		{err: orgdomain.ErrWebhookLimit, answer: x.webhookLimit},
		x.named(write.ErrInvalid),
	}}
}

func (x *exchange) repoWebhookRefusals() refusals {
	return x.webhookRefusals("a webhook with the same config as another and an event in common (open question W92)")
}

// What a repository's and an organisation's webhook are refused alike.

func (x *exchange) misnamedWebhook() error {
	return x.unrecorded(fmt.Sprintf("a webhook called other than %q (open question W92)", webhookName))()
}

func (x *exchange) idleWebhookChange() error {
	return x.unrecorded("a change of a webhook that changes nothing (open question W93)")()
}

func (x *exchange) inactivePinged() error {
	return x.unrecorded("a ping of an inactive webhook (open question W95)")()
}

// newWebhook is a webhook with GitHub's documented defaults: its content type is
// form, the certificate checked, and it is active.
func newWebhook() orgdomain.Webhook { return orgdomain.Webhook{ContentType: orgdomain.HookForm} }

// newWebhookEvents are what a new webhook is subscribed to: push, unless told
// (documented).
func newWebhookEvents(told []string) []string {
	if told == nil {
		return []string{orgdomain.DefaultWebhookEvent}
	}
	return told
}

// ReposCreateWebhook is POST /repos/{owner}/{repo}/hooks: 201 with the webhook,
// which is sent a ping.
func (s *service) ReposCreateWebhook(ctx context.Context, req oas.OptNilReposCreateWebhookReq, params oas.ReposCreateWebhookParams) (oas.ReposCreateWebhookRes, error) {
	x := exchangeFrom(ctx)
	r, err := s.writesWebhooks(ctx, x, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	body := req.Value
	switch {
	case body.Name.Set && body.Name.Value != webhookName:
		return nil, x.misnamedWebhook()
	case !body.Config.Value.URL.Set:
		return nil, x.unrecorded("a webhook without a URL (open question W92)")()
	}
	c := body.Config.Value
	h, err := x.configured(newWebhook(), oas.WebhookConfig{URL: c.URL, ContentType: c.ContentType, Secret: c.Secret, InsecureSsl: c.InsecureSsl})
	if err != nil {
		return nil, err
	}
	if body.Active.Set {
		h.Active = &body.Active.Value
	}
	w, err := s.commandWrite(x, auth.ViewerFrom(ctx), orgdomain.RepoWebhookCreated{Repo: r.FullName(), Webhook: h, Events: newWebhookEvents(body.Events)}, x.repoWebhookRefusals())
	if err != nil {
		return nil, err
	}
	made, err := s.webhookOf(ctx, x, r, orgdomain.RepoWebhookID(w.Seq))
	if err != nil {
		return nil, err
	}
	out, err := x.repoWebhookBody(r, made)
	if err != nil {
		return nil, err
	}
	return &oas.HookHeaders{Location: oas.NewOptString(out.URL), Response: *out}, nil
}

// asSet is a webhook as an event would set it up.
func asSet(h orgdb.OwnWebhook) orgdomain.Webhook {
	out := orgdomain.Webhook{URL: h.URL, ContentType: h.ContentType, InsecureSSL: h.InsecureSSL, Active: &h.Active}
	if h.Secret != nil {
		out.Secret = *h.Secret
	}
	return out
}

// editWebhook writes the change of a webhook and reads it back.
func (s *service) editWebhook(ctx context.Context, x *exchange, r orgdb.Repo, id int64, h orgdomain.Webhook, events []string) (orgdb.OwnWebhook, error) {
	p := orgdomain.RepoWebhookEdited{Repo: r.FullName(), ID: id, Webhook: h, Events: events}
	if err := s.command(x, auth.ViewerFrom(ctx), p, x.repoWebhookRefusals()); err != nil {
		return orgdb.OwnWebhook{}, err
	}
	return s.webhookOf(ctx, x, r, id)
}

// ReposUpdateWebhook is PATCH /repos/{owner}/{repo}/hooks/{hook_id}. A config
// replaces the one there is: documented for the secret, which goes if it isn't
// given again, and refused by name where it matters for the rest (W93).
func (s *service) ReposUpdateWebhook(ctx context.Context, req *oas.ReposUpdateWebhookReq, params oas.ReposUpdateWebhookParams) (oas.ReposUpdateWebhookRes, error) {
	x := exchangeFrom(ctx)
	r, was, err := s.writesWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	h := asSet(was)
	if req.Config.Set {
		if h, err = x.reconfigured(h, req.Config.Value); err != nil {
			return nil, err
		}
	}
	if req.Active.Set {
		h.Active = &req.Active.Value
	}
	events, err := x.resubscribed(was.Events, req)
	if err != nil {
		return nil, err
	}
	if !req.Config.Set && !req.Active.Set && events == nil {
		return nil, x.idleWebhookChange()
	}
	if events == nil {
		events = was.Events
	}
	is, err := s.editWebhook(ctx, x, r, was.ID, h, events)
	if err != nil {
		return nil, err
	}
	return x.repoWebhookBody(r, is)
}

// reconfigured is a webhook whose config is replaced.
func (x *exchange) reconfigured(was orgdomain.Webhook, c oas.WebhookConfig) (orgdomain.Webhook, error) {
	switch {
	case !c.URL.Set,
		!c.ContentType.Set && was.ContentType != orgdomain.HookForm,
		!c.InsecureSsl.Set && was.InsecureSSL:
		return was, x.unrecorded("a webhook's config without its url, or without a content_type or insecure_ssl that isn't the default (open question W93)")()
	}
	was.Secret = ""
	return x.configured(was, c)
}

// partlyConfigured is a webhook with the settings given changed, at least one.
func (x *exchange) partlyConfigured(was orgdomain.Webhook, c oas.WebhookConfig) (orgdomain.Webhook, error) {
	if !c.URL.Set && !c.ContentType.Set && !c.Secret.Set && !c.InsecureSsl.Set {
		return was, x.idleWebhookChange()
	}
	return x.configured(was, c)
}

// resubscribed are a webhook's events as the body has them, nil if it says
// nothing of them.
func (x *exchange) resubscribed(was []string, req *oas.ReposUpdateWebhookReq) ([]string, error) {
	if req.AddEvents == nil && req.RemoveEvents == nil {
		return req.Events, nil
	}
	if req.Events != nil {
		return nil, x.unrecorded("events beside add_events or remove_events (open question W93)")()
	}
	out := slices.DeleteFunc(slices.Clone(was), func(name string) bool { return slices.Contains(req.RemoveEvents, name) })
	for _, name := range req.AddEvents {
		if slices.Contains(req.RemoveEvents, name) {
			return nil, x.unrecorded("an event both added and removed (open question W93)")()
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// ReposUpdateWebhookConfigForRepo is PATCH
// /repos/{owner}/{repo}/hooks/{hook_id}/config: the settings given change, and the
// answer is all of them.
func (s *service) ReposUpdateWebhookConfigForRepo(ctx context.Context, req oas.OptReposUpdateWebhookConfigForRepoReq, params oas.ReposUpdateWebhookConfigForRepoParams) (*oas.WebhookConfig, error) {
	x := exchangeFrom(ctx)
	r, was, err := s.writesWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	c := req.Value
	h, err := x.partlyConfigured(asSet(was), oas.WebhookConfig{URL: c.URL, ContentType: c.ContentType, Secret: c.Secret, InsecureSsl: c.InsecureSsl})
	if err != nil {
		return nil, err
	}
	is, err := s.editWebhook(ctx, x, r, was.ID, h, was.Events)
	if err != nil {
		return nil, err
	}
	return webhookConfigBody(is.Webhook)
}

// ReposDeleteWebhook is DELETE /repos/{owner}/{repo}/hooks/{hook_id}: 204.
func (s *service) ReposDeleteWebhook(ctx context.Context, params oas.ReposDeleteWebhookParams) (oas.ReposDeleteWebhookRes, error) {
	x := exchangeFrom(ctx)
	r, h, err := s.writesWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, auth.ViewerFrom(ctx), orgdomain.RepoWebhookDeleted{Repo: r.FullName(), ID: h.ID}, x.repoWebhookRefusals()); err != nil {
		return nil, err
	}
	return &oas.ReposDeleteWebhookNoContent{}, nil
}

// ReposPingWebhook is POST /repos/{owner}/{repo}/hooks/{hook_id}/pings: 204, and
// a ping.
func (s *service) ReposPingWebhook(ctx context.Context, params oas.ReposPingWebhookParams) (oas.ReposPingWebhookRes, error) {
	x := exchangeFrom(ctx)
	r, h, err := s.writesWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	if !h.Active {
		return nil, x.inactivePinged()
	}
	if err := s.command(x, auth.ViewerFrom(ctx), orgdomain.RepoWebhookPinged{Repo: r.FullName(), ID: h.ID}, x.repoWebhookRefusals()); err != nil {
		return nil, err
	}
	return &oas.ReposPingWebhookNoContent{}, nil
}

// ReposTestPushWebhook is POST /repos/{owner}/{repo}/hooks/{hook_id}/tests: 204, and
// the latest push, if the webhook is subscribed to push. If it isn't, 204 and nothing
// (documented). What the latest push is, and where that isn't known, is
// webhook.TestPush's.
func (s *service) ReposTestPushWebhook(ctx context.Context, params oas.ReposTestPushWebhookParams) (oas.ReposTestPushWebhookRes, error) {
	x := exchangeFrom(ctx)
	r, h, err := s.writesWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	if webhook.Subscribed(h, "push") {
		n, err := webhook.TestPush(ctx, s.pulls, r.FullName(), h)
		if err != nil {
			return nil, fmt.Errorf("webhook: %w", err)
		}
		if n.Withheld != "" {
			return nil, x.notImplemented(n.Withheld)
		}
	}
	if err := s.command(x, auth.ViewerFrom(ctx), orgdomain.RepoWebhookTested{Repo: r.FullName(), ID: h.ID}, x.repoWebhookRefusals()); err != nil {
		return nil, err
	}
	return &oas.ReposTestPushWebhookNoContent{}, nil
}

// repoWebhookDeliveries are the deliveries of a repository's webhook, for a read.
func (s *service) repoWebhookDeliveries(ctx context.Context, x *exchange, owner, name string, id int) (orgdb.Repo, []webhook.Delivery, error) {
	r, h, err := s.readsWebhook(ctx, x, owner, name, id)
	if err != nil {
		return r, nil, err
	}
	all, err := s.deliveriesOf(x, h.ID)
	return r, all, err
}

// ReposListWebhookDeliveries is GET
// /repos/{owner}/{repo}/hooks/{hook_id}/deliveries.
func (s *service) ReposListWebhookDeliveries(ctx context.Context, params oas.ReposListWebhookDeliveriesParams) (oas.ReposListWebhookDeliveriesRes, error) {
	x := exchangeFrom(ctx)
	r, all, err := s.repoWebhookDeliveries(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d%s/deliveries", r.ID, webhookPath(int64(params.HookID)))
	items, err := s.deliveryPage(x, all, path, params.PerPage.Value, params.Cursor.Value, params.Status.Value)
	if err != nil {
		return nil, err
	}
	return new(oas.ReposListWebhookDeliveriesOKApplicationJSON(items)), nil
}

// ReposGetWebhookDelivery is GET
// /repos/{owner}/{repo}/hooks/{hook_id}/deliveries/{delivery_id}.
func (s *service) ReposGetWebhookDelivery(ctx context.Context, params oas.ReposGetWebhookDeliveryParams) (oas.ReposGetWebhookDeliveryRes, error) {
	x := exchangeFrom(ctx)
	_, all, err := s.repoWebhookDeliveries(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	return s.wholeDelivery(x, all, params.DeliveryID)
}

// ReposRedeliverWebhookDelivery is POST
// /repos/{owner}/{repo}/hooks/{hook_id}/deliveries/{delivery_id}/attempts: a new
// delivery of the same event, which the twin's usual driver sends.
func (s *service) ReposRedeliverWebhookDelivery(ctx context.Context, params oas.ReposRedeliverWebhookDeliveryParams) (oas.ReposRedeliverWebhookDeliveryRes, error) {
	x := exchangeFrom(ctx)
	r, h, err := s.writesWebhook(ctx, x, params.Owner, params.Repo, params.HookID)
	if err != nil {
		return nil, err
	}
	all, err := s.deliveriesOf(x, h.ID)
	if err == nil {
		_, err = theDelivery(x, all, params.DeliveryID) // before that the repository is archived
	}
	if err != nil {
		return nil, err
	}
	p := orgdomain.RepoWebhookRedeliveryRequested{Repo: r.FullName(), ID: h.ID, Delivery: int64(params.DeliveryID)}
	refused := x.redeliveryRefusals()
	refused.cases = append(refused.cases, x.named(orgdomain.ErrWebhookArchived))
	if err := s.command(x, auth.ViewerFrom(ctx), p, refused); err != nil {
		return nil, err
	}
	return &oas.Accepted{}, nil
}
