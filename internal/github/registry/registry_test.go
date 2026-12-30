package registry_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

func seed() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "alice"}},
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC), Payload: orgdomain.TokenIssued{Token: "alice-token", Login: "alice", Scopes: []string{"repo"}}},
	}
}

// fixture is a twin, its API's origin and a registry's, whose
// handler is the test's.
type fixture struct {
	t        *testing.T
	twin     *twintest.Twin
	origin   *registry.Origin
	api, reg *httptest.Server
}

func newFixture(t *testing.T, handler func(f *fixture) http.HandlerFunc) *fixture {
	t.Helper()
	clk, err := clock.NewManual(time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: strings.NewReader(seed())})
	if err != nil {
		t.Fatal(err)
	}
	api, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, twin: tw}
	f.origin = registry.New(tw, registry.Config{
		Name:   faultdomain.RegistryContainer,
		Number: 7,
		Header: http.Header{"X-Constant": {"yes"}},
		Fail: func(w http.ResponseWriter, message string) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "failed: "+message)
		},
	})
	f.api = httptest.NewServer(api)
	f.reg = httptest.NewServer(f.origin.Front(handler(f)))
	t.Cleanup(func() {
		f.reg.Close()
		f.api.Close()
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return f
}

// open sends a request, and leaves the answer's body to be read and closed.
func (f *fixture) open(method, url, token string, body io.Reader) *http.Response {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, url, body)
	if err != nil {
		f.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

type answer struct {
	status int
	header http.Header
	body   string
}

func (f *fixture) do(method, url, token, body string) answer {
	f.t.Helper()
	res := f.open(method, url, token, strings.NewReader(body))
	defer res.Body.Close() //nolint:errcheck // a test's response body
	b, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return answer{res.StatusCode, res.Header, string(b)}
}

// apiAnswers has the API read and write. If something holds the twin it never
// returns.
func (f *fixture) apiAnswers(when string) {
	f.t.Helper()
	if a := f.do(http.MethodGet, f.api.URL+"/users/alice", "alice-token", ""); a.status != http.StatusOK {
		f.t.Errorf("%s: a read is %d %s", when, a.status, a.body)
	}
	event := []eventlog.Draft{eventlog.By("alice", orgdomain.TokenIssued{Token: strings.ReplaceAll(when, " ", "-"), Login: "alice", Scopes: []string{}})}
	if a := f.do(http.MethodPost, f.api.URL+"/__control/events", "", event); a.status != http.StatusOK {
		f.t.Errorf("%s: a write is %d %s", when, a.status, a.body)
	}
}

// A client that has read the start of a long answer, and reads no more for now,
// doesn't hold the twin: the server is blocked in writing to it (the answer is
// far more than the sockets hold), and the API and the registry itself answer.
func TestASlowPullHoldsNothingUp(t *testing.T) {
	t.Parallel()
	want := bytes.Repeat([]byte("0123456789abcdef"), 2<<20) // 32 MiB
	d := digest.FromBytes(want)
	f := newFixture(t, func(f *fixture) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.origin.Run(w, r, func(*http.Request) (origin.Answer, error) {
				return f.origin.Blob(f.twin.Blobs(), d, http.Header{"Content-Type": {"application/octet-stream"}}), nil
			})
		}
	})
	f.twin.Store(t, bytes.NewReader(want))

	res := f.open(http.MethodGet, f.reg.URL, "", nil)
	defer res.Body.Close() //nolint:errcheck // a test's response body
	if res.StatusCode != http.StatusOK || res.ContentLength != int64(len(want)) || res.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("the pull is %d, %v", res.StatusCode, res.Header)
	}
	got := make([]byte, 1000, len(want))
	if _, err := io.ReadFull(res.Body, got); err != nil {
		t.Fatal(err)
	}
	f.apiAnswers("half way out")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, f.reg.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=16-19")
	part, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer part.Body.Close() //nolint:errcheck // a test's response body
	if b, err := io.ReadAll(part.Body); err != nil || part.StatusCode != http.StatusPartialContent || string(b) != "0123" {
		t.Errorf("a range beside it is %d %q, %v", part.StatusCode, b, err)
	}

	rest, err := io.ReadAll(res.Body)
	if err != nil || !bytes.Equal(append(got, rest...), want) {
		t.Errorf("the pull ended with %d bytes more, %v", len(rest), err)
	}
}

