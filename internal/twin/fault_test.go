package twin

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/hooks"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestDelayedOnAWallClock: a delivery the settings delay is sent as its time
// comes, and settles then. Its connection is scripted to fail, so that nothing
// is sent over a network.
func TestDelayedOnAWallClock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tw := onWall(t)
		ctx, cancel := context.WithCancel(t.Context())
		kept := keeping(ctx, tw)
		tell(t, tw, write.By("twin", faults.FaultScripted{Webhook: &faults.WebhookMatch{Event: "ping"}, Effect: faults.ConnectionFailed}),
			write.By("twin", consistency.ConsistencySet{WebhookDelay: new(30)}),
			write.By("alice", orgdomain.AppRegistered{Slug: "bot", Name: "Bot", Owner: "acme", Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:1/", ContentType: orgdomain.HookJSON}}))
		if o := <-waiting(ctx, tw, time.Hour); o.err != nil || !o.Settled || o.after != 30*time.Second {
			t.Errorf("%+v", o)
		}
		if got, err := tw.Outbox().ReadDeliveries(); err != nil || len(got) != 1 || got[0].Attempt == nil || got[0].Attempt.StatusCode != hooks.CodeNoConnection || !got[0].Attempt.At.Equal(got[0].Due) {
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
		// At once, or the sender could take the ping before there is one to swap it with.
		if _, _, err := tw.Do(write.By("twin", faults.FaultScripted{Webhook: &faults.WebhookMatch{}, Times: new(1), Effect: faults.Reorder}),
			write.By("twin", faults.FaultScripted{Webhook: &faults.WebhookMatch{Event: "installation"}, Effect: faults.Delay, Seconds: 60}),
			write.By("alice", orgdomain.AppRegistered{Slug: "far", Name: "Far", Owner: "acme", Webhook: &orgdomain.Webhook{URL: "http://203.0.113.1/", ContentType: orgdomain.HookJSON}}),
			write.By("alice", orgdomain.AppInstalled{App: "far", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}})); err != nil {
			t.Fatal(err)
		}
		if o := <-waiting(ctx, tw, time.Hour); !errors.Is(o.err, outbox.ErrNeverSettles) || o.after != time.Minute {
			t.Errorf("%+v", o)
		}
		synctest.Wait()
		if got, err := tw.Outbox().ReadDeliveries(); err != nil || len(got) != 2 || got[0].State != webhook.Blocked || got[1].State != webhook.Blocked {
			t.Errorf("%+v, %v", got, err)
		}
		cancel()
		if err := <-kept; err != nil {
			t.Error(err)
		}
	})
}
