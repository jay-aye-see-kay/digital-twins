package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRequiresItsOwnCheck follows the owner of an App that reviews
// pull requests, making its check hold the merge: the App reports `gate`, and
// an admin adds `gate` to main's required contexts. GitHub pins it to the App
// that reported it, so another App's green `gate` doesn't let the merge
// through, and the first App's does. A check required before anything has
// reported it is any App's.
//
// Source: https://docs.github.com/en/rest/branches/branch-protection#add-status-check-contexts
// and #update-status-check-protection, which says which App an omitted app_id
// picks. Offline and believed, not a recording.
func TestConsumerRequiresItsOwnCheck(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	c := requiredChecks{f: f}
	gate, critic := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token, apps.Token(world.Critic, world.Org, apptest.Ask{}).Token
	head := readShopPull(f, gate)
	c.set(`{"required_status_checks":{"strict":false,"contexts":[]},"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null}`)
	c.wantState("no check required", "clean")

	run := shopCheck(f, gate, head, "gate")
	c.contexts(http.MethodPost, `["gate"]`, "gate")
	c.wantPinned(pinnedCheck{Context: "gate", AppID: &run.App.ID})
	c.refuses("gate still running", `Required status check "gate" is in progress.`)
	c.completes(critic, shopCheck(f, critic, head, "gate").ID, "success")
	c.refuses("another App's gate is green", `Required status check "gate" is in progress.`)
	c.completes(gate, run.ID, "failure")
	c.refuses("the App says no", `Required status check "gate" has failed.`)

	// Required before its first run, so anyone's: the critic's will do.
	c.contexts(http.MethodPost, `{"contexts":["gate","audit"]}`, "gate", "audit")
	c.wantPinned(pinnedCheck{Context: "gate", AppID: &run.App.ID}, pinnedCheck{Context: "audit"})
	c.completes(gate, run.ID, "success")
	c.refuses("nobody has audited", `Required status check "audit" is expected.`)
	// Not required, it no longer holds the pull request; required again, it does.
	c.contexts(http.MethodDelete, `["audit"]`, "gate")
	c.wantState("audit not required", "clean")
	c.contexts(http.MethodPost, `["audit"]`, "gate", "audit")
	c.wantState("audit required again", "blocked")
	c.completes(critic, shopCheck(f, critic, head, "audit").ID, "success")
	c.wantState("both green", "clean")

	if r := f.do(http.MethodPut, shopPull+"/merge", world.Token(world.Alice), fmt.Sprintf(`{"sha":%q}`, head)); r.status != http.StatusOK {
		t.Errorf("the merge: %d %s", r.status, r.body)
	}
}

// requiredChecks is main's protection on acme/shop, as its owner sets it, and
// the pull request it holds.
type requiredChecks struct{ f *fixture }

// pinnedCheck is one of a rule's checks as REST shows it.
type pinnedCheck struct {
	Context string `json:"context"`
	AppID   *int64 `json:"app_id"`
}

const shopProtection = "/repos/" + world.RepoShop + "/branches/main/protection"

// set puts the whole rule.
func (c requiredChecks) set(rule string) {
	c.f.t.Helper()
	if r := c.f.do(http.MethodPut, shopProtection, world.Token(world.Owner), rule); r.status != http.StatusOK {
		c.f.t.Fatalf("PUT protection: %d %s", r.status, r.body)
	}
}

// contexts changes the required contexts, and wants these left.
func (c requiredChecks) contexts(method, body string, want ...string) {
	c.f.t.Helper()
	var got []string
	readerDecode(c.f.t, c.f.do(method, shopProtection+"/required_status_checks/contexts", world.Token(world.Owner), body), http.StatusOK, &got)
	if !slices.Equal(got, want) {
		c.f.t.Fatalf("%s contexts %s: %v, want %v", method, body, got, want)
	}
}

// wantPinned reads which App each required check is pinned to.
func (c requiredChecks) wantPinned(want ...pinnedCheck) {
	c.f.t.Helper()
	var got struct{ Checks []pinnedCheck }
	readerDecode(c.f.t, c.f.do(http.MethodGet, shopProtection+"/required_status_checks", world.Token(world.Owner), ""), http.StatusOK, &got)
	is, err := json.Marshal(got.Checks)
	if err != nil {
		c.f.t.Fatal(err)
	}
	wanted, err := json.Marshal(want)
	if err != nil {
		c.f.t.Fatal(err)
	}
	if string(is) != string(wanted) {
		c.f.t.Errorf("the required checks: %s, want %s", is, wanted)
	}
}

// completes finishes an App's run.
func (c requiredChecks) completes(token string, run int64, conclusion string) {
	c.f.t.Helper()
	path := fmt.Sprintf("/repos/%s/check-runs/%d", world.RepoShop, run)
	if r := c.f.do(http.MethodPatch, path, token, fmt.Sprintf(`{"conclusion":%q}`, conclusion)); r.status != http.StatusOK {
		c.f.t.Fatalf("completing %d: %d %s", run, r.status, r.body)
	}
}

// wantState reads the pull request's mergeable_state.
func (c requiredChecks) wantState(when, want string) {
	c.f.t.Helper()
	var pull struct {
		State string `json:"mergeable_state"`
	}
	readerDecode(c.f.t, c.f.do(http.MethodGet, shopPull, world.Token(world.Alice), ""), http.StatusOK, &pull)
	if pull.State != want {
		c.f.t.Errorf("%s: mergeable_state %q, want %q", when, pull.State, want)
	}
}

// refuses wants a writer's merge refused in these words.
func (c requiredChecks) refuses(when, why string) {
	c.f.t.Helper()
	c.wantState(when, "blocked")
	var got struct{ Message string }
	readerDecode(c.f.t, c.f.do(http.MethodPut, shopPull+"/merge", world.Token(world.Alice), `{}`), http.StatusMethodNotAllowed, &got)
	if got.Message != why {
		c.f.t.Errorf("%s: the merge says %q, want %q", when, got.Message, why)
	}
}
