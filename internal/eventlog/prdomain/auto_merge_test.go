package prdomain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

func settings(c orgdomain.RepoSettingsChange) orgdomain.RepoSettingsChanged {
	return orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: c}
}

// awaiting is the forked world (#1 is bob's, #2 dave's from his fork), whose
// acme/api allows auto-merge and whose main needs an approval and the check ci.
func awaiting() *story.World {
	w := forked()
	w.Do("alice", settings(orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}))
	w.Repo("acme/api").By("alice").RequireReviews("main", 1, false).RequireChecks("main", false, prdomain.RequiredCheck{Context: "ci"})
	return w
}

func enabling(number int, m gitmodel.MergeMethod) prdomain.AutoMergeEnabled {
	return prdomain.AutoMergeEnabled{Repo: "acme/api", Number: number, Method: m}
}

func passes(w *story.World, repo, branch string) {
	api := w.Repo("acme/api")
	api.Status(w.Repo(repo).RefSHA(branch), "ci").By("bob").Success()
}

// merges are the pull requests merged, in order, by whom, and whether by GitHub.
func merges(t *testing.T, w *story.World) []string {
	t.Helper()
	var out []string
	for _, ev := range eventsOf(t, w) {
		if m, ok := ev.Payload.(prdomain.PRMerged); ok {
			by := ev.Actor
			if m.Auto {
				by += " auto"
			}
			out = append(out, by+" "+string(m.Method))
		}
	}
	return out
}

// TestAutoMergeWaits: the merge is made when the last thing the rule asks for
// comes, whichever it is, by who enabled it; nobody's right to get past the rule
// makes it sooner.
func TestAutoMergeWaits(t *testing.T) {
	t.Parallel()
	approve := func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").Approve("") }
	check := func(w *story.World) { passes(w, "acme/api", "feature") }
	unprotect := func(w *story.World) { w.Repo("acme/api").By("alice").Unprotect("main") }
	for name, c := range map[string]struct {
		steps []func(*story.World)
		want  []string
	}{
		"nothing yet":           {nil, nil},
		"approved only":         {[]func(*story.World){approve}, nil},
		"approval, then check":  {[]func(*story.World){approve, check}, []string{"alice auto squash"}},
		"check, then approval":  {[]func(*story.World){check, approve}, []string{"alice auto squash"}},
		"the rule taken away":   {[]func(*story.World){unprotect}, []string{"alice auto squash"}},
		"merged by hand sooner": {[]func(*story.World){func(w *story.World) { w.Repo("acme/api").PR(1).By("alice").Merge(gitmodel.MergeCommit) }, check}, []string{"alice merge"}},
		"disabled": {[]func(*story.World){func(w *story.World) {
			w.Do("bob", prdomain.AutoMergeDisabled{Repo: "acme/api", Number: 1})
		}, approve, check}, nil},
		"a push by a writer": {[]func(*story.World){approve, func(w *story.World) {
			w.Do("bob", pushed(story.Commit("More").File("b.txt", "b\n")))
		}, check}, []string{"alice auto squash"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := awaiting()
			w.Do("alice", enabling(1, gitmodel.Squash)) // an admin, whom the rule doesn't hold
			for _, step := range c.steps {
				step(w)
			}
			w.Check(t)
			if got := merges(t, w); !slices.Equal(got, c.want) {
				t.Errorf("merged %q, want %q", got, c.want)
			}
		})
	}
}

// autoMerges are who has auto-merge enabled on a pull request, in the story's world.
func autoMerges(t *testing.T, w *story.World) []string {
	t.Helper()
	return replayed(t, w).Strings(`SELECT a.login FROM auto_merges am JOIN actors a ON a.id = am.enabler_id ORDER BY am.enabled_seq`)
}

// TestAutoMergeEnds: what disables it, and what doesn't.
func TestAutoMergeEnds(t *testing.T) {
	t.Parallel()
	fork := func(w *story.World, who string) {
		w.Repo("dave/api").Branch("fix").By(who).Push(story.Commit("More").File("more.txt", "m\n"))
	}
	pr := func(w *story.World, who string) *story.PR { return w.Repo("acme/api").PR(2).By(who) }
	for name, c := range map[string]struct {
		step func(*story.World)
		on   bool
	}{
		"nothing":              {func(*story.World) {}, true},
		"a push without write": {func(w *story.World) { fork(w, "dave") }, false},
		"a push with write":    {func(w *story.World) { fork(w, "bob") }, true},
		"a push to the base": {func(w *story.World) {
			w.Do("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{story.Commit("M").File("m.txt", "m\n").Pushed()}})
		}, true},
		"a comment by its author": {func(w *story.World) { pr(w, "dave").Comment("When?") }, true},
		"a draft":                 {func(w *story.World) { pr(w, "dave").ConvertToDraft().Ready() }, false},
		"a close and a reopening": {func(w *story.World) { pr(w, "dave").Close().Reopen() }, false},
		"by its author":           {func(w *story.World) { pr(w, "dave").DisableAutoMerge() }, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := awaiting()
			w.Do("bob", enabling(2, gitmodel.MergeCommit))
			c.step(w)
			w.Check(t)
			if on := len(autoMerges(t, w)) > 0; on != c.on {
				t.Errorf("auto-merge enabled: %v, want %v", on, c.on)
			}
		})
	}
}

