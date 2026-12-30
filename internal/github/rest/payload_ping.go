package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// pingPayload is a new App's hook, as the App reads it, or a repository's or an
// organisation's own webhook as its GET has it. An App's was made with the App and hasn't changed, so
// its times are the App's.
//
// zen is GitHub's random choice. A payload is a function of the write, so it is picked by the
// event's sequence and draws nothing.
func pingPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	phrases := zenPhrases()
	o := newObj().set("zen", phrases[p.Seq%int64(len(phrases))]).set("hook_id", p.To.Hook.ID)
	about, own := p.About.(webhook.AboutOwnWebhook)
	if own && p.To.OrgID != 0 {
		org, err := s.reader.Owner(ctx, p.Org)
		if err != nil {
			return nil, fmt.Errorf("ping: %w", err)
		}
		return o.set("hook", x.orgWebhookObj(org, about.Webhook)), nil
	}
	if own {
		r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
		if err != nil {
			return nil, fmt.Errorf("ping: %w", err)
		}
		return o.set("hook", x.repoWebhookObj(r, about.Webhook)), nil
	}
	a, err := s.reader.AppByID(ctx, p.To.AppID)
	if err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	return o.
		set("hook", newObj().
			set("type", "App").set("id", p.To.Hook.ID).set("name", "web").set("active", p.To.Hook.Active).
			set("events", a.Events).set("config", hookConfigObj(p.To.Hook)).
			set("updated_at", timestamp(a.CreatedAt)).set("created_at", timestamp(a.CreatedAt)).
			set("app_id", a.ID).set("deliveries_url", x.api+deliveriesPath)), nil
}
