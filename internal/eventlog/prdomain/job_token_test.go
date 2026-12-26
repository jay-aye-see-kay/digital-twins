package prdomain_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Card 325: a job's token (docs/actions.md#job-tokens).

// tokenWorld is a repository whose job build runs, with write to what perms has, and another
// beside it.
func tokenWorld(t *testing.T, perms map[string]string) (w *story.World, job *story.JobRef, sha string) {
	t.Helper()
	w = story.New(t0())
	w.User("alice")
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit()
	acme.Repo("other").AutoInit()
	api := w.Repo("acme/api").By("alice")
	sha = api.RefSHA("main")
	run := api.Workflow(ciPath, "CI").PlansJobs(prdomain.PlannedJob{Key: "build", Labels: []string{"self-hosted"}, TimeoutMinutes: 3000, Permissions: perms}, prdomain.PlannedJob{Key: "next", Needs: []string{"build"}}).Run(sha, "push")
	job = run.Job("build")
	w.Check(t)
	return w, job, sha
}

// refusedJob is why the log refuses what a job does with its token.
func refusedJob(t *testing.T, w *story.World, d eventlog.Draft) error {
	t.Helper()
	l, err := w.Log()
	if err != nil {
		t.Fatal(err)
	}
	if d.At.IsZero() {
		d.At = w.Now()
	}
	_, err = l.Append(d)
	return err //nolint:wrapcheck // the refusal, for the test to read
}

func TestJobTokenIssued(t *testing.T) {
	t.Parallel()
	w, job, _ := tokenWorld(t, nil)
	issue := func(actor string, id int64, token string) error {
		return refusedJob(t, w, eventlog.Draft{Actor: actor, Payload: prdomain.JobTokenIssued{Repo: "acme/api", Job: id, Token: token}})
	}
	if err := issue(orgdomain.ActionsBot, job.ID(), "t"); !errors.Is(err, prdomain.ErrJobNotRunning) {
		t.Errorf("of a queued job: %v", err)
	}
	job.Starts()
	w.Check(t)
	for name, c := range map[string]struct {
		actor string
		job   int64
		token string
		err   error
	}{
		"by a person":    {"alice", job.ID(), "t", eventlog.ErrNotAllowed},
		"of no job":      {orgdomain.ActionsBot, 1, "t", eventlog.ErrReference},
		"two words":      {orgdomain.ActionsBot, job.ID(), "a b", eventlog.ErrInvalid},
		"by the harness": {orgdomain.HarnessActor, job.ID(), "t", eventlog.ErrNotAllowed},
	} {
		if err := issue(c.actor, c.job, c.token); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", name, err, c.err)
		}
	}
	job.Token("t")
	w.Check(t)
	if err := issue(orgdomain.ActionsBot, job.ID(), "u"); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("a second of one job: %v", err)
	}
	job.Succeeds()
	w.Check(t)
	if err := issue(orgdomain.ActionsBot, job.ID(), "u"); !errors.Is(err, prdomain.ErrJobNotRunning) {
		t.Errorf("of a job that is over: %v", err)
	}
}

