package story

import (
	"maps"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// App is a GitHub App owned by an organisation in the story. Its bot,
// "<slug>[bot]", is the actor that installation tokens act as.
type App struct {
	org        *Org
	registered orgdomain.AppRegistered
	id         int64
}

// App registers a GitHub App owned by the organisation, registered by the
// organisation's actor. Describe it straight away; it is registered at the
// next step.
func (o *Org) App(slug, name string) *App {
	a := &App{org: o, registered: orgdomain.AppRegistered{Slug: slug, Name: name, Owner: o.login}}
	o.w.stage(a)
	return a
}

func (a *App) create() { a.id = a.org.w.emitEvent(a.org.actor, a.registered).Seq }

// ID is the App's database ID, the sequence of its registration: 0 until it
// is registered, at the next step.
func (a *App) ID() int64 {
	a.org.w.settle()
	return a.id
}

// Slug is the App's slug.
func (a *App) Slug() string { return a.registered.Slug }

// Bot is the login of the App's bot.
func (a *App) Bot() string { return a.registered.Slug + orgdomain.BotSuffix }

// Describe sets the description the App is registered with.
func (a *App) Describe(description string) *App {
	if a.org.w.staged(a, "App.Describe") {
		a.registered.Description = description
	}
	return a
}

// Key sets the PEM of the public key the App's JWTs are signed with
// (internal/appkey makes one from a name): without one it can't
// authenticate.
func (a *App) Key(publicPEM string) *App {
	if a.org.w.staged(a, "App.Key") {
		a.registered.PublicKey = publicPEM
	}
	return a
}

// Homepage sets the App's homepage URL.
func (a *App) Homepage(url string) *App {
	if a.org.w.staged(a, "App.Homepage") {
		a.registered.URL = url
	}
	return a
}

// ClientID sets the App's client ID; without one it is derived from its ID.
func (a *App) ClientID(id string) *App {
	if a.org.w.staged(a, "App.ClientID") {
		a.registered.ClientID = id
	}
	return a
}

// Asks sets the permissions the App asks of an installation (name to
// "read", "write" or "admin"): no installation may hold more.
func (a *App) Asks(permissions map[string]string) *App {
	if a.org.w.staged(a, "App.Asks") {
		a.registered.Permissions = maps.Clone(permissions)
	}
	return a
}

// Install installs the App on all of the organisation's repositories with the
// permissions given (name to "read", "write" or "admin").
func (a *App) Install(permissions map[string]string) *App {
	a.org.w.settle()
	a.org.w.emit(a.org.actor, orgdomain.AppInstalled{
		App: a.registered.Slug, Org: a.org.login, Selection: orgdomain.SelectionAll,
		Permissions: maps.Clone(permissions),
	})
	return a
}

// InstallOn installs the App on only the named repositories of the
// organisation (names without the owner).
func (a *App) InstallOn(permissions map[string]string, repos ...string) *App {
	a.org.w.settle()
	a.org.w.emit(a.org.actor, orgdomain.AppInstalled{
		App: a.registered.Slug, Org: a.org.login, Selection: orgdomain.SelectionSelected,
		Repos: repos, Permissions: maps.Clone(permissions),
	})
	return a
}

// Suspend has an owner suspend the installation, from the organisation's
// settings.
func (a *App) Suspend() *App {
	a.org.w.settle()
	a.org.w.emit(a.org.actor, orgdomain.AppInstallationSuspended{App: a.registered.Slug, Org: a.org.login})
	return a
}

// Unsuspend has an owner lift that suspension.
func (a *App) Unsuspend() *App {
	a.org.w.settle()
	a.org.w.emit(a.org.actor, orgdomain.AppInstallationUnsuspended{App: a.registered.Slug, Org: a.org.login})
	return a
}

// Uninstall removes the App from the organisation.
func (a *App) Uninstall() *App {
	a.org.w.settle()
	a.org.w.emit(a.org.actor, orgdomain.AppUninstalled{App: a.registered.Slug, Org: a.org.login})
	return a
}

// Token has the harness issue an installation token for the App's bot, which
// stands in for GitHub's exchange of an App's JWT for a token.
func (a *App) Token(token string) *App {
	a.org.w.settle()
	a.org.w.emit(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: token, Login: a.Bot()})
	return a
}
