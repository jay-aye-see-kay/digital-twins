package lab

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

func TestWithoutKeepsPartlyClaimedAct(t *testing.T) {
	p := Plan{writes: make([]write.Draft, 2), acts: []planAct{{chapter: "capture", first: 0, types: []write.Type{"one", "two"}}}}
	left, changed := p.Without("capture", func(typ write.Type) bool { return typ == "one" })
	if changed || len(left) != 2 {
		t.Fatal("partly claimed act must stay whole")
	}
	left, changed = p.Without("capture", func(write.Type) bool { return true })
	if !changed || len(left) != 0 {
		t.Fatal("fully claimed act must leave as a whole")
	}
}
