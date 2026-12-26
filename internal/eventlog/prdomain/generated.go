package prdomain

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// GeneratedHistory is the history of a repository made from a template
// (orgdomain.RepoGenerated): for each branch it takes, the template's
// default branch or every branch, one root commit with that branch tip's
// files, authored by the caller at at. The domain's index and the
// projection both build it here, so they agree.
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

// generated gives a repository made from a template its new history.
func (d *Domain) generated(p orgdomain.RepoGenerated, ev eventlog.Event) {
	info, _ := d.org.Repo(p.Template)
	id, _ := d.org.AccountID(ev.Actor)
	rs := d.state(p.Owner + "/" + p.Name)
	rs.store = GeneratedHistory(d.git(d.state(p.Template)), info.DefaultBranch,
		p.IncludeAllBranches, ActorIdentity(ev.Actor, id), ev.At)
	d.startGenerated(ev, rs, info.DefaultBranch)
}