// An upload decides, takes its bytes without the twin, and takes the twin again
// to end: a client that stops half way holds nothing up.
func TestASlowPushHoldsNothingUp(t *testing.T) {
	t.Parallel()
	const first, second = "the first half, ", "and the second"
	arrived := make(chan struct{})
	f := newFixture(t, func(f *fixture) http.HandlerFunc {
		receive := func(w http.ResponseWriter, r *http.Request) {
			u, err := f.twin.Blobs().Upload()
			if err != nil {
				t.Error(err)
				return
			}
			defer u.Cancel() //nolint:errcheck // a test
			if _, err := io.CopyN(u, r.Body, int64(len(first))); err != nil {
				t.Error(err)
			}
			close(arrived)
			if _, err := io.Copy(u, r.Body); err != nil {
				t.Error(err)
			}
			if err := u.Flush(); err != nil {
				t.Error(err)
			}
			f.origin.Run(w, r, func(*http.Request) (origin.Answer, error) {
				var data []byte
				err := f.twin.UseUp(func(tx projection.Tx) (err error) {
					if err = blob.Keep(tx, u.Ref()); err == nil {
						data, err = blob.In(tx.DB).Bytes(blob.Ref{Digest: u.Ref().Digest, Size: u.Size()})
					}
					return err //nolint:wrapcheck // a test's own
				})
				return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }, err //nolint:wrapcheck // as above
			})
		}
		return func(w http.ResponseWriter, r *http.Request) {
			f.origin.Run(w, r, func(*http.Request) (origin.Answer, error) { return receive, nil })
		}
	})

	body, client := io.Pipe()
	go func() {
		_, _ = io.WriteString(client, first)
		<-arrived
		f.apiAnswers("half way in")
		_, _ = io.WriteString(client, second)
		_ = client.Close()
	}()
	res := f.open(http.MethodPut, f.reg.URL, "", body)
	defer res.Body.Close() //nolint:errcheck // a test's response body
	if b, err := io.ReadAll(res.Body); err != nil || string(b) != first+second {
		t.Errorf("the push is %d %q, %v", res.StatusCode, b, err)
	}
}

var errTrouble = errors.New("trouble")

func TestADecisionThatFails(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		decide origin.Decide
		want   string
	}{
		"an error": {func(*http.Request) (origin.Answer, error) { return nil, errTrouble }, "twin error: trouble"},
		//nolint:nilnil // the mistake being tested
		"no answer": {func(*http.Request) (origin.Answer, error) { return nil, nil }, "twin error: " + origin.ErrNoAnswer.Error()},
		"reading the body": {func(r *http.Request) (origin.Answer, error) {
			_, err := io.ReadAll(r.Body)
			return nil, err //nolint:wrapcheck // a test's own
		}, "twin error: " + origin.ErrBody.Error()},
		"a fault": {func(*http.Request) (origin.Answer, error) {
			return nil, fmt.Errorf("%w: %w", projection.ErrFault, errTrouble)
		}, "twin error: the twin is at fault: "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, func(f *fixture) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) { f.origin.Run(w, r, c.decide) }
			})
			a := f.do(http.MethodPut, f.reg.URL, "", "a body")
			if a.status != http.StatusInternalServerError || !strings.HasPrefix(a.body, "failed: "+c.want) {
				t.Errorf("%d %s, want %s", a.status, a.body, c.want)
			}
			f.apiAnswers("afterwards")
		})
	}
}

// brokenTwin refuses, as a twin that is at fault does.
type brokenTwin struct{}

func (brokenTwin) UseUp(func(tx projection.Tx) error) error { return nil }

func (brokenTwin) Exclusive(func() error) error { return projection.ErrFault }

func (brokenTwin) MatchFault(context.Context, faultdomain.Request) (*faultproj.Rule, error) {
	return nil, projection.ErrFault
}

func (brokenTwin) ReadClock() twin.ClockState {
	return twin.ClockState{Now: time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)}
}

func TestABrokenTwinAnswersNothing(t *testing.T) {
	t.Parallel()
	o := registry.New(brokenTwin{}, registry.Config{Fail: func(w http.ResponseWriter, message string) { http.Error(w, message, http.StatusInternalServerError) }})
	w := httptest.NewRecorder()
	o.Front(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the handler ran") })).
		ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if w.Code != http.StatusInternalServerError || !strings.HasPrefix(w.Body.String(), "twin error: the twin is at fault") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Date"); got != "Thu, 01 Jan 2026 01:00:00 GMT" {
		t.Errorf("Date: %q, want the clock's", got)
	}
}

func TestFrontCountsAndMarksEachRequest(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(*fixture) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/bare" {
				w.Header().Del("X-Constant")
			}
		}
	})
	for i, c := range []struct{ path, constant string }{{"/", "yes"}, {"/bare", ""}, {"/", "yes"}} {
		a := f.do(http.MethodGet, f.reg.URL+c.path, "", "")
		if got, want := a.header.Get("X-Github-Request-Id"), fmt.Sprintf("0007:000000:0000000:0000000:%08X", i+1); got != want {
			t.Errorf("request %d has the ID %q, want %q", i+1, got, want)
		}
		if got := a.header.Get("X-Constant"); got != c.constant {
			t.Errorf("%s: the constant header is %q, want %q", c.path, got, c.constant)
		}
	}
}

func TestURL(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ target, given, want string }{
		{"http://twin:8082/v2/", "", "http://twin:8082"},
		{"https://ghcr.io/v2/", "", "https://ghcr.io"},
		{"http://twin:8082/v2/", "https://ghcr.io/", "https://ghcr.io"},
	} {
		o := registry.New(brokenTwin{}, registry.Config{URL: c.given})
		if got := o.URL(httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.target, nil)); got != c.want {
			t.Errorf("%s with %q: %s, want %s", c.target, c.given, got, c.want)
		}
	}
}
