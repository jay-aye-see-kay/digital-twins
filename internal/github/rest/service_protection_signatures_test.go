package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Signatures, a linear history and the lock (card 174,
// docs/domain-branch-protection.md). What they refuse is tested through both
// APIs in internal/server.

// TestProtectionSignatures: the switch over its own operations, with the rest
// of the rule kept. A PUT has no key for it, and leaves it as it was (B21).
func TestProtectionSignatures(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	object := func(on bool) string {
		return fmt.Sprintf(`{"url":"http://twin.test%s","enabled":%t}`, main+signedPart, on)
	}
	reads := func(when string, on bool) {
		t.Helper()
		if r := f.get(world.Owner, main+signedPart); r.Status != http.StatusOK || r.Raw != object(on) {
			t.Errorf("%s: %d %s, want %s", when, r.Status, r.Raw, object(on))
		}
		if whole := f.get(world.Owner, main); !strings.Contains(whole.Raw, `"required_signatures":`+object(on)) {
			t.Errorf("%s: the rule is %s", when, whole.Raw)
		}
	}
	kept := prdomain.ReviewRule{Approvals: 1, DismissStale: true} // the base world's
	edited := func(on bool) twintest.Want {
		return twintest.Want{Actor: world.Owner, Payload: prdomain.BranchProtectionRuleEdited{
			Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &kept, Signatures: on},
		}}
	}
	reads("at first", false)
	for _, c := range []struct {
		method string
		on     bool
		status int
		body   string
	}{
		{http.MethodPost, true, http.StatusOK, object(true)},
		{http.MethodDelete, false, http.StatusNoContent, ""},
	} {
		var r reply
		send := func() { r = f.send(c.method, world.Owner, main+signedPart, "") }
		twintest.WantAppended(t, f.tw, send, edited(c.on))
		if r.Status != c.status || r.Raw != c.body {
			t.Errorf("%s: %d %q", c.method, r.Status, r.Raw)
		}
		reads(c.method, c.on)
		twintest.WantNothingAppended(t, f.tw, send)
		if r.Status != c.status || r.Raw != c.body {
			t.Errorf("%s again: %d %q", c.method, r.Status, r.Raw)
		}
	}
	wantStatus(t, f.send(http.MethodPost, world.Owner, main+signedPart, ""), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPut, world.Owner, main, oneApproval), http.StatusOK, "")
	reads("after a PUT", true)
}

// TestProtectionLinearAndLock: a PUT turns them on and they read back, and a
// linear history is refused by name where only merge commits are allowed, on
// either side (B3).
func TestProtectionLinearAndLock(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	main := protectionPath("acme/api", "main")
	wantStatus(t, f.send(http.MethodPut, world.Owner, main, putWith(`"required_linear_history":true,"lock_branch":true,"allow_fork_syncing":true`)), http.StatusOK, "")
	o := f.get(world.Owner, main).object(t)
	for _, key := range []string{"required_linear_history", "lock_branch", "allow_fork_syncing"} {
		if on, ok := o[key].(map[string]any); !ok || on["enabled"] != true {
			t.Errorf("%s reads %v", key, o[key])
		}
	}
	const neither, linear = `{"allow_squash_merge":false,"allow_rebase_merge":false}`, `"required_linear_history":true`
	refused := func(method, path, body, names string) {
		t.Helper()
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(method, world.Owner, path, body) })
		if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, names) {
			t.Errorf("%s %s: %d %s", method, path, r.Status, r.Raw)
		}
	}
	refused(http.MethodPatch, "/repos/acme/api", neither, "a protection rule or a ruleset requires a linear history")
	wantStatus(t, f.send(http.MethodPut, world.Owner, main, noProtection), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", neither), http.StatusOK, "")
	refused(http.MethodPut, main, putWith(linear), "branch protection: ")
}
