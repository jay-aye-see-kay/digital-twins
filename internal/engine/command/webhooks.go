package command

import "net"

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
