package lab

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

func TestWithoutKeepsPartlyClaimedAct(t *testing.T) {
	p := Plan{writes: make([]eventlog.Draft, 2), acts: []planAct{{chapter: "capture", source: "operation", first: 0, types: []eventlog.Type{"one", "two"}}}}
	left, changed := p.Without("capture", func(typ eventlog.Type, source string) bool { return typ == "one" && source == "operation" })
	if changed || len(left) != 2 {
		t.Fatal("partly claimed act must stay whole")
	}
	left, changed = p.Without("capture", func(_ eventlog.Type, source string) bool { return source == "operation" })
	if !changed || len(left) != 0 {
		t.Fatal("fully claimed act must leave as a whole")
	}
}
