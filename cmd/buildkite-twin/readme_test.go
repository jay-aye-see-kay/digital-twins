package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// readme is the commands of the README's part about this twin: the arguments it is
// started with from source, and the script of what is then asked of it.
func readme(t *testing.T) (args []string, script string) {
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
	for line := range strings.Lines(part) {
		command, indented := strings.CutPrefix(line, "    ")
		if run, ok := strings.CutPrefix(command, "go run ./cmd/buildkite-twin "); ok {
			args = strings.Fields(run)
		} else if indented && !strings.HasPrefix(command, "docker ") {
			script += command
		}
	}
	return args, script
}

// TestREADME runs the README's commands as they are written there, but for the port.
func TestREADME(t *testing.T) {
	t.Parallel()
	args, script := readme(t)
	for i, arg := range args {
		if strings.HasSuffix(arg, ".jsonl") {
			args[i] = "../../" + arg
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() {
		done <- run(ctx, append(args, "-addr", "127.0.0.1:0"), none, io.Discard, func(addr string) { ready <- addr })
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	if strings.Count(script, "localhost:8081") < 5 {
		t.Fatalf("these aren't the README's commands:\n%s", script)
	}
	// Each answer on a line of its own, and a refusal ends the script.
	script = "set -e\ncurl() { command curl --fail-with-body \"$@\"; echo; }\n" + strings.ReplaceAll(script, "localhost:8081", addr)
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, "bash", "-c", script) //nolint:gosec // G204: the README's own commands
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, stderr.String())
	}
	answers := strings.Split(strings.TrimSpace(string(out)), "\n")
	var build struct {
		Number int    `json:"number"`
		State  string `json:"state"`
	}
	if err := json.Unmarshal([]byte(answers[len(answers)-1]), &build); err != nil || build.Number != 3 || build.State != "passed" {
		t.Errorf("the last command's build is %+v, %v:\n%s", build, err, out)
	}
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
