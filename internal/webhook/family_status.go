package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// AboutStatus is what a status payload is about: the status, by its ID, and the
// commit it is on.
type AboutStatus struct {
	ID  int64
	SHA string
}

// status is the status event: a commit status, whoever posted it.
func status() Family {
	return Family{Event: "status", Causes: map[eventlog.Type]Rule{
		prdomain.TypeStatusPosted: after(func(ctx context.Context, t *Tick, p prdomain.StatusPosted) error {
			return t.oweIn(ctx, p.Repo, Notice{About: AboutStatus{ID: t.Event.Seq, SHA: p.SHA}})
		}),
	}}
}
