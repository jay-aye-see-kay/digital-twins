package twin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
)

const pulls = 3 // in each repository

// savedWorld is a repository that merges by itself once a pull request is approved,
// with a webhook at the URL, one with a merge queue, and one whose queue waits for a
// check.
func savedWorld(t *testing.T, start time.Time, hook string) (seed []byte, sha string) {
	t.Helper()
	w := story.New(start)
	for _, u := range []string{"alice", "bob"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.App("ci", "CI").Install(map[string]string{"checks": "write"})
	for _, name := range []string{"api", "queued", "checked"} {
		acme.Repo(name).AutoInit().Collaborator("bob", orgdomain.Write)
		repo := w.Repo("acme/" + name).By("alice")
		w.Wait(orgdomain.SetupTime)
		repo.Branch("main").Push(story.Commit("Workflows").
			File(".github/workflows/own.yml", "on: {push: , pull_request: , merge_group: , repository_dispatch: {types: [go]}, workflow_dispatch: {inputs: {n: {type: number, default: 1}}}}\nrun-name: '${{ github.run_id }} ${{ github.run_number }} ${{ inputs.n }} ${{ github.event.client_payload.n }}'\njobs: {own: {runs-on: ubuntu-latest, timeout-minutes: 7, steps: [{run: make}]}}\n").
			File(".github/workflows/other.yml", "on: {schedule: [{cron: '20 */3 * * *'}], workflow_run: {workflows: [.github/workflows/group.yml]}, issues: , watch: , create: , pull_request_target: {types: [closed]}, pull_request_review: }\nname: Other\nrun-name: '${{ github.event_name }} ${{ github.run_number }} ${{ github.event.workflow_run.id }}'\njobs: {other: {runs-on: x, steps: [{run: make}]}}\n").
			File(".github/workflows/group.yml", "on: {push: {branches: ['b*']}, pull_request: {types: [closed, synchronize]}}\nconcurrency: {group: shared, cancel-in-progress: \"${{ github.event_name == 'push' }}\"}\njobs: {group: {runs-on: x, concurrency: 'job-${{ github.ref }}', steps: [{run: make}]}}\n"))
		for i := range pulls {
			branch := "b" + strconv.Itoa(i)
			repo.Branch(branch).From("main").By("bob").Push(story.Commit("Add").File(branch+".txt", "x\n"))
			repo.OpenPR("bob", "Add").Head(branch).Number()
			repo.Status(repo.RefSHA(branch), "ci").By("bob").Success()
		}
	}
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", AllowAutoMerge: new(true), DeleteBranchOnMerge: new(true)})
	w.Repo("acme/api").By("alice").RequireReviews("main", 1, false)
	w.Do("alice", orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: orgdomain.Webhook{URL: hook, ContentType: "json"}, Events: []string{"*"}})
	queue := prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 2, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 10}
	set := prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/main"}, Rules: prdomain.RulesetRules{MergeQueue: &queue}}
	w.Repo("acme/queued").By("alice").Ruleset("queue", set)
	set.Rules.Checks = &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}}
	w.Repo("acme/checked").By("alice").Ruleset("queue", set)
	sha = w.Repo("acme/api").RefSHA("b0")
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	return seed, sha
}

// imageAt is the seed's world at a time, with its log as it is by then.
func imageAt(t *testing.T, now time.Time, seed []byte) (image *twin.Image, saved []byte) {
	t.Helper()
	clk, err := clock.NewManual(now)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	image, err = tw.Image()
	if err := errors.Join(err, tw.Save(&log), tw.Close()); err != nil {
		t.Fatal(err)
	}
	return image.Reusing(), log.Bytes()
}

// happenings are what may happen in the saved world, and which types of event did.
type happenings struct {
	sha    string // of a commit of acme/api's
	tokens int
	pushed int
	made   map[eventlog.Type]bool
}

func (*happenings) plan() prdomain.Plan {
	return prdomain.Plan{
		{Key: "build", Name: "build", Labels: []string{"ubuntu-latest"}, TimeoutMinutes: 5},
		{Key: "test", Name: "test", Labels: []string{"ubuntu-latest"}, Needs: []string{"build"}},
	}
}

