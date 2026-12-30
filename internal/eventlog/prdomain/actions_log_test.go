package prdomain_test

import (
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// What a runner may tell of a job's log (card 317, docs/actions.md#logs): whole or by its
// steps, once it has the job, and of each step that ran if of any.
func TestLogsTold(t *testing.T) {
	t.Parallel()
	text := func(s string) *blob.Content {
		c := blob.Text(s)
		return &c
	}
	step := func(n int, conclusion prdomain.CheckConclusion, log *blob.Content) prdomain.CheckStep {
		s := prdomain.CheckStep{Name: "step", Number: n, Status: prdomain.CheckCompleted, Conclusion: conclusion, Log: log}
		if conclusion == "" {
			s.Status = prdomain.CheckInProgress
		}
		return s
	}
	runner := &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}
	const success, skipped = prdomain.ConclusionSuccess, prdomain.ConclusionSkipped
	forged := text("a")
	forged.Data = []byte("b")
	for name, c := range map[string]struct {
		reports []prdomain.CheckRunUpdated // all but the last are taken
		err     error
		words   string
	}{
		"whole, in one report":   {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Log: text("a")}}, nil, ""},
		"by steps, one skipped":  {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Steps: []prdomain.CheckStep{step(1, success, text("a")), step(2, skipped, nil), step(3, success, text(""))}}}, nil, ""},
		"as the steps go":        {[]prdomain.CheckRunUpdated{{Runner: runner, Status: prdomain.CheckInProgress, Steps: []prdomain.CheckStep{step(1, "", text("a"))}}, {Conclusion: success, Steps: []prdomain.CheckStep{step(1, success, nil), step(2, success, text("b"))}}}, nil, ""},
		"both":                   {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Log: text("a"), Steps: []prdomain.CheckStep{step(1, success, text("a"))}}}, eventlog.ErrInvalid, "whole and by its steps"},
		"one, then the other":    {[]prdomain.CheckRunUpdated{{Runner: runner, Status: prdomain.CheckInProgress, Log: text("a")}, {Conclusion: success, Steps: []prdomain.CheckStep{step(1, success, text("a"))}}}, eventlog.ErrInvalid, "whole and by its steps"},
		"a step left out":        {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Steps: []prdomain.CheckStep{step(1, success, text("a")), step(2, success, nil)}}}, eventlog.ErrInvalid, `step 2, "step", has none`},
		"a step left queued":     {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Steps: []prdomain.CheckStep{step(1, success, text("a")), {Name: "tidy", Number: 2, Status: prdomain.CheckQueued}}}}, eventlog.ErrInvalid, `step 2, "tidy", is still queued`},
		"one queued before":      {[]prdomain.CheckRunUpdated{{Runner: runner, Status: prdomain.CheckInProgress, Steps: []prdomain.CheckStep{step(1, "", text("a")), {Name: "tidy", Number: 2, Status: prdomain.CheckQueued}}}, {Conclusion: success}}, eventlog.ErrInvalid, `step 2, "tidy", is still queued`},
		"one queued, cancelled":  {[]prdomain.CheckRunUpdated{{Runner: runner, Status: prdomain.CheckInProgress, Steps: []prdomain.CheckStep{step(1, "", text("a")), {Name: "tidy", Number: 2, Status: prdomain.CheckQueued}}}, {Conclusion: cancelled}}, nil, ""},
		"then left out":          {[]prdomain.CheckRunUpdated{{Runner: runner, Status: prdomain.CheckInProgress, Steps: []prdomain.CheckStep{step(1, success, text("a")), step(2, "", text("b"))}}, {Conclusion: success, Steps: []prdomain.CheckStep{step(1, success, nil)}}}, eventlog.ErrInvalid, "step 2 of job"},
		"then skipped":           {[]prdomain.CheckRunUpdated{{Runner: runner, Status: prdomain.CheckInProgress, Steps: []prdomain.CheckStep{step(1, "", text("a"))}}, {Conclusion: success, Steps: []prdomain.CheckStep{step(1, skipped, nil)}}}, eventlog.ErrInvalid, "step 1 of job"},
		"of a skipped step":      {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Steps: []prdomain.CheckStep{step(1, skipped, text("a"))}}}, eventlog.ErrInvalid, "didn't run"},
		"before a runner has it": {[]prdomain.CheckRunUpdated{{Log: text("a")}}, eventlog.ErrInvalid, "no runner has started it"},
		"of a job never started": {[]prdomain.CheckRunUpdated{{Conclusion: cancelled, Log: text("a")}}, eventlog.ErrInvalid, "no runner has started it"},
		"not there":              {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Log: &blob.Content{Ref: blob.Ref{Digest: blob.Text("x").Digest, Size: 1}}}}, eventlog.ErrReference, "blob not found"},
		"not its digest's":       {[]prdomain.CheckRunUpdated{{Runner: runner, Conclusion: success, Log: forged}}, eventlog.ErrInvalid, "doesn't match"},
	} {
		a := playRun(t, plan("build"))
		job, _ := a.domain.WorkflowJob("acme/api", a.suite, "build")
		for i, p := range c.reports {
			p.Repo, p.Run = "acme/api", job
			_, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: p})
			if i < len(c.reports)-1 {
				wantErr(t, name+", before", err, nil)
				continue
			}
			wantErr(t, name, err, c.err)
			if err != nil && !strings.Contains(err.Error(), c.words) {
				t.Errorf("%s: %v doesn't say %q", name, err, c.words)
			}
		}
	}
}

// A run's logs are deleted once it is over, by who can write, and once.
func TestDeleteLogs(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("build"))
	gone := prdomain.WorkflowRunLogsDeleted{Repo: "acme/api", Run: a.suite + 1}
	as := func(actor string, want error) {
		t.Helper()
		_, err := a.Append(eventlog.Draft{Actor: actor, Payload: gone})
		wantErr(t, "by "+actor, err, want)
	}
	as("alice", prdomain.ErrWorkflowRunLogsLater)
	job, _ := a.domain.WorkflowJob("acme/api", a.suite, "build")
	a.do(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: job, Conclusion: prdomain.ConclusionSuccess, Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}})
	as("carol", eventlog.ErrNotAllowed)
	as(orgdomain.ActionsBot, eventlog.ErrNotAllowed)
	as("bob", nil)
	as("alice", prdomain.ErrWorkflowRunLogsGone)
}

// The twin ends a job whose runner told only some of its steps' logs: it asks nobody.
func TestForcedCancelNeedsNoLogs(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("build"))
	job, _ := a.domain.WorkflowJob("acme/api", a.suite, "build")
	log := blob.Text("a")
	a.do(orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: job, Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}, Steps: []prdomain.CheckStep{
		{Name: "make", Number: 1, Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess, Log: &log}, {Name: "test", Number: 2, Status: prdomain.CheckInProgress},
	}})
	a.do("alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: a.suite + 1, Force: true})
	if run, _ := a.domain.CheckRun("acme/api", job); run.Conclusion != cancelled {
		t.Errorf("the job is %+v", run)
	}
}
