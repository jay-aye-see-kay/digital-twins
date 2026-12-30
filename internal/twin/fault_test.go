package twin

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

func faultLine(rule string) string {
	return `{"actor":"twin","type":"fault_scripted","payload":` + rule + `}`
}

// TestDelayedOnAWallClock: a delivery the settings delay is sent as its time
// comes, and settles then. Its connection is scripted to fail, so that nothing
// is sent over a network.
func TestDelayedOnAWallClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		appendLines(t, tw, []eventlog.Draft{
			eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Webhook: &faultdomain.WebhookMatch{Event: "ping"}, Effect: faultdomain.ConnectionFailed}}),
			eventlog.By("twin", consistdomain.ConsistencySet{WebhookDelay: new(30)}),
			eventlog.By("alice", orgdomain.AppRegistered{Slug: "bot", Name: "Bot", Owner: "acme", Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:1/", ContentType: orgdomain.HookJSON}}),
		})
		if o := <-waiting(ctx, tw, time.Hour); o.err != nil || !o.Settled || o.after != 30*time.Second {
			t.Errorf("%+v", o)
		}
		if got, err := tw.Webhooks(); err != nil || len(got) != 1 || got[0].Attempt == nil || got[0].Attempt.StatusCode != hookdomain.CodeNoConnection || !got[0].Attempt.At.Equal(got[0].Due) {
			t.Errorf("%+v, %v", got, err)
		}
		cancel()
		if err := <-kept; err != nil {
			t.Error(err)
		}
	})
}

// TestReorderedOnAWallClock: the sender sleeps while a reordered delivery, which
// is due, waits for one that isn't. One that didn't sleep would never let the
// bubble's time pass.
func TestReorderedOnAWallClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		appendLines(t, tw, []eventlog.Draft{
			eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Webhook: &faultdomain.WebhookMatch{}, Window: rules.Window{Times: new(1)}, Effect: faultdomain.Reorder}}),
			eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Webhook: &faultdomain.WebhookMatch{Event: "installation"}, Effect: faultdomain.Delay, Seconds: 60}}),
			eventlog.By("alice", orgdomain.AppRegistered{Slug: "far", Name: "Far", Owner: "acme", Webhook: &orgdomain.Webhook{URL: "http://203.0.113.1/", ContentType: orgdomain.HookJSON}}),
			eventlog.By("alice", orgdomain.AppInstalled{App: "far", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}}),
		})
		if o := <-waiting(ctx, tw, time.Hour); !errors.Is(o.err, ErrNeverSettles) || o.after != time.Minute {
			t.Errorf("%+v", o)
		}
		synctest.Wait()
		if got, err := tw.Webhooks(); err != nil || len(got) != 2 || got[0].State != webhook.Blocked || got[1].State != webhook.Blocked {
			t.Errorf("%+v, %v", got, err)
		}
		cancel()
		if err := <-kept; err != nil {
			t.Error(err)
		}
	})
}
