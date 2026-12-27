package twin_test

import (
	"context"
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// retried has a job that is retried by itself, and one that has little time.
const retried = "steps: [{command: a, timeout_in_minutes: 1, retry: {automatic: {limit: 1}}}, {block: b}, {command: c}]"

func runningFrom(clk *clock.Clock, seed io.Reader, refusals eventlog.Refusals) (controltest.Running, error) {
	tw, err := twin.New(twin.Config{Refusals: refusals, Clock: clk, Rand: rng.New(1), Seed: seed, Webhooks: rest.NewWebhookBodies("http://bk.test")})
	if err != nil {
		return controltest.Running{}, err //nolint:wrapcheck // for the test to see
	}
	return controltest.Running{Shell: tw.Shell, Work: func() error {
		_, err := tw.Outbox().Deliver(context.Background(), outbox.DeliverOptions{})
		return err //nolint:wrapcheck // as above
	}, Mint: func() ([]string, error) { return mintQueue(context.Background(), tw) }}, nil
}

// mintQueue is the UUID of a new queue. The twin draws no ID: each is made of its event.
func mintQueue(ctx context.Context, tw *twin.Twin) ([]string, error) {
	key := "mint-" + strconv.Itoa(len(tw.EventsAfter(0)))
	var minted []string
	err := tw.Exclusive(func() error {
		if _, err := tw.Writer().Append("alice@acme.test", pipedomain.QueueCreated{Organization: "acme", Cluster: "Linux", Key: key}); err != nil {
			return err //nolint:wrapcheck // for the test to see
		}
		acme, err := tw.Reader().Organizations(ctx)
		if err != nil {
			return err //nolint:wrapcheck // as above
		}
		clusters, err := tw.Pipelines().Clusters(ctx, acme[0].ID, projection.PageArgs{Size: 1})
		if err != nil {
			return err //nolint:wrapcheck // as above
		}
		queues, err := tw.Pipelines().Queues(ctx, clusters.Items[0].ID, projection.PageArgs{Size: 1000})
		for _, q := range queues.Items {
			if q.Key == key {
				minted = append(minted, q.UUID)
			}
		}
		return err //nolint:wrapcheck // as above
	})
	return minted, err //nolint:wrapcheck // as above
}

// TestASavedLogLoads is the property over Buildkite's tokens, clusters, pipelines,
// builds and webhooks, which nobody answers: also where some of what it makes itself, jobs that
// runner rules run, retries and what time does, is refused.
func TestASavedLogLoads(t *testing.T) {
	t.Parallel()
	const alice, bob, repository = "alice@acme.test", "bob@acme.test", "git@github.com:acme/api.git"
	tokens, at := 0, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w := story.New(at)
	w.User(alice, "Alice").User(bob, "Bob").Organization("acme", "Acme", alice).Admin(bob).Cluster("Linux", "small").
		Pipeline("One", "Linux", repository, retried)
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	property := controltest.SavedLogs{Runs: 30, Start: at.Add(time.Hour), Seed: seed, New: runningFrom,
		Next: func(r *rng.Source, _ []eventlog.Event) (string, eventlog.Payload) {
			name := []string{"One", "Two"}[r.IntN(2)]
			slug := map[string]string{"One": "one", "Two": "two"}[name]
			build := builddomain.BuildRef{Organization: "acme", Pipeline: slug, Build: 1 + r.IntN(3)}
			job := builddomain.JobRef{BuildRef: build, Job: new(r.IntN(5))}
			service := hookdomain.ServiceRef{Organization: "acme", Service: 1 + r.IntN(2)}
			if r.IntN(4) == 0 {
				return someRule(r)
			}
			switch r.IntN(18) {
			case 0:
				tokens++
				return alice, orgdomain.APITokenIssued{Token: "t" + strconv.Itoa(tokens-r.IntN(2)), User: alice, Organization: "acme", Description: "d", Scopes: []string{}}
			case 1, 2:
				return eventlog.HarnessActor, orgdomain.APITokenRevoked{Token: "t" + strconv.Itoa(max(1, tokens-r.IntN(2)))}
			case 3:
				return alice, pipedomain.QueueCreated{Organization: "acme", Cluster: "Linux", Key: "q" + strconv.Itoa(r.IntN(4))}
			case 4:
				return alice, pipedomain.PipelineCreated{Organization: "acme", Name: name, Cluster: "Linux", Repository: repository, Configuration: retried}
			case 5:
				return bob, pipedomain.PipelineDeleted{Organization: "acme", Pipeline: slug}
			case 6, 7:
				return bob, builddomain.BuildCreated{Organization: "acme", Pipeline: slug, Commit: "HEAD", Branch: "main"}
			case 8:
				return eventlog.HarnessActor, builddomain.JobAccepted{JobRef: job}
			case 9:
				return eventlog.HarnessActor, builddomain.JobStarted{JobRef: job}
			case 10:
				return eventlog.HarnessActor, builddomain.JobFinished{JobRef: job, ExitStatus: new(r.IntN(2))}
			case 11:
				return bob, builddomain.JobRetried{JobRef: job}
			case 12:
				return bob, builddomain.JobCanceled{JobRef: job}
			case 13:
				return alice, builddomain.JobUnblocked{JobRef: job}
			case 14:
				return alice, hookdomain.ServiceCreated{Organization: "acme", Provider: hookdomain.Provider, URL: new("http://127.0.0.1:1/"), Token: new("t"), Events: hookdomain.Events()}
			case 15:
				return bob, hookdomain.ServiceUpdated{ServiceRef: service, Scope: new(hookdomain.ScopeSomePipelines), Pipelines: []string{slug}}
			case 16:
				return bob, hookdomain.ServiceDisabled{ServiceRef: service}
			default:
				return alice, builddomain.BuildCanceled{BuildRef: build}
			}
		},
	}
	property.Test(t)
	property.Refuses = true
	property.Test(t)
}

// someRule is one of a harness's, the end of all of them, or an agent for them.
func someRule(r *rng.Source) (string, eventlog.Payload) {
	switch r.IntN(5) {
	case 0:
		return eventlog.HarnessActor, runners.Cleared{}
	case 1:
		return eventlog.HarnessActor, builddomain.AgentConnected{Organization: "acme", Name: "ci-" + strconv.Itoa(r.IntN(3)), Cluster: "Linux"}
	}
	return eventlog.HarnessActor, scripted(anyRule(r))
}
