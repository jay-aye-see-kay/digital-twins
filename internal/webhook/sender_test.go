package webhook

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

func consumer(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func to(target string) outbox.Call {
	return outbox.Call{ID: 7001, URL: target, Body: []byte("{}")}
}

// send is an attempt as the twin records it, but for its duration.
func send(t *testing.T, s *outbox.Sender, c outbox.Call) (hookdomain.DeliveryAttempted, error) {
	t.Helper()
	out, err := s.Send(t.Context(), c)
	if err != nil {
		return hookdomain.DeliveryAttempted{}, err //nolint:wrapcheck // for the test to see
	}
	attempt, ok := new(Outbox).Attempt(c.ID, out).(hookdomain.DeliveryAttempted)
	if !ok {
		t.Fatalf("%+v isn't recorded as an attempt at a delivery", out)
	}
	return attempt, nil
}

// closedPort is a loopback URL nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(nil)
	srv.Close()
	return srv.URL
}

// TestSendIsGitHubsExample sends the body and secret of GitHub's page
// "Validating webhook deliveries" (docs/webhooks.md, [S8]): the consumer gets
// them as they were frozen, with the digest the page publishes, and what it
// answers is recorded.
func TestSendIsGitHubsExample(t *testing.T) {
	t.Parallel()
	secret := "It's a Secret to Everybody"
	for _, contentType := range []orgdomain.HookContentType{orgdomain.HookJSON, orgdomain.HookForm} {
		headers, body := request(Recipient{AppID: 7, Hook: orgproj.Webhook{ID: 7001, ContentType: contentType, Secret: &secret}}, "ping", "guid", []byte("Hello, World!"))
		var (
			got     []byte
			header  http.Header
			details []string
		)
		target := consumer(t, func(w http.ResponseWriter, r *http.Request) {
			got, _ = io.ReadAll(r.Body)
			header, details = r.Header, []string{r.Method, r.RequestURI}
			w.Header().Set("X-Seen", "b")
			w.Header().Add("X-Seen", "a")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("queued"))
		})
		// The password in the URL is not sent: no credential is.
		target = strings.Replace(target, "http://", "http://user:pass@", 1) + "/hook?a=b"
		d := outbox.Call{ID: 7001, URL: target, Headers: headers, Body: body}
		attempt, err := send(t, outbox.NewSender(nil), d)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(body) || !slices.Equal(details, []string{"POST", "/hook?a=b"}) {
			t.Errorf("%s: got %q %q, want %q", contentType, details, got, body)
		}
		want := http.Header{"Content-Length": {header.Get("Content-Length")}, "Connection": {"close"}}
		for _, h := range headers {
			want.Set(h.Name, h.Value)
		}
		header.Set("Connection", "close") // net/http's server takes it out
		if !reflect.DeepEqual(header, want) {
			t.Errorf("%s: headers %v, want %v", contentType, header, want)
		}
		if contentType == orgdomain.HookJSON && header.Get("X-Hub-Signature-256") != "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17" {
			t.Errorf("signature %s", header.Get("X-Hub-Signature-256"))
		}
		if contentType == orgdomain.HookForm {
			form, err := url.ParseQuery(string(got))
			if err != nil || form.Get("payload") != "Hello, World!" || header.Get("X-Hub-Signature-256") != "sha256="+sign(sha256.New, secret, got) {
				t.Errorf("form %q: %v %v", got, form, err)
			}
		}
		if want := (hookdomain.DeliveryAttempted{Delivery: 7001, Status: "OK", StatusCode: 202, Response: &hookdomain.Response{
			Headers: []hookdomain.Header{{Name: "Content-Length", Value: "6"}, {Name: "Content-Type", Value: "text/plain; charset=utf-8"}, {Name: "X-Seen", Value: "b"}, {Name: "X-Seen", Value: "a"}},
			Body:    "queued",
		}}); !reflect.DeepEqual(attempt, want) {
			t.Errorf("%s: %+v %+v, want %+v", contentType, attempt, attempt.Response, want)
		}
	}
}

// TestSendOutcomes: each way an attempt ends, in GitHub's words, or in none
// where no document has any.
func TestSendOutcomes(t *testing.T) {
	t.Parallel()
	answer := func(code int) string {
		return consumer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(code)
		})
	}
	hangup := consumer(t, func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	})
	s := outbox.NewSender(nil)
	s.Lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "app.test" {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	for name, tc := range map[string]struct {
		target string
		status hookdomain.Status
		code   int
	}{
		"200":              {answer(200), "OK", 200},
		"a name":           {strings.Replace(answer(299), "127.0.0.1", "app.test", 1), "OK", 299},
		"a redirect":       {answer(302), "", 302},
		"404":              {answer(404), "invalid HTTP response", 404},
		"500":              {answer(500), "invalid HTTP response", 500},
		"refused":          {closedPort(t), "failed to connect to network", 502},
		"unresolved":       {"http://nowhere.test/hook", "failed to connect to host", 502},
		"no HTTP response": {hangup, "", 0},
	} {
		got, err := send(t, s, to(tc.target))
		if err != nil || got.Status != tc.status || got.StatusCode != tc.code || (got.Response == nil) != (got.StatusCode == 0 || got.StatusCode == http.StatusBadGateway) {
			t.Errorf("%s: %+v, %v; want %q %d", name, got, err, tc.status, tc.code)
		}
	}
}

// TestSendKeepsAMegabyte of the answer, and says when there was more.
func TestSendKeepsAMegabyte(t *testing.T) {
	t.Parallel()
	const maxResponse = 1 << 20
	for size, cut := range map[int]bool{maxResponse: false, maxResponse + 1: true, 3 * maxResponse: true} {
		target := consumer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, size)) })
		got, err := send(t, outbox.NewSender(nil), to(target))
		if err != nil || got.Status != "OK" || len(got.Response.Bytes()) != maxResponse || got.Response.Cut != cut {
			t.Errorf("%d bytes: %d kept, cut %v, %v", size, len(got.Response.Bytes()), got.Response.Cut, err)
		}
	}
}

// TestInsecureSSL: a certificate is checked unless the hook says not to.
func TestInsecureSSL(t *testing.T) {
	t.Parallel()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Config.ErrorLog = nil
	srv.StartTLS()
	t.Cleanup(srv.Close)
	trusted := x509.NewCertPool()
	trusted.AddCert(srv.Certificate())
	for name, tc := range map[string]struct {
		roots    *x509.CertPool
		insecure bool
		want     hookdomain.Status
	}{
		"self-signed":           {x509.NewCertPool(), false, "peer certificate cannot be authenticated with given CA certificates"},
		"self-signed, insecure": {x509.NewCertPool(), true, "OK"},
		"trusted":               {trusted, false, "OK"},
	} {
		s, d := outbox.NewSender(nil), to(srv.URL)
		s.Roots, d.InsecureSSL = tc.roots, tc.insecure
		if got, err := send(t, s, d); err != nil || got.Status != tc.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}
