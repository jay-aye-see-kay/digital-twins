package prproj_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func TestBranchRuleLookupIsExact(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx, v := t.Context(), prproj.Viewer(world.Alice)
	repoID := mustPull(t, r, v, world.RepoAPI, 3).RepoID
	if b, ok, err := r.BranchRule(ctx, v, repoID, "main"); err != nil || !ok || b.Pattern != "main" {
		t.Fatalf("expected a rule on main, got %+v, %v, %v", b, ok, err)
	}
	if b, ok, err := r.BranchRule(ctx, v, repoID, ""); err != nil || ok {
		t.Errorf("empty branch: got %+v, %v, %v; want no rule", b, ok, err)
	}
	if b, ok, err := r.BranchRuleByID(ctx, v, repoID, 0); err != nil || ok {
		t.Errorf("zero ID: got %+v, %v, %v; want no rule", b, ok, err)
	}
}
