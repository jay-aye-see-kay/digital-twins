package prdomain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// checkWorld is a repository with three Apps: ci and other, which may write
// checks, and reader, which may only read them. bob is a writer.
func checkWorld() (*story.World, string) {
	w := story.New(t0())
	for _, u := range []string{"alice", "bob"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.App("ci", "CI").Install(map[string]string{"checks": "write", "metadata": "read"})
	acme.App("other", "Other").Install(map[string]string{"checks": "write", "metadata": "read"})
	acme.App("reader", "Reader").Install(map[string]string{"checks": "read", "contents": "write", "metadata": "read"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	acme.Repo("old").AutoInit().Archive()
	return w, w.Repo("acme/api").RefSHA("main")
}

// createCase is a create that is refused with err, or accepted (nil).
type createCase struct {
	name  string
	actor string
	edit  func(*prdomain.CheckRunCreated)
	err   error
}

// createCases are TestCheckRunCreated's.
func createCases() []createCase {
	many := make([]prdomain.CheckAnnotation, prdomain.MaxAnnotationsPerRequest+1)
	for i := range many {
		many[i] = story.Annotation("a.go", 1, 1, prdomain.AnnotationNotice, "n")
	}
	return []createCase{
		{"an App with checks write", "ci[bot]", nil, nil},
		{"completed with a conclusion", "ci[bot]", func(p *prdomain.CheckRunCreated) {
			p.Status, p.Conclusion, p.CompletedAt = prdomain.CheckCompleted, prdomain.ConclusionSuccess, new(t0())
		}, nil},
		{"a conclusion with status in progress", "ci[bot]", func(p *prdomain.CheckRunCreated) {
			p.Status, p.Conclusion = prdomain.CheckInProgress, prdomain.ConclusionNeutral
		}, nil},
		{"a user with write", "bob", nil, prdomain.ErrCheckNeedsApp},
		{"an App with only checks read", "reader[bot]", nil, prdomain.ErrCheckPermission},
		{"an archived repository", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Repo = "acme/old" }, eventlog.ErrNotAllowed},
		{"an unknown repository", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Repo = "acme/nope" }, eventlog.ErrReference},
		{"an unknown commit", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.HeadSHA = strings.Repeat("0", 40) }, eventlog.ErrReference},
		{"a branch name for the SHA", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.HeadSHA = "main" }, eventlog.ErrReference},
		{"no name", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Name = "" }, eventlog.ErrInvalid},
		{"completed without a conclusion", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Status = prdomain.CheckCompleted }, prdomain.ErrCheckIncomplete},
		{"completed_at without a conclusion", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.CompletedAt = new(t0()) }, prdomain.ErrCheckIncomplete},
		{"a stale conclusion", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Conclusion = prdomain.ConclusionStale }, prdomain.ErrCheckConclusionStale},
		{"an unknown conclusion", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Conclusion = "passed" }, eventlog.ErrInvalid},
		{"an unknown status", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Status = "running" }, eventlog.ErrInvalid},
		{"an Actions status", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Status = prdomain.CheckWaiting }, prdomain.ErrCheckUnmodelled},
		{"a fractional started_at", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.StartedAt = new(t0().Add(time.Millisecond)) }, eventlog.ErrInvalid},
		{"an output without a title", "ci[bot]", func(p *prdomain.CheckRunCreated) { p.Output = &prdomain.CheckOutput{Summary: new("s")} }, eventlog.ErrInvalid},
		{"in progress with empty summary", "ci[bot]", func(p *prdomain.CheckRunCreated) {
			p.Status = prdomain.CheckInProgress
			p.Output = story.Output("Mighty Readme report", "")
		}, nil},
		{"51 annotations", "ci[bot]", func(p *prdomain.CheckRunCreated) {
			p.Output = story.Output("t", "s")
			p.Output.Annotations = many
		}, prdomain.ErrCheckTooManyAnnotations},
		{"an annotation with an unknown level", "ci[bot]", func(p *prdomain.CheckRunCreated) {
			p.Output = story.Output("t", "s")
			p.Output.Annotations = []prdomain.CheckAnnotation{story.Annotation("a.go", 1, 1, "error", "m")}
		}, eventlog.ErrInvalid},
		{"annotation columns across lines", "ci[bot]", func(p *prdomain.CheckRunCreated) {
			a := story.Annotation("a.go", 1, 2, prdomain.AnnotationNotice, "m")
			a.StartColumn = new(1)
			p.Output = story.Output("t", "s")
			p.Output.Annotations = []prdomain.CheckAnnotation{a}
		}, prdomain.ErrCheckUnmodelled},
		{"four actions", "ci[bot]", func(p *prdomain.CheckRunCreated) {
			p.Actions = make([]prdomain.CheckAction, 4)
			for i := range p.Actions {
				p.Actions[i] = prdomain.CheckAction{Label: "Fix", Description: "Fix it", Identifier: "fix"}
			}
		}, eventlog.ErrInvalid},
	}
}

