package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// commitComment is the commit_comment event: someone commented on a commit.
// GitHub's has the one action, created, so an edit and a deletion are silent
// (their rows in the write type table).
func commitComment() Family {
	return Family{Event: "commit_comment", Causes: map[write.Type]Rule{
		prdomain.TypeCommitCommentPosted: after(func(ctx context.Context, c *Cause, p prdomain.CommitCommentPosted) error {
			return c.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutSaid{ID: c.Write.Seq}})
		}),
	}}
}
