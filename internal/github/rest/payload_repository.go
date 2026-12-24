package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payloads of what happens to a repository itself: repository, public,
// watch, fork, create, delete and star (docs/webhooks.md#payloads). The
// repository they are about is the envelope's.

// repositoryPayload is what an edit changed, and nothing for any other action.
func repositoryPayload(_ context.Context, _ *service, _ *exchange, p webhook.Payload) (*obj, error) {
	if p.About == nil {
		return newObj(), nil
	}
	about, ok := p.About.(webhook.AboutRepository)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	changes := newObj()
	for _, c := range about.Changes {
		changes.set(c.Field, newObj().set("from", c.From))
	}
	return newObj().set("changes", changes), nil
}

// forkPayload is the new repository, as the envelope has the one it is of.
func forkPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutFork)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, about.Forkee)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notImplemented("a fork the installation can't read: what forkee is then isn't documented (open question W116)")
	}
	if err != nil {
		return nil, fmt.Errorf("payload forkee: %w", err)
	}
	forkee, err := s.repoObj(ctx, x, x.viewer, r)
	if err != nil {
		return nil, err
	}
	forkee.without("permissions")
	return newObj().set("forkee", forkee), nil
}

// refPayload is a branch or tag made or deleted. A new one has the repository's
// default branch and description besides.
func refPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutRef)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	kind := "branch"
	if about.Tag {
		kind = "tag"
	}
	o := newObj().set("ref", about.Name).set("ref_type", kind)
	if about.Made {
		r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
		if err != nil {
			return nil, fmt.Errorf("payload repository: %w", err)
		}
		o.set("master_branch", r.DefaultBranch).set("description", optString(r.Description))
	}
	// "Can be either `user` or a deploy key", and the twin has no deploy keys
	// (an App's is open question W121).
	return o.set("pusher_type", "user"), nil
}

// starPayload is when the star was made: null once it is taken back.
func starPayload(_ context.Context, _ *service, _ *exchange, p webhook.Payload) (*obj, error) {
	if p.Action == "deleted" {
		return newObj().set("starred_at", nil), nil
	}
	return newObj().set("starred_at", timestamp(p.At)), nil
}
