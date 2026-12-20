package pullwrite_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// TestMergeDeletion: which merges delete their head branch (card 133b,
// believed): only under delete_branch_on_merge, never a fork's head, the
// default branch, a branch already gone or one with a review rule; a head
// another open pull request shares, or one another is based on, is refused
// by name.
func TestMergeDeletion(t *testing.T) {
	t.Parallel()
	pull := func(change func(*prproj.Pull)) prproj.Pull {
		p := prproj.Pull{Number: 7, HeadBranch: "feature", BaseBranch: "main"}
		p.Repository.Owner.Login, p.Repository.Name, p.Repository.DefaultBranch = "acme", "api", "main"
		p.Repository.Settings.DeleteBranchOnMerge = true
		if change != nil {
			change(&p)
		}
		return p
	}
	cases := []struct {
		name    string
		p       prproj.Pull
		use     prproj.HeadBranchUse
		deletes bool
		refused string
	}{
		{"deleted", pull(nil), prproj.HeadBranchUse{}, true, ""},
		{"the setting off", pull(func(p *prproj.Pull) { p.Repository.Settings.DeleteBranchOnMerge = false }), prproj.HeadBranchUse{}, false, ""},
		{"a fork's head", pull(func(p *prproj.Pull) { p.IsCrossRepository = true }), prproj.HeadBranchUse{Bases: 1}, false, ""},
		{"the default branch", pull(func(p *prproj.Pull) { p.HeadBranch, p.BaseBranch = "main", "release" }), prproj.HeadBranchUse{}, false, ""},
		{"already gone", pull(func(p *prproj.Pull) { p.HeadDeleted = true }), prproj.HeadBranchUse{}, false, ""},
		{"protected", pull(nil), prproj.HeadBranchUse{Protected: true}, false, ""},
		{"a shared head", pull(nil), prproj.HeadBranchUse{OtherHeads: 1}, false, pullwrite.MergeDeletesSharedHead},
		{"a base", pull(nil), prproj.HeadBranchUse{Bases: 1}, false, pullwrite.MergeRetargets},
	}
	for _, c := range cases {
		del, u := pullwrite.MergeDeletion(c.p, c.use)
		switch {
		case c.refused != "" && (u == nil || u.What != c.refused):
			t.Errorf("%s: refused %+v, want %q", c.name, u, c.refused)
		case c.refused == "" && u != nil:
			t.Errorf("%s: refused %+v", c.name, u)
		case c.deletes && (del == nil || *del != prdomain.HeadRefDeleted{Repo: "acme/api", Number: 7}):
			t.Errorf("%s: deletion %+v", c.name, del)
		case !c.deletes && del != nil:
			t.Errorf("%s: deletes %+v", c.name, del)
		}
	}
}
