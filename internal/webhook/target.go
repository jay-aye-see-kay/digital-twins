package webhook

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// ErrTarget means a target to allow isn't host[:port].
var ErrTarget = errors.New("want host or host:port")

// Target is somewhere deliveries may go besides loopback.
type Target struct {
	// host is a name in lower case, or an address if addr is valid.
	host string
	addr netip.Addr
	port uint16 // 0 for every port
}

// ParseTargets reads a comma-separated list of host[:port], empty for none. A
// host is a name, as webhooks' URLs have it, or an IP address, which a name may
// also resolve to; an IPv6 one with a port is in brackets.
func ParseTargets(list string) ([]Target, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	var out []Target
	for entry := range strings.SplitSeq(list, ",") {
		t, err := parseTarget(strings.TrimSpace(entry))
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func parseTarget(entry string) (Target, error) {
	bad := func() (Target, error) { return Target{}, fmt.Errorf("%w, not %q", ErrTarget, entry) }
	if ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(entry, "["), "]")); err == nil {
		return Target{addr: ip.Unmap()}, nil
	}
	host, port := entry, uint16(0)
	if strings.Contains(entry, ":") {
		h, p, err := net.SplitHostPort(entry)
		if err != nil {
			return bad()
		}
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return bad()
		}
		host, port = h, uint16(n)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return Target{addr: ip.Unmap(), port: port}, nil
	}
	if host == "" || strings.ContainsAny(host, "/@*[]? ") {
		return bad()
	}
	return Target{host: strings.ToLower(host), port: port}, nil
}

// matches reports whether a delivery to the host may go to the address, which
// is the host or what it resolved to.
func (t Target) matches(host string, addr netip.AddrPort) bool {
	if t.port != 0 && t.port != addr.Port() {
		return false
	}
	if t.addr.IsValid() {
		return t.addr == addr.Addr()
	}
	return t.host == strings.ToLower(host)
}
