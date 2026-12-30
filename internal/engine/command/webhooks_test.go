package command_test

import (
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
