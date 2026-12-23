package webhook

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"errors"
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

func to(target string) Delivery {
	return Delivery{ID: 7001, Hook: HookConfig{URL: target}, Body: []byte("{}")}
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
		headers, body := request(orgproj.HookedApp{AppID: 7, Hook: orgproj.AppWebhook{ID: 7001, ContentType: contentType, Secret: &secret}}, "ping", "guid", []byte("Hello, World!"))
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
		d := Delivery{ID: 7001, Hook: HookConfig{URL: target, ContentType: string(contentType)}, Headers: headers, Body: body}
		attempt, err := NewSender(nil).Send(t.Context(), d)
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
	s := NewSender(nil)
	s.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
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
		got, err := s.Send(t.Context(), to(tc.target))
		if err != nil || got.Status != tc.status || got.StatusCode != tc.code || (got.Response == nil) != (got.StatusCode == 0 || got.StatusCode == http.StatusBadGateway) {
			t.Errorf("%s: %+v, %v; want %q %d", name, got, err, tc.status, tc.code)
		}
	}
}

// TestSendKeepsAMegabyte of the answer, and says when there was more.
func TestSendKeepsAMegabyte(t *testing.T) {
	t.Parallel()
	for size, cut := range map[int]bool{maxResponse: false, maxResponse + 1: true, 3 * maxResponse: true} {
		target := consumer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, size)) })
		got, err := NewSender(nil).Send(t.Context(), to(target))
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
		s, d := NewSender(nil), to(srv.URL)
		s.roots, d.Hook.InsecureSSL = tc.roots, tc.insecure
		if got, err := s.Send(t.Context(), d); err != nil || got.Status != tc.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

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
		s.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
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
		s.dial = func(_ context.Context, addr netip.AddrPort) (net.Conn, error) {
			dialled = append(dialled, addr.String())
			return nil, io.ErrUnexpectedEOF
		}
		_, err = s.Send(t.Context(), to(tc.target))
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
