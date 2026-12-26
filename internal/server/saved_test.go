package server

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
)

// TestASpoiltScheduleLoads: a token made for later has its name taken over the
// control plane, and the saved log still loads.
func TestASpoiltScheduleLoads(t *testing.T) {
	t.Parallel()
	const issued = `"type":"token_issued","payload":{"token":"shared",`
	var first *fixture
	controltest.SpoiltSchedule{
		Now: start(),
		Serve: func(clk *clock.Clock, seed string) controltest.Ask {
			var f *fixture
			if seed == "" {
				f = newFixture(t, clk)
				first = f
			} else {
				f = newFixtureOf(t, clk, []byte(seed))
			}
			return func(method, path, body string) (int, string) {
				got := f.do(method, path, "", body)
				return got.status, got.body
			}
		},
		Event: `"actor":"alice",` + issued + `"login":"alice","scopes":["repo"]}`, Refused: `token \"shared\"`,
		Spoil: func() {
			if got := first.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob",`+issued+`"login":"bob","scopes":[]}}`); got.status != http.StatusOK {
				t.Fatal(got.body)
			}
		},
		Another: `"actor":"twin","type":"token_revoked","payload":{"token":"shared"}`,
		Last:    `"actor":"alice","type":"token_issued","payload":{"token":"last","login":"alice","scopes":[]}`,
	}.Test(t)
}
