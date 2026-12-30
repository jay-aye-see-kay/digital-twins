package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// certificate writes a certificate for 127.0.0.1 and its key as PEM files, and
// gives a client that trusts it. It is net/http/httptest's own, as making one
// takes a random source.
func certificate(t *testing.T) (certFile, keyFile string, client *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	key, err := x509.MarshalPKCS8PrivateKey(srv.TLS.Certificates[0].PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	for name, block := range map[string]*pem.Block{
		certFile: {Type: "CERTIFICATE", Bytes: srv.Certificate().Raw},
		keyFile:  {Type: "PRIVATE KEY", Bytes: key},
	} {
		if err := os.WriteFile(name, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, ForceAttemptHTTP2: true}
	t.Cleanup(transport.CloseIdleConnections)
	return certFile, keyFile, &http.Client{Transport: transport}
}

func fetch(t *testing.T, client *http.Client, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func TestRunServesTheRegistries(t *testing.T) {
	t.Parallel()
	certFile, keyFile, trusting := certificate(t)
	for _, c := range []struct {
		scheme string
		client *http.Client
		args   []string
	}{
		{"http", http.DefaultClient, nil},
		{"https", trusting, []string{"-registry-tls-cert", certFile, "-registry-tls-key", keyFile}},
	} {
		at, stderr, stop := runOrigins(t, append(c.args, "-container-addr", "127.0.0.1:0", "-npm-addr", "127.0.0.1:0")...)
		if status, body := fetch(t, c.client, c.scheme+"://"+at.container+"/v2/"); status != http.StatusUnauthorized || !strings.Contains(body, `"UNAUTHORIZED"`) {
			t.Errorf("%s: the container registry: %d %s", c.scheme, status, body)
		}
		if status, body := fetch(t, c.client, c.scheme+"://"+at.npm+"/-/ping"); status != http.StatusOK || body != "" {
			t.Errorf("%s: the npm registry: %d %s", c.scheme, status, body)
		}
		if status, _ := get(t, "http://"+at.api+"/_twin/status"); status != http.StatusOK {
			t.Errorf("%s: the API: %d", c.scheme, status)
		}
		if err := stop(); err != nil {
			t.Errorf("run returned %v on shutdown", err)
		}
		for _, want := range []string{"container registry: listening on " + c.scheme + "://" + at.container, "npm registry: listening on " + c.scheme + "://" + at.npm} {
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("no %q at startup:\n%s", want, stderr)
			}
		}
	}
}

func TestRegistriesAreOffByDefault(t *testing.T) {
	t.Parallel()
	at, stderr, stop := runOrigins(t)
	if err := stop(); err != nil {
		t.Error(err)
	}
	if at.container != "" || at.npm != "" {
		t.Errorf("listening on %+v", at)
	}
	for _, want := range []string{"container registry: not served; -container-addr serves it", "npm registry: not served; -npm-addr serves it"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("no %q at startup:\n%s", want, stderr)
		}
	}
}

func TestRunFailsLoudlyOnABadRegistryFlag(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing.pem")
	err := run(t.Context(), []string{"-addr", "127.0.0.1:0", "-registry-tls-cert", missing, "-registry-tls-key", missing}, env(nil), io.Discard, nil)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing certificate: %v", err)
	}
	at, _, stop := runOrigins(t)
	err = run(t.Context(), []string{"-addr", "127.0.0.1:0", "-npm-addr", at.api}, env(nil), io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "listen: -npm-addr") {
		t.Errorf("an address in use: %v", err)
	}
	if err := stop(); err != nil {
		t.Error(err)
	}
}

// transfers is a registry's handler with what the registries don't have yet: a
// GET that streams a blob, and a PUT that stores one.
type transfers struct {
	t       *testing.T
	origin  *registry.Origin
	blobs   blob.Store
	big     digest.Digest
	running atomic.Int64
	// arrived gets a value when a PUT has its first bytes, and cut the error its
	// reading ended with.
	arrived chan struct{}
	cut     chan error
}

func (h *transfers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.running.Add(1)
	defer h.running.Add(-1)
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		if r.Method == http.MethodGet {
			return h.origin.Blob(h.blobs, h.big, nil), nil
		}
		return h.receive, nil
	})
}

func (h *transfers) receive(_ http.ResponseWriter, r *http.Request) {
	u, err := h.blobs.Upload()
	if err != nil {
		h.t.Error(err)
		return
	}
	defer u.Cancel() //nolint:errcheck // a test
	if _, err := io.CopyN(u, r.Body, 1); err != nil {
		h.t.Error(err)
	}
	h.arrived <- struct{}{}
	_, err = io.Copy(u, r.Body)
	h.cut <- err
}

