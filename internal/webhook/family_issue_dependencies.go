package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// issueDependencies is the issue_dependencies event: the blocking issue's
// repository hears of what it blocks, and the blocked issue's of what blocks it.
func issueDependencies() Family {
	l := issueLink{kind: prdb.DependencyLink, over: "blocking", under: "blocked_by"}
	return Family{Event: "issue_dependencies", Causes: map[write.Type]Rule{
		prdomain.TypeBlockedByAdded: after(func(ctx context.Context, c *Cause, p prdomain.BlockedByAdded) error {
			return c.oweLinked(ctx, l, linkAdded, prdomain.IssueKey{Repo: p.BlockerRepo, Number: p.BlockerNumber}, prdomain.IssueKey{Repo: p.Repo, Number: p.Number})
		}),
		prdomain.TypeBlockedByRemoved: after(func(ctx context.Context, c *Cause, p prdomain.BlockedByRemoved) error {
			return c.oweLinked(ctx, l, linkRemoved, prdomain.IssueKey{Repo: p.BlockerRepo, Number: p.BlockerNumber}, prdomain.IssueKey{Repo: p.Repo, Number: p.Number})
		}),
		prdomain.TypeIssueDeleted:     issueLinksLost[prdomain.IssueDeleted](l),
		prdomain.TypeIssueTransferred: issueLinksLost[prdomain.IssueTransferred](l),
		orgdomain.TypeRepoDeleted:     repoLinksLost(l),
	}}
}
