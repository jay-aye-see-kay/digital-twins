package server

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// GitHub Apps and where they are installed (docs/server.md#apps-and-installations), which on
// GitHub are an owner's clicks.

const wantApp = `an App, such as {"owner": "initech", "name": "Critic", "external_url": "https://critic.test", "permissions": {"checks": "write"}}`

// appJSON is what a PUT of an App changes, in GET /apps/{slug}'s words. Its first five are set
// as it is registered, and are the same ever after.
type appJSON struct {
	Owner       *string           `json:"owner"`
	Name        *string           `json:"name"`
	Description *string           `json:"description"`
	ExternalURL *string           `json:"external_url"`
	Public      *bool             `json:"public"`
	Permissions map[string]string `json:"permissions"`
	Events      []string          `json:"events"`
	// Webhook is PATCH /app/hook/config's words, and whether it is active.
	Webhook *struct {
		URL         *string                    `json:"url"`
		ContentType *orgdomain.HookContentType `json:"content_type"`
		Secret      *string                    `json:"secret"`
		InsecureSSL *string                    `json:"insecure_ssl"`
		Active      *bool                      `json:"active"`
	} `json:"webhook"`
}

// registeredJSON is the answer to a PUT of an App: how it is known, and its private key, which
// is the same every time, if the App is one that the twin has the key of.
type registeredJSON struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	ClientID string `json:"client_id"`
	PEM      string `json:"pem,omitempty"`
}

func (c *ownControl) putApp(r *http.Request, db projection.DB, do engine.Doer, body appJSON) (any, error) {
	ctx, slug := r.Context(), r.PathValue("slug")
	is, err := c.twin.Reader().AppBySlug(ctx, slug)
	var writes []eventlog.Draft
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		writes, err = body.registers(db, slug)
	case err == nil:
		writes, err = body.changes(db, is)
	}
	if err != nil {
		return nil, err
	}
	if _, err := do(writes...); err != nil {
		return nil, err
	}
	if is, err = c.twin.Reader().AppBySlug(ctx, slug); err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	out := registeredJSON{ID: is.ID, Slug: is.Slug, ClientID: is.ClientID}
	if key := appkey.For(is.Slug); is.PublicKey != nil && *is.PublicKey == appkey.PublicPEM(key) {
		out.PEM = appkey.PrivatePEM(key)
	}
	return out, nil
}

func (a appJSON) registers(db projection.DB, slug string) ([]eventlog.Draft, error) {
	if a.Owner == nil || a.Name == nil || a.ExternalURL == nil {
		return nil, fmt.Errorf("%w: there is no App %q, and a new one has an owner, a name and an external_url", eventlog.ErrInvalid, slug)
	}
	owner, err := orgproj.OwnerOf(db, *a.Owner)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	p := orgdomain.AppRegistered{
		Slug: slug, Name: *a.Name, Description: valueOf(a.Description), Owner: *a.Owner, URL: *a.ExternalURL, PublicKey: appkey.PublicPEM(appkey.For(slug)),
		Permissions: a.Permissions, Public: valueOf(a.Public), Events: a.Events,
	}
	if p.Permissions == nil {
		p.Permissions = map[string]string{} // it asks for none
	}
	if h := a.Webhook; h != nil {
		insecure, err := insecureSSL(h.InsecureSSL)
		if err != nil {
			return nil, err
		}
		p.Webhook = &orgdomain.Webhook{URL: valueOf(h.URL), ContentType: valueOf(h.ContentType), Secret: valueOf(h.Secret), InsecureSSL: valueOf(insecure), Active: h.Active}
	}
	return []eventlog.Draft{draftBy(owner, p)}, nil
}

func (a appJSON) changes(db projection.DB, is orgproj.App) (writes []eventlog.Draft, err error) {
	for _, set := range []struct {
		name string
		same bool
	}{
		{"owner", a.Owner == nil || orgdomain.Fold(*a.Owner) == orgdomain.Fold(is.Owner.Login)},
		{"name", a.Name == nil || *a.Name == is.Name},
		{"description", a.Description == nil || *a.Description == valueOf(is.Description)},
		{"external_url", a.ExternalURL == nil || *a.ExternalURL == valueOf(is.URL)},
		{"public", a.Public == nil || *a.Public == is.Public},
	} {
		if !set.same {
			return nil, fmt.Errorf("%w: the %s of %s is as it was registered with, and the twin has it change no more", eventlog.ErrInvalid, set.name, is.Slug)
		}
	}
	owner, err := orgproj.OwnerOf(db, is.Owner.Login)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if a.Permissions != nil {
		writes = append(writes, draftBy(owner, orgdomain.AppPermissionsChanged{App: is.Slug, Permissions: a.Permissions}))
	}
	settings := orgdomain.AppWebhookChanged{App: is.Slug, Events: a.Events}
	if h := a.Webhook; h != nil {
		insecure, err := insecureSSL(h.InsecureSSL)
		if err != nil {
			return nil, err
		}
		config := orgdomain.AppWebhookConfigured{App: is.Slug, URL: h.URL, ContentType: h.ContentType, Secret: h.Secret, InsecureSSL: insecure}
		if orgdomain.AnySet(config) {
			writes = append(writes, draftBy(is.Slug+orgdomain.BotSuffix, config))
		}
		settings.Active = h.Active
	}
	if settings.Active != nil || settings.Events != nil {
		writes = append(writes, draftBy(owner, settings))
	}
	return writes, nil
}

