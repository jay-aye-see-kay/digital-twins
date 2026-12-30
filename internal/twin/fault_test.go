package twin

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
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
		appendLines(t, tw, faultLine(`{"webhook":{"event":"ping"},"effect":"connection_failed"}`)+"\n"+
			`{"actor":"twin","type":"consistency_set","payload":{"webhook_delay":30}}`+"\n"+hookedApp)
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
		appendLines(t, tw, faultLine(`{"webhook":{},"times":1,"effect":"reorder"}`)+"\n"+
			faultLine(`{"webhook":{"event":"installation"},"effect":"delay","seconds":60}`)+"\n"+farApp+"\n"+
			`{"actor":"alice","type":"app_installed","payload":{"app":"far","org":"acme","repository_selection":"all","permissions":{"metadata":"read"}}}`)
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
