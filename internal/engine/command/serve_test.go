package command_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
)

func listen(t *testing.T) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

// A request that the stop finds in progress: with a grace it goes on to its end, and one
// of a server that interrupts is told to give up.
func TestStopWithARequestInProgress(t *testing.T) {
	t.Parallel()
	for want, interrupts := range map[string]bool{"finished": false, "interrupted": true} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			arrived, goOn := make(chan struct{}), make(chan struct{})
			s := &command.Server{Listener: listen(t), Grace: time.Minute, Interrupts: interrupts, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(arrived)
				says := "finished"
				if interrupts {
					<-r.Context().Done()
				} else {
					<-goOn
				}
				if r.Context().Err() != nil {
					says = "interrupted"
				}
				_, _ = io.WriteString(w, says)
			})}
			served := make(chan error, 1)
			var stderr strings.Builder
			go func() { served <- command.Serve(ctx, "toy-twin", []*command.Server{s}, &stderr, nil) }()
			answered := make(chan string, 1)
			go func() {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+s.Listener.Addr().String(), nil)
				if err != nil {
					answered <- err.Error()
					return
				}
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					answered <- err.Error()
					return
				}
				defer res.Body.Close() //nolint:errcheck // a test's response body
				body, _ := io.ReadAll(res.Body)
				answered <- string(body)
			}()
			<-arrived
			stop()
			close(goOn)
			if got := <-answered; got != want {
				t.Errorf("it was answered %s, want %s", got, want)
			}
			if err := <-served; err != nil || stderr.Len() != 0 {
				t.Errorf("it ended with %v, and said %q", err, stderr.String())
			}
		})
	}
}

var errElse = errors.New("something else")

// What fails ends every server: a listener that is closed, or what else the command runs.
func TestAFailureEndsAll(t *testing.T) {
	t.Parallel()
	servers := func() []*command.Server {
		return []*command.Server{{Listener: listen(t), Handler: http.NotFoundHandler(), Grace: time.Minute}, {Listener: listen(t), Handler: http.NotFoundHandler()}}
	}
	failed := make(chan error, 1)
	failed <- errElse
	if err := command.Serve(t.Context(), "toy-twin", servers(), io.Discard, failed); !errors.Is(err, errElse) {
		t.Errorf("it ended with %v", err)
	}
	two := servers()
	_ = two[1].Listener.Close()
	if err := command.Serve(t.Context(), "toy-twin", two, io.Discard, nil); !errors.Is(err, net.ErrClosed) {
		t.Errorf("with a closed listener it ended with %v", err)
	}
}