func (h *happenings) next(r *rng.Source, recorded []eventlog.Event) (string, eventlog.Payload) { //nolint:funlen // a case a happening
	var run int64
	for _, ev := range recorded {
		h.made[ev.Type()] = true
		if ev.Type() == prdomain.TypeWorkflowRunRequested {
			run = ev.Seq
		}
	}
	number := 1 + r.IntN(pulls)
	switch r.IntN(20) {
	case 0:
		h.tokens++
		return "alice", orgdomain.TokenIssued{Token: "t" + strconv.Itoa(h.tokens-r.IntN(2)), Login: "alice", Scopes: []string{}}
	case 1:
		return eventlog.HarnessActor, orgdomain.TokenRevoked{Token: "t" + strconv.Itoa(max(1, h.tokens-r.IntN(2)))}
	case 2:
		return "bob", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: number, Method: gitmodel.Squash}
	case 3:
		return "alice", prdomain.ReviewSubmitted{Repo: "acme/api", Number: number, State: prdomain.Approved}
	case 4:
		return "bob", prdomain.PREnqueued{Repo: "acme/queued", Number: number}
	case 5, 6:
		return "bob", prdomain.PREnqueued{Repo: "acme/checked", Number: number}
	case 7:
		return "bob", prdomain.PRDequeued{Repo: []string{"acme/queued", "acme/checked"}[r.IntN(2)], Number: number}
	case 8, 9:
		return "bob", prdomain.WorkflowRunRequested{Repo: "acme/api", Path: ".github/workflows/ci.yml", Name: "CI", Event: "push", SHA: h.sha, Branch: "b0", Title: "CI", Jobs: h.plan()}
	case 10, 11:
		job := prdomain.CheckRunUpdated{Repo: "acme/api", Run: ids.Child(run+1, 1), Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 1, Name: "r"}}
		if r.IntN(2) == 0 {
			job.Status, job.Conclusion = prdomain.CheckCompleted, prdomain.ConclusionSuccess
		}
		return orgdomain.ActionsBot, job
	case 12:
		return "bob", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: ids.Child(run, 2)}
	case 13, 14:
		h.pushed++
		return "bob", prdomain.CommitsPushed{
			Repo: "acme/" + []string{"api", "queued", "checked"}[r.IntN(3)], Branch: []string{"b0", "b1", "main"}[r.IntN(3)],
			Commits: []prdomain.PushedCommit{story.Commit("Push").File("p.txt", strconv.Itoa(h.pushed)).Pushed()},
		}
	case 15:
		h.pushed++
		return "bob", prdomain.WorkflowDispatched{
			Repo: "acme/api", Path: ".github/workflows/" + []string{"own.yml", "group.yml"}[r.IntN(2)], Ref: "refs/heads/" + []string{"b0", "main"}[r.IntN(2)],
			Inputs: map[string]string{"n": strconv.Itoa(h.pushed)},
		}
	case 16:
		h.pushed++
		return "bob", prdomain.RepositoryDispatched{Repo: "acme/api", Type: []string{"go", "stop"}[r.IntN(2)], ClientPayload: json.RawMessage(`{"n": "<` + strconv.Itoa(h.pushed) + `>"}`)}
	case 17:
		return "bob", prdomain.IssueOpened{Repo: "acme/api", Title: "An issue"}
	case 18:
		if r.IntN(2) == 0 {
			return "bob", orgdomain.RepoUnstarred{Repo: "acme/api"}
		}
		return "bob", orgdomain.RepoStarred{Repo: "acme/api"}
	default:
		if r.IntN(3) > 0 {
			return eventlog.HarnessActor, aRule(r)
		}
		return "alice", prdomain.PRClosed{Repo: "acme/" + []string{"api", "queued"}[r.IntN(2)], Number: number}
	}
}

// aRule is a runner rule, or the end of all of them.
func aRule(r *rng.Source) eventlog.Payload {
	if r.IntN(5) == 0 {
		return runners.Cleared{}
	}
	rule := runners.Rule[prdomain.JobOutcome]{StartAfter: int64(r.IntN(3) * 60), RunFor: new(int64(r.IntN(4) * 300)), Outcome: &prdomain.JobOutcome{
		Conclusion: []prdomain.CheckConclusion{prdomain.ConclusionSuccess, prdomain.ConclusionSuccess, prdomain.ConclusionFailure}[r.IntN(3)],
		Artifacts:  []prdomain.JobArtifact{{Name: "report", Files: map[string]string{"a": "b"}}}, // of two jobs of a run one fails
		Log:        new(blob.Text("said\n")),
	}}
	switch r.IntN(4) {
	case 0:
		rule.Name = []string{"build", "test", "own", "group"}[r.IntN(4)]
	case 1:
		rule.Share = new(0.5)
	case 2:
		rule.Times = new(1 + r.IntN(3))
	}
	return runners.Scripted[prdomain.JobOutcome]{Rule: rule}
}

