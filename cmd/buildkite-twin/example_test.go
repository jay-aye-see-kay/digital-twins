package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/buildkite/go-buildkite/v5"

	"github.com/jay-aye-see-kay/digital-twins/examples/buildkite/backend"
	"github.com/jay-aye-see-kay/digital-twins/examples/buildkite/report"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// client is Buildkite's own Go client with a new token of Owen's that has some scopes.
func (s serving) client(scopes ...string) *buildkite.Client {
	s.t.Helper()
	const token = "fake-token-of-an-example"
	s.tell(world.Owen, orgdomain.APITokenIssued{Token: token, User: world.Owen, Organization: "acme", Description: "An example", Scopes: []string{strings.Join(scopes, `","`)}})
	c, err := buildkite.NewClient(buildkite.WithBaseURL(s.url), buildkite.WithTokenAuth(token), buildkite.WithMaxRetries(0))
	if err != nil {
		s.t.Fatal(err)
	}
	return c
}

// started is a backend of examples/buildkite that hears the twin.
func (s serving) started() *backend.Backend {
	s.t.Helper()
	// The scopes that the example's comment names.
	client := s.client("read_builds", "write_builds", "read_build_logs", "read_artifacts", "read_clusters", "read_notification_services", "write_notification_services")
	mux := http.NewServeMux()
	hook := httptest.NewServer(mux)
	s.t.Cleanup(hook.Close)
	b, err := backend.New(s.t.Context(), backend.Settings{Client: client, Organization: world.Org, HookURL: hook.URL + "/webhook", Secret: "a-secret"})
	if err != nil {
		s.t.Fatal(err)
	}
	mux.Handle("POST /webhook", b)
	return b
}

// ship is a pipeline whose first job uploads the rest: tests, a block that asks for a
// version, and a deploy.
const ship = `steps:
  - label: ":pipeline:"
    command: buildkite-agent pipeline upload
`

const uploaded = `steps:
  - label: Tests
    key: tests
    command: make test
    artifact_paths: reports/*
  - block: Deploy?
    key: approve
    fields: [{text: Version, key: version}]
  - label: Deploy
    key: deploy
    command: make deploy
`

