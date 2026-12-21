package agreement

import (
	"net/http"
	"slices"
	"testing"
)

// TestCommitStatusWritesReadBackAcrossAPIs (card 139): statuses posted over
// REST on a commit without any read back the same through both APIs, the
// combined state moving as each context reports, as the commit statuses
// entities compare them.
func TestCommitStatusWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	sub := refRepo + "@main"
	post := func(body string) {
		t.Helper()
		if r := w.cl.send(http.MethodPost, "/repos/"+refRepo+"/statuses/"+w.main, w.owen.Token, "", body); r.status != http.StatusCreated {
			t.Fatalf("POST %s: %d %s", body, r.status, r.raw)
		}
	}
	agrees := func(want string) {
		t.Helper()
		for _, e := range statusEntities() {
			// Required statuses compare a specific branch with its PR in
			// acme/api, not the unprotected acme/ops branch written here.
			if slices.Contains(e.subjects(cast{repos: []string{refRepo}}), sub) {
				entityAgrees(w.t, w.en, e, sub, w.viewers...)
			}
		}
		if got := str(obj(w.cl.get(w.owen, "/repos/"+refRepo+"/commits/"+w.main+"/status").body)["state"]); got != want {
			t.Errorf("combined state %q, want %q", got, want)
		}
	}
	agrees("pending")
	post(`{"state":"pending","context":"ci/build","target_url":"https://ci.acme.test/1"}`)
	agrees("pending")
	post(`{"state":"success","context":"ci/build","description":"ok"}`)
	agrees("success")
	post(`{"state":"error","context":"ci/deploy"}`)
	agrees("failure")
}
