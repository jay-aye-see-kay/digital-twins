package testinput_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// TestNoted is what go test is told of, in the log it keys a result on.
func TestNoted(t *testing.T) {
	const child = "TESTINPUT_CHILD"
	if os.Getenv(child) != "" {
		testinput.Files(t, "../../scripts/test.sh", "../../scripts/capture")
		testinput.Built(t, "github.com/jay-aye-see-kay/digital-twins/cmd/fidelity")
		return
	}
	log := filepath.Join(t.TempDir(), "log")
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestNoted$", "-test.testlogfile="+log) //nolint:gosec // G204: this very binary
	cmd.Env = append(os.Environ(), child+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	noted, err := os.ReadFile(log) //nolint:gosec // G304: the test's own file
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(noted), "\n")
	for _, want := range []string{
		"../../scripts/test.sh",
		"../../scripts/capture",
		"../../scripts/capture/lib.sh",
		filepath.Join(root, "go.mod"),
		filepath.Join(root, "cmd/fidelity"),
		filepath.Join(root, "internal/fidelity/lab"),
	} {
		if !slices.Contains(lines, "open "+want) {
			t.Errorf("%s isn't noted", want)
		}
	}
}
