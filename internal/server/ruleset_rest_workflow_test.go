package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerManagesARuleset follows a tool that keeps a repository's ruleset
// as its configuration says: an admin finds none by its name and makes it with
// a team that gets past; a writer, by its own link, reads the ruleset without
// who gets past and learns whether they do; the tool then disables it, which
// leaves the rest, and removes it. A rule the twin hasn't built is refused by
// name and leaves nothing behind.
//
// Source: https://docs.github.com/en/rest/repos/rules#create-a-repository-ruleset.
// Believed: no recording has a ruleset.
func TestConsumerManagesARuleset(t *testing.T) {
	t.Parallel()
	bob := newLifecycleClient(t)
	admin := bob
	bob.token, admin.token = world.Token(world.Bob), world.Token(world.Owner)
	const path = "/repos/acme/api/rulesets"
	if found := admin.list(admin.do(http.MethodGet, path, "")); len(found) != 0 {
		t.Fatalf("a ruleset before any is made: %v", found)
	}
	team := admin.object(admin.do(http.MethodGet, "/orgs/acme/teams/platform", ""), http.StatusOK)["id"]
	body := func(rules string) string {
		return fmt.Sprintf(`{"name":"trunk","target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[%s],"bypass_actors":[{"actor_id":%.0f,"actor_type":"Team","bypass_mode":"always"}]}`, rules, team)
	}
	if r := admin.do(http.MethodPost, path, body(`{"type":"merge_queue"}`)); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "R43") {
		t.Errorf("a merge queue without parameters: %d %s", r.status, r.body)
	}
	bob.object(bob.do(http.MethodPost, path, body("")), http.StatusForbidden)
	made := admin.object(admin.do(http.MethodPost, path, body("")), http.StatusCreated)
	listed := bob.list(bob.do(http.MethodGet, path, ""))
	if len(listed) != 1 || listed[0]["id"] != made["id"] {
		t.Fatalf("listed %v, want the one made, %v", listed, made)
	}

	self, ok := strings.CutPrefix(fmt.Sprint(asObject(asObject(listed[0]["_links"])["self"])["href"]), bob.srv.URL)
	if !ok {
		t.Fatalf("a link that isn't the twin's: %v", listed[0]["_links"])
	}
	read := bob.object(bob.do(http.MethodGet, self, ""), http.StatusOK)
	if _, shown := read["bypass_actors"]; shown || read["current_user_can_bypass"] == nil {
		t.Errorf("a writer reads %v", read)
	}

	off := admin.object(admin.do(http.MethodPut, self, `{"enforcement":"disabled"}`), http.StatusOK)
	if off["enforcement"] != "disabled" || off["name"] != "trunk" || fmt.Sprint(off["bypass_actors"], off["conditions"]) != fmt.Sprint(made["bypass_actors"], made["conditions"]) {
		t.Errorf("disabled: %v, made as %v", off, made)
	}
	if r := admin.do(http.MethodDelete, self, ""); r.status != http.StatusNoContent || r.body != "" {
		t.Errorf("DELETE: %d %q", r.status, r.body)
	}
	admin.object(admin.do(http.MethodGet, self, ""), http.StatusNotFound)
}
