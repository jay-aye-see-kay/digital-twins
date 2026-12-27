// Package testinput tells go test what a test's child processes read, so that a
// change to it runs the test again. go test reuses a result while what the test
// binary itself opened is unchanged, and sees nothing of what a script it ran
// opened (docs/tools-and-shipping.md#how-the-checks-run).
package testinput

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Files are files a script reads, the script included. A directory stands for
// every file directly in it, one added later too.
func Files(tb testing.TB, paths ...string) {
	tb.Helper()
	for _, path := range paths {
		open(tb, path)
		info, err := os.Stat(path)
		if err != nil {
			tb.Fatal(err)
		}
		if !info.IsDir() {
			continue
		}
		// Of a directory, scripts/test.sh keeps the names; each file by itself.
		entries, err := os.ReadDir(path)
		if err != nil {
			tb.Fatal(err)
		}
		for _, e := range entries {
			if e.Type().IsRegular() {
				open(tb, filepath.Join(path, e.Name()))
			}
		}
	}
}

// open has a path noted: go test and scripts/test.sh look at what was opened.
func open(tb testing.TB, path string) {
	tb.Helper()
	f, err := os.Open(path) //nolint:gosec // G304: a path the test names
	if err != nil {
		tb.Fatal(err)
	}
	if err := f.Close(); err != nil {
		tb.Fatal(err)
	}
}

// built has a line for each file or directory of this module that the packages
// named are built from: each package's directory, what it embeds, and the
// module's requirements.
const built = `{{if .Module}}{{if .Module.Main}}{{$dir := .Dir}}{{$dir}}/
{{range .EmbedFiles}}{{$dir}}/{{.}}
{{end}}{{.Module.GoMod}}
{{end}}{{end}}`

// Built are packages of this module that a script builds or runs with go, by
// import path: the Go code they are built from, and what it embeds.
func Built(tb testing.TB, packages ...string) {
	tb.Helper()
	cmd := exec.CommandContext(tb.Context(), "go", append([]string{"list", "-deps", "-f", built}, packages...)...) //nolint:gosec // G204: packages the test names
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		tb.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	from := map[string]bool{}
	for line := range strings.Lines(string(out)) {
		switch line = strings.TrimSuffix(line, "\n"); {
		case line == "":
		case filepath.Base(line) == "go.mod":
			from[line], from[filepath.Join(filepath.Dir(line), "go.sum")] = true, true
		default:
			from[filepath.Dir(line)] = true
		}
	}
	if len(from) == 0 {
		tb.Fatalf("%v are built from nothing of this module", packages)
	}
	Files(tb, slices.Sorted(maps.Keys(from))...)
}
