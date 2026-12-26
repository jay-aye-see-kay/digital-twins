package orgdomain

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types for Apps and their installations.
const (
	TypeAppRegistered              eventlog.Type = "app_registered"
	TypeAppInstalled               eventlog.Type = "app_installed"
	TypeAppInstallationChanged     eventlog.Type = "app_installation_changed"
	TypeAppInstallationSuspended   eventlog.Type = "app_installation_suspended"
	TypeAppInstallationUnsuspended eventlog.Type = "app_installation_unsuspended"
	TypeAppUninstalled             eventlog.Type = "app_uninstalled"
	TypeAppPermissionsChanged      eventlog.Type = "app_permissions_changed"
)

func appPayloads() []eventlog.Payload {
	return []eventlog.Payload{AppRegistered{}, AppInstalled{}, AppInstallationChanged{}, AppInstallationSuspended{}, AppInstallationUnsuspended{}, AppUninstalled{}, AppPermissionsChanged{}}
}

// AppRegistered is a user registering a GitHub App, for themselves or for an
// organisation they own. It creates the App and its bot, whose login is
// "<slug>[bot]" and which can then act. Both take the event's database ID.
//
// The rest is what the App's settings page holds (card 081), each optional
// so an App can be told with only what a story needs: ClientID is GitHub's
// client ID (derived from the ID when empty, internal/ids.AppClientID),
// URL the homepage, PublicKey the PEM of the key its JWTs are signed with
// (internal/appkey; without one the App can't authenticate), and
// Permissions what the App asks of an installation (name to "read",
// "write" or "admin"): no installation may hold more. An App told without
// URL or Permissions can't be served where GitHub shows them (GET /app),
// which answers "not implemented" rather than invent them.
//
// Public makes it a public App, which any organisation's owner may install
// and anyone may see; an App is private unless told (GitHub's default), and
// a private App installs only on the account that owns it (believed,
// GitHub's docs: "Private GitHub Apps can only be installed on the account
// that owns the app").
type AppRegistered struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Owner is the user or organisation that owns the App.
	Owner     string `json:"owner"`
	ClientID  string `json:"client_id,omitempty"`
	URL       string `json:"url,omitempty"`
	PublicKey string `json:"public_key,omitempty"`
	// Permissions is omitted when not told; omitzero keeps an empty map, an App
	// that asks for none.
	Permissions map[string]string `json:"permissions,omitzero"`
	Public      bool              `json:"public,omitempty"`
	// Webhook is the App's webhook, nil for none, and Events the webhook events
	// it subscribes to (WebhookEvents), which need one.
	Webhook *Webhook `json:"webhook,omitempty"`
	Events  []string `json:"events,omitempty"`
}

// EventType implements eventlog.Payload.
func (AppRegistered) EventType() eventlog.Type { return TypeAppRegistered }

func (p AppRegistered) check(d *Domain, ev eventlog.Event) error {
	if !slugPattern.MatchString(p.Slug) {
		return fmt.Errorf("%w: slug %q", eventlog.ErrInvalid, p.Slug)
	}
	if p.Name == "" {
		return fmt.Errorf("%w: an App needs a name", eventlog.ErrInvalid)
	}
	if err := d.requireUserActor(ev); err != nil {
		return err
	}
	if o := d.orgs[fold(p.Owner)]; o != nil {
		if !o.isOwner(ev.Actor) {
			return fmt.Errorf("%w: %q is not an owner of %s", eventlog.ErrNotAllowed, ev.Actor, o.login)
		}
	} else if u, err := d.user(p.Owner); err != nil {
		return fmt.Errorf("owner of the App: %w", err)
	} else if fold(u.login) != fold(ev.Actor) {
		return fmt.Errorf("%w: %q can't register an App for %q", eventlog.ErrNotAllowed, ev.Actor, u.login)
	}
	if d.apps[fold(p.Slug)] != nil {
		return fmt.Errorf("%w: App %q", eventlog.ErrExists, p.Slug)
	}
	if p.ClientID != "" && !clientIDPattern.MatchString(p.ClientID) {
		return fmt.Errorf("%w: an App's client ID is one word", eventlog.ErrInvalid)
	}
	if p.ClientID != "" && d.appByClientID(p.ClientID) != nil {
		return fmt.Errorf("%w: client ID %q", eventlog.ErrExists, p.ClientID)
	}
	if p.URL != "" && !strings.HasPrefix(p.URL, "http://") && !strings.HasPrefix(p.URL, "https://") {
		return fmt.Errorf("%w: an App's homepage is an http(s) URL", eventlog.ErrInvalid)
	}
	if p.PublicKey != "" {
		if _, err := appkey.ParsePublic(p.PublicKey); err != nil {
			return fmt.Errorf("%w: public key: %w", eventlog.ErrInvalid, err)
		}
	}
	if p.Permissions != nil {
		if err := checkLevels(p.Permissions); err != nil {
			return err
		}
	}
	return p.checkWebhook()
}

