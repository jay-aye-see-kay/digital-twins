package prdomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// reads asks a state what its rows say of acme/api, as alice, who owns it.
type reads struct {
	t     *testing.T
	pulls *prproj.Reader
	repo  orgproj.Repo
}

func readsOf(t *testing.T, d *domainstest.State) reads {
	t.Helper()
	repos := orgproj.NewReader(d.Proj)
	repo, err := repos.Repo(t.Context(), "alice", "acme/api")
	return reads{t, prproj.NewReader(d.Proj, repos), must(t, repo, err)}
}

func must[T any](t *testing.T, x T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// queued are the entries of the merge queue of main in the story's world.
func queued(t *testing.T, w *story.World) []prproj.QueueEntry {
	t.Helper()
	r := readsOf(t, replayed(t, w))
	entries, err := r.pulls.MergeQueue(t.Context(), "alice", r.repo.ID, "main")
	return must(t, entries, err)
}

func (r reads) layers(branch string) []prdomain.Layer {
	r.t.Helper()
	_, layers, err := r.pulls.LayersFor(r.t.Context(), "alice", r.repo, branch)
	return must(r.t, layers, err)
}

func (r reads) rulesets() []prproj.Ruleset {
	r.t.Helper()
	all, err := r.pulls.Rulesets(r.t.Context(), "alice", r.repo.ID)
	return must(r.t, all, err)
}

// matching are the names of the rulesets that match a branch or a tag.
func (r reads) matching(ref string) (names []string) {
	r.t.Helper()
	all, err := r.pulls.MatchingRulesets(r.t.Context(), "alice", r.repo.ID, ref)
	for _, x := range must(r.t, all, err) {
		names = append(names, x.Says.Name)
	}
	return names
}
