package prproj_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// stacked is acme/api with #1 (feature into main), #2 (stacked, open, into
// feature), #3 (closed, into feature) and #4 (another open one, into
// feature), #1 merged.
func stacked() *story.World {
	w := acmeAPI()
	api := w.Repo("acme/api")
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Feature").File("f.txt", "f\n"))
	api.OpenPR("bob", "Feature").Head("feature").Number()
	api.Branch("stacked").From("feature").By("bob").Push(story.Commit("Stacked").File("s.txt", "s\n"))
	api.OpenPR("bob", "Stacked").Head("stacked").Base("feature").Number()
	api.Branch("closed").From("feature").By("bob").Push(story.Commit("Closed").File("c.txt", "c\n"))
	api.OpenPR("bob", "Closed").Head("closed").Base("feature").Number()
	api.PR(3).By("bob").Close()
	api.Branch("other").From("feature").By("bob").Push(story.Commit("Other").File("o.txt", "o\n"))
	api.OpenPR("bob", "Other").Head("other").Base("feature").Number()
	api.PR(1).By("alice").Merge(gitmodel.MergeCommit)
	return w
}

// acmeAPI is alice owning acme/api, with bob a writer.
func acmeAPI() *story.World {
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	return w
}

// TestMergedHeadDeletedRetargets: deleting a merged pull request's head
// branch moves the open pull requests based on it onto its base, each with
// an automatic_base_change_succeeded event by the deleter after the
// deletion's own, in number order; a closed one keeps its base's name and
// can't be reopened (card 133c, believed). The oracles (the domain against
// the tables, counts, updated_at) hold after every event.
func TestMergedHeadDeletedRetargets(t *testing.T) {
	t.Parallel()

	w := stacked()
	w.Repo("acme/api").PR(1).By("alice").DeleteHeadBranch()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	prtest.CheckDomainAgreement(t, events, []string{"acme/api"})
	checkCounts(t, events)
	checkUpdatedAt(t, events)

	tw := newTwin(t)
	tw.replay(events, nil)
	bases := tw.strings(`SELECT p.number || ' ' || p.base_branch || ' ' || p.base_sha FROM pulls p ORDER BY p.number`)
	main := tw.strings(`SELECT tip_sha FROM git_branches WHERE name = 'main'`)[0]
	merged := tw.strings(`SELECT base_sha FROM pulls WHERE number = 1`)[0]
	closed := tw.strings(`SELECT base_sha FROM pulls WHERE number = 3`)[0]
	if want := []string{"1 main " + merged, "2 main " + main, "3 feature " + closed, "4 main " + main}; !slices.Equal(bases, want) {
		t.Errorf("bases\n got %v\nwant %v", bases, want)
	}
	last := events[len(events)-1].Seq
	got := tw.strings(`SELECT i.number || ' ' || e.kind || ' ' || COALESCE(e.prev, '') || '>' || COALESCE(e.name, '') || ' ' || a.login
		FROM issue_events e JOIN issues i ON i.id = e.issue_id JOIN actors a ON a.id = e.actor_id WHERE e.seq = ? ORDER BY e.id`, last)
	want := []string{"1 head_ref_deleted > alice", "2 automatic_base_change_succeeded feature>main alice", "4 automatic_base_change_succeeded feature>main alice"}
	if !slices.Equal(got, want) {
		t.Errorf("events\n got %v\nwant %v", got, want)
	}
	// The pull requests moved are bumped and tested against their new base.
	if bumped := tw.strings(`SELECT number FROM issues WHERE updated_at = ? ORDER BY number`, events[len(events)-1].At.UTC().Format(time.RFC3339)); !slices.Equal(bumped, []string{"1", "2", "4"}) {
		t.Errorf("bumped: %v", bumped)
	}

	w.Repo("acme/api").PR(3).By("bob").Reopen()
	if _, err := w.Events(); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("reopening #3 with its base gone: %v", err)
	}
}

// TestHeadDeletedRetargetRefusals: a retarget the twin can't make refuses
// the deletion (prdomain.ErrRefUnmodelled), as does deleting the head of a
// pull request that isn't merged while an open one is based on it; a closed
// one based on it doesn't stop the deletion.
func TestHeadDeletedRetargetRefusals(t *testing.T) {
	t.Parallel()

	t.Run("no commits the new base lacks", func(t *testing.T) {
		t.Parallel()
		w := stacked()
		// #2's head merged into main already: nothing to retarget onto.
		w.Repo("acme/api").OpenPR("bob", "Stacked to main").Head("stacked").Number()
		w.Repo("acme/api").PR(1).By("alice").DeleteHeadBranch()
		if _, err := w.Events(); !errors.Is(err, prdomain.ErrRefUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("got %v", err)
		}
	})
	t.Run("not merged", func(t *testing.T) {
		t.Parallel()
		w := acmeAPI()
		api := w.Repo("acme/api")
		api.Branch("feature").From("main").By("alice").Push(story.Commit("Feature").File("f.txt", "f\n"))
		api.OpenPR("alice", "Feature").Head("feature").Number()
		api.Branch("stacked").From("feature").By("alice").Push(story.Commit("Stacked").File("s.txt", "s\n"))
		api.OpenPR("alice", "Stacked").Head("stacked").Base("feature").Number()
		api.PR(1).By("alice").Close()
		api.PR(1).By("alice").DeleteHeadBranch()
		if _, err := w.Events(); !errors.Is(err, prdomain.ErrRefUnmodelled) {
			t.Errorf("an open one based on it: %v", err)
		}
	})
	t.Run("closed one based on it", func(t *testing.T) {
		t.Parallel()
		w := acmeAPI()
		api := w.Repo("acme/api")
		api.Branch("feature").From("main").By("alice").Push(story.Commit("Feature").File("f.txt", "f\n"))
		api.OpenPR("alice", "Feature").Head("feature").Number()
		api.Branch("stacked").From("feature").By("alice").Push(story.Commit("Stacked").File("s.txt", "s\n"))
		api.OpenPR("alice", "Stacked").Head("stacked").Base("feature").Number()
		api.PR(2).By("alice").Close()
		api.PR(1).By("alice").Close()
		api.PR(1).By("alice").DeleteHeadBranch()
		if _, err := w.Events(); err != nil {
			t.Errorf("a closed one based on it: %v", err)
		}
	})
}
