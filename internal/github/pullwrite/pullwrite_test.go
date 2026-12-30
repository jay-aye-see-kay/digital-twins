package pullwrite_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
)

// TestMergeDeletion: which merges delete their head branch (card 133b,
// believed): only under delete_branch_on_merge, never a fork's head, the
// default branch or a branch already gone; a head whose rule keeps it from
// deletion, or that another open pull request shares, is refused by name.
func TestMergeDeletion(t *testing.T) {
	t.Parallel()
	pull := func(change func(*prdb.Pull)) prdb.Pull {
		p := prdb.Pull{Number: 7, HeadBranch: "feature", BaseBranch: "main"}
		p.Repository.Owner.Login, p.Repository.Name, p.Repository.DefaultBranch = "acme", "api", "main"
		p.Repository.Settings.DeleteBranchOnMerge = true
		if change != nil {
			change(&p)
		}
		return p
	}
	cases := []struct {
		name    string
		p       prdb.Pull
		use     prdb.HeadBranchUse
		deletes bool
		refused string
	}{
		{"deleted", pull(nil), prdb.HeadBranchUse{}, true, ""},
		{"the setting off", pull(func(p *prdb.Pull) { p.Repository.Settings.DeleteBranchOnMerge = false }), prdb.HeadBranchUse{}, false, ""},
		{"a fork's head", pull(func(p *prdb.Pull) { p.IsCrossRepository = true }), prdb.HeadBranchUse{}, false, ""},
		{"the default branch", pull(func(p *prdb.Pull) { p.HeadBranch, p.BaseBranch = "main", "release" }), prdb.HeadBranchUse{}, false, ""},
		{"already gone", pull(func(p *prdb.Pull) { p.HeadDeleted = true }), prdb.HeadBranchUse{}, false, ""},
		{"protected from deletion", pull(nil), prdb.HeadBranchUse{Undeletable: true}, false, pullwrite.MergeDeletesProtectedHead},
		{"a shared head", pull(nil), prdb.HeadBranchUse{OtherHeads: 1}, false, pullwrite.MergeDeletesSharedHead},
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
