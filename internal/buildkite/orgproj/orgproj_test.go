package orgproj_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// TestAnEventOfWhatIsNotThere: the domain refuses one, so one that reaches the
// projection is a fault of the twin's, and isn't passed over.
func TestAnEventOfWhatIsNotThere(t *testing.T) {
	t.Parallel()
	for _, p := range []eventlog.Payload{
		orgdomain.MemberAdded{Organization: "acme", User: "a@x", Role: orgdomain.Admin},
		orgdomain.APITokenIssued{Token: "t", User: "a@x", Organization: "acme", Description: "d", Scopes: []string{}},
		orgdomain.APITokenRevoked{Token: "t"},
		orgdomain.RateLimitsSet{Organization: "acme", REST: new(1)},
	} {
		proj, err := projection.New(orgproj.New())
		if err != nil {
			t.Fatal(err)
		}
		ev := eventlog.Event{Seq: 1, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Actor: eventlog.HarnessActor, Payload: p}
		if err := proj.Observe(ev); !errors.Is(err, projection.ErrApply) {
			t.Errorf("%s: %v", ev.Type(), err)
		}
		_ = proj.Close()
	}
}
