package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// issueDependencies is the issue_dependencies event: the blocking issue's
// repository hears of what it blocks, and the blocked issue's of what blocks it.
func issueDependencies() Family {
	l := issueLink{kind: prproj.DependencyLink, over: "blocking", under: "blocked_by"}
	return Family{Event: "issue_dependencies", Causes: map[eventlog.Type]Rule{
		prdomain.TypeBlockedByAdded: after(func(ctx context.Context, t *Tick, p prdomain.BlockedByAdded) error {
			return t.oweLinked(ctx, l, linkAdded, prdomain.IssueKey{Repo: p.BlockerRepo, Number: p.BlockerNumber}, prdomain.IssueKey{Repo: p.Repo, Number: p.Number})
		}),
		prdomain.TypeBlockedByRemoved: after(func(ctx context.Context, t *Tick, p prdomain.BlockedByRemoved) error {
			return t.oweLinked(ctx, l, linkRemoved, prdomain.IssueKey{Repo: p.BlockerRepo, Number: p.BlockerNumber}, prdomain.IssueKey{Repo: p.Repo, Number: p.Number})
		}),
		prdomain.TypeIssueDeleted:     issueLinksLost[prdomain.IssueDeleted](l),
		prdomain.TypeIssueTransferred: issueLinksLost[prdomain.IssueTransferred](l),
		orgdomain.TypeRepoDeleted:     repoLinksLost(l),
	}}
}
