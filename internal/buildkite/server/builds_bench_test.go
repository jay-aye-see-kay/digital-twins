package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// thousand is a thousand builds of ten jobs, all ended. Each of the hooks is
// where a webhook hears of all of it.
func thousand(b *testing.B, hooks ...string) []eventlog.Draft {
	b.Helper()
	w := story.New(newYear()).User(alice, "Alice")
	o := w.Organization("acme", "Acme", alice).Token(alice, all, orgdomain.Scopes()...).Cluster("Linux", "small").
		Pipeline("API", "Linux", repo, "steps:\n"+strings.Repeat("  - {command: make test, label: Tests, agents: {queue: small}}\n", 10))
	w.Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(1 << 30), RESTUser: new(1 << 30)})
	for _, url := range hooks {
		o.Webhook(url, "t", hookdomain.Events()...)
	}
	for n := range 1000 {
		build := o.Build("api", "main", "HEAD", "Try")
		for job := range 10 {
			build.Run(job, (n+job)%7/6)
		}
	}
	return draftsOf(b, w)
}

func draftsOf(b *testing.B, w *story.World) (writes []eventlog.Draft) {
	b.Helper()
	if err := w.Err(); err != nil {
		b.Fatal(err)
	}
	for _, ev := range w.Events() {
		writes = append(writes, ev.Draft())
	}
	return writes
}

// told is a twin that does the writes, and then has its clock at a time.
func told(b *testing.B, writes []eventlog.Draft, then time.Time) *twin.Twin {
	b.Helper()
	clk, err := clock.NewManual(newYear())
	if err != nil {
		b.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Webhooks: rest.NewWebhookBodies("http://bk.test")})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = tw.Close() })
	if _, _, err := tw.Do(writes...); err != nil {
		b.Fatal(err)
	}
	if _, err := tw.SetClock(then); err != nil {
		b.Fatal(err)
	}
	return tw
}

func big(b *testing.B, writes []eventlog.Draft) http.Handler {
	b.Helper()
	tw := told(b, writes, newYear().AddDate(1, 0, 0))
	h, err := server.New(tw, "")
	if err != nil {
		b.Fatal(err)
	}
	return h
}

// BenchmarkLoadBuilds tells a thousand builds of ten jobs.
func BenchmarkLoadBuilds(b *testing.B) {
	writes := thousand(b)
	for b.Loop() {
		big(b, writes)
	}
}

// BenchmarkLoadWebhooks tells them with a webhook that is told of all of it, some
// 34,000 times.
func BenchmarkLoadWebhooks(b *testing.B) {
	writes := thousand(b, "http://127.0.0.1:1/")
	for b.Loop() {
		big(b, writes)
	}
}

// BenchmarkListWebhooks lists them, whose bodies are made for it, and a page of them.
func BenchmarkListWebhooks(b *testing.B) {
	h := big(b, thousand(b, "http://127.0.0.1:1/"))
	for name, query := range map[string]string{"all": "", "all without bodies": "?bodies=false", "a page": "?limit=100", "owed": "?state=owed"} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequestWithContext(b.Context(), http.MethodGet, "/__control/webhooks"+query, nil))
				b.ReportMetric(float64(w.Body.Len())/1e6, "MB")
			}
		})
	}
}

// BenchmarkListBuilds reads a page of a hundred of them, which is a tenth of what an
// analytics job reads.
func BenchmarkListBuilds(b *testing.B) {
	h := big(b, thousand(b))
	const list = "/v2/organizations/acme/builds?per_page=100"
	benchmarkReads(b, h, map[string]string{
		"whole": list, "last page": list + "&page=10", "no jobs": list + "&exclude_jobs=true", "neither": list + "&exclude_jobs=true&exclude_pipeline=true",
		"filtered": list + "&state=failed&branch=m*&created_from=" + newYear().Format(time.RFC3339), "one": pipelines + "/api/builds/500",
	})
}

