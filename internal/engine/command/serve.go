package command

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
)

// Server is one origin of a twin, with a listener of its own.
type Server struct {
	Listener net.Listener
	Handler  http.Handler
	// TLS is nil for plain HTTP.
	TLS *tls.Config
	// Grace is how long the requests in progress have to finish when the server
	// stops. With none they are cut off at once: a transfer can take minutes, so any
	// grace would only delay the stop, and what its client has is short of its
	// Content-Length.
	Grace time.Duration
	// Interrupts ends the context of each request in progress as the server stops, so
	// that one which waits for something gives up and doesn't use its Grace. One that
	// comes to the twin after that is refused.
	Interrupts bool

	srv *http.Server
	// mu guards stopped, and that running is only added to before it is set.
	mu      sync.Mutex
	stopped bool
	running sync.WaitGroup
}

// ServeHTTP answers a request, counted among those that stop waits for.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		panic(http.ErrAbortHandler) // closes the connection
	}
	s.running.Add(1)
	s.mu.Unlock()
	defer s.running.Done()
	s.Handler.ServeHTTP(w, r)
}

// start serves in the background. The server says on errc how it ended.
func (s *Server) start(ctx context.Context, errc chan<- error) {
	if !s.Interrupts {
		ctx = context.WithoutCancel(ctx)
	}
	s.srv = &http.Server{Handler: s, TLSConfig: s.TLS, ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() {
		serve := s.srv.Serve
		if s.TLS != nil {
			serve = func(ln net.Listener) error { return s.srv.ServeTLS(ln, "", "") }
		}
		errc <- fmt.Errorf("serve: %w", serve(s.Listener))
	}()
}

// stop ends the server. When it returns no handler is running, so the twin and
// its files can be closed.
func (s *Server) stop(ctx context.Context, name string, stderr io.Writer) error {
	err := s.shutdown(ctx, name, stderr)
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.running.Wait()
	if err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

func (s *Server) shutdown(ctx context.Context, name string, stderr io.Writer) error {
	if s.Grace > 0 {
		ctx, cancel := context.WithTimeout(ctx, s.Grace)
		defer cancel()
		if err := s.srv.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			return err //nolint:wrapcheck // stop wraps it
		}
		// net/http counts a connection that hasn't sent a request yet as busy
		// until it is 5 s old, so a client that opened one and went away (gh
		// does) can hold Shutdown for the whole deadline on a loaded machine.
		// After the deadline, close what is left: the twin has stopped either
		// way.
		_, _ = fmt.Fprintf(stderr, "%s: connections still open after %s: closing them\n", name, s.Grace)
	}
	return s.srv.Close() //nolint:wrapcheck // stop wraps it
}

// Serve serves the origins of the command called name until ctx is cancelled or
// something fails: one of them, or what else reports on failed, which may be nil. Either
// way all of them have stopped when it returns.
func Serve(ctx context.Context, name string, servers []*Server, stderr io.Writer, failed <-chan error) error {
	running, cancel := context.WithCancel(ctx)
	defer cancel()
	served := make(chan error, len(servers))
	for _, s := range servers {
		s.start(running, served)
	}
	var first error
	select {
	case first = <-served:
	case first = <-failed:
	case <-ctx.Done():
	}
	cancel()
	for _, s := range servers {
		if err := s.stop(context.WithoutCancel(ctx), name, stderr); err != nil && first == nil {
			first = err
		}
	}
	return first
}