// TestAutoMergeRefusals: each case refused, by its reason.
func TestAutoMergeRefusals(t *testing.T) {
	t.Parallel()
	enabled := func(w *story.World) { w.Do("bob", enabling(1, gitmodel.Squash)) }
	set := func(c orgdomain.RepoSettingsChange) func(*story.World) {
		return func(w *story.World) { w.Do("alice", settings(c)) }
	}
	off := prdomain.AutoMergeDisabled{Repo: "acme/api", Number: 1}
	for name, c := range map[string]struct {
		before func(*story.World)
		actor  string
		event  eventlog.Payload
		want   error
	}{
		"without write":        {nil, "carol", enabling(1, gitmodel.Squash), eventlog.ErrNotAllowed},
		"by an App":            {nil, "builder[bot]", enabling(1, gitmodel.Squash), eventlog.ErrNotAllowed},
		"no such method":       {nil, "bob", enabling(1, "octopus"), prdomain.ErrMergeMethod},
		"a method not allowed": {set(orgdomain.RepoSettingsChange{AllowRebaseMerge: new(false)}), "bob", enabling(1, gitmodel.Rebase), prdomain.ErrMethodNotAllowed},
		"not allowed here":     {set(orgdomain.RepoSettingsChange{AllowAutoMerge: new(false)}), "bob", enabling(1, gitmodel.Squash), prdomain.ErrAutoMergeOff},
		"no rule":              {func(w *story.World) { w.Repo("acme/api").By("alice").Unprotect("main") }, "bob", enabling(1, gitmodel.Squash), prdomain.ErrAutoMergeNoRule},
		"a draft":              {func(w *story.World) { w.Repo("acme/api").PR(1).By("bob").ConvertToDraft() }, "bob", enabling(1, gitmodel.Squash), eventlog.ErrNotAllowed},
		"closed":               {func(w *story.World) { w.Repo("acme/api").PR(1).By("bob").Close() }, "bob", enabling(1, gitmodel.Squash), eventlog.ErrNotAllowed},
		"twice":                {enabled, "alice", enabling(1, gitmodel.Rebase), prdomain.ErrAutoMergeOn},
		"nothing holds it": {func(w *story.World) {
			w.Repo("acme/api").PR(1).By("alice").Approve("")
			passes(w, "acme/api", "feature")
		}, "alice", enabling(1, gitmodel.Squash), prdomain.ErrAutoMergeReady},
		"none to disable":                     {nil, "bob", off, prdomain.ErrAutoMergeNone},
		"disabling someone else's":            {enabled, "carol", off, eventlog.ErrNotAllowed},
		"the setting turned off":              {enabled, "alice", settings(orgdomain.RepoSettingsChange{AllowAutoMerge: new(false)}), orgdomain.ErrAutoMergeStranded},
		"its method turned off":               {enabled, "alice", settings(orgdomain.RepoSettingsChange{AllowSquashMerge: new(false)}), orgdomain.ErrAutoMergeStranded},
		"an auto merge nobody asked for":      {nil, "bob", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash, Auto: true}, prdomain.ErrAutoMergeNone},
		"an auto merge by another method":     {enabled, "bob", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Rebase, Auto: true}, eventlog.ErrInvalid},
		"an auto merge by someone else":       {enabled, "alice", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash, Auto: true}, eventlog.ErrInvalid},
		"an auto merge before its time":       {enabled, "bob", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.Squash, Auto: true}, prdomain.ErrReviewRequired},
		"a new base by someone without write": {func(w *story.World) { w.Do("bob", enabling(2, gitmodel.Squash)) }, "dave", prdomain.PREdited{Repo: "acme/api", Number: 2, Base: new("other")}, prdomain.ErrAutoMergeUnmodelled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := awaiting()
			w.Repo("acme/api").Branch("other").From("main").By("alice").Push(story.Commit("Other").File("other.txt", "o\n"))
			if c.before != nil {
				c.before(w)
			}
			w.Check(t)
			w.Do(c.actor, c.event)
			if err := w.Err(); !errors.Is(err, c.want) {
				t.Errorf("%v, want %v", err, c.want)
			}
		})
	}
}

// TestAutoMergeOrder: one event that frees several merges them in the order they
// were enabled, each into the base the last one left.
func TestAutoMergeOrder(t *testing.T) {
	t.Parallel()
	w := awaiting()
	w.Do("bob", enabling(2, gitmodel.Squash))
	w.Do("alice", enabling(1, gitmodel.Rebase))
	w.Repo("acme/api").By("alice").Unprotect("main")
	w.Check(t)
	if got, want := merges(t, w), []string{"bob auto squash", "alice auto rebase"}; !slices.Equal(got, want) {
		t.Errorf("merged %q, want %q", got, want)
	}
}

// TestAutoMergeDeletesHead: where merged heads are deleted, the deletion follows
// the merge, by the same person.
func TestAutoMergeDeletesHead(t *testing.T) {
	t.Parallel()
	w := awaiting()
	w.Do("alice", settings(orgdomain.RepoSettingsChange{DeleteBranchOnMerge: new(true)}))
	w.Do("bob", enabling(1, gitmodel.Squash))
	w.Repo("acme/api").By("alice").Unprotect("main")
	w.Check(t)
	events := eventsOf(t, w)
	last := events[len(events)-1]
	if last.Actor != "bob" || last.Payload != (prdomain.HeadRefDeleted{Repo: "acme/api", Number: 1}) || last.At != events[len(events)-3].At {
		t.Errorf("after the merge: %+v", last)
	}
}
