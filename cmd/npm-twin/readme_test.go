package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/doccmds"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// do runs the commands of a document as they are written there, but for the ports, on a twin
// started as it says, with npm kept to the twin, in a directory, and is what is printed.
func do(t *testing.T, s doccmds.Step, made, dir string) string {
	t.Helper()
	if s.Before != "" {
		if out, err := npmtest.New(t, "http://127.0.0.1:1", "").Run("bash", "-c", "cd '"+dir+"'\n"+doccmds.Prelude+s.Before); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	twin := serveCommand(t, s.In(made, "../..")...)
	defer twin.stop() // the next step's is another
	at := func(origin string) string { return strings.TrimPrefix(origin, "http://") }
	script := strings.NewReplacer("localhost:8084", at(twin.registry), "localhost:8085", at(twin.downloads)).Replace(s.Script)
	if script == s.Script || strings.Contains(script, "localhost") {
		t.Fatalf("these aren't the document's commands:\n%s", script)
	}
	c := npmtest.New(t, twin.registry, "")
	// go builds with this machine's caches, as the client's home is an empty one.
	caches, err := exec.CommandContext(t.Context(), "go", "env", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	build, modules, _ := strings.Cut(strings.TrimSpace(string(caches)), "\n")
	out, err := c.Run("bash", "-c", "export GOCACHE='"+build+"' GOMODCACHE='"+modules+"' TMPDIR='"+t.TempDir()+"'\ncd '"+dir+"'\n"+doccmds.Prelude+script)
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
	steps := doccmds.Read(t, "../../README.md", "## Running the npm twin", "npm-twin", "docker ")
	root, err := filepath.Abs("../..") // npm runs in a directory of its own
	if err != nil {
		t.Fatal(err)
	}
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
		t.Run(strings.Fields(steps[i].Script)[0], func(t *testing.T) {
			t.Parallel()
			printed := do(t, steps[i], "", root)
			for _, want := range wanted {
				if !strings.Contains(printed, want) {
					t.Errorf("no %q in\n%s", want, printed)
				}
			}
		})
	}
}

// TestAWorldOfYourOwn runs the commands of docs/your-own-world.md for this twin.
func TestAWorldOfYourOwn(t *testing.T) {
	t.Parallel()
	steps := doccmds.Read(t, "../../docs/your-own-world.md", "## For the npm twin", "npm-twin")
	if len(steps) != 2 {
		t.Fatalf("the page starts %d twins", len(steps))
	}
	dir := t.TempDir()
	for i, wanted := range [][]string{
		{"+ @initech/hello@1.0.0", `{"start":"2026-01-06","end":"2026-01-08","package":"@initech/hello","downloads":[{"downloads":120,"day":"2026-01-06"},`},
		{`"name":"@initech/hello"`},
	} {
		printed := do(t, steps[i], dir, dir)
		for _, want := range wanted {
			if !strings.Contains(printed, want) {
				t.Errorf("step %d: no %s in\n%s", i+1, want, printed)
			}
		}
	}
}
