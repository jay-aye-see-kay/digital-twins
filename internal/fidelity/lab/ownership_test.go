package lab

import (
	"bytes"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

func TestWithoutKeepsPartlyClaimedAct(t *testing.T) {
	p := Plan{seed: []byte("one\ntwo\n"), lines: [][]byte{[]byte("one"), []byte("two")}, acts: []planAct{{chapter: "capture", source: "operation", first: 0, types: []eventlog.Type{"one", "two"}}}}
	seed, changed := p.Without("capture", func(typ eventlog.Type, source string) bool { return typ == "one" && source == "operation" })
	if changed || !bytes.Equal(seed, p.Seed()) {
		t.Fatal("partly claimed act must stay whole")
	}
	seed, changed = p.Without("capture", func(_ eventlog.Type, source string) bool { return source == "operation" })
	if !changed || len(seed) != 0 {
		t.Fatal("fully claimed act must leave as a whole")
	}
}