func (p AppRegistered) apply(d *Domain, ev eventlog.Event) {
	a := &app{slug: p.Slug, owner: p.Owner, id: ev.Seq, clientID: p.ClientID, public: p.Public, hasWebhook: p.Webhook != nil, subscribed: slices.Clone(p.Events)}
	if p.Permissions != nil {
		a.permissions = maps.Clone(p.Permissions)
	}
	d.apps[fold(p.Slug)] = a
}

// AppPermissionsChanged is the App's owner replacing the permissions it
// asks for, from its settings, and losing the webhook events that need one
// it no longer asks for (KeptSubscriptions). Its installations keep what they hold until an
// owner of each accepts the new ones (AppInstallationChanged): captured, the
// lab App changed at 12:25:48 on 2026-11-28 (org-apps 002's updated_at) and
// its installation at 12:27:16 (org-users 023).
type AppPermissionsChanged struct {
	App         string            `json:"app"`
	Permissions map[string]string `json:"permissions"`
}

// EventType implements eventlog.Payload.
func (AppPermissionsChanged) EventType() eventlog.Type { return TypeAppPermissionsChanged }

func (p AppPermissionsChanged) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.ownedApp(p.App, ev); err != nil {
		return err
	}
	if p.Permissions == nil {
		return fmt.Errorf("%w: the App's permissions are given, an empty map for none", eventlog.ErrInvalid)
	}
	return checkLevels(p.Permissions)
}

func (p AppPermissionsChanged) apply(d *Domain, _ eventlog.Event) {
	a := d.apps[fold(p.App)]
	a.permissions = maps.Clone(p.Permissions)
	a.subscribed = KeptSubscriptions(a.subscribed, a.permissions)
}

// registeredApp is the App with the slug, which a world registered: not one of
// GitHub's own.
func (d *Domain) registeredApp(slug string) (*app, error) {
	a := d.apps[fold(slug)]
	if a == nil {
		return nil, fmt.Errorf("%w: App %q", eventlog.ErrReference, slug)
	}
	if err := d.refuseBuiltin(slug); err != nil {
		return nil, err
	}
	return a, nil
}

// ownedApp is the registered App with the slug, when the event's actor may
// change its settings: the user who owns it, or an owner of the organisation
// that does.
func (d *Domain) ownedApp(slug string, ev eventlog.Event) (*app, error) {
	a, err := d.registeredApp(slug)
	if err != nil {
		return nil, err
	}
	if err := d.requireUserActor(ev); err != nil {
		return nil, err
	}
	if o := d.orgs[fold(a.owner)]; o != nil {
		if !o.isOwner(ev.Actor) {
			return nil, fmt.Errorf("%w: %q is not an owner of %s", eventlog.ErrNotAllowed, ev.Actor, o.login)
		}
	} else if fold(a.owner) != fold(ev.Actor) {
		return nil, fmt.Errorf("%w: %q can't change %s, %s's App", eventlog.ErrNotAllowed, ev.Actor, a.slug, a.owner)
	}
	return a, nil
}

