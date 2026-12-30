package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/buildkite/go-buildkite/v5"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TestGoBuildkite calls every method of Buildkite's own Go client, at the version in
// go.mod, against the command with the example world, and holds what came of each against
// testdata/go-buildkite.txt: an answer that the client reads, and in which it finds what
// was sent, or a refusal by name. After an upgrade of the client, or an operation more in
// the twin, run it with TWIN_GO_BUILDKITE_UPDATE=1 and read what changed.
func TestGoBuildkite(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-run=false")
	s.unlimited()
	s.tell("owen@acme.test", builddomain.AgentConnected{Organization: "acme", Name: "ci-1", Cluster: "Default cluster", Tags: []string{"os=linux"}, Hostname: "ci-1.test", Version: "3.1.0"})
	c := newCalls(t, s)
	c.served()
	c.theRest()

	const file = "testdata/go-buildkite.txt"
	got := "# What each method of github.com/buildkite/go-buildkite " + buildkite.Version + " is answered with.\n" +
		"# Made by TestGoBuildkite with TWIN_GO_BUILDKITE_UPDATE=1.\n" + strings.Join(slices.Sorted(slices.Values(c.lines)), "\n") + "\n"
	if os.Getenv("TWIN_GO_BUILDKITE_UPDATE") != "" {
		if err := os.WriteFile(file, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil || string(want) != got {
		t.Errorf("%s isn't what the client is answered (%v), which is\n%s", file, err, got)
	}
}

// calls is the client, and what came of what it was asked.
type calls struct {
	t     *testing.T
	s     serving
	bk    *buildkite.Client
	last  exchange
	made  map[string]bool
	lines []string
}

// exchange is one request of the client's and its answer.
type exchange struct {
	method, url string
	status      int
	body        []byte
}

// RoundTrip notes each request and its answer.
func (c *calls) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err //nolint:wrapcheck // the client's to wrap
	}
	defer resp.Body.Close() //nolint:errcheck // read to its end
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	c.last = exchange{r.Method, r.URL.String(), resp.StatusCode, body}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

func newCalls(t *testing.T, s serving) *calls {
	t.Helper()
	c := &calls{t: t, s: s, made: map[string]bool{}}
	var err error
	if c.bk, err = buildkite.NewClient(buildkite.WithBaseURL(s.url), buildkite.WithTokenAuth(world.OwenToken), buildkite.WithHTTPClient(&http.Client{Transport: c}), buildkite.WithMaxRetries(0)); err != nil {
		t.Fatal(err)
	}
	return c
}

// noted writes down what the last request was answered with.
func (c *calls) noted(name string) {
	c.made[name] = true
	answer := http.StatusText(c.last.status)
	var refusal twinsRefusal
	if c.last.status >= http.StatusBadRequest && json.Unmarshal(c.last.body, &refusal) == nil {
		if answer = refusal.Message; refusal.Operation != "" {
			answer = refusal.Operation + ", " + refusal.Message
		}
	}
	c.lines = append(c.lines, fmt.Sprintf("%s: %d %s", name, c.last.status, answer))
}

// reads is a call that the twin serves, and what the client made of it: all that it has a
// field for has to be there as it was sent.
func reads[T any](c *calls, name string, call func() (T, *buildkite.Response, error)) T {
	c.t.Helper()
	got, _, err := call()
	c.noted(name)
	if err != nil {
		c.t.Errorf("%s: %v\n%s", name, err, c.last.body)
		return got
	}
	for _, lost := range lostIn(c.t, c.last.body, got) {
		c.t.Errorf("%s: %s", name, lost)
	}
	return got
}

// lostIn is what a value that the client read from a body has otherwise than the body.
func lostIn(t *testing.T, body []byte, value any) []string {
	t.Helper()
	typed, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var sent, read any
	if err := errors.Join(json.Unmarshal(body, &sent), json.Unmarshal(typed, &read)); err != nil {
		t.Fatal(err)
	}
	return differences("", sent, read)
}

// differences are what the client's value has that isn't what was sent. It leaves out
// what is empty, so a null and an empty text are the same to it.
func differences(at string, sent, read any) []string {
	switch read := read.(type) {
	case map[string]any:
		object, ok := sent.(map[string]any)
		if !ok {
			if empty(read) {
				return nil
			}
			return []string{fmt.Sprintf("%s is %v, and was sent as %v", at, read, sent)}
		}
		var out []string
		for name, value := range read {
			out = append(out, differences(at+"."+name, object[name], value)...)
		}
		return out
	case []any:
		list, ok := sent.([]any)
		if !ok || len(list) != len(read) {
			return []string{fmt.Sprintf("%s has %d, and was sent as %v", at, len(read), sent)}
		}
		var out []string
		for i := range read {
			out = append(out, differences(fmt.Sprintf("%s[%d]", at, i), list[i], read[i])...)
		}
		return out
	case string:
		text, _ := sent.(string)
		a, err := time.Parse(time.RFC3339, text)
		b, err2 := time.Parse(time.RFC3339, read)
		if text == read || err == nil && err2 == nil && a.Equal(b) {
			return nil
		}
	default:
		if sent == read || sent == nil && empty(read) {
			return nil
		}
	}
	return []string{fmt.Sprintf("%s is %v, and was sent as %v", at, read, sent)}
}

// empty is whether there is nothing in what the client read.
func empty(v any) bool {
	if object, ok := v.(map[string]any); ok {
		for _, value := range object {
			if !empty(value) {
				return false
			}
		}
		return true
	}
	return v == nil || reflect.ValueOf(v).IsZero()
}

// does is a call that is served and answers nothing to read.
func (c *calls) does(name string, call func() (*buildkite.Response, error)) {
	c.t.Helper()
	_, err := call()
	c.noted(name)
	if err != nil {
		c.t.Errorf("%s: %v\n%s", name, err, c.last.body)
	}
}

// theRest calls every method that hasn't been called, with the organisation and else a
// word for each text. Its answer has to be a refusal by name.
func (c *calls) theRest() {
	c.t.Helper()
	client := reflect.ValueOf(c.bk).Elem()
	for i := range client.NumField() {
		field := client.Type().Field(i)
		if field.Type.Kind() != reflect.Pointer || !strings.Contains(field.Type.Elem().Name(), "Service") {
			continue
		}
		service := client.Field(i)
		for j := range service.NumMethod() {
			name := field.Name + "." + service.Type().Method(j).Name
			if c.made[name] {
				continue
			}
			c.last = exchange{}
			service.Method(j).Call(c.arguments(service.Method(j).Type()))
			c.noted(name)
			if c.last.status != http.StatusNotImplemented {
				c.t.Errorf("%s is answered with a %d: write a call of it in served, or its path in askedByClients\n%s", name, c.last.status, c.last.body)
			}
		}
	}
}

// arguments are some that a method sends a request with.
func (c *calls) arguments(method reflect.Type) []reflect.Value {
	args := make([]reflect.Value, method.NumIn())
	text := world.Org // the first; the others are x
	for i := range args {
		switch in := method.In(i); {
		case in == reflect.TypeFor[context.Context]():
			args[i] = reflect.ValueOf(c.t.Context())
		case in == reflect.TypeFor[io.Writer]():
			args[i] = reflect.ValueOf(io.Discard)
		case in == reflect.TypeFor[buildkite.CreatePackageInput](): // it reads the package first
			args[i] = reflect.ValueOf(buildkite.CreatePackageInput{Package: strings.NewReader("x"), Filename: "x"})
		case in == reflect.TypeFor[buildkite.ReleaseResourceCreate](): // it looks at these two before it asks
			args[i] = reflect.ValueOf(buildkite.ReleaseResourceCreate{Name: "x", Deployable: buildkite.ReleaseDeployableRef{ID: "x"}})
		case strings.HasSuffix(in.Name(), "Ref"):
			args[i] = reflect.New(in).Elem()
			args[i].FieldByName("ID").SetString("x")
		case in.Kind() == reflect.String:
			args[i] = reflect.ValueOf(text).Convert(in)
			text = "x"
		default:
			args[i] = reflect.Zero(in)
		}
	}
	return args
}

// served calls what the twin serves, as somebody would who has read the client's documentation.
func (c *calls) served() {
	ctx, bk, org := c.t.Context(), c.bk, world.Org
	reads(c, "User.CurrentUser", func() (buildkite.User, *buildkite.Response, error) { return bk.User.CurrentUser(ctx) })
	reads(c, "AccessTokens.Get", func() (buildkite.AccessToken, *buildkite.Response, error) { return bk.AccessTokens.Get(ctx) })
	reads(c, "Organizations.List", func() ([]buildkite.Organization, *buildkite.Response, error) {
		return bk.Organizations.List(ctx, &buildkite.OrganizationListOptions{Page: 1, PerPage: 5})
	})
	reads(c, "Organizations.Get", func() (buildkite.Organization, *buildkite.Response, error) { return bk.Organizations.Get(ctx, org) })
	c.pipelines(c.clusters())
	c.builds()
	c.agents()
	c.services()
	c.does("AccessTokens.Revoke", func() (*buildkite.Response, error) { // the last, and then another token
		other, err := buildkite.NewClient(buildkite.WithBaseURL(c.s.url), buildkite.WithTokenAuth(world.BobToken), buildkite.WithHTTPClient(&http.Client{Transport: c}))
		if err != nil {
			return nil, err //nolint:wrapcheck // a test's
		}
		return other.AccessTokens.Revoke(ctx)
	})
}

func (c *calls) clusters() (cluster string) {
	ctx, bk, org := c.t.Context(), c.bk, world.Org
	clusters := reads(c, "Clusters.List", func() ([]buildkite.Cluster, *buildkite.Response, error) { return bk.Clusters.List(ctx, org, nil) })
	cluster = clusters[0].ID
	reads(c, "Clusters.Get", func() (buildkite.Cluster, *buildkite.Response, error) { return bk.Clusters.Get(ctx, org, cluster) })
	queue := reads(c, "ClusterQueues.Create", func() (buildkite.ClusterQueue, *buildkite.Response, error) {
		return bk.ClusterQueues.Create(ctx, org, cluster, buildkite.ClusterQueueCreate{Key: "gpu", Description: "With a GPU", RetryAgentAffinity: buildkite.RetryAgentAffinityPreferDifferent})
	}).ID
	reads(c, "ClusterQueues.List", func() ([]buildkite.ClusterQueue, *buildkite.Response, error) {
		return bk.ClusterQueues.List(ctx, org, cluster, nil)
	})
	reads(c, "ClusterQueues.Pause", func() (buildkite.ClusterQueue, *buildkite.Response, error) {
		return bk.ClusterQueues.Pause(ctx, org, cluster, queue, buildkite.ClusterQueuePause{Note: "A new driver"})
	})
	if got := reads(c, "ClusterQueues.Get", func() (buildkite.ClusterQueue, *buildkite.Response, error) {
		return bk.ClusterQueues.Get(ctx, org, cluster, queue)
	}); !got.DispatchPaused || got.DispatchPausedNote != "A new driver" {
		c.t.Errorf("the paused queue is %+v", got)
	}
	c.does("ClusterQueues.Resume", func() (*buildkite.Response, error) { return bk.ClusterQueues.Resume(ctx, org, cluster, queue) })
	return cluster
}

func (c *calls) pipelines(cluster string) {
	ctx, bk, org := c.t.Context(), c.bk, world.Org
	reads(c, "Pipelines.Create", func() (buildkite.Pipeline, *buildkite.Response, error) {
		return bk.Pipelines.Create(ctx, org, buildkite.CreatePipeline{
			Name: "Nightly", Repository: "git@github.com:acme/api.git", ClusterID: cluster, Tags: []string{"night"},
			Configuration:             "steps:\n  - command: make soak\n    artifact_paths: \"logs/**\"\n    timeout_in_minutes: 30\n    agents: [queue=gpu]\n    env: {SOAK: \"1h\"}\n",
			DefaultCommandStepTimeout: 60, Description: "What takes all night",
		})
	})
	reads(c, "Pipelines.List", func() ([]buildkite.Pipeline, *buildkite.Response, error) {
		return bk.Pipelines.List(ctx, org, &buildkite.PipelineListOptions{Name: "night"})
	})
	if got := reads(c, "Pipelines.Get", func() (buildkite.Pipeline, *buildkite.Response, error) { return bk.Pipelines.Get(ctx, org, "nightly") }); len(got.Steps) != 1 || got.Steps[0].Env["SOAK"] != "1h" {
		c.t.Errorf("the pipeline's steps are %+v", got.Steps)
	}
	reads(c, "Pipelines.Update", func() (buildkite.Pipeline, *buildkite.Response, error) {
		return bk.Pipelines.Update(ctx, org, "nightly", buildkite.UpdatePipeline{Description: buildkite.Some(""), Name: buildkite.Some("Soak"), SkipQueuedBranchBuilds: buildkite.Some(false)})
	})
	c.does("Pipelines.Archive", func() (*buildkite.Response, error) { return bk.Pipelines.Archive(ctx, org, "soak") })
	c.does("Pipelines.Unarchive", func() (*buildkite.Response, error) { return bk.Pipelines.Unarchive(ctx, org, "soak") })
	c.does("Pipelines.Delete", func() (*buildkite.Response, error) { return bk.Pipelines.Delete(ctx, org, "soak") })
}

func (c *calls) builds() { //nolint:funlen // a list
	ctx, bk, org := c.t.Context(), c.bk, world.Org
	created := reads(c, "Builds.Create", func() (buildkite.Build, *buildkite.Response, error) {
		return bk.Builds.Create(ctx, org, world.Web, buildkite.CreateBuild{Commit: "HEAD", Branch: "main", Message: "By the client", Env: map[string]string{"A": "1"}, MetaData: map[string]string{"ticket": "WEB-7"}})
	})
	number := strconv.Itoa(created.Number)
	c.s.tell("agent:acme/ci-1", builddomain.JobAccepted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: RAW(number)}, Job: new(0)}})
	c.s.tell("agent:acme/ci-1", builddomain.JobStarted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: RAW(number)}, Job: new(0)}})
	c.s.tell("agent:acme/ci-1", builddomain.ArtifactUploaded{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: RAW(number)}, Job: new(0)}, Path: "logs/junit.xml", MimeType: "text/xml", Content: new(blob.Text("<testsuite/>"))})
	c.s.tell("agent:acme/ci-1", builddomain.JobFinished{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: RAW(number)}, Job: new(0)}, ExitStatus: new(0), Log: new(blob.Text("--- Tests\nok\n"))})

	month := &buildkite.BuildsListOptions{CreatedFrom: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), CreatedTo: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC), Branch: []string{"main"}, IncludeRetriedJobs: true, MetaData: buildkite.MetaDataFilters{MetaData: map[string]string{"ticket": "WEB-7"}}}
	for name, call := range map[string]func() ([]buildkite.Build, *buildkite.Response, error){
		"Builds.List":      func() ([]buildkite.Build, *buildkite.Response, error) { return bk.Builds.List(ctx, month) },
		"Builds.ListByOrg": func() ([]buildkite.Build, *buildkite.Response, error) { return bk.Builds.ListByOrg(ctx, org, month) },
		"Builds.ListByPipeline": func() ([]buildkite.Build, *buildkite.Response, error) {
			return bk.Builds.ListByPipeline(ctx, org, world.Web, month)
		},
	} {
		if got := reads(c, name, call); len(got) != 1 || got[0].ID != created.ID {
			c.t.Errorf("%s has %d builds", name, len(got))
		}
	}
	build := reads(c, "Builds.Get", func() (buildkite.Build, *buildkite.Response, error) {
		return bk.Builds.Get(ctx, org, world.Web, number, &buildkite.BuildGetOptions{JobStates: []string{"passed", "blocked"}})
	})
	jobs := reads(c, "Jobs.ListByBuild", func() (buildkite.JobsList, *buildkite.Response, error) {
		return bk.Jobs.ListByBuild(ctx, org, world.Web, number, &buildkite.JobsListOptions{PerPage: 2})
	})
	next, err := jobs.Links.Next.ToOptions()
	if err != nil || len(jobs.Items) != 2 || len(build.Jobs) != 3 {
		c.t.Fatalf("%d jobs in a page, %d in the build, %v", len(jobs.Items), len(build.Jobs), err)
	}
	reads(c, "Jobs.ListByBuild", func() (buildkite.JobsList, *buildkite.Response, error) {
		return bk.Jobs.ListByBuild(ctx, org, world.Web, number, next)
	})
	tests, block := jobs.Items[0].ID, jobs.Items[1].ID
	reads(c, "Jobs.GetJob", func() (buildkite.Job, *buildkite.Response, error) {
		return bk.Jobs.GetJob(ctx, org, world.Web, number, tests)
	})
	reads(c, "Jobs.GetJobByOrg", func() (buildkite.Job, *buildkite.Response, error) { return bk.Jobs.GetJobByOrg(ctx, org, tests) })
	reads(c, "Jobs.GetJobLog", func() (buildkite.JobLog, *buildkite.Response, error) {
		return bk.Jobs.GetJobLog(ctx, org, world.Web, number, tests)
	})
	reads(c, "Jobs.GetJobEnvironmentVariables", func() (buildkite.JobEnvs, *buildkite.Response, error) {
		return bk.Jobs.GetJobEnvironmentVariables(ctx, org, world.Web, number, tests)
	})
	var text, again, file bytes.Buffer
	c.does("Jobs.DownloadJobLog", func() (*buildkite.Response, error) {
		return bk.Jobs.DownloadJobLog(ctx, org, world.Web, number, tests, &text)
	})
	c.does("Jobs.DownloadJobLogByOrg", func() (*buildkite.Response, error) { return bk.Jobs.DownloadJobLogByOrg(ctx, org, tests, &again) })
	c.does("Jobs.JobLogExists", func() (*buildkite.Response, error) {
		there, resp, err := bk.Jobs.JobLogExists(ctx, org, world.Web, number, tests)
		if !there || resp.ContentLength != 13 {
			c.t.Errorf("a log of %d bytes: %t", resp.ContentLength, there)
		}
		return resp, err //nolint:wrapcheck // a test's
	})

	artifact := reads(c, "Artifacts.ListByBuild", func() ([]buildkite.Artifact, *buildkite.Response, error) {
		return bk.Artifacts.ListByBuild(ctx, org, world.Web, number, &buildkite.ArtifactListOptions{State: "finished", Path: "logs/*"})
	})[0]
	reads(c, "Artifacts.ListByJob", func() ([]buildkite.Artifact, *buildkite.Response, error) {
		return bk.Artifacts.ListByJob(ctx, org, world.Web, number, tests, nil)
	})
	reads(c, "Artifacts.Get", func() (buildkite.Artifact, *buildkite.Response, error) {
		return bk.Artifacts.Get(ctx, org, world.Web, number, tests, artifact.ID)
	})
	c.does("Artifacts.DownloadArtifactByURL", func() (*buildkite.Response, error) {
		return bk.Artifacts.DownloadArtifactByURL(ctx, artifact.DownloadURL, &file)
	})
	if got := []string{text.String(), again.String(), file.String()}; !slices.Equal(got, []string{"--- Tests\nok\n", "--- Tests\nok\n", "<testsuite/>"}) {
		c.t.Errorf("downloaded %q", got)
	}
	c.does("Artifacts.Delete", func() (*buildkite.Response, error) {
		return bk.Artifacts.Delete(ctx, org, world.Web, number, tests, artifact.ID)
	})

	reads(c, "Jobs.UnblockJob", func() (buildkite.Job, *buildkite.Response, error) {
		return bk.Jobs.UnblockJob(ctx, org, world.Web, number, block, &buildkite.JobUnblockOptions{Fields: map[string]string{"version": "2.2.0"}})
	})
	deploy := reads(c, "Builds.Get", func() (buildkite.Build, *buildkite.Response, error) {
		return bk.Builds.Get(ctx, org, world.Web, number, nil)
	})
	if deploy.MetaData["version"] != "2.2.0" {
		c.t.Errorf("the block's field came to %v", deploy.MetaData)
	}
	job := deploy.Jobs[2].ID
	reads(c, "Jobs.CancelJob", func() (buildkite.Job, *buildkite.Response, error) {
		return bk.Jobs.CancelJob(ctx, org, world.Web, number, job)
	})
	retry := reads(c, "Jobs.RetryJob", func() (buildkite.Job, *buildkite.Response, error) {
		return bk.Jobs.RetryJob(ctx, org, world.Web, number, job)
	})
	reads(c, "Jobs.CancelJobByOrg", func() (buildkite.Job, *buildkite.Response, error) { return bk.Jobs.CancelJobByOrg(ctx, org, retry.ID) })
	rebuilt := reads(c, "Builds.Rebuild", func() (buildkite.Build, *buildkite.Response, error) {
		b, err := bk.Builds.Rebuild(ctx, org, world.Web, number)
		return b, nil, err //nolint:wrapcheck // a test's
	})
	reads(c, "Builds.Cancel", func() (buildkite.Build, *buildkite.Response, error) {
		b, err := bk.Builds.Cancel(ctx, org, world.Web, strconv.Itoa(rebuilt.Number))
		return b, nil, err //nolint:wrapcheck // a test's
	})
}