// mintTokens has the twin draw the token of an App's installation, as an App's request does,
// and one of each job that runs and has none, as a runner's does.
func mintTokens(ctx context.Context, tw *twin.Twin) ([]string, error) {
	var minted []string
	if err := tw.Exclusive(func() error {
		token, err := tw.Draws().Token(ctx)
		if err != nil {
			return err //nolint:wrapcheck // for the test to see
		}
		minted = append(minted, token)
		_, err = tw.Writer().Append(orgproj.Credential{Viewer: eventlog.HarnessActor}, orgdomain.TokenIssued{Token: token, Login: "ci[bot]"})
		return err //nolint:wrapcheck // as above
	}); err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	running := map[int64]bool{}
	for _, ev := range tw.EventsAfter(0) {
		if job, ok := ev.Payload.(prdomain.CheckRunUpdated); ok {
			running[job.Run] = job.Status == prdomain.CheckInProgress
		}
	}
	for _, job := range slices.Sorted(maps.Keys(running)) {
		if !running[job] {
			continue
		}
		g, _, err := tw.JobToken(ctx, job, "")
		switch {
		case err == nil:
			minted = append(minted, g.Token)
		case !errors.Is(err, prdomain.ErrJobNotRunning) && !errors.Is(err, eventlog.ErrExists):
			return nil, err //nolint:wrapcheck // as above
		}
	}
	return minted, nil
}

// TestASavedLogLoads is the property over what GitHub's twin makes itself too: merges
// (auto-merge), workflow runs started from files, the queueing of their jobs, the landing and timing out of merge groups, the
// limits of a workflow run, what runner rules have reported, and, in a run more, attempts at webhook deliveries.
// Then where some of what it makes itself is refused.
func TestASavedLogLoads(t *testing.T) {
	t.Parallel()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(app.Close)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seed, sha := savedWorld(t, start, app.URL)
	image, seed := imageAt(t, start.Add(time.Hour), seed) // spares each twin the seed's ticks
	h := &happenings{sha: sha, made: map[eventlog.Type]bool{}}
	property := controltest.SavedLogs{
		Runs: 10, Start: start.Add(time.Hour), Seed: seed,
		New: func(clk *clock.Clock, seed io.Reader, refusals eventlog.Refusals) (controltest.Running, error) {
			tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: seed, From: image, Refusals: refusals})
			if err != nil {
				return controltest.Running{}, fmt.Errorf("new: %w", err)
			}
			return controltest.Running{Shell: tw.Shell, Mint: func() ([]string, error) { return mintTokens(t.Context(), tw) }}, nil
		},
		Next: h.next,
	}
	property.Test(t)

	// Where some of what it makes itself is refused, by nothing but the test.
	property.Refuses = true
	property.Test(t)

	property.Runs, property.Refuses = 1, false
	property.New = func(clk *clock.Clock, seed io.Reader, refusals eventlog.Refusals) (controltest.Running, error) {
		tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: seed, Refusals: refusals, Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test"))})
		if err != nil {
			return controltest.Running{}, fmt.Errorf("new: %w", err)
		}
		return controltest.Running{Shell: tw.Shell, Work: func() error {
			_, err := tw.Deliver(t.Context(), twin.DeliverOptions{})
			return err //nolint:wrapcheck // for the test to see
		}, Mint: func() ([]string, error) { return mintTokens(t.Context(), tw) }}, nil
	}
	property.Test(t)
	for _, typ := range []eventlog.Type{
		prdomain.TypePRMerged, prdomain.TypeMergeGroupMerged, prdomain.TypeMergeGroupTimedOut, prdomain.TypeCheckRunCreated, "webhook_delivery_attempted", prdomain.TypeHeadRefDeleted,
		runners.TypeScripted, runners.TypeCleared, prdomain.TypeCheckRunUpdated,
		prdomain.TypeWorkflowDispatched, prdomain.TypeRepositoryDispatched, prdomain.TypeWorkflowScheduleDue,
	} {
		if !h.made[typ] {
			t.Errorf("no run made a %s", typ)
		}
	}
}
