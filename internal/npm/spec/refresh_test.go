package spec_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// refresh runs specs/npm/refresh.sh in a copy of its directory, and is what it said and its
// exit code.
func refresh(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", append([]string{"refresh.sh"}, args...)...) //nolint:gosec // G204: the repository's own script
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func copied(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"bash", "jq", "shasum", "sed", "diff"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	testinput.Files(t, specs)
	dir := t.TempDir()
	for _, name := range []string{"refresh.sh", "pins.env", "npm.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(read(t, filepath.Join(specs, name))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// page is npm's page as it was, with a description in it: here ours to change.
func page(t *testing.T, dir, description string) string {
	t.Helper()
	at := filepath.Join(dir, "page.html")
	line := `      const __redoc_state = {"menu":{},"spec":{"data":` + strings.ReplaceAll(description, "\n", "") + `},"options":{}};`
	if err := os.WriteFile(at, []byte("<html>\n"+line+"\n\n      var container;\n</html>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return at
}

// The script says what a new page has changed, by where it is, copies it only when it is
// told to, and not at all if the licence isn't the one that was read.
func TestRefreshSaysWhatChanged(t *testing.T) {
	t.Parallel()
	dir, was := copied(t), read(t, specs+"/npm.json")
	if out, code := refresh(t, dir); code != 0 || !strings.Contains(out, "verified") {
		t.Fatalf("as it is: %d %s", code, out)
	}
	if out, code := refresh(t, dir, "diff", page(t, dir, was)); code != 0 || !strings.Contains(out, "as pinned") {
		t.Errorf("the same page: %d %s", code, out)
	}

	now := strings.Replace(was, `"/-/npm/v1/tokens/token/{token}"`, `"/-/npm/v2/tokens/{token}"`, 1)
	now = strings.Replace(now, `"packageName",`, "", 1)
	now = strings.Replace(now, `"info": {`, `"info": {"x-logo": {"url": "data:"},`, 1)
	changed := page(t, dir, now)
	out, code := refresh(t, dir, "diff", changed)
	for _, want := range []string{
		"operation gone: DELETE /-/npm/v1/tokens/token/{token}\n", "operation new:  DELETE /-/npm/v2/tokens/{token}\n",
		`  was components > schemas > PackageVersionStatus > required > 0 = "packageName"` + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %s", want, out[:min(2000, len(out))])
		}
	}
	if code != 1 || strings.Contains(out, "logo") {
		t.Errorf("exit %d", code)
	}
	if _, code := refresh(t, dir); code != 0 {
		t.Error("diff changed the copy")
	}
	if out, code := refresh(t, dir, "update", changed); code != 0 {
		t.Errorf("update: %d %s", code, out)
	}
	if out, code := refresh(t, dir); code != 0 || !strings.Contains(read(t, filepath.Join(dir, "npm.json")), "/-/npm/v2/tokens/{token}") {
		t.Errorf("after an update: %d %s", code, out)
	}
}

func TestRefreshRefuses(t *testing.T) {
	t.Parallel()
	dir, was := copied(t), read(t, specs+"/npm.json")
	for name, c := range map[string]struct{ page, want string }{
		"another licence": {page(t, t.TempDir(), strings.Replace(was, `"name": "MIT"`, `"name": "BUSL"`, 1)), `license is now "BUSL`},
		"no description":  {page(t, t.TempDir(), `{}`), "no description found"},
	} {
		if out, code := refresh(t, dir, "update", c.page); code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	if read(t, filepath.Join(dir, "npm.json")) != was {
		t.Error("a page that was refused is copied")
	}
	if err := os.WriteFile(filepath.Join(dir, "npm.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := refresh(t, dir); code != 1 || !strings.Contains(out, "checksum mismatch") {
		t.Errorf("a copy that was edited: %d %s", code, out)
	}
}