// TestJobTokenBounds: what the domain lets a job do is what its token may, in its repository,
// while it runs.
func TestJobTokenBounds(t *testing.T) {
	t.Parallel()
	w, job, sha := tokenWorld(t, map[string]string{"checks": "write", "contents": "read"})
	job.Starts().Token("t")
	id := job.ID()
	w.Check(t)
	bot := orgdomain.ActionsBot
	check := func(repo string) prdomain.CheckRunCreated {
		return prdomain.CheckRunCreated{Repo: repo, HeadSHA: sha, Name: "report", Status: prdomain.CheckInProgress}
	}
	status := prdomain.StatusPosted{Repo: "acme/api", SHA: sha, State: prdomain.StatusPending, Context: "c"}
	for name, c := range map[string]struct {
		draft eventlog.Draft
		err   error
	}{
		"by a person":               {eventlog.Draft{Actor: "alice", Job: id, Payload: status}, eventlog.ErrInvalid},
		"of a job with no token":    {eventlog.Draft{Actor: bot, Job: id + 1, Payload: check("acme/api")}, orgdomain.ErrJobTokenOver},
		"without the permission":    {eventlog.Draft{Actor: bot, Job: id, Payload: status}, eventlog.ErrNotAllowed},
		"a push with contents:read": {eventlog.Draft{Actor: bot, Job: id, Payload: prdomain.CommitsPushed{Repo: "acme/api", Branch: "x", From: "main"}}, eventlog.ErrNotAllowed},
		"another repository":        {eventlog.Draft{Actor: bot, Job: id, Payload: check("acme/other")}, prdomain.ErrCheckPermission},
		"its own job":               {eventlog.Draft{Actor: bot, Job: id, Payload: prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Conclusion: prdomain.ConclusionSuccess}}, prdomain.ErrCheckUnmodelled},
		"its run cancelled":         {eventlog.Draft{Actor: bot, Job: id, Payload: prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: 1}}, eventlog.ErrNotAllowed},
	} {
		if err := refusedJob(t, w, c.draft); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", name, err, c.err)
		}
	}
	job.Does(check("acme/api"))
	made := prDomain(t, w)
	w.Check(t)
	var run int64
	for candidate := id; candidate < id+20; candidate++ {
		if info, ok := made.CheckRun("acme/api", candidate); ok && info.Name == "report" {
			run = candidate
		}
	}
	if err := refusedJob(t, w, eventlog.Draft{Actor: bot, Payload: prdomain.CheckRunUpdated{Repo: "acme/api", Run: run, Conclusion: prdomain.ConclusionSuccess}}); !errors.Is(err, eventlog.ErrInvalid) || errors.Is(err, prdomain.ErrCheckUnmodelled) {
		t.Errorf("a runner's report on a check run that is no job: %v", err)
	}
	job.Does(prdomain.CheckRunUpdated{Repo: "acme/api", Run: run, Conclusion: prdomain.ConclusionFailure}).Succeeds()
	w.Check(t)
	if err := refusedJob(t, w, eventlog.Draft{Actor: bot, Job: id, Payload: check("acme/api")}); !errors.Is(err, orgdomain.ErrJobTokenOver) {
		t.Errorf("after the job: %v", err)
	}
	// One that runs for days, on a runner of the organisation's.
	long, job, sha := tokenWorld(t, map[string]string{"checks": "write"})
	job.Starts().Token("t")
	long.Check(t)
	late := eventlog.Draft{Actor: bot, Job: job.ID(), At: long.Now().Add(orgdomain.JobTokenLifetime), Payload: prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: sha, Name: "report"}}
	if err := refusedJob(t, long, late); !errors.Is(err, orgdomain.ErrJobTokenOver) {
		t.Errorf("after a day: %v", err)
	}
}