// Both registries are stopped with a pull and a push half way through, over HTTP
// and HTTPS: at once, without an error, and with no handler left running, so what
// is closed next is used by nobody.
func TestStopWithTransfersInProgress(t *testing.T) {
	t.Parallel()
	certFile, keyFile, trusting := certificate(t)
	plain := &http.Transport{}
	t.Cleanup(plain.CloseIdleConnections)
	t.Run("http", func(t *testing.T) {
		t.Parallel()
		stopWithTransfers(t, options{}, "http://", &http.Client{Transport: plain})
	})
	t.Run("https", func(t *testing.T) {
		t.Parallel()
		stopWithTransfers(t, options{registryCert: certFile, registryKey: keyFile}, "https://", trusting)
	})
}

func stopWithTransfers(t *testing.T, o options, scheme string, client *http.Client) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	origins, h := transferOrigins(t, o)
	served := make(chan error, 1)
	var stderr bytes.Buffer
	go func() { served <- command.Serve(ctx, "github-twin", origins, &stderr, nil) }()

	registries := origins[1:]
	pulls := make([]io.ReadCloser, 0, len(registries))
	gone, pushed := make(chan struct{}), make(chan struct{}, len(registries))
	for _, s := range registries {
		url := scheme + s.Listener.Addr().String()
		pulls = append(pulls, startPull(t, client, url))
		go push(t, client, url, gone, pushed)
		<-h.arrived
	}
	if n := h.running.Load(); n != 4 {
		t.Errorf("%d transfers in progress, want 4", n)
	}

	cancel()
	if err := <-served; err != nil {
		t.Errorf("serve: %v", err)
	}
	if n := h.running.Load(); n != 0 {
		t.Errorf("%d handlers still running", n)
	}
	close(gone)
	if stderr.Len() != 0 {
		t.Errorf("it waited:\n%s", &stderr)
	}
	for _, body := range pulls {
		if n, err := io.Copy(io.Discard, body); err == nil {
			t.Errorf("a pull that was cut ended well, after %d bytes", n)
		}
		_ = body.Close()
		if err := <-h.cut; err == nil {
			t.Error("a push that was cut ended well")
		}
		<-pushed
	}
	if err := h.blobs.Source(func(db projection.DB) error {
		if n := blobtest.Count(db); n != 1 {
			t.Errorf("%d blobs, want the one pulled and no upload", n)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}

// transferOrigins is the command's own servers, on free ports, but for what the
// registries answer.
func transferOrigins(t *testing.T, o options) ([]*command.Server, *transfers) {
	t.Helper()
	const free = "127.0.0.1:0"
	o.addr, o.containerAddr, o.npmAddr, o.ClockMode = free, free, free, "manual"
	cert, err := o.registryTLS()
	if err != nil {
		t.Fatal(err)
	}
	ls, err := o.listen(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ls.close)
	tw, err := o.newTwin(io.Discard, ls.api.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tw.Close() })
	big := make([]byte, 32<<20) // far more than the sockets hold
	h := &transfers{
		t: t, blobs: tw.Blobs(), big: digest.FromBytes(big), arrived: make(chan struct{}), cut: make(chan error, 2),
		origin: registry.New(tw, registry.Config{Fail: func(_ http.ResponseWriter, message string) { t.Error(message) }}),
	}
	if err := tw.Exclusive(func() error {
		return tw.UseUp(func(tx projection.Tx) error { return blob.Keep(tx, blob.NewRef(big)) })
	}); err != nil {
		t.Fatal(err)
	}
	origins := o.origins(ls, http.NotFoundHandler(), tw, cert)
	origins[1].Handler, origins[2].Handler = h, h
	return origins, h
}

// startPull reads the start of a pull, and leaves the rest.
func startPull(t *testing.T, client *http.Client, url string) io.ReadCloser {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(io.Discard, res.Body, 1000); err != nil {
		t.Fatal(err)
	}
	return res.Body
}

// push sends the start of a body, and no more until the server is gone. Only then
// does the body end: Go's client waits for that before it says what went wrong.
func push(t *testing.T, client *http.Client, url string, gone <-chan struct{}, done chan<- struct{}) {
	t.Helper()
	defer func() { done <- struct{}{} }()
	body, w := io.Pipe()
	go func() {
		_, _ = io.WriteString(w, "a start")
		<-gone
		_ = w.CloseWithError(io.ErrUnexpectedEOF)
	}()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, url, body)
	if err != nil {
		t.Error(err)
		return
	}
	res, err := client.Do(req)
	if err != nil {
		return // cut off, as it is to be
	}
	_ = res.Body.Close()
	t.Errorf("a push that was cut was answered %d", res.StatusCode)
}
