// Package testkey says what decides the result of a package's tests: what its binary is
// built from, the environment and the programs it is given, and the content of the files it
// opens (docs/tools-and-shipping.md#tests-that-passed-arent-run-again). scripts/suite and
// scripts/mutants keep results by it.
package testkey

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// given are the variables a test is given, by name, or by a prefix that ends in *. The rest
// of the caller's environment doesn't reach it, so that what isn't in the key can't decide a
// result. mise run t gives a test everything.
var given = []string{ //nolint:gochecknoglobals // a table
	"PATH", "USER", "LOGNAME", "SHELL", "LANG", "LC_*", "TZ",
	"GO*", "CGO_*", "CC", "CXX", "GIT_*", "TWIN_*", "AGREEMENT_*", "DOCKER_*", "npm_config_*",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "NIX_SSL_CERT_FILE",
}

// unkeyed are given too and aren't in the key: they say where something is kept that is
// held otherwise, or are a C compiler's wrapper's own, which Go's build IDs answer for.
var unkeyed = []string{ //nolint:gochecknoglobals // a table
	"TMPDIR", "HOME", "GOCACHE", "GOMODCACHE", "GOPATH", "GOTMPDIR", "DOCKER_CONFIG",
	"NIX_*", "SDKROOT", "DEVELOPER_DIR",
}

func named(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool {
		prefix, many := strings.CutSuffix(n, "*")
		return n == name || many && strings.HasPrefix(name, prefix)
	})
}

// World is what every test of a run is given beside its code: an environment, a place for
// temporary files, and the programs on PATH.
type World struct {
	Root   string   // the checkout
	module string   // its module's path
	tmp    string   // the tests' TMPDIR
	Own    string   // a directory in tmp of this run's own
	Env    []string // for go and for the tests
	passes []string // directories with nothing in them that a result depends on
	onPath []string // the directories of PATH
	Keyed  []string // the lines of the key about it
}

// NewWorld makes the environment of the tests from the caller's. Close it after.
func NewWorld(ctx context.Context, caller []string) (*World, error) {
	w := &World{}
	goVars := map[string]string{}
	if err := output(ctx, caller, &goVars, "go", "env", "-json", "GOCACHE", "GOMODCACHE", "GOPATH", "GOROOT", "GOFLAGS", "GOPROXY", "GOSUMDB", "GOTOOLCHAIN"); err != nil {
		return nil, err
	}
	var m struct{ Path, Dir string }
	if err := output(ctx, caller, &m, "go", "list", "-m", "-json"); err != nil {
		return nil, err
	}
	w.Root, w.module = m.Dir, m.Path

	vars := map[string]string{}
	for _, kv := range caller {
		name, value, _ := strings.Cut(kv, "=")
		if named(given, name) || named(unkeyed, name) {
			vars[name] = value
		}
	}
	home := vars["HOME"]
	vars["PATH"] = distinct(vars["PATH"], filepath.Join(goVars["GOROOT"], "bin"))
	w.tmp = filepath.Clean(os.TempDir())
	own, err := os.MkdirTemp(w.tmp, "suite-")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrKey, err)
	}
	w.Own = own
	w.passes = []string{w.tmp, "/dev", "/proc", "/sys", "/nix/store", goVars["GOCACHE"], goVars["GOMODCACHE"], goVars["GOROOT"]}
	if at, err := filepath.EvalSymlinks(w.tmp); err == nil {
		w.passes = append(w.passes, at)
	}
	// A home with nothing in it and no settings of git's, as on the release gate's machine:
	// the user's own can't decide a result. What Go and docker need of the real one is named.
	vars["TMPDIR"], vars["HOME"] = w.tmp, filepath.Join(own, "home")
	vars["GIT_CONFIG_GLOBAL"], vars["GIT_CONFIG_NOSYSTEM"] = os.DevNull, "1"
	if vars["DOCKER_CONFIG"] == "" {
		vars["DOCKER_CONFIG"] = filepath.Join(home, ".docker")
	}
	delete(goVars, "GOROOT")
	maps.Copy(vars, goVars)
	vars["GOENV"] = "off"
	// Without the checkout's path in what is compiled, nor the commit in a program that a
	// test builds.
	vars["GOFLAGS"] = strings.TrimSpace(goVars["GOFLAGS"] + " -trimpath -buildvcs=false")
	if err := os.Mkdir(vars["HOME"], 0o700); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrKey, err)
	}
	for name, value := range vars {
		w.Env = append(w.Env, name+"="+value)
		if !named(unkeyed, name) {
			w.Keyed = append(w.Keyed, "env "+name+"="+strings.ReplaceAll(value, w.Root, "$ROOT"))
		}
	}
	slices.Sort(w.Keyed)
	w.Keyed = append(w.Keyed, w.programs(vars["PATH"])...)
	return w, nil
}

// distinct is PATH without what doesn't change what is found on it: a directory a second
// time, which mise takes out, and Go's own, which go run and go test put first.
func distinct(path, goBin string) string {
	var dirs []string
	for _, dir := range filepath.SplitList(path) {
		if dir != goBin && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}

// Close removes the run's own directory.
func (w *World) Close() { _ = os.RemoveAll(w.Own) }

// programs says what is on PATH: a directory of Nix's store by its name, which its content
// decides, and any other by the size and time of each file in it.
func (w *World) programs(path string) []string {
	var lines []string
	for _, dir := range filepath.SplitList(path) {
		w.onPath = append(w.onPath, filepath.Clean(dir))
		if strings.HasPrefix(dir, "/nix/store/") {
			continue // its name is in PATH, which is in the key
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			lines = append(lines, "no programs in "+dir)
			continue
		}
		h := NewHash()
		for _, e := range entries {
			info, err := os.Stat(filepath.Join(dir, e.Name()))
			if err != nil {
				continue // a link to nothing
			}
			_, _ = fmt.Fprintln(h, e.Name(), info.Size(), info.Mode(), info.ModTime().UnixNano())
		}
		lines = append(lines, "programs in "+dir+" "+h.Hex())
	}
	return lines
}

// Daemon is what docker says of its daemon, for the tests that ask one.
func (w *World) Daemon(ctx context.Context) string {
	cmd := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Client.Version}} {{.Server.Version}} {{.Server.Os}}")
	cmd.Env = w.Env
	out, err := cmd.Output()
	if err != nil {
		return "docker: none answers"
	}
	return "docker: " + strings.TrimSpace(string(out))
}

// output decodes the JSON a command prints.
func output(ctx context.Context, env []string, into any, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: go, with this command's own arguments
	cmd.Env, cmd.Stderr = env, os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%w: %s %v: %w", ErrKey, name, args, err)
	}
	if err := json.Unmarshal(out, into); err != nil {
		return fmt.Errorf("%w: %s %v: %w", ErrKey, name, args, err)
	}
	return nil
}
