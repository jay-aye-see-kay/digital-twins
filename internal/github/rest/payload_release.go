package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// releasePayload is a release as GET /releases/{id} answers it, a draft's too,
// with its assets, and what an edit changed: the old name, body and tag_name,
// and what it said of the latest release (docs/domain-releases.md#webhooks).
func releasePayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutRelease)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	repo, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload release: %w", err)
	}
	rel, err := s.pulls.Release(ctx, x.viewer, repo.ID, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload release: %w", err)
	}
	assets, err := s.assetsOf(ctx, x, x.viewer, repo.FullName(), rel)
	if err != nil {
		return nil, err
	}
	o := newObj()
	if p.Action == actionEdited {
		changes := wasObj("body", about.Body, "name", about.Name, "tag_name", about.TagName)
		if about.MakeLatest != nil {
			changes.set("make_latest", newObj().set("to", *about.MakeLatest))
		}
		o.set("changes", changes)
	}
	return o.set("release", x.releaseObj(repo.FullName(), rel, assets)), nil
}
