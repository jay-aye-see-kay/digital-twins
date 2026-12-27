package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestReopenOfWhatItsBaseHas: a pull request is closed, and its branch merged into its base by
// hand. Nothing is left to merge, so to reopen it is refused by name, by every way there is, as
// to open it again is; with a new commit it is reopened. Believed: no page says what GitHub
// answers, and no recording has it.
// https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request
func TestReopenOfWhatItsBaseHas(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, "http://127.0.0.1:9/hook")
	h.branch("side", "main")
	h.put(world.Alice, "side", "side.txt")
	const pull = `{"title":"Side","head":"side","base":"main"}`
	made := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", pull)
	path, id := fmt.Sprintf("%v", made["number"]), made["node_id"]
	h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/"+path, `{"state":"closed"}`)
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/merges", `{"base":"main","head":"side"}`)

	const why = "no commits between"
	for name, r := range map[string]reply{
		"pulls/update":      h.f.do(http.MethodPatch, ledgerAPI+"/pulls/"+path, world.Token(world.Alice), `{"state":"open"}`),
		"issues/update":     h.f.do(http.MethodPatch, ledgerAPI+"/issues/"+path, world.Token(world.Alice), `{"state":"open"}`),
		"pulls/create":      h.f.do(http.MethodPost, ledgerAPI+"/pulls", world.Token(world.Alice), pull),
		"reopenPullRequest": h.f.query(world.Token(world.Alice), fmt.Sprintf(`mutation { reopenPullRequest(input: {pullRequestId: %q}) { clientMutationId } }`, id)),
	} {
		if !strings.Contains(r.body, why) || !strings.Contains(r.body, "not implemented") {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if p := h.pull(world.RepoLedger, path); p["state"] != "closed" || p["merged"] != false {
		t.Errorf("it is %v, merged %v", p["state"], p["merged"])
	}
	h.put(world.Alice, "side", "more.txt")
	h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/"+path, `{"state":"open"}`)
	if p := h.pull(world.RepoLedger, path); p["state"] != "open" || fmt.Sprint(p["commits"]) != "1" {
		t.Errorf("with a new commit it is %v, of %v commits", p["state"], p["commits"])
	}
}
