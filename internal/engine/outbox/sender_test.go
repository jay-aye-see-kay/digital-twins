package outbox

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"testing"
)

// TestOutboundAccess: a target is checked at the dial, once its name is
// resolved. One that isn't loopback or allowed is not connected to at all, and
// one that is, is connected to at the address that was checked. Nothing here
// reaches the network.
func TestOutboundAccess(t *testing.T) {
	t.Parallel()
	names := map[string][]string{
		"localhost": {"::1", "127.0.0.1"}, "app": {"10.0.0.5"}, "sneaky.test": {"203.0.113.7"},
		"mixed.test": {"203.0.113.7", "127.0.0.1"},
	}
	for name, tc := range map[string]struct {
		allow, target string
		dialled       []string // none: blocked
	}{
		"loopback":                  {"", "http://127.0.0.1:81/", []string{"127.0.0.1:81"}},
		"all of loopback":           {"", "http://127.8.9.1/", []string{"127.8.9.1:80"}},
		"IPv6 loopback":             {"", "https://[::1]/", []string{"[::1]:443"}},
		"loopback in IPv6":          {"", "http://[::ffff:127.0.0.1]/", []string{"127.0.0.1:80"}},
		"localhost":                 {"", "http://localhost:81/", []string{"[::1]:81", "127.0.0.1:81"}},
		"an address":                {"", "http://203.0.113.7/", nil},
		"every address":             {"", "http://0.0.0.0/", nil},
		"a private address":         {"", "http://10.0.0.5/", nil},
		"a name that isn't":         {"", "http://sneaky.test/", nil},
		"a name that partly is":     {"", "http://mixed.test/", []string{"127.0.0.1:80"}},
		"an allowed name":           {"other, APP", "http://app:3000/", []string{"10.0.0.5:3000"}},
		"an allowed name and port":  {"app:3000", "http://app:3000/", []string{"10.0.0.5:3000"}},
		"another port of it":        {"app:3000", "http://app:3001/", nil},
		"the address it has":        {"10.0.0.5", "http://app/", []string{"10.0.0.5:80"}},
		"an allowed address's name": {"app", "http://10.0.0.5/", nil},
		"a longer name":             {"app", "http://app.test/", nil},
	} {
		allow, err := ParseTargets(tc.allow)
		if err != nil {
			t.Fatal(err)
		}
		s := NewSender(allow)
		s.Lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
			addrs := names[host]
			if host == "app.test" {
				addrs = names["app"]
			}
			out := make([]netip.Addr, len(addrs))
			for i, a := range addrs {
				out[i] = netip.MustParseAddr(a)
			}
			return out, nil
		}
		var dialled []string
		s.Dial = func(_ context.Context, addr netip.AddrPort) (net.Conn, error) {
			dialled = append(dialled, addr.String())
			return nil, io.ErrUnexpectedEOF
		}
		_, err = s.Send(t.Context(), Call{ID: 7001, URL: tc.target})
		if !slices.Equal(dialled, tc.dialled) || errors.Is(err, ErrBlocked) != (tc.dialled == nil) {
			t.Errorf("%s: connected to %q, %v; want %q", name, dialled, err, tc.dialled)
		}
	}
}

func TestParseTargetsRefuses(t *testing.T) {
	t.Parallel()
	for _, list := range []string{"http://app", "app:", "app:0", "app:http", "app:70000", ":80", "a,,b", "10.0.0.0/8", "*.test", "app/hook", "[app]"} {
		if got, err := ParseTargets(list); !errors.Is(err, ErrTarget) {
			t.Errorf("%q: %+v, %v", list, got, err)
		}
	}
	got, err := ParseTargets(" [::1]:80, fd00::1 ,[fd00::2]")
	if err != nil || len(got) != 3 || got[0].port != 80 || !got[2].addr.IsValid() {
		t.Errorf("%+v, %v", got, err)
	}
}
