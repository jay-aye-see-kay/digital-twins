package command_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
)

func TestOrigin(t *testing.T) {
	t.Parallel()
	for listening, want := range map[string]string{
		"127.0.0.1:80": "http://127.0.0.1:80", "0.0.0.0:80": "http://127.0.0.1:80", "[::]:80": "http://127.0.0.1:80",
		"[::1]:80": "http://[::1]:80", "10.0.0.1:80": "http://10.0.0.1:80",
	} {
		addr := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(listening))
		if got := command.Origin("", addr); got != want {
			t.Errorf("%s: %s, want %s", listening, got, want)
		}
		if got := command.Origin("http://bk:80", addr); got != "http://bk:80" {
			t.Errorf("%s, told another: %s", listening, got)
		}
	}
}

// sender is a twin whose sending ends with err, or with ctx if that is nil.
type sender struct {
	mode    clock.Mode
	err     error
	started bool
}

func (s *sender) ReadClock() engine.ClockState { return engine.ClockState{Mode: s.mode} }

func (s *sender) KeepDelivering(ctx context.Context) error {
	if s.started = true; s.err != nil {
		return s.err
	}
	<-ctx.Done()
	return nil
}

var errSending = errors.New("a delivery nobody can make sense of")

func TestKeepDelivering(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		sender  sender
		started bool
		failed  error
	}{
		"on a step clock": {sender{mode: clock.Step}, false, nil},
		"on a wall clock": {sender{mode: clock.Wall}, true, nil},
		"a broken twin":   {sender{mode: clock.Wall, err: engine.ErrBroken}, true, nil},
		"anything else":   {sender{mode: clock.Wall, err: errSending}, true, errSending},
	} {
		failed := make(chan error, 1)
		command.KeepDelivering(t.Context(), &c.sender, failed)() // which waits for the end
		close(failed)
		if got := <-failed; c.sender.started != c.started || !errors.Is(got, c.failed) {
			t.Errorf("%s: started %t, failed %v", name, c.sender.started, got)
		}
	}
}
