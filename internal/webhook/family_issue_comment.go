package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

const commentNotServed = "not built: the twin doesn't make this issue_comment action's payload"

// issueComment is the issue_comment event: a conversation comment, on an issue
// or a pull request.
func issueComment() Family {
	return Family{Event: "issue_comment", Causes: map[write.Type]Rule{
		prdomain.TypeIssueCommentPosted: after(func(ctx context.Context, c *Cause, p prdomain.IssueCommentPosted) error {
			return c.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutSaid{ID: c.Write.Seq}})
		}),
		prdomain.TypeIssueCommentEdited: resaid(prdomain.OnIssueComment, func(p prdomain.IssueCommentEdited) (string, int64, string) {
			return p.Repo, p.Comment, p.Body
		}),
		prdomain.TypeIssueCommentDeleted:  unsaid(func(p prdomain.IssueCommentDeleted) (string, int64) { return p.Repo, p.Comment }),
		prdomain.TypeIssueCommentPinned:   withheld("pinned", commentNotServed),
		prdomain.TypeIssueCommentUnpinned: withheld("unpinned", commentNotServed),
	}}
}