// TestJobTokenOfAForksBranch: which of a run's pull requests it is from decides whether its
// token is read-only, and one that two repositories have can't be told.
func TestJobTokenOfAForksBranch(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		event     string
		own, fork bool // whose branch topic has a pull request
		sameTip   bool
		level     string // of contents, "" for a refusal
	}{
		"its own":                     {"pull_request", true, false, false, "write"},
		"a fork's":                    {"pull_request", false, true, false, "read"},
		"a review of a fork's":        {"pull_request_review", false, true, false, "read"},
		"a fork's, in the base":       {"pull_request_target", false, true, false, "write"},
		"both, by its commit":         {"pull_request", true, true, false, "read"},
		"both, at one commit":         {"pull_request", true, true, true, ""},
		"both, at one, in the base's": {"pull_request_target", true, true, true, "write"},
	} {
		w := story.New(t0())
		w.User("alice")
		w.User("frank")
		w.Org("acme", "alice").Repo("api").AutoInit()
		api := w.Repo("acme/api").By("alice")
		w.Wait(time.Minute)
		fork := func() {
			if c.fork {
				w.Do("frank", orgdomain.RepoForked{Source: "acme/api", Owner: "frank", Name: "api"}).Wait(time.Minute)
			}
		}
		if !c.sameTip {
			fork()
		}
		theirs := w.Repo("frank/api").By("frank")
		tip := func(r *story.RepoRef, by, text string) {
			r.Branch("topic").From("main").By(by).Push(story.Commit("Topic").File("t.txt", text))
		}
		if c.own {
			tip(api, "alice", "one\n")
			api.OpenPR("alice", "Own").Head("topic").Number()
		}
		if c.sameTip {
			fork() // which copies the branch
		} else if c.fork {
			tip(theirs, "frank", "two\n")
		}
		of := api
		if c.fork {
			w.Do("frank", prdomain.PROpened{Repo: "acme/api", Head: "topic", HeadRepo: "frank/api", Base: "main", Title: "Theirs"})
			of = theirs
		}
		w.Check(t)
		job := api.Workflow(ciPath, "CI").PlansJobs(prdomain.PlannedJob{Key: "build", Permissions: map[string]string{"contents": "write"}}).On("topic").Run(of.RefSHA("topic"), c.event).Job("build").Starts()
		w.Check(t)
		job.Token("t")
		if c.level == "" {
			if err := w.Err(); !errors.Is(err, prdomain.ErrCheckUnmodelled) {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		w.Check(t)
		if _, perms, ok := orgDomain(t, w).JobToken(job.ID(), w.Now()); !ok || perms["contents"] != c.level {
			t.Errorf("%s: %v %v, want contents at %s", name, ok, perms, c.level)
		}
	}
}

// TestJobPermissionsAgree: what a workflow file can ask for is what a plan can say.
func TestJobPermissionsAgree(t *testing.T) {
	t.Parallel()
	for _, level := range []string{"read", "write"} {
		file := (&workflowfile.Permissions{All: level}).Levels()
		if want := orgdomain.AllJobPermissions(level); !maps.Equal(file, want) {
			t.Errorf("%s-all of a file is %v, and of a plan %v", level, file, want)
		}
		if err := orgdomain.CheckJobPermissions(file); err != nil {
			t.Error(err)
		}
	}
	for name, level := range map[string]string{"contents": "admin", "content": "read", "id_token": "read", "vulnerability_alerts": "write", "pull-requests": "read", "issues": "none"} {
		if err := orgdomain.CheckJobPermissions(map[string]string{name: level}); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %s: %v", name, level, err)
		}
	}
}

// orgDomain is the organisation domain as a story leaves it.
func orgDomain(t *testing.T, w *story.World) *orgdomain.Domain {
	t.Helper()
	var org *orgdomain.Domain
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if org == nil {
			org, _ = ds[0].(*orgdomain.Domain)
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range eventsOf(t, w) {
		if int64(l.Len()) >= ev.Seq {
			continue // the log made it itself
		}
		if _, err := l.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}); err != nil {
			t.Fatal(err)
		}
	}
	return org
}

// TestJobTokenEnqueues: a job adds a pull request to a merge queue, unless it would have the
// queue land a change of a workflow.
func TestJobTokenEnqueues(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"docs.md", ".github/workflows/new.yml"} {
		w := queues()
		api := w.Repo("acme/api").By("alice")
		api.Branch("work").From("main").By("alice").Push(story.Commit("Work").File(path, "on: push\n"))
		number := api.OpenPR("alice", "Work").Head("work").Number()
		api.Status(api.RefSHA("work"), "ci").By("alice").Success()
		job := api.Workflow(ciPath, "CI").PlansJobs(prdomain.PlannedJob{Key: "build", Permissions: map[string]string{"contents": "write"}}).
			On("main").Run(api.RefSHA("main"), "push").Job("build").Starts().Token("t")
		w.Check(t)
		job.Does(prdomain.PREnqueued{Repo: "acme/api", Number: number})
		if err := w.Err(); path == "docs.md" && err != nil || path != "docs.md" && !errors.Is(err, prdomain.ErrProtectionUnmodelled) {
			t.Errorf("%s: %v", path, err)
		}
	}
}
