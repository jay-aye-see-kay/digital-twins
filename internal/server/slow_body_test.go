package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// A client that sends its body slowly holds nobody else up, over each API and the
// control plane.
func TestASlowBodyHoldsNothing(t *testing.T) {
	t.Parallel()
	f := newStep(t)
	for _, c := range []struct {
		path, want string
		body       []eventlog.Draft
		status     int
	}{
		{"/user/repos", `{"name":"slow"}`, `"full_name":"alice/slow"`, http.StatusCreated},
		{"/graphql", `{"query":"{viewer{login}}"}`, `"login":"alice"`, http.StatusOK},
		{"/__control/events", []eventlog.Draft{eventlog.By("zoe", orgdomain.UserCreated{Login: "zoe"})}, `"login":"zoe"`, http.StatusOK},
	} {
		status, answer := controltest.SlowBody(t, f.srv.URL, http.MethodPost, c.path, "Bearer alice-token", c.body)
		if status != c.status || !strings.Contains(answer, c.want) {
			t.Errorf("%s: %d %s", c.path, status, answer)
		}
	}
}
