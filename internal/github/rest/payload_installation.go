package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// installationPayload is installation and the repositories it covers, every
// one for a selection of all (believed: GitHub's page calls them "an array of
// repository objects that the installation can access"). requester, who asked
// an owner to install the App, is left out: nobody asks here.
func installationPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutInstallation)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	in, err := s.payloadInstallation(ctx, x, p)
	if err != nil {
		return nil, err
	}
	return newObj().set("installation", in).set("repositories", payloadRepoRows(about.Repos)), nil
}

// installationRepositoriesPayload is the installation, now, and what it gained
// or lost. requester is required here, and null: nobody asks.
func installationRepositoriesPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutInstallationRepos)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	in, err := s.payloadInstallation(ctx, x, p)
	if err != nil {
		return nil, err
	}
	return newObj().set("installation", in).set("repository_selection", p.Installation.Selection).
		set("repositories_added", payloadRepoRows(about.Added)).
		set("repositories_removed", payloadRepoRows(about.Removed)).
		set("requester", nil), nil
}

// payloadInstallation is the installation as its App reads it: with the App's
// JWT, which is what reads an installation over REST, so its times are UTC
// (installationObj).
func (s *service) payloadInstallation(ctx context.Context, x *exchange, p webhook.Payload) (*obj, error) {
	app := *x
	app.cred = orgproj.Credential{Viewer: x.viewer, App: p.To.AppSlug}
	return s.installationObj(ctx, &app, *p.Installation)
}

// payloadRepoRows are repositories as installation payloads list them.
func payloadRepoRows(repos []orgproj.InstalledRepo) []*obj {
	out := make([]*obj, len(repos))
	for i, r := range repos {
		out[i] = newObj().set("id", r.ID).set("node_id", r.NodeID()).set("name", r.Name).
			set("full_name", r.FullName()).set("private", r.Private)
	}
	return out
}
