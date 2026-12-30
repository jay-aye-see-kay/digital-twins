package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

var errOutbound = errors.New("outbound request forbidden")

type localTransport struct {
	host        string
	requestHost string
	next        http.RoundTripper
}

func (t localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != t.host || r.URL.Scheme != "http" {
		return nil, errOutbound
	}
	if t.requestHost != "" {
		r = r.Clone(r.Context())
		r.Host = t.requestHost
	}
	res, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, fmt.Errorf("local request: %w", err)
	}
	return res, nil
}

func downloadServer(t *testing.T, override bool) (string, *http.Client) {
	t.Helper()
	clk, err := clock.NewManual(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), From: twintest.Base(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	srv := httptest.NewUnstartedServer(nil)
	origin := "http://" + srv.Listener.Addr().String()
	var opts []Option
	if override {
		opts = append(opts, WithAPIURL(origin))
	}
	srv.Config.Handler, err = New(tw.Twin, opts...)
	if err != nil {
		t.Fatal(err)
	}
	srv.Start()
	t.Cleanup(srv.Close)
	parsed, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	requestHost := ""
	if override {
		requestHost = "different.invalid"
	}
	return origin, &http.Client{Transport: localTransport{host: parsed.Host, requestHost: requestHost, next: http.DefaultTransport}}
}

func downloadGet(t *testing.T, client *http.Client, target, token string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBody(t, res)
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, body
}

func tarReadme(t *testing.T, archive []byte) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := gz.Close(); err != nil {
			t.Error(err)
		}
	}()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(h.Name, "/README.md") {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
}
func zipReadme(t *testing.T, archive []byte) []byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, "/README.md") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		return b
	}
	return nil
}

func checkArchives(t *testing.T, client *http.Client, origin, token string, raw []byte) {
	t.Helper()
	for _, format := range []string{"tarball", "zipball"} {
		endpoint := origin + "/repos/acme/ops/" + format + "/main"
		noFollow := *client
		noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := noFollow.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		location := res.Header.Get("Location")
		if res.StatusCode != http.StatusFound || !strings.HasPrefix(location, origin+"/") {
			t.Fatalf("redirect: %d %s", res.StatusCode, location)
		}
		closeBody(t, res)
		status, _ := downloadGet(t, client, location, "")
		if status != http.StatusNotFound {
			t.Errorf("private archive download anonymous: %d", status)
		}
		status, archive := downloadGet(t, client, endpoint, token)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %s", format, status, archive)
		}
		_, again := downloadGet(t, client, endpoint, token)
		if !bytes.Equal(archive, again) {
			t.Errorf("%s is not deterministic", format)
		}
		found := tarReadme
		if format == "zipball" {
			found = zipReadme
		}
		if !bytes.Equal(raw, found(t, archive)) {
			t.Errorf("%s README differs", format)
		}
	}
}

// A transport allowlist proves that following redirects cannot leave the twin.
func TestLocalDownloads(t *testing.T) {
	for _, override := range []bool{false, true} {
		t.Run(map[bool]string{false: "request-origin", true: "api-url"}[override], func(t *testing.T) {
			origin, client := downloadServer(t, override)
			token := world.Token(world.Bob)
			status, body := downloadGet(t, client, origin+"/repos/acme/ops/contents/README.md", token)
			if status != 200 {
				t.Fatalf("contents: %d %s", status, body)
			}
			var file struct {
				DownloadURL string `json:"download_url"`
			}
			if err := json.Unmarshal(body, &file); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(file.DownloadURL, origin+"/") {
				t.Fatalf("download URL: %s", file.DownloadURL)
			}
			status, raw := downloadGet(t, client, file.DownloadURL, token)
			if status != 200 || len(raw) == 0 {
				t.Fatalf("raw: %d %q", status, raw)
			}
			status, _ = downloadGet(t, client, file.DownloadURL, "")
			if status != 404 {
				t.Fatalf("private raw anonymous: %d", status)
			}
			checkArchives(t, client, origin, token, raw)
		})
	}
}
