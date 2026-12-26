package server_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// thousand is a thousand builds of ten jobs, all ended, as a seed.
func thousand(b *testing.B) []byte {
	b.Helper()
	w := story.New(newYear()).User(alice, "Alice")
	o := w.Organization("acme", "Acme", alice).Token(alice, all, orgdomain.Scopes()...).Cluster("Linux", "small").
		Pipeline("API", "Linux", repo, "steps:\n"+strings.Repeat("  - {command: make test, label: Tests, agents: {queue: small}}\n", 10))
	w.Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(1 << 30), RESTUser: new(1 << 30)})
	for n := range 1000 {
		build := o.Build("api", "main", "HEAD", "Try")
		for job := range 10 {
			build.Run(job, (n+job)%7/6)
		}
	}
	seed, err := w.JSONL()
	if err != nil {
		b.Fatal(err)
	}
	return seed
}

func big(b *testing.B, seed []byte) http.Handler {
	b.Helper()
	clk, err := clock.NewManual(newYear().AddDate(1, 0, 0))
	if err != nil {
		b.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = tw.Close() })
	h, err := server.New(tw, "")
	if err != nil {
		b.Fatal(err)
	}
	return h
}

// BenchmarkLoadBuilds loads a thousand builds of ten jobs.
func BenchmarkLoadBuilds(b *testing.B) {
	seed := thousand(b)
	for b.Loop() {
		big(b, seed)
	}
}

// BenchmarkListBuilds reads a page of a hundred of them, which is a tenth of what an
// analytics job reads.
func BenchmarkListBuilds(b *testing.B) {
	h := big(b, thousand(b))
	const list = "/v2/organizations/acme/builds?per_page=100"
	for name, path := range map[string]string{
		"whole": list, "last page": list + "&page=10", "no jobs": list + "&exclude_jobs=true", "neither": list + "&exclude_jobs=true&exclude_pipeline=true",
		"filtered": list + "&state=failed&branch=m*&created_from=" + newYear().Format(time.RFC3339), "one": pipelines + "/api/builds/500",
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				w := httptest.NewRecorder()
				r, err := http.NewRequestWithContext(b.Context(), http.MethodGet, path, http.NoBody)
				if err != nil {
					b.Fatal(err)
				}
				r.Header.Set("Authorization", "Bearer "+all)
				h.ServeHTTP(w, r)
				if w.Code != http.StatusOK {
					b.Fatalf("%d %s", w.Code, w.Body)
				}
				b.ReportMetric(float64(w.Body.Len())/1000, "kB")
			}
		})
	}
}
