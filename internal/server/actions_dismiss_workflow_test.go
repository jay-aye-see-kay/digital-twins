package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestStandingDismissal: a repository deploys by an environment, which the twin can't start a
// run of, and has a file with two reasons. Each push has a run missing, and its lists of runs
// refused. A standing dismissal of the reason has them back, for each push to come, of the
// runs that nothing else keeps from being started; one of the file has the other. What is
// dismissed and how often is said, a saved log has it, and the runs are missing again once
// it is ended. The twin's own way.
func TestStandingDismissal(t *testing.T) { //nolint:funlen // one repository, step by step
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	const api = "/repos/" + world.RepoAPI
	alice := world.Token(world.Alice)
	pushes := 0
	put := func(path, text string) {
		t.Helper()
		pushes++
		j.call(alice, http.MethodPut, fmt.Sprintf("%s/contents/%s", api, path), fmt.Sprintf(`{"message":"Add","branch":"rework-routes","content":%q}`, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	}
	push := func() { t.Helper(); put(fmt.Sprintf("n%d.txt", pushes), "x") }
	lists := func(f jobTokens, when string, want int) {
		t.Helper()
		if r := f.f.do(http.MethodGet, api+"/actions/runs", alice, ""); r.status != want {
			t.Errorf("%s: %d %s, want %d", when, r.status, r.body, want)
		}
	}
	dismiss := func(more string, want int) {
		t.Helper()
		r := j.f.do(http.MethodPost, "/_twin/actions/dismiss", "", `{"repo":"acme/api"`+more+`}`)
		if r.status != want {
			t.Errorf("dismissing %s: %d %s, want %d", more, r.status, r.body, want)
		}
	}
	standing := func(f jobTokens, want string) {
		t.Helper()
		if r := f.f.do(http.MethodGet, "/_twin/actions", "", ""); !strings.Contains(r.body, `"standing_dismissals":[`+want+`]`) {
			t.Errorf("%s, want %s", r.body, want)
		}
	}
	const (
		environment = `,"reason":"unplanned-environment"`
		both        = `,"path":".github/workflows/both.yml"`
		on, off     = `,"standing":true`, `,"standing":false`
	)
	put(".github/workflows/deploy.yml", "on: push\njobs: {ship: {runs-on: x, environment: prod, steps: [{run: a}]}, more: {runs-on: x, environment: prod, steps: [{run: a}]}}\n")
	lists(j, "a deployment", http.StatusNotImplemented)
	standing(j, "")

	for more, want := range map[string]int{
		`,"reason":"environment"` + on: http.StatusUnprocessableEntity, on: http.StatusUnprocessableEntity, `,"seq":1` + environment + on: http.StatusUnprocessableEntity,
		environment + off: http.StatusUnprocessableEntity, `,"reason":"event-unbuilt"`: http.StatusUnprocessableEntity, `,"stand":true`: http.StatusBadRequest,
	} {
		dismiss(more, want)
	}
	dismiss(environment, http.StatusOK)
	lists(j, "dismissed once", http.StatusOK)
	push()
	lists(j, "pushed again", http.StatusNotImplemented)
	dismiss(environment+on, http.StatusOK)
	dismiss(environment+on, http.StatusUnprocessableEntity)
	lists(j, "dismissed for good", http.StatusOK)
	push()
	lists(j, "and pushed", http.StatusOK)

	put(".github/workflows/both.yml", "on: push\njobs: {ship: {runs-on: '${{ github.triggering_actor }}', steps: [{run: a}]}, more: {runs-on: x, environment: prod, steps: [{run: a}]}}\n")
	if r := j.f.do(http.MethodGet, api+"/actions/runs", alice, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "both.yml") {
		t.Errorf("a run with another reason too: %d %s", r.status, r.body)
	}
	dismiss(both+on, http.StatusOK)
	push()
	lists(j, "the file dismissed for good", http.StatusOK)

	told := j.f.twin.Status().Seq
	saved := newJobTokens(t, []byte(j.f.do(http.MethodGet, "/_twin/events", "", "").body), j.f.twin.ReadClock().Now)
	for _, f := range []jobTokens{j, saved} {
		lists(f, "as saved", http.StatusOK)
		var is struct {
			Standing []standingDismissalJSON `json:"standing_dismissals"`
		}
		readerDecode(t, f.f.do(http.MethodGet, "/_twin/actions", "", ""), http.StatusOK, &is)
		if len(is.Standing) != 2 || is.Standing[0].Reason != "unplanned-environment" || is.Standing[0].Dismissed != 4 || is.Standing[1].Path != ".github/workflows/both.yml" || is.Standing[1].Dismissed != 2 || is.Standing[1].Seq >= told {
			t.Errorf("standing: %+v", is.Standing)
		}
	}
	dismiss(both+off, http.StatusOK)
	dismiss(both+off, http.StatusUnprocessableEntity)
	lists(j, "ended, before a push", http.StatusOK)
	push()
	lists(j, "ended", http.StatusNotImplemented)
}
