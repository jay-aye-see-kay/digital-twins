package outbox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
)

func TestConfigNeedsATimeout(t *testing.T) {
	t.Parallel()
	clk, err := clock.NewManual(time.Unix(0, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	for name, cfg := range map[string]Config{"no timeout": {Clock: clk}, "no clock": {Timeout: time.Second}} {
		if _, err := New(nil, cfg); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := New(nil, Config{Clock: clk, Timeout: time.Second}); err != nil {
		t.Error(err)
	}
}

// Go adds a User-Agent of its own to a request that has none.
func TestSendAddsNoUserAgent(t *testing.T) {
	t.Parallel()
	got := make(chan http.Header, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.Header }))
	defer srv.Close()
	if _, err := NewSender(nil).Send(context.Background(), Call{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if ua, ok := (<-got)["User-Agent"]; ok {
		t.Errorf("User-Agent: %q", ua)
	}
}
