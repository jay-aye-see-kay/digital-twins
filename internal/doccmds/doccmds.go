// Package doccmds reads the commands that a document has its reader run, so that a test
// runs them as they are written. They are the document's indented lines. One that starts a
// twin from source is what the commands after it are asked of.
package doccmds

import (
	"os"
	"strings"
	"testing"
)

// Step is a twin that the reader starts, by its arguments, and the script of what is then
// asked of it.
type Step struct {
	Args   []string
	Script string
}

// Prelude has a script print each answer on lines of its own, and end at a refusal.
const Prelude = "set -e\ncurl() { command curl -sS --fail-with-body \"$@\"; echo; }\n"

// Read is the commands under a heading, up to the next of its level, that start the twin
// of that name or are asked of it. A line that begins with one of skip isn't one of them.
func Read(t *testing.T, path, heading, twin string, skip ...string) []Step {
	t.Helper()
	text, err := os.ReadFile(path) //nolint:gosec // G304: a document of this repository
	if err != nil {
		t.Fatal(err)
	}
	level, _, _ := strings.Cut(heading, " ")
	_, part, found := strings.Cut(string(text), "\n"+heading+"\n")
	if !found {
		t.Fatalf("%s has no part %q", path, heading)
	}
	part, _, _ = strings.Cut(part, "\n"+level+" ")
	var steps []Step
	for line := range strings.Lines(part) {
		command, indented := strings.CutPrefix(line, "    ")
		switch run, starts := strings.CutPrefix(strings.TrimSpace(command)+" ", "go run ./cmd/"+twin+" "); {
		case !indented || skipped(command, skip):
		case starts:
			steps = append(steps, Step{Args: strings.Fields(run)})
		case len(steps) == 0:
			t.Fatalf("%s has %q before it starts a %s", path, command, twin)
		default:
			steps[len(steps)-1].Script += command
		}
	}
	if len(steps) == 0 {
		t.Fatalf("%s starts no %s under %q", path, twin, heading)
	}
	return steps
}

func skipped(command string, skip []string) bool {
	for _, prefix := range skip {
		if strings.HasPrefix(command, prefix) {
			return true
		}
	}
	return false
}