func (c *calls) agents() {
	ctx, bk, org := c.t.Context(), c.bk, world.Org
	agent := reads(c, "Agents.List", func() ([]buildkite.Agent, *buildkite.Response, error) {
		return bk.Agents.List(ctx, org, &buildkite.AgentListOptions{Name: "ci-1", Version: "3.1.0"})
	})[0].ID
	reads(c, "Agents.Get", func() (buildkite.Agent, *buildkite.Response, error) { return bk.Agents.Get(ctx, org, agent) })
	c.does("Agents.Pause", func() (*buildkite.Response, error) {
		return bk.Agents.Pause(ctx, org, agent, &buildkite.AgentPauseOptions{Note: "A new disk", TimeoutInMinutes: 60})
	})
	c.does("Agents.Resume", func() (*buildkite.Response, error) { return bk.Agents.Resume(ctx, org, agent) })
	c.does("Agents.Stop", func() (*buildkite.Response, error) { return bk.Agents.Stop(ctx, org, agent, false) })
}

func (c *calls) services() {
	ctx, bk, org := c.t.Context(), c.bk, world.Org
	service := reads(c, "NotificationServices.Create", func() (buildkite.NotificationService, *buildkite.Response, error) {
		return bk.NotificationServices.Create(ctx, org, buildkite.NotificationServiceCreate{
			Provider: "webhook", Description: "A backend", BranchConfiguration: "main", Settings: buildkite.NotificationServiceSettings{"url": "http://127.0.0.1:1/", "token": "a-secret", "token_mode": "signature", "events": []string{"build.finished"}},
		})
	}).ID
	reads(c, "NotificationServices.List", func() (buildkite.NotificationServicesList, *buildkite.Response, error) {
		return bk.NotificationServices.List(ctx, org, &buildkite.NotificationServicesListOptions{PerPage: 1})
	})
	reads(c, "NotificationServices.Update", func() (buildkite.NotificationService, *buildkite.Response, error) {
		return bk.NotificationServices.Update(ctx, org, service, buildkite.NotificationServiceUpdate{Description: buildkite.Some("The backend")})
	})
	reads(c, "NotificationServices.Disable", func() (buildkite.NotificationService, *buildkite.Response, error) {
		return bk.NotificationServices.Disable(ctx, org, service)
	})
	reads(c, "NotificationServices.Enable", func() (buildkite.NotificationService, *buildkite.Response, error) {
		return bk.NotificationServices.Enable(ctx, org, service)
	})
	reads(c, "NotificationServices.Get", func() (buildkite.NotificationService, *buildkite.Response, error) {
		return bk.NotificationServices.Get(ctx, org, service)
	})
	c.does("NotificationServices.Delete", func() (*buildkite.Response, error) { return bk.NotificationServices.Delete(ctx, org, service) })
}

