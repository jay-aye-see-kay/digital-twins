package orgdomain_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TestAnInstallationTokensWriteReachesItsInstallationOnly: the security
// review's H2 in the domain. A bot is one actor for every installation of
// its App, but an event made with an installation token names its
// installation, and reaches only that installation's organisation; a
// private App installs only on its owner, a public one anywhere (believed,
// GitHub's docs).
func TestAnInstallationTokensWriteReachesItsInstallationOnly(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("dave", orgdomain.OrgCreated{Login: "zeta"})
	w.do("dave", orgdomain.RepoCreated{Owner: "zeta", Name: "secret", Visibility: orgdomain.Private})
	admin := map[string]string{"administration": "write", "metadata": "read"}
	all := func(app, org string) orgdomain.AppInstalled {
		return orgdomain.AppInstalled{App: app, Org: org, Selection: orgdomain.SelectionAll, Permissions: admin}
	}
	if err := w.try("dave", all("builder", "zeta")); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a private App installed on another organisation: %v", err)
	}
	w.do("alice", orgdomain.AppRegistered{Slug: "roamer", Name: "Roamer", Owner: "acme", Public: true})
	onAcme := w.do("alice", all("roamer", "acme"))
	onZeta := w.do("dave", all("roamer", "zeta"))
	topics := orgdomain.RepoTopicsReplaced{Repo: "zeta/secret", Names: []string{"x"}}
	as := func(installation int64) error {
		if _, err := w.log.Append(eventlog.Draft{Actor: "roamer[bot]", Installation: installation, Payload: topics}); err != nil {
			return fmt.Errorf("append: %w", err)
		}
		return nil
	}
	if err := as(onAcme.Seq); err == nil {
		t.Error("the acme installation's token wrote zeta's repository")
	}
	if err := as(onZeta.Seq); err != nil {
		t.Errorf("zeta's installation's token on zeta's repository: %v", err)
	}
	if err := as(builderInstallation); !errors.Is(err, eventlog.ErrInvalid) {
		t.Errorf("acting through another App's installation: %v", err)
	}
	if err := as(9999); !errors.Is(err, eventlog.ErrReference) {
		t.Errorf("acting through no installation there is: %v", err)
	}
}

// TestASelectedInstallationCoversRepositoriesByID: a repository deleted and
// made again under the same name isn't the one the installation selected
// (the security review's L1: the domain keeps the selection by ID, as the
// projection does).
func TestASelectedInstallationCoversRepositoriesByID(t *testing.T) {
	t.Parallel()
	w := base(t)
	bot := "builder[bot]"
	if p := w.role(bot, "acme/api"); p != orgdomain.Write {
		t.Fatalf("builder on acme/api: %s", p)
	}
	w.do("alice", orgdomain.RepoDeleted{Repo: "acme/api"})
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private})
	if p := w.role(bot, "acme/api"); p != orgdomain.None {
		t.Errorf("builder on a new acme/api: %s, want none", p)
	}
}

// TestCappedTokenPermissions: a narrowed token's permissions are capped at
// the installation's as they are now (the security review's M1).
func TestCappedTokenPermissions(t *testing.T) {
	t.Parallel()
	got := orgdomain.Capped(map[string]string{"members": "read", "contents": "write", "issues": "write"},
		map[string]string{"contents": "read", "issues": "write", "metadata": "read"})
	want := map[string]string{"contents": "read", "issues": "write"}
	if len(got) != len(want) || got["contents"] != "read" || got["issues"] != "write" {
		t.Errorf("Capped = %v, want %v", got, want)
	}
}
