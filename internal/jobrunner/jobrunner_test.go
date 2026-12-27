package jobrunner

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestEnvironmentFiles(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "output")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a=1\r\n\nb=x=y\nnotes<<EOF\none\n\ntwo=2\nEOF\nlast<<--\n--\n")
	got, err := readPairs(file)
	want := pairs{{"a", "1"}, {"b", "x=y"}, {"notes", "one\n\ntwo=2"}, {"last", ""}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("read %q (%v), want %q", got, err, want)
	}
	for _, text := range []string{"novalue\n", "=x\n", "a<<EOF\nnever ended\n", "<<EOF\nx\nEOF\n", "a<<\n"} {
		write(text)
		if got, err := readPairs(file); !errors.Is(err, ErrEnvFile) {
			t.Errorf("%q is read as %q (%v)", text, got, err)
		}
	}
	write("/a/bin\n\n/b/bin\n")
	if lines, err := readLines(file); err != nil || !slices.Equal(lines, []string{"/a/bin", "/b/bin"}) {
		t.Errorf("read %q (%v)", lines, err)
	}
}

func TestWorkflowCommands(t *testing.T) {
	t.Parallel()
	got := commands("::group::Build it\nplain ::error::not at the start\n::endgroup::\n::error file=a.go,line=3::It broke\n::warning::Careful\n::add-mask::x\n::debug::d\n")
	want := "##[group]Build it\nplain ::error::not at the start\n##[endgroup]\n##[error]It broke\n##[warning]Careful\n::add-mask::x\n##[debug]d\n"
	if got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestShells(t *testing.T) {
	t.Parallel()
	for shell, want := range map[string][]string{
		"bash": {"bash", "--noprofile", "--norc", "-eo", "pipefail", "{0}"}, "sh": {"sh", "-e", "{0}"}, "python": {"python", "{0}"},
		"perl {0}": {"perl", "{0}"},
	} {
		if got, _, err := shellOf(shell); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s is %q (%v), want %q", shell, got, err, want)
		}
	}
	for _, shell := range []string{"pwsh", "powershell", "cmd", "fish"} {
		if got, _, err := shellOf(shell); !errors.Is(err, ErrStep) {
			t.Errorf("%s is %q (%v)", shell, got, err)
		}
	}
}

func TestLabelsAndSettings(t *testing.T) {
	t.Parallel()
	r := &Runner{Twin: "http://127.0.0.1:1", Name: "r", Labels: []string{"self-hosted", "Linux"}, Work: t.TempDir()}
	for _, c := range []struct {
		labels []string
		want   bool
	}{{nil, true}, {[]string{"linux"}, true}, {[]string{"SELF-HOSTED", "linux"}, true}, {[]string{"ubuntu-latest"}, false}, {[]string{"linux", "gpu"}, false}} {
		if got := r.takes(c.labels); got != c.want {
			t.Errorf("a job for %q is taken: %v", c.labels, got)
		}
	}
	for _, bad := range []*Runner{{Twin: "127.0.0.1:1", Name: "r", Labels: []string{"x"}, Work: "w"}, {Twin: "http://x", Labels: []string{"x"}, Work: "w"}, {Twin: "http://x", Name: "r", Work: "w"}} {
		if _, err := bad.RunWaiting(t.Context()); !errors.Is(err, ErrSetting) {
			t.Errorf("%+v runs (%v)", bad, err)
		}
	}
}

func TestReadJob(t *testing.T) {
	t.Parallel()
	const text = "on: push\nenv: {A: 1, B: true}\njobs:\n  one: &one\n    runs-on: x\n    steps:\n      - run: echo\n        with: {n: 0, s: ~}\n        wait: a\n  Two: *one\n"
	f, j, err := readJob(text, "two")
	if err != nil || !slices.Equal(f.Env, pairs{{"A", "1"}, {"B", "true"}}) || len(j.Steps) != 1 || !slices.Equal(j.Steps[0].With, pairs{{"n", "0"}, {"s", ""}}) ||
		!slices.Equal(j.Steps[0].unbuilt(), []string{"wait"}) {
		t.Errorf("read %+v %+v (%v)", f, j, err)
	}
	for _, bad := range []string{"jobs: {one: {steps: [{run: [a]}]}}", "jobs: {one: {env: [a]}}", "{", "jobs: {}"} {
		if _, _, err := readJob(bad, "one"); !errors.Is(err, ErrFile) {
			t.Errorf("%q is read (%v)", bad, err)
		}
	}
}
