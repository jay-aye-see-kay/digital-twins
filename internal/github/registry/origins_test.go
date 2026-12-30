package registry_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/container"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry/npm"
)

// Each registry refuses in its own words, and has none of the API's headers.
func TestOriginsAnswerNotImplemented(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(*fixture) http.HandlerFunc { return nil })
	const (
		containerSays = `{"errors":[{"code":"UNSUPPORTED","message":"not implemented by the twin: `
		npmSays       = `{"error":"not implemented by the twin: `
	)
	hosts := map[string]http.Handler{"container": container.New(f.twin.Twin, ""), "npm": npm.New(f.twin.Twin, "")}
	for _, c := range []struct {
		host, method, path string
		status             int
		media, body        string
	}{
		{"container", http.MethodGet, "/", 501, "application/json", containerSays + `GET /"}]}` + "\n"},
		{"container", http.MethodPut, "/token?service=ghcr.io", 501, "application/json", containerSays + `PUT /token"}]}` + "\n"},
		{"container", http.MethodHead, "/v2/_catalog", 501, "application/json", containerSays + `HEAD /v2/_catalog"}]}` + "\n"},
		{"container", http.MethodGet, "/v2//x/../y", 501, "application/json", containerSays + `GET /v2//x/../y"}]}` + "\n"},
		{"container", http.MethodGet, "/-/ping", 501, "application/json", containerSays + `GET /-/ping"}]}` + "\n"},
		{"container", http.MethodGet, "/__control/status", 501, "application/json", containerSays + `GET /__control/status"}]}` + "\n"},
		{"npm", http.MethodGet, "/-/ping", 200, "", ""},
		{"npm", http.MethodPost, "/-/ping", 501, "text/plain; charset=utf-8", npmSays + `POST /-/ping"}` + "\n"},
		{"npm", http.MethodGet, "/-/whoami", 501, "text/plain; charset=utf-8", npmSays + `GET /-/whoami"}` + "\n"},
		{"npm", http.MethodDelete, "/@acme%2fweb", 501, "text/plain; charset=utf-8", npmSays + `DELETE /@acme%2fweb"}` + "\n"},
		{"npm", http.MethodGet, "/__control/status", 501, "text/plain; charset=utf-8", npmSays + `GET /__control/status"}` + "\n"},
	} {
		w := httptest.NewRecorder()
		hosts[c.host].ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), c.method, c.path, nil))
		res := w.Result()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		what := c.host + " " + c.method + " " + c.path
		if res.StatusCode != c.status || string(body) != c.body || res.Header.Get("Content-Type") != c.media {
			t.Errorf("%s: %d %s %s", what, res.StatusCode, res.Header.Get("Content-Type"), body)
		}
		for name, want := range map[string]string{
			"Server":                          "github.com",
			"Docker-Distribution-Api-Version": map[string]string{"container": "registry/2.0"}[c.host],
			"X-Github-Api-Version-Selected":   "",
			"X-Ratelimit-Limit":               "",
			"X-Github-Media-Type":             "",
			"Date":                            "Thu, 01 Jan 2026 01:00:00 GMT",
		} {
			if got := res.Header.Get(name); got != want {
				t.Errorf("%s: %s is %q, want %q", what, name, got, want)
			}
		}
		if res.Header.Get("X-Github-Request-Id") == "" {
			t.Errorf("%s: no request ID", what)
		}
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}
}
