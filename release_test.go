package twins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryTwinIsReleased: scripts/release/twins.txt, which the release scripts and
// workflows read, names every command that is a twin, by the name's end, with the seed
// of its image, and each has what its image is made and tested with; but for one that
// waits for its release, which the test names.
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
		cells := strings.Fields(line)
		if len(cells) != 2 || listed[cells[0]] {
			t.Fatalf("%s: %q isn't a twin's command, once, and its image's seed", file, line)
		}
		twin, seed := cells[0], cells[1]
		listed[twin] = true
		for _, path := range []string{"cmd/" + twin + "/main.go", "docker/" + twin + "/Dockerfile", seed} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s has %s: %v", file, twin, err)
			}
		}
		if strings.Count(smoke, "\n"+twin+")") != 2 {
			t.Errorf("scripts/release/smoke-image.sh doesn't know %s's port and what to ask it", twin)
		}
	}
	// A twin that serves too little to be of use to anybody yet, and what is to release it.
	// It has neither an image nor a seed.
	unreleased := map[string]string{
		"npm-twin": "it publishes and reads packages, with no dist-tags moved and no downloads yet: npm card 8 (tasks/backlog/npm-cards.md) releases it",
	}
	commands, err := filepath.Glob("cmd/*-twin")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range commands {
		twin := filepath.Base(dir)
		if _, waits := unreleased[twin]; listed[twin] == waits {
			t.Errorf("%s is listed in %s: %t, and waits for its release: %t", dir, file, listed[twin], waits)
		}
		delete(unreleased, twin)
	}
	if len(unreleased) > 0 {
		t.Errorf("no commands: %v", unreleased)
	}
}
