// Package gittest is what tests that run the git binary share: finding it.
package gittest

import (
	"os"
	"os/exec"
	"testing"
)

// Require skips a test when git isn't on PATH (the twin degrades without
// it), unless TWIN_GH_REQUIRED is set, as `mise run check` and `verify` set
// it: there the git oracles must run, so a missing git fails.
func Require(tb testing.TB) {
	tb.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		if os.Getenv("TWIN_GH_REQUIRED") != "" {
			tb.Fatal("git is not on PATH, and TWIN_GH_REQUIRED says the git tests must run")
		}
		tb.Skip("git is not installed (set TWIN_GH_REQUIRED to fail instead)")
	}
}
