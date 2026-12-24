package agreement

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
)

// TestOwnWebhookReadsBack: a repository's own webhook (card 251), and an
// organisation's (card 263), made, changed, pinged, asked to deliver again and
// deleted. GraphQL has no webhooks, so each is read back over REST alone.
func TestOwnWebhookReadsBack(t *testing.T) {
	t.Parallel()
	t.Run("a repository's", func(t *testing.T) {
		t.Parallel()
		ownWebhookReadsBack(t, "/repos/acme/api/hooks", `{"add_events":["pull_request"]}`)
	})
	t.Run("an organisation's", func(t *testing.T) {
		t.Parallel()
		ownWebhookReadsBack(t, "/orgs/acme/hooks", `{"events":["push","pull_request"]}`)
	})
}

func ownWebhookReadsBack(t *testing.T, hooks, subscribe string) {
	t.Helper()
	en := newEnvFor(t, t, withWebhooks(webhooktest.Checked(t, rest.NewPayloads("http://twin.test"))))
	const token = "owen-hooks"
	en.appendEvents(`{"actor":"owen","type":"token_issued","payload":{"token":"` + token + `","login":"owen","scopes":["repo","admin:org_hook"]}}`)
	cl := en.client(t, "", 100)
	send := func(method, path, body string, want int) string {
		t.Helper()
		r := cl.send(method, hooks+path, token, "", body)
		if r.status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.raw, want)
		}
		return r.raw
	}
	var hook struct {
		ID int64 `json:"id"`
	}
	made := send(http.MethodPost, "", `{"name":"web","config":{"url":"http://127.0.0.1:1/hook","content_type":"json"}}`, http.StatusCreated)
	if err := json.Unmarshal([]byte(made), &hook); err != nil {
		t.Fatal(err)
	}
	one := fmt.Sprintf("/%d", hook.ID)
	if got := send(http.MethodGet, one, "", http.StatusOK); got != made {
		t.Errorf("made %s, read %s", made, got)
	}
	wrote := send(http.MethodPatch, one, subscribe, http.StatusOK)
	if got := send(http.MethodGet, one, "", http.StatusOK); got != wrote || got == made {
		t.Errorf("changed %s, read %s", wrote, got)
	}
	wrote = send(http.MethodPatch, one+"/config", `{"secret":"fake-secret"}`, http.StatusOK)
	if got := send(http.MethodGet, one+"/config", "", http.StatusOK); got != wrote {
		t.Errorf("configured %s, read %s", wrote, got)
	}
	send(http.MethodPost, one+"/pings", "", http.StatusNoContent)
	type item struct {
		ID         int64  `json:"id"`
		Event      string `json:"event"`
		Redelivery bool   `json:"redelivery"`
	}
	list := func(want int) []item {
		t.Helper()
		if _, err := en.tw.Deliver(t.Context(), twin.DeliverOptions{}); err != nil {
			t.Fatal(err)
		}
		var out []item
		if err := json.Unmarshal([]byte(send(http.MethodGet, one+"/deliveries", "", http.StatusOK)), &out); err != nil || len(out) != want {
			t.Fatalf("deliveries %+v (%v), want %d", out, err, want)
		}
		return out
	}
	newest := list(2)[0]
	send(http.MethodPost, fmt.Sprintf("%s/deliveries/%d/attempts", one, newest.ID), "", http.StatusAccepted)
	if again := list(3)[0]; !again.Redelivery || again.Event != "ping" {
		t.Errorf("sent again: %+v", again)
	}
	send(http.MethodDelete, one, "", http.StatusNoContent)
	send(http.MethodGet, one, "", http.StatusNotFound)
}
