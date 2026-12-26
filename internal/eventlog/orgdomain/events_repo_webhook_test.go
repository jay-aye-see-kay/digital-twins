package orgdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// repoHook is a webhook of acme/api with one change.
func repoHook(change func(*orgdomain.RepoWebhookCreated), events ...string) orgdomain.RepoWebhookCreated {
	p := orgdomain.RepoWebhookCreated{
		Repo: "acme/api", Events: events,
		Webhook: orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookJSON, Secret: "s3cret"},
	}
	if change != nil {
		change(&p)
	}
	return p
}

func TestRepoWebhookRefusals(t *testing.T) {
	t.Parallel()
	w := base(t)
	id := orgdomain.RepoWebhookID(w.do("alice", repoHook(nil, "push", "status")).Seq)
	other := orgdomain.RepoWebhookID(w.do("alice", repoHook(nil, "pull_request")).Seq)
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "old", Visibility: orgdomain.Public})
	inOld := func(p *orgdomain.RepoWebhookCreated) { p.Repo = "acme/old" }
	old := orgdomain.RepoWebhookID(w.do("alice", repoHook(inOld, "push")).Seq)
	w.do("alice", orgdomain.RepoArchived{Repo: "acme/old"})
	set := repoHook(nil).Webhook
	for _, c := range []struct {
		name, actor string
		p           eventlog.Payload
		want        error
		says        string
	}{
		{"an unknown repository", "alice", repoHook(func(p *orgdomain.RepoWebhookCreated) { p.Repo = "acme/nope" }, "push"), eventlog.ErrReference, "acme/nope"},
		{"someone who isn't an admin", "dave", repoHook(nil, "push"), eventlog.ErrNotAllowed, "dave"},
		{"an App without the permission", "builder[bot]", repoHook(nil, "push"), eventlog.ErrNotAllowed, "repository_hooks: write"},
		{"an archived repository", "alice", repoHook(inOld, "push"), orgdomain.ErrWebhookArchived, "W96"},
		{"an archived repository's deleted", "alice", orgdomain.RepoWebhookDeleted{Repo: "acme/old", ID: old}, orgdomain.ErrWebhookArchived, "W96"},
		{"no URL", "alice", repoHook(func(p *orgdomain.RepoWebhookCreated) { p.Webhook.URL = "" }, "push"), eventlog.ErrInvalid, "http(s) URL"},
		{"no event", "alice", repoHook(nil), eventlog.ErrInvalid, "no event"},
		{"an event twice", "alice", repoHook(nil, "push", "push"), eventlog.ErrInvalid, "twice"},
		{"all events and one", "alice", repoHook(nil, "push", "*"), eventlog.ErrInvalid, `"*"`},
		{"an event the twin doesn't send", "alice", repoHook(nil, "workflow_dispatch"), eventlog.ErrInvalid, `"workflow_dispatch"`},
		{"an App's event", "alice", repoHook(nil, "installation"), eventlog.ErrInvalid, `can't subscribe to the webhook event "installation"`},
		{"ping", "alice", repoHook(nil, "ping"), eventlog.ErrInvalid, `"ping"`},
		{"another's configuration and an event of it", "alice", repoHook(nil, "check_run", "push"), eventlog.ErrExists, "in common"},
		{"another's configuration and all events", "alice", repoHook(nil, "*"), eventlog.ErrExists, "in common"},
		{"edited into another's event", "alice", orgdomain.RepoWebhookEdited{Repo: "acme/api", ID: other, Webhook: set, Events: []string{"push"}}, eventlog.ErrExists, "in common"},
		{"an unknown webhook edited", "alice", orgdomain.RepoWebhookEdited{Repo: "acme/api", ID: 1, Webhook: set, Events: []string{"push"}}, eventlog.ErrReference, "webhook 1"},
		{"another repository's deleted", "alice", orgdomain.RepoWebhookDeleted{Repo: "acme/api", ID: old}, eventlog.ErrReference, "acme/api"},
		{"an unknown webhook pinged", "alice", orgdomain.RepoWebhookPinged{Repo: "acme/api", ID: 1}, eventlog.ErrReference, "webhook 1"},
		{"an unknown webhook tested", "alice", orgdomain.RepoWebhookTested{Repo: "acme/api", ID: 1}, eventlog.ErrReference, "webhook 1"},
		{"tested by someone who isn't an admin", "dave", orgdomain.RepoWebhookTested{Repo: "acme/api", ID: id}, eventlog.ErrNotAllowed, "dave"},
		{"an archived repository's tested", "alice", orgdomain.RepoWebhookTested{Repo: "acme/old", ID: old}, orgdomain.ErrWebhookArchived, "W96"},
		{"a delivery to come sent again", "alice", orgdomain.RepoWebhookRedeliveryRequested{Repo: "acme/api", ID: id, Delivery: 1 << 40}, eventlog.ErrReference, "no event before"},
	} {
		w.refuses(t, c.name, c.actor, c.p, c.want, c.says)
	}
	// The same events elsewhere, or the same configuration with others, are fine,
	// and so is one edited to what it is.
	w.do("alice", repoHook(func(p *orgdomain.RepoWebhookCreated) { p.Webhook.URL += "/2" }, "*"))
	w.do("alice", repoHook(nil, "check_run"))
	w.do("alice", orgdomain.RepoWebhookEdited{Repo: "acme/api", ID: id, Webhook: set, Events: []string{"push", "status"}})
}

// An App makes one through an installation that has the permission at write.
func TestAppMakesARepoWebhook(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("alice", orgdomain.AppRegistered{Slug: "wirer", Name: "Wirer", Owner: "acme"})
	for level, want := range map[string]error{"read": eventlog.ErrNotAllowed, "write": nil} {
		in := w.do("alice", orgdomain.AppInstalled{App: "wirer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"repository_hooks": level}})
		if _, err := w.log.Append(eventlog.Draft{Actor: "wirer[bot]", Installation: in.Seq, Payload: repoHook(nil, "push")}); !errors.Is(err, want) {
			t.Errorf("with %s: error = %v, want %v", level, err, want)
		}
		w.do("alice", orgdomain.AppUninstalled{App: "wirer", Org: "acme"})
	}
}
