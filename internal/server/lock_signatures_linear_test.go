package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The lock, signatures and a linear history of a branch's rule, over both APIs
// (card 174, docs/domain-branch-protection.md). All of it is believed: no
// capture has such a rule, and the words are guesses but for the lock's, which
// a third party saw on a push. Pushes are internal/github/gitserve's.

const (
	isLocked     = "Cannot change this locked branch"
	notSigned    = "Commits must have verified signatures."
	noMergesHere = "This branch must not contain merge commits."
	theirAsync   = "not implemented: GitHub's answer to an asynchronous merge the background run would fail ("
	ownAsync     = "not implemented: GitHub's answer to an admin's asynchronous merge past "
)

// settingOn puts a rule with one setting on a branch of acme/api as its owner.
func settingOn(owner lifecycleClient, branch, setting string, admins bool) {
	owner.t.Helper()
	path := doorsRepo + "/branches/" + branch + "/protection"
	more := map[string]string{"lock": `,"lock_branch":true`, "linear": `,"required_linear_history":true`}[setting]
	owner.object(owner.do(http.MethodPut, path, fmt.Sprintf(`{"required_status_checks":null,"enforce_admins":%t,"required_pull_request_reviews":null,"restrictions":null%s}`, admins, more)), http.StatusOK)
	if setting == "signatures" {
		owner.object(owner.do(http.MethodPost, path+"/required_signatures", ""), http.StatusOK)
	}
}

// TestMergesUnderLockSignaturesLinear: a merge each of the three holds, for a
// writer, an admin and an admin the rule includes, over both APIs and
// asynchronously, and what the pull request's merge state says of it.
func TestMergesUnderLockSignaturesLinear(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ setting, words, state, past string }{
		{"lock", isLocked, "BLOCKED", "a locked base branch"},
		{"signatures", notSigned, "BLOCKED", "required signatures"}, // a file over the contents API is unsigned
		{"linear", noMergesHere, "CLEAN", "a required linear history"},
	} {
		for _, who := range []struct {
			name, login string
			enforced    bool
		}{{"a writer", world.Alice, false}, {"an admin", world.Owner, false}, {"an admin, included", world.Owner, true}} {
			t.Run(c.setting+"/"+who.name, func(t *testing.T) {
				t.Parallel()
				client, tw := newLifecycleTwin(t)
				owner, as := client, client
				owner.token, as.token = world.Token(world.Owner), world.Token(who.login)
				settingOn(owner, "main", c.setting, who.enforced)
				words, async, admin := c.words, theirAsync+c.words+")", who.name == "an admin"
				if admin {
					words, async = "", ownAsync+c.past+" without bypass_rules"
				}
				for i, merge := range []func(id, pull string) string{
					func(_, pull string) string { return restMerge(as, pull+"/merge") },
					func(id, _ string) string { return graphqlMerge(as, id) },
				} {
					head := fmt.Sprintf("change-%d", i)
					newHead(client, head)
					made := client.object(client.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, head)), http.StatusCreated)
					id, pull := fmt.Sprint(made["node_id"]), linkPath(client, made)
					wantMergeState(as, pull, c.state, "")
					var got string
					twintest.WantNothingAppended(t, tw, func() { got = restMerge(as, pull+"/merge-async") })
					if got != async {
						t.Errorf("merge-async: %q, want %q", got, async)
					}
					do := func() { got = merge(id, pull) }
					if words == "" {
						do()
					} else {
						twintest.WantNothingAppended(t, tw, do)
					}
					if got != words {
						t.Errorf("merge %d: %q, want %q", i, got, words)
					}
				}
			})
		}
	}
}

// TestLinearHistorySquashes: under a linear history a squash and a rebase
// merge, which a merge commit doesn't.
func TestLinearHistorySquashes(t *testing.T) {
	t.Parallel()
	c, _ := newLifecycleTwin(t)
	owner := c
	owner.token = world.Token(world.Owner)
	settingOn(owner, "main", "linear", true)
	for _, method := range []string{"squash", "rebase"} {
		newHead(c, method)
		made := c.object(c.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, method)), http.StatusCreated)
		c.object(c.do(http.MethodPut, linkPath(c, made)+"/merge", fmt.Sprintf(`{"merge_method":%q}`, method)), http.StatusOK)
	}
}