// Who may create a check run, on what, with what (card 140).
func TestCheckRunCreated(t *testing.T) {
	t.Parallel()

	for _, c := range createCases() {
		w, sha := checkWorld()
		p := prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: sha, Name: "build"}
		if c.edit != nil {
			c.edit(&p)
		}
		w.Do(c.actor, p)
		err := w.Err()
		if !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
		if errors.Is(c.err, prdomain.ErrCheckUnmodelled) && !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %v doesn't wrap ErrInvalid", c.name, err)
		}
	}
}

// Who may update a run, and how its lifecycle may move.
func TestCheckRunUpdated(t *testing.T) {
	t.Parallel()

	type step struct {
		actor string
		p     prdomain.CheckRunUpdated
	}
	cases := []struct {
		name string
		// done creates the run completed first.
		done  bool
		steps []step
		err   error
	}{
		{"start then complete", false, []step{
			{"ci[bot]", prdomain.CheckRunUpdated{Status: prdomain.CheckInProgress}},
			{"ci[bot]", prdomain.CheckRunUpdated{Conclusion: prdomain.ConclusionFailure}},
		}, nil},
		{"a completed run's conclusion changed", true, []step{{"ci[bot]", prdomain.CheckRunUpdated{Conclusion: prdomain.ConclusionSuccess}}}, nil},
		{"a completed run's output", true, []step{{"ci[bot]", prdomain.CheckRunUpdated{Output: &prdomain.CheckOutput{Summary: new("more")}}}}, nil},
		{"another App", false, []step{{"other[bot]", prdomain.CheckRunUpdated{Status: prdomain.CheckInProgress}}}, prdomain.ErrCheckRunApp},
		{"a user", false, []step{{"bob", prdomain.CheckRunUpdated{Status: prdomain.CheckInProgress}}}, prdomain.ErrCheckNeedsApp},
		{"completed without a conclusion", false, []step{{"ci[bot]", prdomain.CheckRunUpdated{Status: prdomain.CheckCompleted}}}, prdomain.ErrCheckIncomplete},
		{"reopened", true, []step{{"ci[bot]", prdomain.CheckRunUpdated{Status: prdomain.CheckInProgress}}}, prdomain.ErrCheckUnmodelled},
		{"a stale conclusion", false, []step{{"ci[bot]", prdomain.CheckRunUpdated{Conclusion: prdomain.ConclusionStale}}}, prdomain.ErrCheckConclusionStale},
		{"an empty name", false, []step{{"ci[bot]", prdomain.CheckRunUpdated{Name: new("")}}}, eventlog.ErrInvalid},
		{"an output without a summary", false, []step{{"ci[bot]", prdomain.CheckRunUpdated{Output: &prdomain.CheckOutput{}}}}, eventlog.ErrInvalid},
	}
	for _, c := range cases {
		w, sha := checkWorld()
		run := w.Repo("acme/api").App("ci").CheckRun(sha, "build")
		if c.done {
			run.Completes("failure", nil)
		} else {
			run.Queues()
		}
		for _, s := range c.steps {
			s.p.Repo, s.p.Run = "acme/api", run.ID()
			w.Do(s.actor, s.p)
		}
		err := w.Err()
		if !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}

	w, _ := checkWorld()
	w.Do("ci[bot]", prdomain.CheckRunUpdated{Repo: "acme/api", Run: 999, Status: prdomain.CheckInProgress})
	if err := w.Err(); !errors.Is(err, eventlog.ErrReference) || errors.Is(err, prdomain.ErrCheckRunApp) {
		t.Errorf("an unknown run: %v, want a plain unknown reference", err)
	}
}

