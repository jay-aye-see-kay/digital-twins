package server_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
)

// TestASpoiltScheduleLoads: a token that is to be revoked is revoked by its owner
// first, and the saved log still loads.
func TestASpoiltScheduleLoads(t *testing.T) {
	t.Parallel()
	const revoked = `"actor":"twin","type":"api_token_revoked","payload":{"token":`
	var first *fixture
	controltest.SpoiltSchedule{
		Now: newYear().Add(time.Hour),
		Serve: func(clk *clock.Clock, seed string) controltest.Ask {
			var f *fixture
			if seed == "" {
				f = serve(t, base(), clk)
				first = f
			} else {
				f = load(t, []byte(seed), clk)
			}
			return func(method, path, body string) (int, string) {
				got := f.send(method, path, "", body)
				return got.status, got.raw
			}
		},
		Event: revoked + `"alice-token"}`, Refused: `token \"alice-token\" is already revoked`,
		Spoil: func() {
			first.ask("access-token/revoke-current-token", "/v2/access-token", "alice-token", http.StatusNoContent)
		},
		Another: revoked + `"alice-other"}`,
		Last:    revoked + `"bob-token"}`,
	}.Test(t)
}
