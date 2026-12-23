package webhook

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

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
)

// ErrBlocked means a delivery's target is neither loopback nor allowed, so
// nothing was sent.
var ErrBlocked = errors.New("webhook target not allowed")

// maxResponse is how much of a consumer's answer is kept: 1 MiB.
const maxResponse = 1 << 20

// Sender posts deliveries: the twin's only outbound calls
// (docs/webhooks.md#outbound-access). It holds none of the twin's state, so it
// is called without the twin's lock, which it must be: the consumer may call
// the twin before it answers.
type Sender struct {
	allow []Target
	// lookup resolves a host name and dial connects to an address: the real
	// network, but in a test. roots are the certificates trusted, nil for the
	// machine's.
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	dial   func(ctx context.Context, addr netip.AddrPort) (net.Conn, error)
	roots  *x509.CertPool
}

// NewSender is a sender that may call loopback and the targets allowed.
func NewSender(allow []Target) *Sender {
	return &Sender{
		allow: slices.Clone(allow),
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		dial: func(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", addr.String())
		},
	}
}

// Send posts a delivery's request as it was frozen, once, and says what came of
// it, but for the duration, which is the twin's clock's. It fails only when
// there is no outcome to record: with ErrBlocked, or because ctx ended, and then
// the consumer may have got the delivery all the same.
//
// A fault rule may have settled the outcome: a connection_failed isn't sent at
// all, and what the consumer answers to a delivery_timeout is discarded. One that
// can't be connected to has no time to run out, so that is what is recorded.
func (s *Sender) Send(ctx context.Context, d Delivery) (hookdomain.DeliveryAttempted, error) {
	if d.has(faultdomain.ConnectionFailed) {
		return hookdomain.Refused(d.ID), nil
	}
	out, err := s.post(ctx, d)
	if err == nil && d.has(faultdomain.DeliveryTimeout) && out.Connected() {
		return hookdomain.TimedOut(d.ID), nil
	}
	return out, err
}

// post makes the call.
func (s *Sender) post(ctx context.Context, d Delivery) (hookdomain.DeliveryAttempted, error) {
	out := hookdomain.DeliveryAttempted{Delivery: d.ID}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Hook.URL, bytes.NewReader(d.Body))
	if err != nil {
		return out, fmt.Errorf("webhook delivery %d: %w", d.ID, err)
	}
	for _, h := range d.Headers {
		// Not Header.Set, which would spell X-GitHub-Event X-Github-Event.
		req.Header[h.Name] = append(req.Header[h.Name], h.Value)
	}
	// A transport and no client, which would follow redirects and turn a
	// password in the URL into a credential. Proxy is nil: no variable is read.
	// Each delivery has a connection of its own, which also means that the
	// transport never sends one twice.
	transport := &http.Transport{
		DialContext:        s.connect,
		DisableKeepAlives:  true,
		DisableCompression: true, // or it would ask for gzip and record what it unpacked
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			RootCAs:            s.roots,
			InsecureSkipVerify: d.Hook.InsecureSSL, //nolint:gosec // G402: the hook's own insecure_ssl, which GitHub offers
		},
	}
	res, err := transport.RoundTrip(req)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return out, fmt.Errorf("webhook delivery %d: %w", d.ID, context.Cause(ctx))
		case errors.Is(err, ErrBlocked):
			return out, err //nolint:wrapcheck // connect's own error, which names the target
		}
		out.Status, out.StatusCode = failed(err)
		return out, nil
	}
	defer res.Body.Close() //nolint:errcheck // read as far as it is wanted
	var from io.Reader = res.Body
	if res.StatusCode == http.StatusSwitchingProtocols {
		from = http.NoBody // what follows a 101 is a connection, which nothing here would end
	}
	body, err := io.ReadAll(io.LimitReader(from, maxResponse+1))
	if err != nil && ctx.Err() != nil {
		return out, fmt.Errorf("webhook delivery %d: %w", d.ID, context.Cause(ctx))
	}
	out.Status, out.StatusCode = hookdomain.Answered(res.StatusCode), res.StatusCode
	out.Response = hookdomain.NewResponse(responseHeaders(res.Header), body[:min(len(body), maxResponse)], err != nil || len(body) > maxResponse)
	return out, nil
}

// failed is what GitHub calls an attempt with no answer: nothing, for one no
// document describes (W20).
func failed(err error) (hookdomain.Status, int) {
	var (
		unresolved  *net.DNSError
		certificate *tls.CertificateVerificationError
	)
	switch {
	case errors.As(err, &unresolved):
		return hookdomain.StatusUnresolved, hookdomain.CodeNoConnection
	case errors.As(err, &certificate):
		return hookdomain.StatusCertificate, hookdomain.CodeNoConnection
	case errors.Is(err, syscall.ECONNREFUSED):
		return hookdomain.StatusRefused, hookdomain.CodeNoConnection
	}
	return "", 0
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
	} else if addrs, err = s.lookup(ctx, host); err != nil {
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	var failures []error
	for _, ip := range addrs {
		addr := netip.AddrPortFrom(ip.Unmap(), uint16(port))
		if !s.allows(host, addr) {
			continue
		}
		conn, err := s.dial(ctx, addr)
		if err == nil {
			return conn, nil
		}
		failures = append(failures, err)
	}
	if len(failures) == 0 {
		return nil, fmt.Errorf("%w: %s is at %v, which isn't loopback; start the twin with -webhook-allow %s to call it", ErrBlocked, target, addrs, target)
	}
	return nil, errors.Join(failures...)
}

func (s *Sender) allows(host string, addr netip.AddrPort) bool {
	return addr.Addr().IsLoopback() || slices.ContainsFunc(s.allow, func(t Target) bool { return t.matches(host, addr) })
}

// responseHeaders are the response's, sorted by name, but for Date
// (hookdomain.Response).
func responseHeaders(h http.Header) []hookdomain.Header {
	var out []hookdomain.Header
	for _, name := range slices.Sorted(maps.Keys(h)) {
		if name == "Date" {
			continue
		}
		for _, value := range h[name] {
			out = append(out, hookdomain.Header{Name: name, Value: strings.ToValidUTF8(value, "\uFFFD")})
		}
	}
	return out
}