// settingWords are what a setting refuses at a door that steady's rule guards.
// A ref moved is to a contents commit, which is unsigned; the merge an update
// makes is GitHub's, but main's news, which it brings, isn't.
func settingWords(setting, door string) string {
	const unsigned = " update-ref, a file created, a file updated, a file deleted, updateRef, updateRefs, "
	const merges = " merges, mergeBranch, update-branch, updatePullRequestBranch, "
	in := func(doors string) bool { return strings.Contains(doors, " "+door+", ") }
	var said []string
	add := func(on bool, words string) {
		if on {
			said = append(said, words)
		}
	}
	add(setting == "lock", isLocked)
	add(setting == "linear" && in(merges), noMergesHere)
	add(setting == "signatures" && (in(unsigned) || in(merges)), notSigned)
	add(strings.HasSuffix(door, ", forced"), cannotForce)
	add(door == "delete-ref" || door == "deleteRef", cannotDelete)
	return strings.Join(said, " ")
}

// TestDoorsUnderLockSignaturesLinear: every way to change a branch over the
// APIs, for a writer and an admin the rule includes, whom each setting holds
// alike, and what the pull request's fields foretell.
func TestDoorsUnderLockSignaturesLinear(t *testing.T) {
	t.Parallel()
	for setting, edit := range map[string]string{"lock": "false", "signatures": "true", "linear": "true"} {
		for who, admins := range map[string]bool{world.Alice: false, world.Owner: true} {
			t.Run(setting+"/"+who, func(t *testing.T) {
				t.Parallel()
				d := openDoors(t, who)
				d.behind()
				settingOn(d.owner, "steady", setting, admins)
				for field, want := range map[string]string{"viewerCanEditFiles": edit, "viewerCanUpdateBranch": "?", "viewerCanDeleteHeadRef": "false"} {
					if got := d.says(field); got != want {
						t.Errorf("%s: %s, want %s", field, got, want)
					}
				}
				for _, door := range d.all("", "") {
					// Set up past the rule, which is then put back.
					d.owner.do(http.MethodDelete, doorsRepo+"/branches/steady/protection", "")
					write := door.try()
					settingOn(d.owner, "steady", setting, admins)
					d.held(door.name, settingWords(setting, door.name), write)
				}
			})
		}
	}
}

// held makes a write to steady and wants it refused with these words, with
// nothing recorded, or made where there are none.
func (d *doors) held(door, words string, write func() string) {
	t := d.who.t
	t.Helper()
	before := d.tip("steady")
	if words == "" {
		if got := write(); got != "" {
			t.Errorf("%s: %q, want it made", door, got)
		}
	} else {
		var got string
		twintest.WantNothingAppended(t, d.tw, func() { got = write() })
		if !strings.Contains(got, words) {
			t.Errorf("%s: %q, want %q", door, got, words)
		}
	}
	if moved := d.tip("steady") != before; moved != (words == "") {
		t.Errorf("%s: the branch moved: %t", door, moved)
	}
}

// TestLockedHeadOutlivesItsMerge: where head branches are deleted on merge, a
// locked one is refused by name though its rule allows deletions (B11), but to
// an admin the lock lets past.
func TestLockedHeadOutlivesItsMerge(t *testing.T) {
	t.Parallel()
	c, tw := newLifecycleTwin(t)
	owner := c
	owner.token = world.Token(world.Owner)
	owner.object(owner.do(http.MethodPatch, doorsRepo, `{"delete_branch_on_merge":true}`), http.StatusOK)
	owner.object(owner.do(http.MethodPut, apiProtection, `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null}`), http.StatusOK)
	newHead(c, "kept")
	owner.object(owner.do(http.MethodPut, doorsRepo+"/branches/kept/protection", `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null,"lock_branch":true,"allow_deletions":true}`), http.StatusOK)
	pull := linkPath(c, c.object(c.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Change","head":"kept","base":"main"}`), http.StatusCreated))
	twintest.WantNothingAppended(t, tw, func() {
		if got := restMerge(c, pull+"/merge"); !strings.HasPrefix(got, "not implemented: ") || !strings.Contains(got, "head branch") {
			t.Errorf("a writer's merge: %q", got)
		}
	})
	if got := restMerge(owner, pull+"/merge"); got != "" {
		t.Errorf("an admin's merge: %q", got)
	}
	if r := c.do(http.MethodGet, doorsRepo+"/git/ref/heads/kept", ""); r.status != http.StatusNotFound {
		t.Errorf("the head is still there: %s", r.body)
	}
}
