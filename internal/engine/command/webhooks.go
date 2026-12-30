package command

import (
	"context"
	"fmt"
	"net"
)

// What the command of a twin with an outbox does for it.

// Origin is where a twin is reached with no request to tell, for the addresses in its
// webhooks: told, if the command was, or the address it listens on, over loopback when that
// is every address. The twin is made once that is known, as it derives webhooks while it
// loads its seed.
func Origin(told string, addr net.Addr) string {
	if told != "" {
		return told
	}
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "http://" + addr.String()
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// KeepDelivering has a twin send its webhooks by itself while its clock runs, as its service
// does (outbox.Outbox.KeepDelivering), until ctx ends or stop is called, which waits for the
// end. What else ends it is reported on failed.
func KeepDelivering(ctx context.Context, deliver func(ctx context.Context) error, failed chan<- error) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := deliver(ctx); err != nil {
			failed <- fmt.Errorf("send webhooks: %w", err)
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