// A run left incomplete goes stale after 14 days: an update then is refused
// as unmodelled; one the day before is not.
func TestCheckRunStaleUpdate(t *testing.T) {
	t.Parallel()

	w, sha := checkWorld()
	ci := w.Repo("acme/api").App("ci")
	early := ci.CheckRun(sha, "early").Queues()
	late := ci.CheckRun(sha, "late").Queues()
	done := ci.CheckRun(sha, "done").Completes("success", nil)
	w.Wait(prdomain.CheckRunStaleAfter - 2*time.Hour)
	early.Starts()
	w.Check(t)
	w.Wait(3 * time.Hour)
	done.Reports(prdomain.CheckOutput{Summary: new("a completed run isn't stale")})
	w.Check(t)
	late.Completes("success", nil)
	if err := w.Err(); !errors.Is(err, prdomain.ErrCheckUnmodelled) {
		t.Errorf("updating a stale run: %v, want unmodelled", err)
	}
}

// One suite per App per commit: a second run of the same App joins it, and
// another App gets its own, each made by its first run (ids.Child).
func TestCheckRunImplicitSuite(t *testing.T) {
	t.Parallel()

	w, sha := checkWorld()
	api := w.Repo("acme/api")
	a := api.App("ci").CheckRun(sha, "build").Queues()
	b := api.App("ci").CheckRun(sha, "lint").Queues()
	c := api.App("other").CheckRun(sha, "build").Queues()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	var d *prdomain.Domain
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if d == nil {
			d, _ = ds[1].(*prdomain.Domain)
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if _, err := l.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}); err != nil {
			t.Fatal(err)
		}
	}
	info := func(id int64) prdomain.CheckRunInfo {
		i, ok := d.CheckRun("acme/api", id)
		if !ok {
			t.Fatalf("run %d unknown", id)
		}
		return i
	}
	if ia, ib, ic := info(a.ID()), info(b.ID()), info(c.ID()); ia.Suite != ids.Child(a.ID(), 1) || ib.Suite != ia.Suite || ic.Suite == ia.Suite || ic.Suite != ids.Child(c.ID(), 1) {
		t.Errorf("suites: %d, %d, %d", ia.Suite, ib.Suite, ic.Suite)
	}
}

// A suite takes at most MaxRunsPerName runs of one name; the next is
// refused by name, while another name and another App's suite still take
// more.
func TestCheckRunsPerName(t *testing.T) {
	t.Parallel()

	w, sha := checkWorld()
	ci := w.Repo("acme/api").App("ci")
	for range prdomain.MaxRunsPerName {
		ci.CheckRun(sha, "build").Queues()
	}
	ci.CheckRun(sha, "lint").Queues()
	w.Repo("acme/api").App("other").CheckRun(sha, "build").Queues()
	w.Check(t)
	ci.CheckRun(sha, "build").Queues()
	if err := w.Err(); !errors.Is(err, prdomain.ErrCheckUnmodelled) {
		t.Errorf("the 1001st run of a name: %v, want unmodelled", err)
	}
}
