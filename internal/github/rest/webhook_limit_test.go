package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestWebhookLimit: a repository, and an organisation, has at most 20 webhooks for an event,
// one for every event counted for each, and the next is refused with the words of GitHub's
// troubleshooting page (believed; docs/webhooks.md, W92). Another event has room, and so
// has this one once a webhook of its is gone or listens to something else.
func TestWebhookLimit(t *testing.T) {
	for _, c := range []struct{ name, path, token string }{
		{"a repository's", repoHooksPath, world.Owner}, {"an organisation's", orgHooksPath, hookOwner},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newBase(t)
			f.append(hookScope()...)
			n := 0
			try := func(events string) reply {
				n++
				return f.send(http.MethodPost, c.token, c.path, fmt.Sprintf(`{"name":"web","events":[%s],"active":%t,"config":{"url":"http://localhost:8182/%d"}}`, events, n%2 == 0, n))
			}
			refused := func(what string, send func() reply) {
				t.Helper()
				twintest.WantNothingAppended(t, f.tw, func() {
					r := send()
					want := `{"message":"Validation Failed","errors":[{"resource":"Hook","code":"custom","field":"events","message":"You cannot have more than 20 webhooks"}]`
					if r.Status != http.StatusUnprocessableEntity || !strings.HasPrefix(r.Raw, want) {
						t.Errorf("%s: %d %s", what, r.Status, r.Raw)
					}
				})
			}
			made := make([]string, 0, 20)
			for i := range 20 {
				r := try([]string{`"push"`, `"push","issues"`, `"*"`}[i%3])
				wantStatus(t, r, http.StatusCreated, "")
				made = append(made, fmt.Sprintf("%s/%.0f", c.path, r.object(t)["id"]))
			}
			refused("a 21st for push", func() reply { return try(`"status","push"`) })
			refused("a 21st for every event", func() reply { return try(`"*"`) })
			r := try(`"status"`)
			wantStatus(t, r, http.StatusCreated, "")
			other := fmt.Sprintf("%s/%.0f", c.path, r.object(t)["id"])
			refused("another turned to push", func() reply {
				return f.send(http.MethodPatch, c.token, other, `{"events":["push"]}`)
			})
			wantStatus(t, f.send(http.MethodPatch, c.token, made[0], `{"active":true}`), http.StatusOK, "") // one of the 20 can change
			wantStatus(t, f.send(http.MethodPatch, c.token, made[0], `{"events":["label"]}`), http.StatusOK, "")
			wantStatus(t, f.send(http.MethodPatch, c.token, other, `{"events":["push"]}`), http.StatusOK, "")
			refused("a 21st again", func() reply { return try(`"push"`) })
			wantStatus(t, f.send(http.MethodDelete, c.token, made[1], ""), http.StatusNoContent, "")
			wantStatus(t, try(`"push"`), http.StatusCreated, "")
		})
	}
}
