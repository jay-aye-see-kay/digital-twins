package agreement

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestEveryEntityIsInOneShard: each entity names a shard there is, under a
// name of its own, each shard has entities, and each shard has its package,
// shards/<name>, which runs it and nothing else. An entity in no shard would
// never be compared.
func TestEveryEntityIsInOneShard(t *testing.T) {
	t.Parallel()
	used := map[shard]bool{}
	named := map[string]bool{}
	for _, e := range allEntities() {
		if !slices.Contains(shards, e.shard) {
			t.Errorf("entity %q names no shard of shards.go (%q), so nothing compares it: set its shard", e.name, e.shard)
		}
		if named[e.name] {
			t.Errorf("two entities are named %q: each needs a name of its own", e.name)
		}
		used[e.shard], named[e.name] = true, true
	}
	for i, sh := range shards {
		if sh == "" || string(sh) == packageName() || slices.Contains(shards[:i], sh) {
			t.Errorf("shard %q: a shard needs a name of its own", sh)
		}
		if !used[sh] {
			t.Errorf("shard %q has no entity", sh)
		}
	}

	// Each shard's package, and no package for a shard that isn't one.
	dirs, err := os.ReadDir("shards")
	if err != nil {
		t.Fatal(err)
	}
	var pkgs []string
	for _, d := range dirs {
		if d.IsDir() {
			pkgs = append(pkgs, d.Name())
		}
	}
	for _, sh := range shards {
		if !slices.Contains(pkgs, string(sh)) {
			t.Errorf("shard %q has no package: add shards/%s (a copy of another shard's, naming it)", sh, sh)
			continue
		}
		src, err := os.ReadFile(filepath.Join("shards", string(sh), "agreement_test.go"))
		if err != nil {
			t.Error(err)
			continue
		}
		if want := "agreement.Main(m, " + strconv.Quote(string(sh)) + ")"; !strings.Contains(string(src), want) {
			t.Errorf("shards/%s/agreement_test.go doesn't run its shard: want %s", sh, want)
		}
	}
	for _, p := range pkgs {
		if !slices.Contains(shards, shard(p)) {
			t.Errorf("shards/%s is a package for no shard in shards.go", p)
		}
	}
}
