package prproj_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// pinWorld is globex/web, where the ci and other Apps report checks by name:
// some at ranAt, and the rest a day later, on two commits.
type pinWorld struct {
	w     *story.World
	ciID  int64
	ranAt time.Time // of "old"
}

func tellPinWorld() pinWorld {
	w := acmeAPI()
	globex := w.Org("globex", "alice")
	globex.Repo("web").AutoInit()
	grants := map[string]string{"checks": "write", "statuses": "write", "metadata": "read"}
	ci := globex.App("ci", "CI").Install(grants)
	globex.App("other", "Other").Install(grants)
	w.Wait(orgdomain.SetupTime)
	web := w.Repo("globex/web").By("alice")
	first := web.RefSHA("main")
	ran := func(app, sha, name string) { web.App(app).CheckRun(sha, name).Completes("success", nil) }

	w.At(prtest.Start().Add(time.Hour))
	ran("ci", first, "old")
	ran("ci", first, "old and new")
	ran("other", first, "moved")
	web.App("ci").CheckRun(first, "still queued").Queues()

	w.Wait(24 * time.Hour)
	web.Branch("main").Push(story.Commit("Add a").File("a.go", "package a\n"))
	second := web.RefSHA("main")
	ran("ci", first, "both commits")
	web.App("ci").CheckRun(second, "both commits").Queues()
	web.App("ci").CheckRun(second, "old and new").Queues()
	ran("ci", second, "moved")
	ran("ci", first, "two Apps")
	ran("other", second, "two Apps")
	ran("ci", second, "Cased")
	ran("ci", second, "with a person's status")
	web.Status(second, "with a person's status").Success()
	web.Status(second, "a person's status").Success()
	web.Status(second, "a bot's status").By("ci[bot]").Success()
	ran("ci", second, "one App, both ways")
	web.Status(second, "ONE APP, both ways").By("ci[bot]").Success()
	ran("ci", second, "another App's status")
	web.Status(second, "another App's status").By("other[bot]").Success()
	return pinWorld{w: w, ciID: ci.ID()}
}

// pinReader is the world replayed, asked at a time of the caller's.
type pinReader struct {
	pinWorld
	t  *testing.T
	tw *twin
	r  *prproj.Reader
}

func newPinReader(t *testing.T) pinReader {
	t.Helper()
	p := pinReader{pinWorld: tellPinWorld(), t: t, tw: newTwin(t)}
	events, err := p.w.Events()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if run, ok := ev.Payload.(prdomain.CheckRunCreated); ok && run.Name == "old" {
			p.ranAt = ev.At
		}
	}
	p.tw.replay(events, nil)
	p.r = prproj.NewReader(p.tw.proj, orgproj.NewReader(p.tw.proj))
	return p
}

// pin is the App one name is pinned to at at, 0 for any source.
func (p pinReader) pin(at time.Time, repo, name string) (int64, error) {
	p.t.Helper()
	id := repoID(p.t, p.tw, repo)
	var checks []prdomain.RequiredCheck
	if err := p.tw.proj.Pinned(at, func() error {
		var err error
		if checks, err = p.r.PinChecks(p.t.Context(), "alice", id, []string{name}); err != nil {
			return fmt.Errorf("pin: %w", err)
		}
		return nil
	}); err != nil {
		return 0, fmt.Errorf("at %s: %w", at, err)
	}
	if len(checks) != 1 || checks[0].Context != name {
		p.t.Fatalf("%s: %+v", name, checks)
	}
	if checks[0].AppID == nil {
		return 0, nil
	}
	return *checks[0].AppID, nil
}

// TestPinChecks (card 168): the App a check required without one is pinned
// to, from the repository's reports of that name (B22, believed;
// https://docs.github.com/en/rest/branches/branch-protection#update-status-check-protection).
func TestPinChecks(t *testing.T) {
	t.Parallel()
	p := newPinReader(t)
	const (
		web, api                    = "globex/web", "acme/api"
		week                        = 7 * 24 * time.Hour
		several, onlyStatus, tooOld = "several Apps", "only as a commit status", "over 7 days ago"
	)
	soon, late := p.w.Now().Add(time.Minute), p.ranAt.Add(week+time.Hour)
	for _, c := range []struct {
		repo, name string
		at         time.Time
		app        int64  // 0 for any source
		why        string // why it isn't settled
	}{
		{web, "never run", soon, 0, ""},
		{web, "both commits", soon, p.ciID, ""},
		{web, "old", soon, p.ciID, ""},
		{web, "old", p.ranAt.Add(week), p.ciID, ""},
		{web, "old", p.ranAt.Add(week + time.Second), 0, tooOld},
		{web, "old and new", late, p.ciID, ""},
		{web, "still queued", soon, p.ciID, ""},
		{web, "still queued", late, 0, tooOld},
		{web, "two Apps", soon, 0, several},
		{web, "moved", soon, 0, several},
		{web, "moved", late, 0, several}, // however old the other App's is
		{web, "cased", soon, 0, ""},      // a run matches by its exact name, as the gate has it
		{web, "Cased", soon, p.ciID, ""},
		{web, "a person's status", soon, 0, ""},
		{web, "with a person's status", soon, p.ciID, ""},
		{web, "a bot's status", soon, 0, onlyStatus},
		{web, "A Bot's Status", soon, 0, onlyStatus}, // a status matches ignoring case
		{web, "one App, both ways", soon, p.ciID, ""},
		{web, "another App's status", soon, 0, several},
		{api, "both commits", soon, 0, ""}, // another repository's runs say nothing
	} {
		got, err := p.pin(c.at, c.repo, c.name)
		if got != c.app || errors.Is(err, prproj.ErrPinUnsettled) != (c.why != "") || err != nil && !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s %q at %s: App %d, %v; want %d %q", c.repo, c.name, c.at, got, err, c.app, c.why)
		}
	}
	// Several names come back in the order given.
	checks, err := p.r.PinChecks(t.Context(), "alice", repoID(t, p.tw, api), []string{"b", "a"})
	if err != nil || len(checks) != 2 || checks[0].Context != "b" || checks[1].Context != "a" {
		t.Errorf("several: %+v %v", checks, err)
	}
}
