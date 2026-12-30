package twins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryTwinIsReleased: scripts/release/twins.txt, which the release scripts and
// workflows read, names every command that is a twin, by the name's end, and each has what its image is made and tested with.
func TestEveryTwinIsReleased(t *testing.T) {
	t.Parallel()

	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path) //nolint:gosec // G304: a file of this repository
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const file = "scripts/release/twins.txt"
	table, smoke := read(file), read("scripts/release/smoke-image.sh")
	if !strings.HasSuffix(table, "\n") {
		t.Errorf("%s has no newline at its end, so the scripts would pass over its last line", file)
	}
	listed := map[string]bool{}
	for line := range strings.Lines(table) {
		twin := strings.TrimSpace(line)
		if listed[twin] {
			t.Fatalf("%s has %q twice", file, twin)
		}
		listed[twin] = true
		for _, path := range []string{"cmd/" + twin + "/main.go", "docker/" + twin + "/Dockerfile"} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s has %s: %v", file, twin, err)
			}
		}
		if strings.Count(smoke, "\n"+twin+")") != 2 {
			t.Errorf("scripts/release/smoke-image.sh doesn't know %s's port and what to ask it", twin)
		}
	}
	commands, err := filepath.Glob("cmd/*-twin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range commands {
		if !listed[filepath.Base(dir)] {
			t.Errorf("%s isn't listed in %s", dir, file)
		}
	}
}
