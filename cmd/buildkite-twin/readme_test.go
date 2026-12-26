package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testaddr"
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
	_, part, found := strings.Cut(string(text), "\n## Running the Buildkite twin\n")
	if !found {
		t.Fatal("the README has no part about running this twin")
	}
	part, _, _ = strings.Cut(part, "\n## ")
	var steps []step
	for line := range strings.Lines(part) {
		command, indented := strings.CutPrefix(line, "    ")
		if run, ok := strings.CutPrefix(command, "go run ./cmd/buildkite-twin "); ok {
			steps = append(steps, step{args: strings.Fields(run)})
		} else if indented && !strings.HasPrefix(command, "docker ") && !strings.HasPrefix(command, "bk ") { // TestBK is about bk
			steps[len(steps)-1].script += command
		}
	}
	return steps
}

// do runs a step as it is written there, but for the ports, and is the lines printed.
func (s step) do(t *testing.T) []string {
	t.Helper()
	for i, arg := range s.args {
		if strings.HasSuffix(arg, ".jsonl") {
			s.args[i] = "../../" + arg
		}
	}
	addr := strings.TrimPrefix(serveCommand(t, s.args...).url, "http://")
	script := strings.ReplaceAll(s.script, "localhost:8081", addr)
	if script == s.script {
		t.Fatalf("these aren't the README's commands:\n%s", script)
	}
	script = strings.ReplaceAll(script, "examples/buildkite run ", "examples/buildkite run -webhook-url http://"+testaddr.Free(t)+"/webhook ")
	// Each answer on a line of its own, and a refusal ends the script.
	script = "set -e\ncurl() { command curl --fail-with-body \"$@\"; echo; }\n" + script
	var stderr strings.Builder
	cmd := exec.CommandContext(t.Context(), "bash", "-c", script) //nolint:gosec // G204: the README's own commands
	cmd.Dir, cmd.Stderr = "../..", &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, stderr.String())
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// TestREADME runs the README's commands.
func TestREADME(t *testing.T) {
	t.Parallel()
	testinput.Built(t, "github.com/jay-aye-see-kay/digital-twins/examples/buildkite")
	steps := readme(t)
	if len(steps) != 2 {
		t.Fatalf("the README starts %d twins", len(steps))
	}
	t.Run("a look around", func(t *testing.T) {
		t.Parallel()
		answers := steps[0].do(t)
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
		printed := strings.Join(steps[1].do(t), "\n")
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
