package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestFetchesOfNpmsPages: the requests that npm's own pages show, of the example world's
// packages in place of theirs, with no client: docs/download-counts.md, REGISTRY-API.md and
// responses/package-metadata.md of github.com/npm/registry at ae49abf1.
func TestFetchesOfNpmsPages(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld)
	const abbreviated = "application/vnd.npm.install-v1+json"
	for _, c := range []struct {
		url, accept string
		status      int
		has         string
	}{
		{s.downloads + "/downloads/point/last-day", "", 200, `"start":"2025-12-31","end":"2025-12-31"}`},
		{s.downloads + "/downloads/point/2025-02-01", "", 200, `"start":"2025-02-01","end":"2025-02-01"}`},
		{s.downloads + "/downloads/point/last-week/acme-cli", "", 200, `"start":"2025-12-25","end":"2025-12-31","package":"acme-cli"}`},
		{s.downloads + "/downloads/point/2025-02-01:2025-02-08/acme-cli", "", 200, `"start":"2025-02-01","end":"2025-02-08","package":"acme-cli"}`},
		{s.downloads + "/downloads/point/last-month/@acme/web", "", 200, `"start":"2025-12-02","end":"2025-12-31","package":"@acme/web"}`},
		{s.downloads + "/downloads/range/last-week", "", 200, `{"start":"2025-12-25","end":"2025-12-31","downloads":[{"downloads":`},
		{s.downloads + "/downloads/range/last-month/acme-cli", "", 200, `"package":"acme-cli","downloads":[{"downloads":`},
		{s.downloads + "/downloads/point/last-day/acme-cli,acme-charts", "", 200, `{"acme-cli":{"downloads":`},
		{s.downloads + "/downloads/point/last-day/@acme/web,@acme/charts", "", 400, `scoped packages are not currently supported in bulk lookups`}, // "you cannot request"
		{s.downloads + "/versions/acme-cli/last-week", "", 200, `{"package":"acme-cli","downloads":{"1.0.0":`},
		{s.downloads + "/versions/@acme%2Fweb/last-week", "", 200, `{"package":"@acme/web","downloads":{"1.0.0":`},
		{s.registry + "/", "", 200, `{}`},
		{s.registry + "/acme-cli", "", 200, `"readme":"# acme-cli`},
		{s.registry + "/acme-cli", abbreviated, 200, `{"name":"acme-cli","dist-tags":{"latest":"1.0.0"},"versions":{`},
		{s.registry + "/acme-cli/0.1.0", "", 200, `"version":"0.1.0"}`},
		{s.registry + "/acme-cli/latest", "", 200, `"version":"1.0.0"}`},
		{s.registry + "/-/v1/search?text=acme", "", 501, `not implemented: getsearch`},
		{s.registry + "/-/all", "", 501, `not implemented: GET /-/all`},
		// What a dashboard asks for by its own clock, in another year than the twin's.
		{s.downloads + "/downloads/range/2026-11-26:2026-12-26/acme-cli", "", 501, `Today is 2026-01-01 by the twin's clock`},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, c.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.accept != "" {
			req.Header.Set("Accept", c.accept)
		}
		resp, err := s.confined().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != c.status || !strings.Contains(string(body), c.has) {
			t.Errorf("%s: %d %.300s, %v\nwant %d with %s", c.url, resp.StatusCode, body, err, c.status, c.has)
		}
		// Any page may read it, by the browser's rule, a refusal of the twin's too.
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" && c.url != s.registry+"/" {
			t.Errorf("%s may be read by %q", c.url, got)
		}
	}
}
