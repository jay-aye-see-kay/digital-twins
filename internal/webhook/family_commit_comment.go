package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// commitComment is the commit_comment event: someone commented on a commit.
// GitHub's has the one action, created, so an edit and a deletion are silent
// (their rows in the event type table).
func commitComment() Family {
	return Family{Event: "commit_comment", Causes: map[eventlog.Type]Rule{
		prdomain.TypeCommitCommentPosted: after(func(ctx context.Context, t *Tick, p prdomain.CommitCommentPosted) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutSaid{ID: t.Event.Seq}})
		}),
	}}
}
