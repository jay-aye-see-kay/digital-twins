package domains_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

func TestAllBuildsAFreshLogAndFreshStateEachTime(t *testing.T) {
	t.Parallel()

	if _, err := eventlog.New(nil, domains.All); err != nil {
		t.Fatalf("the domains don't make a log: %v", err)
	}
	a, b := domains.All(), domains.All()
	if len(a) != 6 || a[0] == b[0] || a[1] == b[1] {
		t.Error("All must return new organisation and pull request domains on every call")
	}
}
