package lab_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// The lab tells without error, and the same way twice.
func TestTell(t *testing.T) {
	t.Parallel()
	a := twintest.Of(t, lab)
	b := twintest.Of(t, lab)
	if !bytes.Equal(a, b) {
		t.Fatal("the lab story told differently twice")
	}
}

// The diffs capture's big files have patches of exactly the sizes they're
// named for, so the capture brackets GitHub's cap where it means to.
func TestDiffPatchSizes(t *testing.T) {
	t.Parallel()
	sizes := map[string]int{}
	for _, f := range gitmodel.DiffTrees(lab.DiffBase(), lab.DiffHead()) {
		sizes[f.Path] = len(f.Patch())
		t.Logf("%-28s %-8s %-22s +%d -%d binary=%v patch=%d", f.Path, f.Status, f.PreviousPath, f.Additions, f.Deletions, f.Binary, len(f.Patch()))
	}
	for _, size := range lab.DiffPatchSizes() {
		if p := fmt.Sprintf("diffs/big/%06d.txt", size); sizes[p] != size {
			t.Errorf("%s: patch is %d bytes", p, sizes[p])
		}
	}
}

// A plan leaves out exactly the acts of one chapter whose events are all
// claimed, and nothing else; with nothing claimed it is the whole seed.
func TestPlanWithout(t *testing.T) {
	t.Parallel()
	p, err := lab.NewPlan()
	if err != nil {
		t.Fatal(err)
	}
	locks := func(typ eventlog.Type, _ string) bool {
		return typ == prdomain.TypeIssueLocked || typ == prdomain.TypeIssueUnlocked
	}
	if seed, changed := p.Without("pr-bumps", nil); changed || !bytes.Equal(seed, p.Seed()) {
		t.Error("nothing claimed, yet the seed changed")
	}
	seed, changed := p.Without("pr-bumps", locks)
	if !changed {
		t.Fatal("pr-bumps locks and unlocks a pull request, yet nothing was left out")
	}
	count := func(b []byte, typ eventlog.Type) int {
		return bytes.Count(b, []byte(`"type":"`+string(typ)+`"`))
	}
	for _, typ := range []eventlog.Type{prdomain.TypeIssueLocked, prdomain.TypeIssueUnlocked} {
		if got := count(seed, typ); got != 0 {
			t.Errorf("%d %s events left in pr-bumps' seed", got, typ)
		}
	}
	if bytes.Contains(seed, []byte(`"seq"`)) {
		t.Error("the seed without acts keeps its seq numbers, which no longer match the lines")
	}
	// Another chapter's acts all stay: their writes aren't sent in this
	// replay (pr-bumps' locks are the only ones in the lab).
	if _, changed := p.Without("ties", locks); changed {
		t.Error("ties' seed changed for events only pr-bumps tells")
	}
	if _, changed := p.Without(lab.Setup, locks); changed {
		t.Error("the setup's seed changed")
	}
}
