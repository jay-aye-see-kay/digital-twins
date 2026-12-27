package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// step is a twin that the README has its reader start from source, by its arguments, and
// the script of what is then asked of it.
type step struct {
	args   []string
	script string
}

// readme is the commands of the README's part about this twin.
func readme(t *testing.T) []step {
	t.Helper()
	text, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, part, found := strings.Cut(string(text), "\n## Running the npm twin\n")
	if !found {
		t.Fatal("the README has no part about running this twin")
	}
	part, _, _ = strings.Cut(part, "\n## ")
	var steps []step
	for line := range strings.Lines(part) {
		command, indented := strings.CutPrefix(line, "    ")
		if run, ok := strings.CutPrefix(command, "go run ./cmd/npm-twin "); ok {
			steps = append(steps, step{args: strings.Fields(run)})
		} else if indented && !strings.HasPrefix(command, "docker ") {
			steps[len(steps)-1].script += command
		}
	}
	return steps
}

// do runs a step as it is written there, but for the ports, with npm kept to the twin, and
// is what is printed.
func (s step) do(t *testing.T) string {
	t.Helper()
	for i, arg := range s.args {
		if strings.HasSuffix(arg, ".jsonl") {
			s.args[i] = "../../" + arg
		}
	}
	twin := serveCommand(t, s.args...)
	at := func(origin string) string { return strings.TrimPrefix(origin, "http://") }
	script := strings.NewReplacer("localhost:8084", at(twin.registry), "localhost:8085", at(twin.downloads)).Replace(s.script)
	if script == s.script || strings.Contains(script, "localhost") {
		t.Fatalf("these aren't the README's commands:\n%s", script)
	}
	c := npmtest.New(t, twin.registry, "")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	// go builds with this machine's caches, as the client's home is an empty one.
	caches, err := exec.CommandContext(t.Context(), "go", "env", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	build, modules, _ := strings.Cut(strings.TrimSpace(string(caches)), "\n")
	// Each answer on a line of its own, and a refusal ends the script.
	prelude := "set -e\nexport GOCACHE='" + build + "' GOMODCACHE='" + modules + "' TMPDIR='" + t.TempDir() + "'\ncd '" + root + "'\n" +
		"curl() { command curl --fail-with-body \"$@\"; echo; }\n"
	out, err := c.Run("bash", "-c", prelude+script)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

// TestREADME runs the README's commands.
func TestREADME(t *testing.T) {
	t.Parallel()
	testinput.Built(t, "github.com/jay-aye-see-kay/digital-twins/examples/npm")
	testinput.Files(t, "../../examples/npm/package")
	steps := readme(t)
	if len(steps) != 2 {
		t.Fatalf("the README starts %d twins", len(steps))
	}
	for i, wanted := range [][]string{
		{
			`"version":"2.2.0"}`, `{"latest":"2.2.0","next":"3.0.0-beta.1","legacy":"1.2.1"}`, `{"package":"@acme/web","downloads":{"1.0.0":`,
			"+ @acme/hello@1.0.0", "+stable: @acme/hello@1.0.0", "@acme/hello@1.0.0 | Proprietary",
			`{"downloads":1,"start":"2026-01-01","end":"2026-01-01","package":"@acme/hello"}`,
		},
		{
			"@acme/web@2.3.0: published true, moved [latest], deprecated [1.0.0 1.1.0 1.1.1 1.2.0 2.0.0 1.2.1 2.1.0 2.1.1 2.1.2]\n",
			"@acme/web@2.3.0: published false, moved [], deprecated []\n",
			"@acme/web 2.3.0\n", " downloads in a year\n  2025-01  ", " of it on deprecated versions\n  2.2.0 ",
			"acme-charts 1.0.0\n  deprecated: Moved to @acme/charts\n", "@acme/billing 1.1.0\n  no counts: it is restricted\n",
		},
	} {
		t.Run(strings.Fields(steps[i].script)[0], func(t *testing.T) {
			t.Parallel()
			printed := steps[i].do(t)
			for _, want := range wanted {
				if !strings.Contains(printed, want) {
					t.Errorf("no %q in\n%s", want, printed)
				}
			}
		})
	}
}