// appByClientID is the App with the client ID, or nil.
func (d *Domain) appByClientID(clientID string) *app {
	for _, slug := range slices.Sorted(maps.Keys(d.apps)) {
		if a := d.apps[slug]; a.clientID == clientID {
			return a
		}
	}
	return nil
}

// AppInstalled is an organisation owner installing an App on the
// organisation, on all repositories or a chosen few, with the permissions the
// installation holds (permission name to "read", "write" or "admin").
type AppInstalled struct {
	App         string            `json:"app"`
	Org         string            `json:"org"`
	Selection   Selection         `json:"repository_selection"`
	Repos       []string          `json:"repositories,omitempty"`
	Permissions map[string]string `json:"permissions"`
}

// EventType implements eventlog.Payload.
func (AppInstalled) EventType() eventlog.Type { return TypeAppInstalled }

func (p AppInstalled) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.requireOwner(p.Org, ev); err != nil {
		return err
	}
	a := d.apps[fold(p.App)]
	if a == nil {
		return fmt.Errorf("%w: App %q", eventlog.ErrReference, p.App)
	}
	if err := d.refuseBuiltin(p.App); err != nil {
		return err
	}
	if !a.public && fold(a.owner) != fold(p.Org) {
		return fmt.Errorf("%w: %s is a private App of %s, which only its owner may install", eventlog.ErrNotAllowed, a.slug, a.owner)
	}
	if d.installations[installKey(p.Org, p.App)] != nil {
		return fmt.Errorf("%w: %s is already installed on %s", eventlog.ErrExists, p.App, p.Org)
	}
	return checkInstallation(d, p.Org, p.App, p.Selection, p.Repos, p.Permissions)
}

func (p AppInstalled) apply(d *Domain, ev eventlog.Event) {
	in := d.newInstallation(p.Org, p.Selection, p.Repos, p.Permissions)
	in.id, in.org, in.app = ev.Seq, p.Org, p.App
	d.installations[installKey(p.Org, p.App)] = in
}

// AppInstallationChanged is an owner replacing an installation's repository
// selection and permissions with new ones.
type AppInstallationChanged struct {
	App         string            `json:"app"`
	Org         string            `json:"org"`
	Selection   Selection         `json:"repository_selection"`
	Repos       []string          `json:"repositories,omitempty"`
	Permissions map[string]string `json:"permissions"`
}

// EventType implements eventlog.Payload.
func (AppInstallationChanged) EventType() eventlog.Type { return TypeAppInstallationChanged }

func (p AppInstallationChanged) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.requireOwner(p.Org, ev); err != nil {
		return err
	}
	if d.installations[installKey(p.Org, p.App)] == nil {
		return fmt.Errorf("%w: %s is not installed on %s", eventlog.ErrReference, p.App, p.Org)
	}
	return checkInstallation(d, p.Org, p.App, p.Selection, p.Repos, p.Permissions)
}

func (p AppInstallationChanged) apply(d *Domain, _ eventlog.Event) {
	old := d.installations[installKey(p.Org, p.App)]
	in := d.newInstallation(p.Org, p.Selection, p.Repos, p.Permissions)
	in.id, in.org, in.app, in.suspended = old.id, old.org, old.app, old.suspended
	d.installations[installKey(p.Org, p.App)] = in
}

// AppUninstalled is an owner removing an installation.
type AppUninstalled struct {
	App string `json:"app"`
	Org string `json:"org"`
}

// EventType implements eventlog.Payload.
func (AppUninstalled) EventType() eventlog.Type { return TypeAppUninstalled }

func (p AppUninstalled) check(d *Domain, ev eventlog.Event) error {
	if _, err := d.requireOwner(p.Org, ev); err != nil {
		return err
	}
	if d.installations[installKey(p.Org, p.App)] == nil {
		return fmt.Errorf("%w: %s is not installed on %s", eventlog.ErrReference, p.App, p.Org)
	}
	return nil
}

