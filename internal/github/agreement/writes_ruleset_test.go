package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestRulesetWritesReadBack (card 227): each REST write of a ruleset reads back
// over REST as it was meant. GraphQL doesn't serve rulesets yet: card 231
// compares the two.
func TestRulesetWritesReadBack(t *testing.T) {
	t.Parallel()
	w := newSettingsWriter(t)
	const path = "/repos/acme/api/rulesets"
	send := func(method, to, body string, status int) response {
		t.Helper()
		r := w.cl.send(method, to, w.owen.Token, "", body)
		if r.status != status {
			t.Fatalf("%s %s: %d %s", method, to, r.status, r.raw)
		}
		return r
	}
	made := send(http.MethodPost, path, `{"name":"trunk","enforcement":"active","conditions":{"ref_name":{"include":["~ALL"],"exclude":[]}}}`, http.StatusCreated)
	one := fmt.Sprintf("%s/%.0f", path, obj(made.body)["id"])
	w.want("the POST", one, map[string]any{"name": "trunk", "enforcement": "active"})
	send(http.MethodPut, one, `{"enforcement":"disabled"}`, http.StatusOK)
	w.want("the PUT", one, map[string]any{"name": "trunk", "enforcement": "disabled"})
	send(http.MethodDelete, one, "", http.StatusNoContent)
	if r := w.cl.get(w.owen, one); r.status != http.StatusNotFound {
		t.Errorf("after the DELETE: %d %s", r.status, r.raw)
	}
}
