package webhook_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// TestQuiet: events are quiet until one gives anyone a webhook, or is about a
// delivery.
func TestQuiet(t *testing.T) {
	t.Parallel()
	events := func(ps ...eventlog.Payload) []eventlog.Event {
		out := make([]eventlog.Event, len(ps))
		for i, p := range ps {
			out[i] = eventlog.Event{Seq: int64(i + 1), Actor: "alice", Payload: p}
		}
		return out
	}
	hook := &orgdomain.Webhook{URL: "http://127.0.0.1:9/hook"}
	for name, tc := range map[string]struct {
		events []eventlog.Event
		want   bool
	}{
		"none":                          {nil, true},
		"a user and an App without one": {events(orgdomain.UserCreated{Login: "alice"}, orgdomain.AppRegistered{Slug: "quiet"}), true},
		"an App with a webhook":         {events(orgdomain.UserCreated{Login: "alice"}, orgdomain.AppRegistered{Slug: "loud", Webhook: hook}), false},
		"a repository's webhook":        {events(orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: *hook}), false},
		"an organisation's webhook":     {events(orgdomain.OrgWebhookCreated{Org: "acme", Webhook: *hook}), false},
		"an attempt":                    {events(hookdomain.DeliveryAttempted{Delivery: 1}), false},
		"a redelivery asked for":        {events(hookdomain.RedeliveryRequested{Delivery: 1}), false},
		"one of a repository's":         {events(orgdomain.RepoWebhookRedeliveryRequested{Repo: "acme/api", ID: 1, Delivery: 1}), false},
	} {
		if got := webhook.Quiet(tc.events); got != tc.want {
			t.Errorf("%s: quiet %v, want %v", name, got, tc.want)
		}
	}
}
