package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// mergeGroupPayload is a merge queue's group, whose commit is as a check suite has its
// own, and why it is destroyed.
func mergeGroupPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutMergeGroup)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	head, err := s.pulls.Commit(ctx, x.viewer, p.Repo, about.HeadSHA)
	if err != nil {
		return nil, fmt.Errorf("payload merge group: %w", err)
	}
	group := newObj().set("head_sha", about.HeadSHA).set("head_ref", about.HeadRef).
		set("base_sha", about.BaseSHA).set("base_ref", about.BaseRef).set("head_commit", suiteCommit(head))
	return newObj().setIf(about.Reason != "", "reason", about.Reason).set("merge_group", group), nil
}
