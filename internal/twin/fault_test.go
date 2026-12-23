package twin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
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
		if o := <-waiting(ctx, tw, WaitOptions{Timeout: time.Hour}); o.err != nil || !o.Settled || o.after != 30*time.Second {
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
		if o := <-waiting(ctx, tw, WaitOptions{Timeout: time.Hour}); !errors.Is(o.err, ErrNeverSettles) || o.after != time.Minute {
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

// TestALoadedDrop: a delivery is dropped as the log is loaded too, where its rule
// has counted it, and a log can't say that it was attempted or asked for again.
func TestALoadedDrop(t *testing.T) {
	t.Parallel()
	past := seed[:strings.LastIndex(strings.TrimSpace(seed), "\n")+1]
	rule := int64(strings.Count(past, "\n")) + 1
	at := func(line string) string {
		return strings.Replace(line, "{", `{"at":"2026-01-01T00:00:05Z",`, 1) + "\n"
	}
	log := past + at(faultLine(`{"webhook":{},"effect":"drop","times":1}`)) + at(hookedApp)
	ping := ids.Child(rule+1, 1)
	renders := renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return json.RawMessage(`{}`), "", nil })
	tw, err := newHooked(t, log, renders)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tw.Webhooks()
	if err != nil || len(got) != 1 || got[0].State != webhook.Dropped || got[0].ID != ping || got[0].Fault == nil || got[0].Fault.ID != rule {
		t.Errorf("%+v, %v", got, err)
	}
	if rules, err := tw.Faults(t.Context()); err != nil || len(rules) != 1 || rules[0].Matched != 1 || rules[0].Fired != 1 {
		t.Errorf("%+v, %v", rules, err)
	}
	for line, want := range map[string]error{
		fmt.Sprintf(`{"actor":"twin","type":"webhook_delivery_attempted","payload":{"delivery":%d,"duration":0}}`, ping): webhook.ErrAttempt,
		fmt.Sprintf(`{"actor":"bot[bot]","type":"webhook_redelivery_requested","payload":{"delivery":%d}}`, ping):        webhook.ErrRedelivery,
	} {
		if _, err := newHooked(t, log+at(line), renders); !errors.Is(err, want) || !strings.Contains(err.Error(), "dropped") {
			t.Errorf("%s: %v", line, err)
		}
	}
}