func benchmarkReads(b *testing.B, h http.Handler, paths map[string]string) {
	b.Helper()
	for name, path := range paths {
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

// BenchmarkArtifacts reads pages of the 5,000 artifacts that a job can have.
func BenchmarkArtifacts(b *testing.B) {
	w := story.New(newYear()).User(alice, "Alice")
	o := w.Organization("acme", "Acme", alice).Token(alice, all, orgdomain.Scopes()...).Cluster("Linux", "small").Agent("ci-1", "Linux").
		Pipeline("API", "Linux", repo, "steps: [{command: make}]")
	w.Do(eventlog.HarnessActor, orgdomain.RateLimitsSet{Organization: "acme", REST: new(1 << 30), RESTUser: new(1 << 30)}).Step(0)
	build := o.Build("api", "main", "HEAD", "Try").By("ci-1").Accept(0).Start(0)
	for n := range 5000 {
		build.Artifact(0, fmt.Sprintf("log/%d/%d.txt", n%10, n), "text/plain", "fine")
	}
	writes := draftsOf(b, w)
	const list = pipelines + "/api/builds/1/artifacts?per_page=100"
	benchmarkReads(b, big(b, writes), map[string]string{"first": list, "last": list + "&page=50", "filtered": list + "&state=expired&path=log/7/*&page=5"})
}

// BenchmarkLargeBuild tells the progress of a build of 4,000 jobs, the most there can be.
func BenchmarkLargeBuild(b *testing.B) {
	w := story.New(newYear()).User(alice, "Alice")
	o := w.Organization("acme", "Acme", alice).Cluster("Linux", "small").Pipeline("API", "Linux", repo, "steps:\n"+strings.Repeat("  - {command: make test, agents: {queue: small}}\n", 4000))
	build := o.Build("api", "main", "HEAD", "Try")
	for job := range 100 {
		build.Run(job, 0)
	}
	writes := draftsOf(b, w)
	for b.Loop() {
		big(b, writes)
	}
	b.ReportMetric(float64(b.Elapsed().Milliseconds())/float64(b.N)/300, "ms/event")
}

// BenchmarkRuledBuilds runs a thousand builds of ten jobs by one rule, from when they are
// asked for to when the last is over: 32,000 events.
func BenchmarkRuledBuilds(b *testing.B) {
	for name, c := range map[string]struct {
		apart  time.Duration // from one build to the next
		agents int           // that the rule gives the jobs to, or 0 for none named
	}{"one after the other": {time.Second, 0}, "all at once": {0, 0}, "all at once for 100 agents": {0, 100}} {
		b.Run(name, func(b *testing.B) {
			w := story.New(newYear()).User(alice, "Alice")
			o := w.Organization("acme", "Acme", alice).Cluster("Linux", "small").
				Pipeline("API", "Linux", repo, "steps:\n"+strings.Repeat("  - {command: make test, label: Tests, agents: {queue: small}}\n", 10))
			rule := runners.Rule[builddomain.Outcome]{StartAfter: 2000, RunFor: new(int64(30)), Outcome: &builddomain.Outcome{ExitStatus: new(0), Log: new(blob.Text("--- Tests\nok\n"))}}
			for n := range c.agents {
				o.Agent(fmt.Sprintf("ci-%d", n), "Linux")
				rule.Runner = "*"
			}
			w.Do(eventlog.HarnessActor, runners.Scripted[builddomain.Outcome]{Rule: rule}).Step(c.apart)
			for range 1000 {
				o.Build("api", "main", "HEAD", "Try")
			}
			writes := draftsOf(b, w)
			for b.Loop() {
				tw := told(b, writes, newYear().Add(30*time.Minute))
				if _, err := tw.AdvanceClock(7 * 24 * time.Hour); err != nil {
					b.Fatal(err)
				}
				if s, err := tw.Status(); err != nil || s.Seq < 31000 {
					b.Fatalf("%d events, %v", s.Seq, err)
				}
				_ = tw.Close()
			}
		})
	}
}
