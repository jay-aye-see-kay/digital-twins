package outbox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestConfigNeedsATimeout(t *testing.T) {
	t.Parallel()
	if _, err := New(nil, nil, Config{}); !errors.Is(err, ErrConfig) {
		t.Error(err)
	}
	if _, err := New(nil, nil, Config{Timeout: time.Second}); err != nil {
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
