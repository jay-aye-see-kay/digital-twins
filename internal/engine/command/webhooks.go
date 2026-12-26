package command

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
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

// Sender is a twin that sends what it owes others.
type Sender interface {
	ReadClock() engine.ClockState
	// KeepDelivering is outbox.Outbox.KeepDelivering.
	KeepDelivering(ctx context.Context) error
}

// KeepDelivering has a twin on a wall clock send its webhooks by itself, as its service
// does, until ctx ends or stop is called, which waits for the end. On another clock the
// harness asks for each round, and nothing is started. A twin that breaks ends it and is
// still served, to say so; anything else that ends it is reported on failed.
func KeepDelivering(ctx context.Context, t Sender, failed chan<- error) (stop func()) {
	if t.ReadClock().Mode != clock.Wall {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := t.KeepDelivering(ctx); err != nil && !errors.Is(err, engine.ErrBroken) {
			failed <- fmt.Errorf("send webhooks: %w", err)
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
