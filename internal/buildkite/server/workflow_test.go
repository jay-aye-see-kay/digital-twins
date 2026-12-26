package server_test

import (
	"net/http"
	"testing"
)

// TestConsumerIdentifiesItsToken is what a backend does with a token it was given:
// asks whose it is and what it may do, finds the organisation, follows the address in
// the answer, and in the end gives the token up. The last three steps are Buildkite's
// own rehearsal of a revocation, "Expect 200, then 204, then 401"
// (https://buildkite.com/docs/platform/security/checklist).
func TestConsumerIdentifiesItsToken(t *testing.T) {
	t.Parallel()
	f := at(t)

	token := f.ask("access-token/get-current-token", "/v2/access-token", "alice-token", http.StatusOK)
	uuid, _ := token.object(t)["uuid"].(string)
	f.want(token, `{"uuid":"`+uuid+`","scopes":["read_user","read_organizations"],"description":"alice-token",`+
		`"created_at":"2026-01-01T00:00:04Z","expires_at":null,"user":{"email":"me@keithpitt.com","name":"Alice"}}`)

	user := f.ask("user/get-current-user", "/v2/user", "alice-token", http.StatusOK)
	f.want(user, `{"id":"019b76da-a800-48d6-a1ca-c2a8adaf2557","graphql_id":"VXNlci0tLTAxOWI3NmRhLWE4MDAtNDhkNi1hMWNhLWMyYThhZGFmMjU1Nw==",`+
		`"name":"Alice","email":"me@keithpitt.com","avatar_url":"https://www.gravatar.com/avatar/e14f55d3f939977cecbf51b64ff6f861",`+
		`"created_at":"2026-01-01T00:00:00.000Z"}`)

	list := f.ask("organizations/list-organizations", "/v2/organizations", "alice-token", http.StatusOK)
	one := f.ask("organizations/get-organization", "/v2/organizations/acme", "alice-token", http.StatusOK)
	f.want(list, "["+one.raw+"]")
	acme := one.object(t)
	for name, want := range map[string]string{
		"url": f.url + "/v2/organizations/acme", "web_url": "https://buildkite.com/acme", "slug": "acme", "name": "Acme Inc",
		"pipelines_url": f.url + "/v2/organizations/acme/pipelines", "agents_url": f.url + "/v2/organizations/acme/agents",
		"emojis_url": f.url + "/v2/organizations/acme/emojis", "created_at": "2026-01-01T00:00:02.000Z",
	} {
		if acme[name] != want {
			t.Errorf("%s is %v, want %s", name, acme[name], want)
		}
	}

	// What the twin has yet to model says so, by name.
	pipelines := f.send(http.MethodGet, "/v2/organizations/acme/pipelines", "Bearer alice-token", "")
	if pipelines.status != http.StatusForbidden {
		t.Errorf("pipelines without read_pipelines: %d %s", pipelines.status, pipelines.raw)
	}
	audit := f.send(http.MethodGet, "/v2/organizations/acme/rate_limit", "Bearer alice-token", "")
	f.want(audit, `{"message":"not implemented","operation":"rate-limits/get-rate-limits",`+
		`"documentation_url":"https://buildkite.com/docs/apis/rest-api/organizations/rate-limits#get-rate-limits"}`)

	before := f.twin.Status().Seq
	f.ask("access-token/revoke-current-token", "/v2/access-token", "alice-token", http.StatusNoContent)
	f.ask("access-token/get-current-token", "/v2/access-token", "alice-token", http.StatusUnauthorized)
	f.ask("access-token/revoke-current-token", "/v2/access-token", "alice-token", http.StatusUnauthorized)
	events := f.twin.EventsAfter(before)
	if len(events) != 1 || events[0].Type() != "api_token_revoked" || events[0].Actor != "me@keithpitt.com" {
		t.Errorf("the revocation is recorded as %+v", events)
	}
	f.ask("organizations/list-organizations", "/v2/organizations", "alice-other", http.StatusOK) // her other token works on
}
