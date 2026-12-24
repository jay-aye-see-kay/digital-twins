package orgdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

func orgHook(events ...string) orgdomain.OrgWebhookCreated {
	return orgdomain.OrgWebhookCreated{
		Org: "acme", Events: events,
		Webhook: orgdomain.Webhook{URL: "http://localhost:8182/hook", ContentType: orgdomain.HookJSON},
	}
}

func TestOrgWebhookRefusals(t *testing.T) {
	t.Parallel()
	w := base(t)
	id := orgdomain.OrgWebhookID(w.do("alice", orgHook("push")).Seq)
	other := orgdomain.OrgWebhookID(w.do("alice", orgHook("status")).Seq)
	set := orgHook().Webhook
	w.do("alice", orgHook("team", "org_block")) // which a repository's can't have
	w.do("alice", orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: set, Events: []string{"push"}})
	repos := orgdomain.RepoWebhookID(w.do("alice", orgdomain.RepoWebhookCreated{Repo: "acme/api", Webhook: set, Events: []string{"status"}}).Seq)
	unknown := orgHook("push")
	unknown.Org = "nope"
	for _, c := range []struct {
		name, actor string
		p           eventlog.Payload
		want        error
		says        string
	}{
		{"an unknown organisation", "alice", unknown, eventlog.ErrReference, "nope"},
		{"a member who isn't an owner", "bob", orgHook("fork"), eventlog.ErrNotAllowed, "not an owner"},
		{"an App without the permission", "builder[bot]", orgHook("fork"), eventlog.ErrNotAllowed, "organization_hooks: write"},
		{"no event", "alice", orgHook(), eventlog.ErrInvalid, "no event"},
		{"an App's event", "alice", orgHook("installation"), eventlog.ErrInvalid, "an organisation's webhook can't subscribe"},
		{"another's configuration and an event of it", "alice", orgHook("push"), eventlog.ErrExists, "in common"},
		{"edited into another's event", "alice", orgdomain.OrgWebhookEdited{Org: "acme", ID: other, Webhook: set, Events: []string{"*"}}, eventlog.ErrExists, "in common"},
		{"a member's edit", "bob", orgdomain.OrgWebhookEdited{Org: "acme", ID: id, Webhook: set, Events: []string{"push"}}, eventlog.ErrNotAllowed, "not an owner"},
		{"a repository's deleted", "alice", orgdomain.OrgWebhookDeleted{Org: "acme", ID: repos}, eventlog.ErrReference, "of acme"},
		{"an unknown webhook pinged", "alice", orgdomain.OrgWebhookPinged{Org: "acme", ID: 1}, eventlog.ErrReference, "webhook 1"},
		{"a delivery to come sent again", "alice", orgdomain.OrgWebhookRedeliveryRequested{Org: "acme", ID: id, Delivery: 1 << 40}, eventlog.ErrReference, "no event before"},
	} {
		w.refuses(t, c.name, c.actor, c.p, c.want, c.says)
	}
}

// An App makes one through an installation that has the permission at write,
// whichever repositories it covers.
func TestAppMakesAnOrgWebhook(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("alice", orgdomain.AppRegistered{Slug: "wirer", Name: "Wirer", Owner: "acme"})
	for level, want := range map[string]error{"read": eventlog.ErrNotAllowed, "write": nil} {
		in := w.do("alice", orgdomain.AppInstalled{App: "wirer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"}, Permissions: map[string]string{"organization_hooks": level}})
		if _, err := w.log.Append(eventlog.Draft{Actor: "wirer[bot]", Installation: in.Seq, Payload: orgHook("push")}); !errors.Is(err, want) {
			t.Errorf("with %s: error = %v, want %v", level, err, want)
		}
		w.do("alice", orgdomain.AppUninstalled{App: "wirer", Org: "acme"})
	}
}
