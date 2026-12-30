package twintest

import (
	"context"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// KeepDelivering has a twin whose clock runs call Apps' webhooks by itself, as the
// command does, until the test ends or stop is called, which waits for the end.
func KeepDelivering(tb testing.TB, tw *twin.Twin) (stop func()) {
	tb.Helper()
	ctx, cancel := context.WithCancel(tb.Context())
	ended := make(chan error, 1)
	go func() { ended <- tw.KeepDelivering(ctx) }()
	stop = sync.OnceFunc(func() {
		cancel()
		if err := <-ended; err != nil {
			tb.Errorf("the webhook sender ended with %v", err)
		}
	})
	tb.Cleanup(stop)
	return stop
}