func valueOf[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// insecureSSL reads GitHub's "0" or "1".
func insecureSSL(told *string) (*bool, error) {
	if told == nil {
		return nil, nil //nolint:nilnil // not told
	}
	if *told != "0" && *told != "1" {
		return nil, fmt.Errorf(`%w: insecure_ssl is "0" or "1", not %q`, control.ErrBadRequest, *told)
	}
	return new(*told == "1"), nil
}

const wantInstallation = `where an App is installed, such as {"repositories": ["web"], "tokens": {"critic-token": {}}}, or {} for all repositories`

// installationJSON is what a PUT of an installation changes, in the words of
// GET /app/installations/{id}. Repositories are names, and to give them is to select them. A new
// installation is on all, unless told, and holds what the App asks for, as on GitHub; later it
// holds what it did until somebody accepts more.
type installationJSON struct {
	RepositorySelection *orgdomain.Selection  `json:"repository_selection"`
	Repositories        []string              `json:"repositories"`
	Permissions         map[string]string     `json:"permissions"`
	Suspended           *bool                 `json:"suspended"`
	Tokens              map[string]*tokenJSON `json:"tokens"`
}

func (c *ownControl) putInstallation(r *http.Request, db projection.DB, do engine.Doer, body installationJSON) (any, error) {
	ctx, slug, account := r.Context(), r.PathValue("slug"), r.PathValue("account")
	owner, err := orgproj.OwnerOf(db, account)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	app, err := c.twin.Reader().AppBySlug(ctx, slug)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", eventlog.ErrReference, err)
	}
	is, err := c.twin.Reader().AppInstallationOn(ctx, slug, account)
	there := err == nil
	if !there && !errors.Is(err, orgproj.ErrNotFound) {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	to := orgdomain.AppInstalled{App: slug, Org: account, Selection: orgdomain.SelectionAll, Permissions: app.Permissions}
	if there {
		to.Selection, to.Permissions = orgdomain.Selection(is.Selection), is.Permissions
		if to.Selection == orgdomain.SelectionSelected {
			to.Repos = orgproj.SelectedRepos(db, is.ID)
		}
	}
	if body.RepositorySelection != nil {
		to.Selection, to.Repos = *body.RepositorySelection, nil
	} else if body.Repositories != nil {
		to.Selection = orgdomain.SelectionSelected
	}
	if body.Repositories != nil {
		to.Repos = body.Repositories
	}
	if body.Permissions != nil {
		to.Permissions = body.Permissions
	}
	var writes []eventlog.Draft
	switch {
	case !there:
		writes = append(writes, draftBy(owner, to))
	case body.RepositorySelection != nil || body.Repositories != nil || body.Permissions != nil:
		writes = append(writes, draftBy(owner, orgdomain.AppInstallationChanged(to)))
	}
	if s := body.Suspended; s != nil && *s && is.Suspension == nil {
		writes = append(writes, draftBy(owner, orgdomain.AppInstallationSuspended{App: slug, Org: account}))
	} else if s != nil && !*s && is.Suspension != nil {
		writes = append(writes, draftBy(owner, orgdomain.AppInstallationUnsuspended{App: slug, Org: account}))
	}
	if _, err := do(writes...); err != nil {
		return nil, err
	}
	if is, err = c.twin.Reader().AppInstallationOn(ctx, slug, account); err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	tokens, err := c.tokens(r, app.Slug+orgdomain.BotSuffix, is.ID, body.Tokens)
	if err != nil {
		return nil, err
	}
	if _, err := do(tokens...); err != nil {
		return nil, err
	}
	return map[string]int64{"id": is.ID}, nil
}

func (c *ownControl) uninstall(r *http.Request, db projection.DB, do engine.Doer, _ struct{}) (any, error) {
	account := r.PathValue("account")
	owner, err := orgproj.OwnerOf(db, account)
	if err == nil {
		_, err = do(draftBy(owner, orgdomain.AppUninstalled{App: r.PathValue("slug"), Org: account}))
	}
	return nil, err //nolint:wrapcheck // it says what it is
}
