package testkey

import (
	"path/filepath"
	"testing"
)

// TestProgramsAreNoInputs: a test that looks along PATH, as one that keys results does,
// doesn't have each program of the machine read whole to keep its result. On GitHub's
// machines that took minutes, in which nobody read what the other tests said.
func TestProgramsAreNoInputs(t *testing.T) {
	bin, etc := "/opt/bin", "/opt/etc"
	w := &World{Root: t.TempDir(), onPath: []string{bin}}
	inputs, err := (&Tree{w: w}).Opened([]byte("# test log\nopen "+bin+"\nstat "+bin+"/tool\nopen "+bin+"/tool\nopen "+bin+"/lib/tool.conf\nopen "+etc+"/tool.conf\n"), "scripts")
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(inputs))
	for _, in := range inputs {
		got = append(got, filepath.ToSlash(in.Path))
	}
	if len(got) != 2 || got[0] != bin+"/lib/tool.conf" || got[1] != etc+"/tool.conf" {
		t.Errorf("inputs %q, want the two files that aren't programs", got)
	}
}
