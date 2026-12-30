package outbox

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked means a call's target is neither loopback nor allowed, so
// nothing was sent.
var ErrBlocked = errors.New("webhook target not allowed")

// maxResponse is how much of an answer is kept: 1 MiB.
const maxResponse = 1 << 20

// Outcome is what came of sending a call.
type Outcome struct {
	End End
	// Code, Headers and Body are the answer's, for an Answered one. Headers are
	// sorted by name, without Date: the other's real clock would make no two runs'
	// logs the same. Cut is whether there was more of the body, or it was cut off.
	Code    int
	Headers []Header
	Body    []byte
	Cut     bool
	// Took is how far the twin's clock moved meanwhile.
	Took time.Duration
}

// End is how an attempt at a call ended.
type End int

// The ends.
const (
	// Broken is a connection that failed in no way below, or ended with no HTTP
	// response.
	Broken End = iota
	// Answered is any HTTP response, a failure's too.
	Answered
	// Refused is a connection the other machine refused.
	Refused
	// Unresolved is a host name with no address.
	Unresolved
	// Untrusted is a TLS certificate that can't be verified.
	Untrusted
	// TimedOut is no whole answer in time (Config.Timeout).
	TimedOut
)

// connected reports whether the other side may have got the call.
func (e End) connected() bool { return e != Refused && e != Unresolved && e != Untrusted }

// Sender posts calls: the twin's only outbound ones
// (docs/webhooks.md#outbound-access). It holds none of the twin's state, so it
// is called without the twin's lock, which it must be: who is called may call
// the twin before it answers.
type Sender struct {
	allow []Target
	// Lookup resolves a host name and Dial connects to an address: the real
	// network, but in a test. Roots are the certificates trusted, nil for the
	// machine's.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	Dial   func(ctx context.Context, addr netip.AddrPort) (net.Conn, error)
	Roots  *x509.CertPool
}

// NewSender is a sender that may call loopback and the targets allowed.
func NewSender(allow []Target) *Sender {
	return &Sender{
		allow: slices.Clone(allow),
		Lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		Dial: func(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", addr.String())
		},
	}
}

// Send posts a call as it was frozen, once, and says what came of it, but for how
// long it took. It fails only when there is no outcome to record: with ErrBlocked,
// or because ctx ended, and then the other side may have got it all the same.
//
// A fault may have settled the outcome: a ConnectionFailed isn't sent at all, and
// what is answered to a DeliveryTimeout is discarded. One that can't be connected
// to has no time to run out, so that is its outcome.
func (s *Sender) Send(ctx context.Context, c Call) (Outcome, error) {
	if c.has(ConnectionFailed) {
		return Outcome{End: Refused}, nil
	}
	out, err := s.post(ctx, c)
	if err == nil && c.has(DeliveryTimeout) && out.End.connected() {
		return Outcome{End: TimedOut}, nil
	}
	return out, err
}

// post makes the call.
func (s *Sender) post(ctx context.Context, c Call) (Outcome, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(c.Body))
	if err != nil {
		return Outcome{}, fmt.Errorf("webhook delivery %d: %w", c.ID, err)
	}
	for _, h := range c.Headers {
		// Not Header.Set, which would spell X-GitHub-Event X-Github-Event.
		req.Header[h.Name] = append(req.Header[h.Name], h.Value)
	}
	if _, ok := req.Header["User-Agent"]; !ok {
		req.Header["User-Agent"] = []string{""} // or Go sends its own, which the call doesn't say
	}
	// A transport and no client, which would follow redirects and turn a
	// password in the URL into a credential. Proxy is nil: no variable is read.
	// Each call has a connection of its own, which also means that the
	// transport never sends one twice.
	transport := &http.Transport{
		DialContext:        s.connect,
		DisableKeepAlives:  true,
		DisableCompression: true, // or it would ask for gzip and record what it unpacked
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			RootCAs:            s.Roots,
			InsecureSkipVerify: c.InsecureSSL, //nolint:gosec // G402: the call's own setting, which a service may offer (GitHub's insecure_ssl)
		},
	}
	res, err := transport.RoundTrip(req)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return Outcome{}, fmt.Errorf("webhook delivery %d: %w", c.ID, context.Cause(ctx))
		case errors.Is(err, ErrBlocked):
			return Outcome{}, err //nolint:wrapcheck // connect's own error, which names the target
		}
		return Outcome{End: failed(err)}, nil
	}
	defer res.Body.Close() //nolint:errcheck // read as far as it is wanted
	var from io.Reader = res.Body
	if res.StatusCode == http.StatusSwitchingProtocols {
		from = http.NoBody // what follows a 101 is a connection, which nothing here would end
	}
	body, err := io.ReadAll(io.LimitReader(from, maxResponse+1))
	if err != nil && ctx.Err() != nil {
		return Outcome{}, fmt.Errorf("webhook delivery %d: %w", c.ID, context.Cause(ctx))
	}
	return Outcome{
		End: Answered, Code: res.StatusCode, Headers: responseHeaders(res.Header),
		Body: body[:min(len(body), maxResponse)], Cut: err != nil || len(body) > maxResponse,
	}, nil
}

// failed is how an attempt with no answer ended.
func failed(err error) End {
	var (
		unresolved  *net.DNSError
		certificate *tls.CertificateVerificationError
	)
	switch {
	case errors.As(err, &unresolved):
		return Unresolved
	case errors.As(err, &certificate):
		return Untrusted
	case errors.Is(err, syscall.ECONNREFUSED):
		return Refused
	}
	return Broken
}

// connect is the transport's dial. It resolves the name itself and connects to
// the very address it checked, so that a name can't resolve to one address for
// the check and to another for the connection.
func (s *Sender) connect(ctx context.Context, _, target string) (net.Conn, error) {
	host, portName, err := net.SplitHostPort(target)
	if err != nil {
		return nil, fmt.Errorf("target %s: %w", target, err)
	}
	port, err := strconv.ParseUint(portName, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("target %s: %w", target, err)
	}
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else if addrs, err = s.Lookup(ctx, host); err != nil {
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	var failures []error
	for _, ip := range addrs {
		addr := netip.AddrPortFrom(ip.Unmap(), uint16(port))
		if !s.allows(host, addr) {
			continue
		}
		conn, err := s.Dial(ctx, addr)
		if err == nil {
			return conn, nil
		}
		failures = append(failures, err)
	}
	if len(failures) == 0 {
		return nil, fmt.Errorf("%w: %s is at %v, which isn't loopback; start the twin with --webhook-allow %s to call it", ErrBlocked, target, addrs, target)
	}
	return nil, errors.Join(failures...)
}

func (s *Sender) allows(host string, addr netip.AddrPort) bool {
	return addr.Addr().IsLoopback() || slices.ContainsFunc(s.allow, func(t Target) bool { return t.matches(host, addr) })
}

// responseHeaders are Outcome.Headers.
func responseHeaders(h http.Header) []Header {
	var out []Header
	for _, name := range slices.Sorted(maps.Keys(h)) {
		if name == "Date" {
			continue
		}
		for _, value := range h[name] {
			out = append(out, Header{Name: name, Value: strings.ToValidUTF8(value, "\uFFFD")})
		}
	}
	return out
}