// TestConsumerRunsBuildsByWebhook: the backend of examples/buildkite makes a pipeline and
// runs builds of it to their end on a wall clock, hearing of each by its webhook, with a
// harness that says only how jobs go: one that is retried and opened, with a log and an
// artifact read, one that fails for good, one that is held, and several at once.
func TestConsumerRunsBuildsByWebhook(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-run")
	s.unlimited()
	b := s.started()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()

	client, err := buildkite.NewClient(buildkite.WithBaseURL(s.url), buildkite.WithTokenAuth(world.OwenToken)) // who may make a pipeline
	if err != nil {
		t.Fatal(err)
	}
	clusters, _, err := client.Clusters.List(ctx, world.Org, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Pipelines.Create(ctx, world.Org, buildkite.CreatePipeline{Name: "Ship", Repository: "git@github.com:acme/ship.git", ClusterID: clusters[0].ID, Configuration: ship}); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{
		`{"name":":pipeline:","run_for":0,"outcome":{"exit_status":0,"uploads":[{"definition":` + quoted(uploaded) + `}]}}`,
		// The branch flaky fails once, and broken always.
		`{"name":"tests","labels":["branch=flaky","retry=0"],"run_for":0,"outcome":{"exit_status":1,"log":"--- FAIL: TestShip\n","artifacts":[{"path":"reports/tests.txt","mime_type":"text/plain","content":"1 failed"}]}}`,
		`{"name":"tests","labels":["branch=broken"],"run_for":0,"outcome":{"exit_status":1,"log":"--- FAIL: TestShip\n"}}`,
		`{"name":"tests","run_for":0,"outcome":{"exit_status":0,"log":"ok\n","artifacts":[{"path":"reports/tests.txt","mime_type":"text/plain","content":"all passed"}]}}`,
		`{"name":"deploy","run_for":0,"outcome":{"exit_status":0,"log":"deployed\n"}}`,
	} {
		s.harness(http.MethodPost, "runners", rule)
	}
	order := func(branch string) backend.Order {
		return backend.Order{
			Pipeline: "ship", Build: buildkite.CreateBuild{Commit: "HEAD", Branch: branch, Message: "Ship it"},
			Open: map[string]map[string]string{"approve": {"version": "1.2.0"}}, Artifacts: "reports/*",
		}
	}

	got, err := b.Run(ctx, order("flaky"))
	if err != nil || got.Build.State != "passed" || !slices.Equal(got.Retried, []string{"Tests"}) || got.Build.MetaData["version"] != "1.2.0" {
		t.Errorf("a flaky build: %+v, %v", got, err)
	}
	if want := map[string]string{"reports/tests.txt": "all passed"}; !reflect.DeepEqual(got.Files, want) || len(got.Failed) > 0 {
		t.Errorf("it left %v, and %v failed", got.Files, got.Failed)
	}

	got, err = b.Run(ctx, order("broken"))
	if err != nil || got.Build.State != "failed" || !reflect.DeepEqual(got.Failed, map[string]string{"Tests": "--- FAIL: TestShip\n"}) {
		t.Errorf("a broken build: %+v, %v", got, err)
	}

	held := order("main")
	held.Open = nil
	if got, err = b.Run(ctx, held); err == nil || !got.Build.Blocked {
		t.Errorf("a held build: %+v, %v", got, err)
	}

	const several = 5
	numbers := make(chan int, several)
	for range several {
		go func() {
			got, err := b.Run(ctx, order("main"))
			if err != nil || got.Build.State != "passed" {
				t.Errorf("one of several: %+v, %v", got, err)
			}
			numbers <- got.Build.Number
		}()
	}
	all := make([]int, several)
	for i := range all {
		all[i] = <-numbers
	}
	if slices.Sort(all); !slices.Equal(all, []int{4, 5, 6, 7, 8}) {
		t.Errorf("the builds are %v", all)
	}
}

// TestConsumerMissesAWebhook: while the backend can't be reached its build finishes, and it
// finds out as it catches up. Nothing is sent again.
func TestConsumerMissesAWebhook(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-run=false")
	s.unlimited()
	b := s.started()
	ended := make(chan backend.Result, 1)
	go func() {
		got, err := b.Run(t.Context(), backend.Order{Pipeline: world.Docs, Build: buildkite.CreateBuild{Commit: "HEAD", Branch: "main", Message: "Nobody hears"}})
		if err != nil {
			t.Error(err)
		}
		ended <- got
	}()
	// On a step clock a webhook waits for the harness to have it delivered, which it never does.
	s.harness(http.MethodPost, "runners", `{"run_for":1,"outcome":{"exit_status":0}}`)
	for {
		s.harness(http.MethodPost, "clock", `{"advance":"1s"}`)
		b.CatchUp()
		select {
		case got := <-ended:
			if got.Build.State != "passed" {
				t.Errorf("%+v", got.Build)
			}
			return
		case <-t.Context().Done():
			t.Fatal("it never found out")
		default:
		}
	}
}

// TestConsumerReportsOnAMonth: the report of examples/buildkite on a month of builds, which
// a harness has run by rules, finds what the harness did: which tests were flaky, how long
// each step took, and how long jobs waited.
func TestConsumerReportsOnAMonth(t *testing.T) { //nolint:funlen // one story
	t.Parallel()
	s := serveCommand(t, "--clock-run=false", "--clock-step", "0", "--clock-start", "2026-03-01T00:00:00Z")
	s.harness(http.MethodPost, "events", strings.Join([]string{
		[]eventlog.Draft{eventlog.By("owen@acme.test", orgdomain.UserCreated{Email: "owen@acme.test", Name: "Owen"})},
		[]eventlog.Draft{eventlog.By("owen@acme.test", orgdomain.OrganizationCreated{Slug: "acme", Name: "Acme"})},
		[]eventlog.Draft{eventlog.By("owen@acme.test", pipedomain.ClusterCreated{Organization: "acme", Name: "CI"})},
		[]eventlog.Draft{eventlog.By("owen@acme.test", pipedomain.QueueCreated{Organization: "acme", Cluster: "CI", Key: "default"})},
		[]eventlog.Draft{eventlog.By("owen@acme.test", pipedomain.ClusterUpdated{Organization: "acme", Cluster: "CI", DefaultQueue: "default"})},
		[]eventlog.Draft{eventlog.By("owen@acme.test", pipedomain.QueueCreated{Organization: "acme", Cluster: "CI", Key: "deploy"})},
		[]eventlog.Draft{eventlog.By("owen@acme.test", pipedomain.QueueCreated{Organization: "acme", Cluster: "CI", Key: "many"})},
	}, "\n"))
	s.unlimited()
	const shards = 130 // more than a page of jobs
	many := "steps:\n" + strings.Repeat("  - {label: Shard, command: make shard, agents: [queue=many]}\n", shards)
	s.tell(world.Owen, pipedomain.PipelineCreated{Organization: "acme", Name: "Many", Cluster: "CI", Repository: "git@github.com:acme/many.git", Configuration: RAW(quoted(many))})
	s.tell(world.Owen, pipedomain.PipelineCreated{Organization: "acme", Name: "App", Cluster: "CI", Repository: "git@github.com:acme/app.git", Configuration: RAW(quoted(`steps:
  - {label: Unit, key: unit, command: make unit}
  - {label: Browser, key: browser, command: make browser, retry: {automatic: [{exit_status: 1, limit: 2}]}}
  - {label: Lint, command: make lint, soft_fail: true}
  - wait
  - {label: Deploy, key: deploy, command: make deploy, agents: [queue=deploy]}
`))})
	for _, rule := range []string{
		// Of the first tries of the browser's tests, 7 fail, and 3 of those again; and one, of
		// another test, whose log alone says so.
		`{"name":"browser","labels":["retry=0"],"after":20,"times":7,"run_for":240,"outcome":{"exit_status":1,"artifacts":[{"path":"out/junit-1.xml","mime_type":"text/xml","content":"<testsuites><testsuite><testcase name=\"checks out\"><failure/></testcase><testcase name=\"logs in\"/></testsuite></testsuites>"}]}}`,
		`{"name":"browser","labels":["retry=1"],"times":3,"run_for":240,"outcome":{"exit_status":1,"log":"--- FAIL: checks_in (1.00s)\n"}}`,
		// Three of the unit tests fail for good, which is no flake. The lint always does.
		`{"name":"unit","after":50,"times":3,"run_for":60,"outcome":{"exit_status":1,"log":"--- FAIL: TestUnit (1.00s)\n"}}`,
		`{"name":"Lint","run_for":5,"outcome":{"exit_status":1}}`,
		// One deploy of ten waits for long.
		`{"name":"deploy","after":100,"times":20,"start_after":900,"run_for":30,"outcome":{"exit_status":0}}`,
		`{"name":"deploy","start_after":20,"run_for":30,"outcome":{"exit_status":0}}`,
		`{"name":"unit","start_after":3,"run_for":60,"outcome":{"exit_status":0}}`,
		`{"name":"browser","start_after":3,"run_for":300,"outcome":{"exit_status":0}}`,
		`{"name":"Shard","run_for":1,"outcome":{"exit_status":0}}`,
	} {
		s.harness(http.MethodPost, "runners", rule)
	}
	client := s.client("read_builds", "write_builds", "read_build_logs", "read_artifacts", "read_clusters")
	const builds = 217 // more than two pages: seven a day in March
	for i := range builds {
		if _, _, err := client.Builds.Create(t.Context(), world.Org, "app", buildkite.CreateBuild{Commit: "HEAD", Branch: "main", Message: fmt.Sprintf("Change %d", i)}); err != nil {
			t.Fatal(err)
		}
		s.harness(http.MethodPost, "clock", `{"advance":"3h25m"}`)
	}
	if _, _, err := client.Builds.Create(t.Context(), world.Org, "many", buildkite.CreateBuild{Commit: "HEAD", Branch: "main", Message: "Shards"}); err != nil {
		t.Fatal(err)
	}
	s.harness(http.MethodPost, "clock", `{"advance":"24h"}`)
	if _, _, err := client.Builds.Create(t.Context(), world.Org, "app", buildkite.CreateBuild{Commit: "HEAD", Branch: "main", Message: "In April"}); err != nil {
		t.Fatal(err)
	}

	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	got, err := report.Reader{Client: client, Organization: world.Org}.Read(t.Context(), from, from.AddDate(0, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	flakes := map[string]int{}
	for _, one := range got.Flaky {
		flakes[one.Pipeline+"/"+one.Step+" "+one.Test] = len(one.Builds)
	}
	if want := map[string]int{"app/browser checks out": 7, "app/browser checks_in": 3}; !reflect.DeepEqual(flakes, want) {
		t.Errorf("flaky are %v, want %v", got.Flaky, want)
	}
	// Three builds had no deploy, and ten jobs were retries.
	if want := builds + 1; got.Builds != want || got.Jobs != 4*builds+10+shards || got.States["passed"] != want-3 || got.States["failed"] != 3 {
		t.Errorf("%d builds with %d jobs: %v", got.Builds, got.Jobs, got.States)
	}
	wantSteps := []report.Times{
		{Name: "app/browser", Count: builds, Median: 300 * time.Second, P95: 300 * time.Second},
		{Name: "app/unit", Count: builds - 3, Median: time.Minute, P95: time.Minute},
		{Name: "app/deploy", Count: builds - 3, Median: 30 * time.Second, P95: 30 * time.Second},
		{Name: "many/Shard", Count: shards, Median: time.Second, P95: time.Second},
	}
	if !reflect.DeepEqual(got.Steps, wantSteps) {
		t.Errorf("the steps are\n%v, want\n%v", got.Steps, wantSteps)
	}
	wantQueues := []report.Times{
		{Name: "CI/deploy", Count: builds - 3, Median: 20 * time.Second, P95: 15 * time.Minute},
		{Name: "CI/default", Count: 3*builds + 10, Median: 3 * time.Second, P95: 3 * time.Second},
		{Name: "CI/many", Count: shards},
	}
	if !reflect.DeepEqual(got.Queues, wantQueues) {
		t.Errorf("the queues are\n%v, want\n%v", got.Queues, wantQueues)
	}
}
