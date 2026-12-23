package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

const commentNotServed = "not built: the twin doesn't make this issue_comment action's payload"

// issueComment is the issue_comment event: a conversation comment, on an issue
// or a pull request.
func issueComment() Family {
	return Family{Event: "issue_comment", Causes: map[eventlog.Type]Rule{
		prdomain.TypeIssueCommentPosted: after(func(ctx context.Context, t *Tick, p prdomain.IssueCommentPosted) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: "created", About: AboutSaid{ID: t.Event.Seq}})
		}),
		prdomain.TypeIssueCommentEdited: resaid(prdomain.OnIssueComment, func(p prdomain.IssueCommentEdited) (string, int64, string) {
			return p.Repo, p.Comment, p.Body
		}),
		prdomain.TypeIssueCommentDeleted:  unsaid(func(p prdomain.IssueCommentDeleted) (string, int64) { return p.Repo, p.Comment }),
		prdomain.TypeIssueCommentPinned:   withheld("pinned", commentNotServed),
		prdomain.TypeIssueCommentUnpinned: withheld("unpinned", commentNotServed),
	}}
}
