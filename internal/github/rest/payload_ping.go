package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// pingPayload is a new App's hook, as the App reads it. The hook was made with
// the App and hasn't changed, so its times are the App's.
//
// zen is GitHub's random choice. A payload is a function of the log, so it is
// picked by the event's sequence and draws nothing.
func pingPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	a, err := s.reader.AppByID(ctx, p.App.AppID)
	if err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	phrases := zenPhrases()
	return newObj().
		set("zen", phrases[p.Seq%int64(len(phrases))]).
		set("hook_id", p.App.Hook.ID).
		set("hook", newObj().
			set("type", "App").set("id", p.App.Hook.ID).set("name", "web").set("active", p.App.Hook.Active).
			set("events", a.Events).set("config", hookConfigObj(p.App.Hook)).
			set("updated_at", timestamp(a.CreatedAt)).set("created_at", timestamp(a.CreatedAt)).
			set("app_id", a.ID).set("deliveries_url", x.api+deliveriesPath)), nil
}
