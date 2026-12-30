package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/doccmds"
	"github.com/jay-aye-see-kay/digital-twins/internal/testaddr"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// do runs the commands of a document as they are written there, but for the ports, on a twin
// started as it says, in a directory, and is the lines printed.
func do(t *testing.T, s doccmds.Step, made, dir string) []string {
	t.Helper()
	if s.Before != "" {
		bash(t, s.Before, dir)
	}
	twin := serveCommand(t, s.In(made, "../..")...)
	defer twin.stop() // the next step's is another
	addr := strings.TrimPrefix(twin.url, "http://")
	script := strings.ReplaceAll(s.Script, "localhost:8081", addr)
	if script == s.Script {
		t.Fatalf("these aren't the document's commands:\n%s", script)
	}
	script = strings.ReplaceAll(script, "examples/buildkite run ", "examples/buildkite run --webhook-url http://"+testaddr.Free(t)+"/webhook ")
	return strings.Split(strings.TrimSpace(bash(t, script, dir)), "\n")
}

func bash(t *testing.T, script, dir string) string {
	t.Helper()
	var stderr strings.Builder
	cmd := exec.CommandContext(t.Context(), "bash", "-c", doccmds.Prelude+script) //nolint:gosec // G204: a document's own commands
	cmd.Dir, cmd.Stderr = dir, &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, stderr.String())
	}
	return string(out)
}

// TestREADME runs the README's commands.
func TestREADME(t *testing.T) {
	t.Parallel()
	testinput.Built(t, "github.com/jay-aye-see-kay/digital-twins/examples/buildkite")
	steps := doccmds.Read(t, "../../README.md", "## Running the Buildkite twin", "buildkite-twin", "docker ", "bk ") // TestBK is about bk
	if len(steps) != 2 {
		t.Fatalf("the README starts %d twins", len(steps))
	}
	t.Run("a look around", func(t *testing.T) {
		t.Parallel()
		answers := do(t, steps[0], "", "../..")
		var build struct {
			Number int    `json:"number"`
			State  string `json:"state"`
		}
		if err := json.Unmarshal([]byte(answers[len(answers)-1]), &build); err != nil || build.Number != 3 || build.State != "passed" {
			t.Errorf("the last command's build is %+v, %v:\n%s", build, err, strings.Join(answers, "\n"))
		}
	})
	t.Run("a backend and a report", func(t *testing.T) {
		t.Parallel()
		printed := strings.Join(do(t, steps[1], "", "../.."), "\n")
		for _, want := range []string{
			"https://buildkite.com/acme/web/builds/4: passed\nretried :jest: Tests\n",
			"\n30 builds, 88 jobs\n",
			"\n  shop/e2e TestCheckout  4 [3 7 10 15]\n  shop/e2e TestSearch    1 [10]\n",
			"\nSlow steps          jobs  median  95%\n  shop/e2e          17    ",
			"\nWaits by queue             jobs  median  95%\n  Default cluster/default  55    ",
		} {
			if !strings.Contains(printed, want) {
				t.Errorf("no %q in\n%s", want, printed)
			}
		}
	})
}

// TestAWorldOfYourOwn runs the commands of docs/your-own-world.md for this twin.
func TestAWorldOfYourOwn(t *testing.T) {
	t.Parallel()
	steps := doccmds.Read(t, "../../docs/your-own-world.md", "## For the Buildkite twin", "buildkite-twin")
	if len(steps) != 1 {
		t.Fatalf("the page starts %d twins", len(steps))
	}
	dir := t.TempDir()
	answers := do(t, steps[0], dir, dir)
	var build struct {
		State string            `json:"state"`
		Jobs  []json.RawMessage `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(answers[len(answers)-1]), &build); err != nil || build.State != "passed" || len(build.Jobs) != 3 {
		t.Errorf("the build is %+v, %v:\n%s", build, err, strings.Join(answers, "\n"))
	}
}
