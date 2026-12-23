package twin

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// TestALoadedAttemptNeedsItsDelivery: a log that says a delivery was attempted
// that there is none of, or that couldn't be made, doesn't load, and says which.
func TestALoadedAttemptNeedsItsDelivery(t *testing.T) {
	t.Parallel()
	past := seed[:strings.LastIndex(strings.TrimSpace(seed), "\n")+1]
	registered := int64(strings.Count(past, "\n")) + 1
	app := strings.Replace(hookedApp, "{", `{"at":"2026-01-01T00:00:05Z",`, 1) + "\n"
	attempt := func(delivery int64) string {
		return fmt.Sprintf(`{"at":"2026-01-01T00:00:06Z","actor":"twin","type":"webhook_delivery_attempted","payload":{"delivery":%d,"duration":0}}`, delivery)
	}
	ping, reason := ids.Child(registered, 1), ""
	renders := renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return json.RawMessage(`{}`), reason, nil })
	if tw, err := newHooked(t, past+app+attempt(ping), renders); err != nil {
		t.Errorf("a delivery there is: %v", err)
	} else if got, err := tw.Webhooks(); err != nil || len(got) != 1 || got[0].State != webhook.Attempted || got[0].Attempt == nil {
		t.Errorf("%+v, %v", got, err)
	}
	for name, seed := range map[string]string{
		"another of that event": past + app + attempt(ping+1),
		"of an event with none": past + app + attempt(ids.Child(1, 1)),
		"with no App":           past + attempt(ids.Child(1, 1)),
	} {
		if _, err := newHooked(t, seed, renders); !errors.Is(err, webhook.ErrAttempt) || !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), "names delivery") {
			t.Errorf("%s: %v", name, err)
		}
	}
	reason = "W0"
	if _, err := newHooked(t, past+app+attempt(ping), renders); !errors.Is(err, webhook.ErrAttempt) || !strings.Contains(err.Error(), "can't be made: W0") {
		t.Errorf("a withheld one: %v", err)
	}
}
