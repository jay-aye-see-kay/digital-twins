package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutStatus is what a status payload is about: the status, by its ID, and the
// commit it is on.
type AboutStatus struct {
	ID  int64
	SHA string
}

// status is the status event: a commit status, whoever posted it.
func status() Family {
	return Family{Event: "status", Causes: map[write.Type]Rule{
		prdomain.TypeStatusPosted: after(func(ctx context.Context, c *Cause, p prdomain.StatusPosted) error {
			return c.oweIn(ctx, p.Repo, Notice{About: AboutStatus{ID: c.Write.Seq, SHA: p.SHA}})
		}),
	}}
}
