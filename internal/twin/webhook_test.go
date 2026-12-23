package twin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

type renderFunc func(p webhook.Payload) (json.RawMessage, string, error)

func (f renderFunc) Render(_ context.Context, _ webhook.World, p webhook.Payload) (json.RawMessage, string, error) {
	return f(p)
}

var errRender = errors.New("no such field")

const hookedApp = `{"actor":"alice","type":"app_registered","payload":{"slug":"bot","name":"Bot","owner":"acme","webhook":{"url":"http://127.0.0.1:1/","content_type":"json"}}}`

func newHooked(t *testing.T, seed string, r webhook.Renderer) (*Twin, error) {
	t.Helper()
	clk, err := clock.NewStep(start(), 0)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := New(Config{Clock: clk, Rand: rng.New(7), Seed: strings.NewReader(seed), Webhooks: r})
	if err == nil {
		t.Cleanup(func() {
			if err := tw.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	return tw, err
}

// TestAPayloadThatFailsBreaksTheTwin, as a failed tick does: a delivery is
// never dropped without a word.
func TestAPayloadThatFailsBreaksTheTwin(t *testing.T) {
	t.Parallel()
	fails := renderFunc(func(webhook.Payload) (json.RawMessage, string, error) { return nil, "", errRender })
	tw, err := newHooked(t, seed, fails)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := tw.Append(strings.NewReader(hookedApp)); !errors.Is(err, ErrBroken) || !errors.Is(err, errRender) {
		t.Errorf("append: %v, want ErrBroken and why", err)
	}
	if _, err := tw.Webhooks(); !errors.Is(err, ErrBroken) {
		t.Errorf("webhooks: %v, want ErrBroken", err)
	}
	loaded := strings.Replace(hookedApp, "{", `{"at":"2026-01-01T00:00:05Z",`, 1)
	past := seed[:strings.LastIndex(strings.TrimSpace(seed), "\n")+1]
	if _, err := newHooked(t, past+loaded, fails); !errors.Is(err, errRender) {
		t.Errorf("load: %v, want the renderer's error", err)
	}
}

// TestAPayloadOverTheCapIsWithheld, naming its size: GitHub doesn't deliver
// one over 25 MB.
func TestAPayloadOverTheCapIsWithheld(t *testing.T) {
	t.Parallel()
	size := 25_000_000
	tw, err := newHooked(t, seed, renderFunc(func(webhook.Payload) (json.RawMessage, string, error) {
		return json.RawMessage(`"` + strings.Repeat("x", size-2) + `"`), "", nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	appendLines(t, tw, hookedApp)
	size++
	appendLines(t, tw, strings.ReplaceAll(hookedApp, `"bot"`, `"bot2"`))
	got, err := tw.Webhooks()
	if err != nil || len(got) != 2 {
		t.Fatalf("%d deliveries, %v; want 2", len(got), err)
	}
	if got[0].State != webhook.Owed || len(got[0].Body) != 25_000_000 {
		t.Errorf("at the cap: %s, %d bytes", got[0].State, len(got[0].Body))
	}
	if d := got[1]; d.State != webhook.Withheld || d.Body != nil || !strings.Contains(d.Reason, "25000001 bytes") {
		t.Errorf("over the cap: %s, %q", d.State, d.Reason)
	}
}
