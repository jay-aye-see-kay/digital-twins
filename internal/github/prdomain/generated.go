package prdomain

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// GeneratedHistory is the history of a repository made from a template
// (orgdomain.RepoGenerated): for each branch it takes, the template's
// default branch or every branch, one root commit with that branch tip's
// files, authored by the caller at at.
func GeneratedHistory(template *gitmodel.Store, defaultBranch string, all bool, caller gitmodel.Identity, at time.Time) *gitmodel.Store {
	out := gitmodel.NewStore()
	for _, b := range template.Branches() {
		if !all && b != defaultBranch {
			continue
		}
		tip, _ := template.Tip(b)
		c := gitmodel.TemplateCommit(tip.Files, tip.Modes, gitmodel.Signature{Identity: caller, When: at})
		out.Add(c)
		out.SetBranch(b, c.SHA)
	}
	return out
}
