package command_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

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

var errSending = errors.New("a delivery nobody can make sense of")

func TestKeepDelivering(t *testing.T) {
	t.Parallel()
	for _, ends := range []error{nil, errSending} {
		failed := make(chan error, 1)
		stop := command.KeepDelivering(t.Context(), func(ctx context.Context) error {
			if ends == nil {
				<-ctx.Done()
			}
			return ends
		}, failed)
		stop() // which waits for the end
		close(failed)
		if got := <-failed; !errors.Is(got, ends) {
			t.Errorf("failed with %v, want %v", got, ends)
		}
	}
}