func (p AppUninstalled) apply(d *Domain, _ eventlog.Event) {
	delete(d.installations, installKey(p.Org, p.App))
}

func checkInstallation(d *Domain, orgLogin, slug string, sel Selection, repos []string, perms map[string]string) error {
	if !sel.valid() {
		return fmt.Errorf("%w: repository selection %q (want all or selected)", eventlog.ErrInvalid, sel)
	}
	if sel == SelectionAll && len(repos) > 0 {
		return fmt.Errorf("%w: repositories given for selection all", eventlog.ErrInvalid)
	}
	if sel == SelectionSelected && len(repos) == 0 {
		return fmt.Errorf("%w: selection selected needs repositories", eventlog.ErrInvalid)
	}
	seen := map[string]bool{}
	for _, name := range repos {
		if seen[fold(name)] {
			return fmt.Errorf("%w: repository %q listed twice", eventlog.ErrInvalid, name)
		}
		seen[fold(name)] = true
		if !d.RepoExists(orgLogin + "/" + name) {
			return fmt.Errorf("%w: repository %s/%s", eventlog.ErrReference, orgLogin, name)
		}
	}
	if len(perms) == 0 {
		return fmt.Errorf("%w: an installation needs permissions", eventlog.ErrInvalid)
	}
	if err := checkLevels(perms); err != nil {
		return err
	}
	if a := d.apps[fold(slug)]; a != nil && a.permissions != nil {
		if name, ok := Within(perms, a.permissions); !ok {
			return fmt.Errorf("%w: the installation's %s is more than %s asks for", eventlog.ErrInvalid, name, a.slug)
		}
	}
	return nil
}

func checkLevels(perms map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(perms)) {
		if name == "" || LevelRank(perms[name]) == 0 {
			return fmt.Errorf("%w: permission %q: %q (want read, write or admin)", eventlog.ErrInvalid, name, perms[name])
		}
	}
	return nil
}

// LevelRank orders an App permission's levels: read 1, write 2, admin 3, and
// 0 for anything else.
func LevelRank(level string) int {
	switch level {
	case levelRead:
		return 1
	case levelWrite:
		return 2
	case "admin":
		return 3
	}
	return 0
}

// Within reports whether every permission in perms is held in grant at its
// level or above, and if not, the first (by name) that isn't.
func Within(perms, grant map[string]string) (string, bool) {
	for _, name := range slices.Sorted(maps.Keys(perms)) {
		if LevelRank(grant[name]) < LevelRank(perms[name]) {
			return name, false
		}
	}
	return "", true
}

// Capped is a narrowed token's permissions as they hold now: each at most
// what the installation holds at present, and gone if it holds none (M1 of
// the security review: an installation that loses a permission takes it
// from the tokens already made; believed, GitHub's docs: a token has the
// installation's permissions, which it may only narrow).
func Capped(token, installation map[string]string) map[string]string {
	out := make(map[string]string, len(token))
	for _, name := range slices.Sorted(maps.Keys(token)) {
		have, level := installation[name], token[name]
		switch {
		case LevelRank(have) == 0:
			continue
		case LevelRank(have) < LevelRank(level):
			level = have
		}
		out[name] = level
	}
	return out
}

// newInstallation is an installation as told: its selected repositories
// kept by ID (the projection's installation_repos does too, so a repository
// deleted and made again under the same name is covered by neither).
func (d *Domain) newInstallation(orgLogin string, sel Selection, repos []string, perms map[string]string) *installation {
	in := &installation{selection: sel, repos: map[int64]bool{}, permissions: map[string]string{}}
	for _, name := range repos {
		in.repos[d.repos[fold(orgLogin+"/"+name)].id] = true
	}
	maps.Copy(in.permissions, perms)
	return in
}
