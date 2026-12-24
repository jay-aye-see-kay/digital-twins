package orgdomain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TestSuspendingAnInstallation is who may suspend and unsuspend an
// installation, and what its App may do meanwhile. builder[bot] is an App's own.
func TestSuspendingAnInstallation(t *testing.T) {
	t.Parallel()
	suspend := orgdomain.AppInstallationSuspended{App: "builder", Org: "acme"}
	unsuspend := orgdomain.AppInstallationUnsuspended{App: "builder", Org: "acme"}
	refused := func(w *world, actor string, p eventlog.Payload, want ...error) {
		t.Helper()
		err := w.try(actor, p)
		for _, e := range want {
			if !errors.Is(err, e) {
				t.Errorf("%s: %T: %v, want %v", actor, p, err, e)
			}
		}
	}
	for _, by := range []struct{ side, other string }{{"alice", "builder[bot]"}, {"builder[bot]", "alice"}} {
		w := base(t)
		w.do("dave", orgdomain.AppRegistered{Slug: "elsewhere", Name: "Elsewhere", Owner: "dave"})
		refused(w, "bob", suspend, eventlog.ErrNotAllowed)
		refused(w, "elsewhere[bot]", suspend, eventlog.ErrNotAllowed)
		refused(w, "elsewhere[bot]", orgdomain.AppInstallationSuspended{App: "elsewhere", Org: "acme"}, eventlog.ErrReference)
		refused(w, by.side, unsuspend, orgdomain.ErrNotSuspended)
		w.do(by.side, suspend)
		refused(w, by.side, suspend, orgdomain.ErrAlreadySuspended)
		refused(w, by.other, unsuspend, orgdomain.ErrOthersSuspension)
		refused(w, "bob", unsuspend, eventlog.ErrNotAllowed)

		// A change of what it holds doesn't lift it.
		w.do("alice", orgdomain.AppInstallationChanged{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}})
		refused(w, by.side, suspend, orgdomain.ErrAlreadySuspended)
		w.do(by.side, unsuspend)

		// Installed again, it is another installation.
		w.do(by.side, suspend)
		w.do("alice", orgdomain.AppUninstalled{App: "builder", Org: "acme"})
		refused(w, by.side, unsuspend, eventlog.ErrReference)
		w.do("alice", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}})
		refused(w, by.side, unsuspend, orgdomain.ErrNotSuspended)
	}
}

// TestASuspendedInstallationActsForNobody: neither a token of its App's making
// nor an event through it, though the harness may tell of a token there is.
func TestASuspendedInstallationActsForNobody(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("alice", orgdomain.AppUninstalled{App: "builder", Org: "acme"})
	inst := w.do("alice", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}}).Seq
	w.do("alice", orgdomain.AppInstallationSuspended{App: "builder", Org: "acme"})
	expires := start().Add(24 * time.Hour)
	token := orgdomain.TokenIssued{Token: "ghs_x", Login: "builder[bot]", Installation: inst, ExpiresAt: &expires}
	if err := w.try("builder[bot]", token); !errors.Is(err, orgdomain.ErrInstallationSuspended) {
		t.Errorf("a token: %v", err)
	}
	w.do(orgdomain.HarnessActor, token)
	through := func(p eventlog.Payload) error {
		_, err := w.log.Append(eventlog.Draft{Actor: "builder[bot]", Installation: inst, Payload: p})
		return err //nolint:wrapcheck // the test's own
	}
	if err := through(orgdomain.TokenRevoked{Token: "ghs_x"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("acting through it: %v", err)
	}
	w.do("alice", orgdomain.AppInstallationUnsuspended{App: "builder", Org: "acme"})
	if err := through(orgdomain.AppInstallationSuspended{App: "builder", Org: "acme"}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("suspending it through itself: %v", err)
	}
	if err := through(orgdomain.TokenRevoked{Token: "ghs_x"}); err != nil {
		t.Errorf("acting through it again: %v", err)
	}
}
