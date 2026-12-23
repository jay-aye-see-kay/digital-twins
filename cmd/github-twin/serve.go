package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// listeners are the origins' listeners. A registry with no address has none.
type listeners struct{ api, container, npm net.Listener }

// addresses is where the origins listen, "" for one that isn't served.
type addresses struct{ api, container, npm string }

// listen opens the listener of each origin that has an address, all or none.
func (o options) listen(ctx context.Context) (listeners, error) {
	var ls listeners
	var lc net.ListenConfig
	for _, l := range []struct {
		flag, addr string
		to         *net.Listener
	}{{"-addr", o.addr, &ls.api}, {"-container-addr", o.containerAddr, &ls.container}, {"-npm-addr", o.npmAddr, &ls.npm}} {
		if l.addr == "" && l.flag != "-addr" {
			continue
		}
		ln, err := lc.Listen(ctx, "tcp", l.addr)
		if err != nil {
			ls.close()
			return listeners{}, fmt.Errorf("listen: %s: %w", l.flag, err)
		}
		*l.to = ln
	}
	return ls, nil
}

func (ls listeners) each(fn func(net.Listener)) {
	for _, ln := range []net.Listener{ls.api, ls.container, ls.npm} {
		if ln != nil {
			fn(ln)
		}
	}
}

func (ls listeners) close() {
	ls.each(func(ln net.Listener) { _ = ln.Close() }) // a server may have closed it
}

func (ls listeners) addresses() addresses {
	of := func(ln net.Listener) string {
		if ln == nil {
			return ""
		}
		return ln.Addr().String()
	}
	return addresses{api: of(ls.api), container: of(ls.container), npm: of(ls.npm)}
}

// registryTLS is the registries' certificate, or nil for plain HTTP. The twin
// takes one and never makes one (docs/packages.md#reaching-it).
func (o options) registryTLS() (*tls.Config, error) {
	if o.registryCert == "" {
		return nil, nil //nolint:nilnil // http.Server's own word for plain HTTP
	}
	pair, err := tls.LoadX509KeyPair(o.registryCert, o.registryKey)
	if err != nil {
		return nil, fmt.Errorf("registry certificate: %w", err)
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, nil
}

// origins is a server for each listener, the API's first.
func (o options) origins(ls listeners, api http.Handler, t *twin.Twin, cert *tls.Config) []*origin {
	all := []*origin{{ln: ls.api, handler: api, grace: 5 * time.Second}}
	if ls.container != nil {
		all = append(all, &origin{ln: ls.container, handler: container.New(t, o.containerURL), tls: cert})
	}
	if ls.npm != nil {
		all = append(all, &origin{ln: ls.npm, handler: npm.New(t, o.npmURL), tls: cert})
	}
	return all
}

// origin is one server of the command.
type origin struct {
	ln      net.Listener
	handler http.Handler
	// tls is nil for plain HTTP.
	tls *tls.Config
	// grace is how long the requests in progress have to finish when the server
	// stops. A registry has none: a transfer can take minutes, so any grace would
	// only delay the stop, and what its client has is short of its Content-Length.
	grace time.Duration

	srv *http.Server
	// mu guards stopped, and that running is only added to before it is set.
	mu      sync.Mutex
	stopped bool
	running sync.WaitGroup
}

// ServeHTTP answers a request, counted among those that wait waits for.
func (s *origin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		panic(http.ErrAbortHandler) // closes the connection
	}
	s.running.Add(1)
	s.mu.Unlock()
	defer s.running.Done()
	s.handler.ServeHTTP(w, r)
}

// start serves in the background. The server says on errc how it ended.
func (s *origin) start(ctx context.Context, errc chan<- error) {
	s.srv = &http.Server{Handler: s, TLSConfig: s.tls, ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		serve := s.srv.Serve
		if s.tls != nil {
			serve = func(ln net.Listener) error { return s.srv.ServeTLS(ln, "", "") }
		}
		errc <- fmt.Errorf("serve: %w", serve(s.ln))
	}()
}

// stop ends the server. When it returns no handler is running, so the twin and
// its files can be closed.
func (s *origin) stop(ctx context.Context, stderr io.Writer) error {
	err := s.shutdown(ctx, stderr)
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.running.Wait()
	if err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

func (s *origin) shutdown(ctx context.Context, stderr io.Writer) error {
	if s.grace > 0 {
		ctx, cancel := context.WithTimeout(ctx, s.grace)
		defer cancel()
		if err := s.srv.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			return err //nolint:wrapcheck // stop wraps it
		}
		// net/http counts a connection that hasn't sent a request yet as busy
		// until it is 5 s old, so a client that opened one and went away (gh
		// does) can hold Shutdown for the whole deadline on a loaded machine.
		// After the deadline, close what is left: the twin has stopped either
		// way.
		_, _ = fmt.Fprintf(stderr, "github-twin: connections still open after %s: closing them\n", s.grace)
	}
	return s.srv.Close() //nolint:wrapcheck // stop wraps it
}

// serve serves the origins until ctx is cancelled, which ends every request's
// context too, or something fails, one of them or what else reports on errc.
// Either way all of them have stopped when it returns.
func serve(ctx context.Context, origins []*origin, stderr io.Writer, errc <-chan error) error {
	running, cancel := context.WithCancel(ctx)
	defer cancel()
	served := make(chan error, len(origins))
	for _, s := range origins {
		s.start(running, served)
	}
	var failed error
	select {
	case failed = <-served:
	case failed = <-errc:
	case <-ctx.Done():
	}
	cancel()
	for _, s := range origins {
		if err := s.stop(context.WithoutCancel(ctx), stderr); err != nil && failed == nil {
			failed = err
		}
	}
	return failed
}
