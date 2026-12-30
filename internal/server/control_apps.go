package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// GitHub Apps and where they are installed (docs/server.md#apps-and-installations), which on
// GitHub are an owner's clicks.

const wantApp = `an App, such as {"owner": "initech", "name": "Critic", "external_url": "https://critic.test", "permissions": {"checks": "write"}}`

// appJSON is what a PUT of an App changes, in GET /apps/{slug}'s words. Its first five are set
// as it is registered, and are the same ever after.
type appJSON struct {
	Owner       *string            `json:"owner"`
	Name        *string            `json:"name"`
	Description *string            `json:"description"`
	ExternalURL *string            `json:"external_url"`
	Public      *bool              `json:"public"`
	Permissions map[string]*string `json:"permissions"`
	Events      []string           `json:"events"`
	Webhook     *appWebhookJSON    `json:"webhook"`
}

// appWebhookJSON has PATCH /app/hook/config's words, and whether the webhook is active.
type appWebhookJSON struct {
	URL         *string                    `json:"url"`
	ContentType *orgdomain.HookContentType `json:"content_type"`
	Secret      *string                    `json:"secret"`
	InsecureSSL *string                    `json:"insecure_ssl"`
	Active      *bool                      `json:"active"`
}

// registeredJSON is the answer to a PUT of an App: how it is known, and its private key, which
// is the same every time, if the App is one that the twin has the key of.
type registeredJSON struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	ClientID string `json:"client_id"`
	PEM      string `json:"pem,omitempty"`
}

func (c *ownControl) putApp(r *http.Request, db projection.DB, do control.Doer, body appJSON) (any, error) {
	ctx, slug := r.Context(), r.PathValue("slug")
	is, err := c.twin.Reader().AppBySlug(ctx, slug)
	var writes []control.Write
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
		return nil, err
	}
	out := registeredJSON{ID: is.ID, Slug: is.Slug, ClientID: is.ClientID}
	if key := appkey.For(is.Slug); is.PublicKey != nil && *is.PublicKey == appkey.PublicPEM(key) {
		out.PEM = appkey.PrivatePEM(key)
	}
	return out, nil
}

func (a appJSON) registers(db projection.DB, slug string) ([]control.Write, error) {
	if a.Owner == nil || a.Name == nil || a.ExternalURL == nil {
		return nil, fmt.Errorf("%w: there is no App %q, and a new one has an owner, a name and an external_url", eventlog.ErrInvalid, slug)
	}
	owner, err := orgproj.OwnerOf(db, *a.Owner)
	if err != nil {
		return nil, control.Of("owner", err)
	}
	permissions := control.Merged(map[string]string{}, a.Permissions) // which asks for none if none is told
	if err := checkPermissions(permissions); err != nil {
		return nil, err
	}
	p := orgdomain.AppRegistered{
		Slug: slug, Name: *a.Name, Description: valueOf(a.Description), Owner: *a.Owner, URL: *a.ExternalURL, PublicKey: appkey.PublicPEM(appkey.For(slug)),
		Permissions: permissions, Public: valueOf(a.Public), Events: a.Events,
	}
	if h := a.Webhook; h != nil {
		insecure, err := insecureSSL(h.InsecureSSL)
		if err != nil {
			return nil, err
		}
		p.Webhook = &orgdomain.Webhook{URL: valueOf(h.URL), ContentType: valueOf(h.ContentType), Secret: valueOf(h.Secret), InsecureSSL: valueOf(insecure), Active: h.Active}
	}
	return []control.Write{control.By(owner, "", p)}, nil
}

// checkPermissions refuses names and levels that GitHub's description of an App's permissions
// hasn't got, by the first.
func checkPermissions(permissions map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(permissions)) {
		var is oas.AppPermissions
		one, _ := json.Marshal(map[string]string{name: permissions[name]}) //nolint:errchkjson // texts always do
		err := errors.Join(is.UnmarshalJSON(one), is.Validate())
		if known, _ := is.MarshalJSON(); string(known) == "{}" {
			return control.Of("permissions", fmt.Errorf("%w: GitHub has none called %q", eventlog.ErrInvalid, name))
		}
		if err != nil {
			return control.Of("permissions."+name, fmt.Errorf("%w: GitHub has no level %q of it", eventlog.ErrInvalid, permissions[name]))
		}
	}
	return nil
}

