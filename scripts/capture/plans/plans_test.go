// Package plans has no code: these are the tests of the capture plans next to
// it, which are shell (docs/capture-plans.md). They make no call to GitHub.
package plans

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// plan is what a plan says of itself: list.sh json.
type plan struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Roles    []string `json:"roles"`
	Requests int      `json:"requests"`
	Writes   int      `json:"writes"`
	Minutes  int      `json:"minutes"`
	Creates  string   `json:"creates"`
	Leaves   string   `json:"leaves"`
}

// maxWrites is the most any plan may write: docs/capture-plans.md.
const maxWrites = 62

// command is bash on a script here, with nothing of the caller's captures in
// its environment and no way out over HTTPS.
func command(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	testinput.Files(t, ".", "..", "../config")
	for _, tool := range []string{"bash", "curl", "git", "go", "jq", "openssl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	if err := exec.CommandContext(t.Context(), "bash", "-c", "((BASH_VERSINFO[0] >= 5))").Run(); err != nil {
		t.Skip("bash is older than 5")
	}
	cmd := exec.CommandContext(t.Context(), "bash", args...) //nolint:gosec // G204: the repository's own scripts
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CAPTURE_") && !strings.HasPrefix(kv, "PLAN_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "HTTPS_PROXY=http://127.0.0.1:9", "CAPTURE_GH=/usr/bin/false")
	return cmd
}

func plans(t *testing.T) []plan {
	t.Helper()
	cmd := command(t, "list.sh", "json")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("list.sh json: %v\n%s", err, stderr.String())
	}
	var all []plan
	for dec := json.NewDecoder(bytes.NewReader(out)); dec.More(); {
		var p plan
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		all = append(all, p)
	}
	return all
}

// Every plan states what it costs and makes, those that only read come first,
// and none names an account.
func TestPlansStateTheirBudget(t *testing.T) {
	files, err := filepath.Glob("[0-9]*.sh")
	if err != nil {
		t.Fatal(err)
	}
	all := plans(t)
	if len(all) != len(files) {
		t.Fatalf("%d plans described, of %d", len(all), len(files))
	}
	account := regexp.MustCompile(`ghtwin|sandbox-|/Users/`)
	creating := false
	for i, p := range all {
		if p.Name+".sh" != files[i] {
			t.Errorf("%s calls itself %s", files[i], p.Name)
		}
		switch p.Kind {
		case "reads":
			if p.Writes != 0 || p.Creates != "nothing" || p.Leaves != "nothing" {
				t.Errorf("%s only reads, yet has %d writes, creates %s and leaves %s", p.Name, p.Writes, p.Creates, p.Leaves)
			}
			if creating {
				t.Errorf("%s only reads, and comes after one that creates", p.Name)
			}
		case "creates":
			creating = true
			if p.Writes == 0 || p.Writes > maxWrites || p.Writes > p.Requests {
				t.Errorf("%s: %d writes of %d requests", p.Name, p.Writes, p.Requests)
			}
		default:
			t.Errorf("%s: kind %q", p.Name, p.Kind)
		}
		if p.Requests == 0 || p.Minutes == 0 || len(p.Roles) == 0 {
			t.Errorf("%s doesn't say what it needs: %+v", p.Name, p)
		}
		text, err := os.ReadFile(files[i])
		if err != nil {
			t.Fatal(err)
		}
		if name := account.Find(text); name != nil {
			t.Errorf("%s names %s: plans take their accounts from the configuration", p.Name, name)
		}
	}
}

// Without its name in PLAN_GO, a plan sends nothing, whatever the
// configuration; nor with it and no configuration.
func TestPlansDontRunUnasked(t *testing.T) {
	for _, env := range [][]string{
		{"CAPTURE_CONFIG=" + filepath.Join("..", "config", "example.env")},
		{"CAPTURE_CONFIG=" + filepath.Join("..", "config", "example.env"), "PLAN_GO=11-queue-read"},
		{"PLAN_GO=10-rulesets-read"},
	} {
		cmd := command(t, "10-rulesets-read.sh")
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(out), "this would call GitHub") {
			t.Errorf("with %v: %v\n%s", env, err, out)
		}
	}
}

// Which step settles each open question, for the log: a new question in the
// docs isn't a failure here, only of list.sh questions.
func TestPlansAnswerTheOpenQuestions(t *testing.T) {
	testinput.Files(t, "../../../docs/rulesets.md", "../../../docs/merge-queue.md", "../../../docs/webhooks.md")
	cmd := command(t, "list.sh", "questions")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	if n := strings.Count(string(out), "\n"); n < 200 {
		t.Errorf("%d questions mapped", n)
	}
	if stderr.Len() > 0 {
		t.Logf("to bring up to date:\n%s", stderr.String())
	}
}

// Whoever has an account plans a capture: they try a plan that only reads
// against a twin, and it runs, inside its budget, as a stranger and as nobody.
func TestConsumerRehearsesACapture(t *testing.T) {
	work := t.TempDir()
	cmd := command(t, "dry-run.sh", "10-rulesets-read")
	const module = "github.com/jay-aye-see-kay/digital-twins/"
	testinput.Built(t, module+"cmd/github-twin", module+"cmd/app-key")
	testinput.Files(t, "../../../internal/world/base.jsonl")
	cmd.Env = append(cmd.Env, "DRY_RUN_DIR="+work)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("dry-run.sh: %v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(work, "summary.jsonl")) //nolint:gosec // G304: the test's own directory
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s", data)
	var got struct {
		Name     string `json:"name"`
		Requests int    `json:"requests"`
		Writes   int    `json:"writes"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(data), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "10-rulesets-read" || got.Requests < 10 || got.Requests > 24 || got.Writes != 0 {
		t.Errorf("got %+v", got)
	}
}
