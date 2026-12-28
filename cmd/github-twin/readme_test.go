package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/doccmds"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// doDocument runs the commands of a document as they are written there, but for the port,
// on a twin started as it says, in a directory, and is what they print.
func doDocument(t *testing.T, s doccmds.Step, dir string) string {
	t.Helper()
	bash := func(script string) string {
		var stderr strings.Builder
		cmd := exec.CommandContext(t.Context(), "bash", "-c", doccmds.Prelude+script) //nolint:gosec // G204: a document's own commands
		cmd.Dir, cmd.Stderr = dir, &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v\n%s%s", err, out, stderr.String())
		}
		return string(out)
	}
	if s.Before != "" {
		bash(s.Before)
	}
	addr, _, stop := runInBackground(t, s.In(dir, "../..")...)
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	script := strings.ReplaceAll(s.Script, "localhost:8080", addr)
	if script == s.Script || strings.Contains(script, "localhost") {
		t.Fatalf("these aren't the document's commands:\n%s", script)
	}
	return bash(script)
}

// TestREADME runs the README's commands.
func TestREADME(t *testing.T) {
	t.Parallel()
	steps := doccmds.Read(t, "../../README.md", "## Running the GitHub twin", "github-twin", "docker ")
	if len(steps) != 2 { // the second is TestREADMERelease's
		t.Fatalf("the README starts %d twins", len(steps))
	}
	dir := t.TempDir()
	printed := doDocument(t, steps[0], dir)
	for _, want := range []string{
		`"login":"alice"`, `{"data":{"viewer":{"login":"alice"},"organization":{"repositories":{"nodes":[{"name":"api"}`,
		`"now":"2025-06-03T11:31:22Z"`, `"type":"runner_scripted"`,
	} {
		if !strings.Contains(printed, want) {
			t.Errorf("no %q in\n%.4000s", want, printed)
		}
	}
	if out, err := exec.CommandContext(t.Context(), "git", "-C", dir+"/api", "log", "-1", "--format=%an").Output(); err != nil || len(out) == 0 { //nolint:gosec // G204: a directory of the test's
		t.Errorf("the clone: %s, %v", out, err)
	}
}

// TestREADMERelease runs the README's commands for a release by a tag: the twin, the
// runner beside it, and what alice does. They are as written, but for the port, the folder
// of the blobs, and that the runner, which the reader starts in a terminal of its own, is
// built first and stopped at the end.
func TestREADMERelease(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	ghTools(t)
	testinput.Files(t, "../../examples/release")
	steps := doccmds.Read(t, "../../README.md", "## Running the GitHub twin", "github-twin", "docker ")
	if len(steps) != 2 {
		t.Fatalf("the README starts %d twins", len(steps))
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const start, runner = "go run ./cmd/github-runner ", "github.com/jay-aye-see-kay/digital-twins/cmd/github-runner"
	s := steps[1]
	flags, rest, found := strings.Cut(strings.TrimPrefix(s.Script, start), "\n")
	if !found || !strings.HasPrefix(s.Script, start) {
		t.Fatalf("the runner isn't started first:\n%s", s.Script)
	}
	binary := filepath.Join(t.TempDir(), "github-runner")
	testinput.Built(t, runner)
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, runner).CombinedOutput(); err != nil { //nolint:gosec // G204: this repository's own command
		t.Fatalf("%v: %s", err, out)
	}
	blobs := slices.Index(s.Args, "-blob-dir")
	if blobs < 0 {
		t.Fatalf("the twin has no blob store: %q", s.Args)
	}
	s.Args[blobs+1] = t.TempDir()
	s.Script = binary + " -work " + t.TempDir() + " " + flags + " 2>runner.log &\nRUNNER=$!\n" +
		strings.ReplaceAll(rest, "$PWD/examples/release", root+"/examples/release") + "kill $RUNNER\n"
	printed := doDocument(t, s, t.TempDir())
	for _, want := range []string{
		`"success"`, `"tag_name": "v1.2.0"`, `"author": "github-actions[bot]"`, `"hello-v1.2.0.tar.gz"`, `"hello.sh"`,
		`"body": "## What's Changed\n* Add the deploy runbook by @bob in https://github.com/acme/ops/pull/1\n\n## New Contributors\n* @bob made their first contribution in https://github.com/acme/ops/pull/1\n\n**Full Changelog**: https://github.com/acme/ops/commits/v1.2.0"`,
		`{"name":"Release","event":"push","head_branch":"v1.2.0","conclusion":"success"}`,
	} {
		if !strings.Contains(printed, want) {
			t.Errorf("no %s in\n%s", want, printed)
		}
	}
}

// TestAWorldOfYourOwn runs the commands of docs/your-own-world.md for this twin, and looks at
// what it says of a wrong line.
func TestAWorldOfYourOwn(t *testing.T) {
	t.Parallel()
	const page = "../../docs/your-own-world.md"
	steps := doccmds.Read(t, page, "## For the GitHub twin", "github-twin")
	if len(steps) != 2 {
		t.Fatalf("the page starts %d twins", len(steps))
	}
	dir := t.TempDir()
	for i, wanted := range [][]string{
		{`"title":"Say hello"`, `"status":"completed"`, `"conclusion":"success"`, `"state":"APPROVED"`, `"merged":true`},
		{`"merged_at":"2026-01-06T10:03:01Z"`},
	} {
		printed := doDocument(t, steps[i], dir)
		for _, want := range wanted {
			if !strings.Contains(printed, want) {
				t.Errorf("step %d: no %s in\n%s", i+1, want, printed)
			}
		}
	}

	text, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := os.ReadFile(filepath.Join(dir, "world.jsonl")) //nolint:gosec // G304: made above
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(seed), "\n")
	wrong := filepath.Join(dir, "wrong.jsonl")
	if err := os.WriteFile(wrong, []byte(strings.Join(append(lines[:3:3], lines[4:]...), "")), 0o600); err != nil { //nolint:gosec // G703: a directory of the test's; the line that is out makes the organisation
		t.Fatal(err)
	}
	err = run(t.Context(), []string{"-seed-file", wrong, "-addr", "127.0.0.1:0"}, env(nil), io.Discard, nil)
	if err == nil || !strings.Contains(string(text), "\ngithub-twin: "+err.Error()+"\n") {
		t.Errorf("the page doesn't have what a wrong line is told: %v", err)
	}
}

// TestReleaseNote runs what docs/releases/v0.0.9.md has its reader send to a twin, each block
// to one of the example world, but for the repair, which has tests of its own.
func TestReleaseNote(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../docs/releases/v0.0.9.md")
	if err != nil {
		t.Fatal(err)
	}
	var answers strings.Builder
	for _, block := range strings.Split(string(text), "```sh\n")[1:] {
		if block, _, _ = strings.Cut(block, "```"); strings.Contains(block, "localhost:8080") {
			answers.WriteString(doDocument(t, doccmds.Step{Args: []string{"-seed-file", "internal/world/base.jsonl"}, Script: block}, t.TempDir()))
		}
	}
	printed := answers.String()
	for _, want := range []string{
		`"type":"runner_scripted"`, `"payload":{"start":false}`, `"payload":{"repo":"acme/api","start":false}`,
		`{"seq":303,"at":"2025-06-03T10:31:22Z","actor":"alice","type":"workflow_run_requested"`, `"run":304,"conclusion":"success"}}]}`,
	} {
		if !strings.Contains(printed, want) {
			t.Errorf("no %s in\n%s", want, printed)
		}
	}
}