func (a appJSON) changes(db projection.DB, is orgproj.App) (writes []control.Write, err error) {
	if a.Owner != nil && orgdomain.Fold(*a.Owner) == orgdomain.Fold(is.Owner.Login) {
		a.Owner = nil // in other letters
	}
	if err := cmp.Or(
		control.Same("owner", a.Owner, is.Owner.Login), control.Same("name", a.Name, is.Name), control.Same("description", a.Description, valueOf(is.Description)),
		control.Same("external_url", a.ExternalURL, valueOf(is.URL)), control.Same("public", a.Public, is.Public),
	); err != nil {
		return nil, err //nolint:wrapcheck // it is control's
	}
	owner, err := orgproj.OwnerOf(db, is.Owner.Login)
	if err != nil {
		return nil, err
	}
	if to := control.Merged(is.Permissions, a.Permissions); !maps.Equal(to, is.Permissions) {
		if err := checkPermissions(to); err != nil {
			return nil, err
		}
		keeps := orgdomain.AppEvents(orgproj.Subscriptions(db, is.ID), to)
		if i := slices.IndexFunc(is.Events, func(name string) bool { return !slices.Contains(keeps, name) }); i >= 0 && a.Events == nil {
			return nil, control.Of("permissions", fmt.Errorf("%w: %s would hear of %s no more, so say its events too", eventlog.ErrInvalid, is.Slug, is.Events[i]))
		}
		writes = append(writes, control.By(owner, "permissions", orgdomain.AppPermissionsChanged{App: is.Slug, Permissions: to}))
	}
	settings := orgdomain.AppWebhookChanged{App: is.Slug, Events: a.Events}
	if h := a.Webhook; h != nil {
		insecure, err := insecureSSL(h.InsecureSSL)
		if err != nil {
			return nil, err
		}
		config := orgdomain.AppWebhookConfigured{App: is.Slug, URL: h.URL, ContentType: h.ContentType, Secret: h.Secret, InsecureSSL: insecure}
		if orgdomain.AnySet(config) {
			writes = append(writes, control.By(is.Slug+orgdomain.BotSuffix, "webhook", config))
		}
		settings.Active = h.Active
	}
	if settings.Active != nil || settings.Events != nil {
		writes = append(writes, control.By(owner, "events", settings))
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
		return nil, fmt.Errorf(`%w: webhook.insecure_ssl is "0" or "1", not %q`, control.ErrBadRequest, *told)
	}
	return new(*told == "1"), nil
}

const wantInstallation = `where an App is installed, such as {"repositories": ["web"], "tokens": {"critic-token": {}}}, or {} for all repositories`

// installationJSON is what a PUT of an installation changes, in the words of
// GET /app/installations/{id}. Repositories are names, and to give them is to select them. A new
// installation is on all, unless told, and holds what the App asks for, as on GitHub; later it
// holds what it did until somebody accepts more.
type installationJSON struct {
	RepositorySelection *orgdomain.Selection       `json:"repository_selection"`
	Repositories        []string                   `json:"repositories"`
	Permissions         map[string]*string         `json:"permissions"`
	Suspended           *bool                      `json:"suspended"`
	Tokens              map[string]json.RawMessage `json:"tokens"`
}

// installable is the App and an owner of the account that a path names.
func (c *ownControl) installable(r *http.Request, db projection.DB) (app orgproj.App, owner string, err error) {
	slug, account := r.PathValue("slug"), r.PathValue("account")
	if app, err = c.twin.Reader().AppBySlug(r.Context(), slug); errors.Is(err, orgproj.ErrNotFound) {
		err = fmt.Errorf("%w: App %q", control.ErrNotThere, slug)
	}
	if err != nil {
		return app, "", err
	}
	if owner, err = orgproj.OwnerOf(db, account); errors.Is(err, eventlog.ErrReference) {
		err = fmt.Errorf("%w: account %q", control.ErrNotThere, account)
	}
	return app, owner, err
}

func (c *ownControl) putInstallation(r *http.Request, db projection.DB, do control.Doer, body installationJSON) (any, error) {
	ctx, slug, account := r.Context(), r.PathValue("slug"), r.PathValue("account")
	app, owner, err := c.installable(r, db)
	if err != nil {
		return nil, err
	}
	is, err := c.twin.Reader().AppInstallationOn(ctx, slug, account)
	there := err == nil
	if !there && !errors.Is(err, orgproj.ErrNotFound) {
		return nil, err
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
	to.Permissions = control.Merged(to.Permissions, body.Permissions)
	var writes []control.Write
	switch {
	case !there:
		writes = append(writes, control.By(owner, "", to))
	case body.RepositorySelection != nil || body.Repositories != nil || body.Permissions != nil:
		writes = append(writes, control.By(owner, "", orgdomain.AppInstallationChanged(to)))
	}
	if s := body.Suspended; s != nil && *s && is.Suspension == nil {
		writes = append(writes, control.By(owner, "suspended", orgdomain.AppInstallationSuspended{App: slug, Org: account}))
	} else if s != nil && !*s && is.Suspension != nil {
		writes = append(writes, control.By(owner, "suspended", orgdomain.AppInstallationUnsuspended{App: slug, Org: account}))
	}
	if _, err := do(writes...); err != nil {
		return nil, err
	}
	if is, err = c.twin.Reader().AppInstallationOn(ctx, slug, account); err != nil {
		return nil, err
	}
	bot := app.Slug + orgdomain.BotSuffix
	tokens, err := c.tokens(ctx, db, botAt(bot, is.Account.Login), bot, is.ID, body.Tokens)
	if err != nil {
		return nil, err
	}
	if _, err := do(tokens...); err != nil {
		return nil, err
	}
	return map[string]int64{"id": is.ID}, nil
}

func (c *ownControl) uninstall(r *http.Request, db projection.DB, do control.Doer, _ struct{}) (any, error) {
	app, owner, err := c.installable(r, db)
	if err != nil {
		return nil, err
	}
	account := r.PathValue("account")
	if _, err := c.twin.Reader().AppInstallationOn(r.Context(), app.Slug, account); errors.Is(err, orgproj.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s is not installed on %s", control.ErrNotThere, app.Slug, account)
	}
	_, err = do(control.By(owner, "", orgdomain.AppUninstalled{App: app.Slug, Org: account}))
	return nil, err
}