// TestGoBuildkiteWaitsOutALimit: the client reads in a 429 how long to wait, and is served
// once the twin's minute is over. On a clock that only the harness moves it says so to nobody:
// it would try again until it gives up.
func TestGoBuildkiteWaitsOutALimit(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-run=false", "--clock-step", "0", "--clock-start", "2025-07-01T09:00:59Z") // a second of the minute is left
	s.tell("twin", orgdomain.RateLimitsSet{Organization: "acme", REST: new(2)})
	var waits []time.Duration
	bk, err := buildkite.NewClient(buildkite.WithBaseURL(s.url), buildkite.WithTokenAuth(world.OwenToken), buildkite.WithRateLimitNotify(func(_ int, wait time.Duration) {
		waits = append(waits, wait)
		s.harness(http.MethodPost, "clock", `{"advance":"1s"}`)
	}))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, _, err := bk.User.CurrentUser(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(waits) != 1 || waits[0] < time.Second || waits[0] > 3*time.Second { // it adds up to a second and a half
		t.Errorf("it waited %v", waits)
	}
}

// TestGoBuildkiteReadsWebhooks: the client takes the signature of each kind of webhook that
// the twin sends, and reads its body as it was sent.
func TestGoBuildkiteReadsWebhooks(t *testing.T) {
	t.Parallel()
	const secret = "a-secret"
	var heard []string
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { // one at a time
		name := buildkite.WebHookType(r)
		heard = append(heard, name)
		body, err := buildkite.ValidatePayload(r, []byte(secret))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			return
		}
		event, err := buildkite.ParseWebHook(name, body)
		if err != nil {
			t.Errorf("%s: %v\n%s", name, err, body)
			return
		}
		for _, lost := range lostIn(t, body, event) {
			t.Errorf("%s: %s", name, lost)
		}
	}))
	defer hook.Close()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-run=false")
	c := newCalls(t, s)
	want := []string{
		"agent.connected", "agent.disconnected", "agent.lost", "agent.stopped", "agent.stopping", "build.failing", "build.finished", "build.running", "build.scheduled",
		"job.activated", "job.finished", "job.scheduled", "job.started", "ping",
	}
	if _, _, err := c.bk.NotificationServices.Create(t.Context(), world.Org, buildkite.NotificationServiceCreate{
		Provider: "webhook", Settings: buildkite.NotificationServiceSettings{"url": hook.URL, "token": secret, "token_mode": "signature", "events": want},
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gone", "lost", "told"} {
		s.tell(world.Owen, builddomain.AgentConnected{Organization: "acme", Name: name, Cluster: "Default cluster", Tags: []string{"os=linux"}, Priority: new(3)})
	}
	s.tell("agent:acme/gone", builddomain.AgentDisconnected{AgentRef: builddomain.AgentRef{Organization: "acme", Agent: "gone"}})
	s.tell("twin", builddomain.AgentLost{AgentRef: builddomain.AgentRef{Organization: "acme", Agent: "lost"}})
	const web, api = `{"organization":"acme","pipeline":"web","build":4,"job":`, `{"organization":"acme","pipeline":"api","build":8,"job":`
	s.tell(world.Alice, builddomain.BuildCreated{Organization: "acme", Pipeline: "web", Commit: "HEAD", Branch: "main"})
	s.tell("agent:acme/told", builddomain.JobAccepted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: 4}, Job: new(0)}})
	s.tell("agent:acme/told", builddomain.JobStarted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: 4}, Job: new(0)}})
	s.tell(world.Owen, builddomain.AgentStopping{AgentRef: builddomain.AgentRef{Organization: "acme", Agent: "told"}})
	s.tell("agent:acme/told", builddomain.JobFinished{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: 4}, Job: new(0)}, ExitStatus: new(0)})
	s.tell("agent:acme/told", builddomain.AgentDisconnected{AgentRef: builddomain.AgentRef{Organization: "acme", Agent: "told"}})
	s.tell(world.Bob, builddomain.JobUnblocked{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "web", Build: 4}, Job: new(1)}, Fields: map[string]string{"version": "2.0.0"}})
	s.tell(world.Alice, builddomain.BuildCreated{Organization: "acme", Pipeline: "api", Commit: "HEAD", Branch: "main"})
	s.tell("twin", builddomain.JobAccepted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "api", Build: 8}, Job: new(1)}}) // another of its jobs is with an agent, so it is failing and not failed
	s.tell("twin", builddomain.JobAccepted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "api", Build: 8}, Job: new(0)}})
	s.tell("twin", builddomain.JobStarted{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "api", Build: 8}, Job: new(0)}})
	s.tell("twin", builddomain.JobFinished{JobRef: builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: "acme", Pipeline: "api", Build: 8}, Job: new(0)}, ExitStatus: new(1), Signal: "SIGKILL"})
	s.harness(http.MethodPost, "webhooks/deliver", "")
	slices.Sort(heard)
	if got := slices.Compact(heard); !slices.Equal(got, want) {
		t.Errorf("heard %v, want %v", got, want)
	}
}

// TestLostIn: what the comparison above sees.
func TestLostIn(t *testing.T) {
	t.Parallel()
	const body = `{"id":"a","number":2,"created_at":"2026-01-01T00:00:00.000Z","message":null,"jobs":[{"id":"j","exit_status":1}]}`
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	exit, other := 1, 2
	if lost := lostIn(t, []byte(body), buildkite.Build{ID: "a", Number: 2, CreatedAt: buildkite.NewTimestamp(at), Jobs: []buildkite.Job{{ID: "j", ExitStatus: &exit}}}); len(lost) != 0 {
		t.Errorf("of the same build: %q", lost)
	}
	for _, wrong := range []buildkite.Build{
		{ID: "b"}, {Message: "x"}, {Number: 3}, {CreatedAt: buildkite.NewTimestamp(at.Add(time.Second))}, {Jobs: []buildkite.Job{}, Blocked: true}, {Jobs: []buildkite.Job{{ExitStatus: &other}}}, {Jobs: make([]buildkite.Job, 2)},
	} {
		if lost := lostIn(t, []byte(body), wrong); len(lost) != 1 {
			t.Errorf("of %+v: %q", wrong, lost)
		}
	}
}
