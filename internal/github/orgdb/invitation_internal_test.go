package orgdb

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// TestInvitationLifetimeSQL: the lifetime SQL's default is the domain's.
func TestInvitationLifetimeSQL(t *testing.T) {
	t.Parallel()
	if want := fmt.Sprintf("), %d)", int(orgdomain.OrgInvitationLifetime.Seconds())); !strings.HasSuffix(lifetime, want) {
		t.Errorf("lifetime %q doesn't end %q", lifetime, want)
	}
}
