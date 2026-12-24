// Package dockertest is a real docker as a consumer of the twin's container
// registry: the machine's own command and its daemon, neither pinned nor the
// flake's, with a configuration of the test's (docs/packages.md#a-real-docker).
package dockertest

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Required, in the environment, makes the tests of a real docker fail, not skip, without one
// (docs/tools-and-shipping.md#docker).
const Required = "TWIN_DOCKER_REQUIRED"

// CLI is the machine's own docker, with a configuration of the test's.
type CLI struct {
	tb  testing.TB
	env []string
}

// Without ends a test that can't have a docker: skipped, or failed if it is Required.
func Without(tb testing.TB, why string) {
	tb.Helper()
	if os.Getenv(Required) != "" {
		tb.Fatal(why)
	}
	tb.Skip(why + " (set " + Required + " to fail instead)")
}

// New is the docker on PATH and the daemon its user has chosen. The test is
// skipped where either is missing.
func New(tb testing.TB) CLI {
	tb.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		Without(tb, "docker is not on PATH")
	}
	ctx, cancel := context.WithTimeout(tb.Context(), 20*time.Second)
	defer cancel()
	// The context is in the user's configuration, which the test only reads here.
	host, err := exec.CommandContext(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}").Output()
	if err != nil {
		Without(tb, fmt.Sprintf("docker context inspect: %v", err))
	}
	config := tb.TempDir()
	// With no login in it, docker looks for the machine's keychain and writes the
	// twin's token there. One, to nowhere, keeps it to this file.
	if err := os.WriteFile(filepath.Join(config, "config.json"), []byte(`{"auths":{"twin-test.invalid":{}}}`), 0o600); err != nil {
		tb.Fatal(err)
	}
	d := CLI{tb: tb, env: slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "DOCKER_") || strings.HasPrefix(v, "BUILDX_")
	})}
	d.env = append(d.env, "DOCKER_CONFIG="+config, "DOCKER_HOST="+strings.TrimSpace(string(host)))
	version, err := d.run(ctx, "", "version", "--format", "client {{.Client.Version}}, server {{.Server.Version}} on {{.Server.Os}}")
	if err != nil {
		Without(tb, "no Docker daemon answers: "+version)
	}
	tb.Log(version)
	if !strings.HasSuffix(version, " on linux") {
		Without(tb, "the daemon doesn't run Linux images: "+version)
	}
	return d
}

// Run runs docker, and is what it printed, on both of its outputs.
func (d CLI) Run(stdin string, args ...string) (string, error) {
	d.tb.Helper()
	return d.run(d.tb.Context(), stdin, args...)
}

func (d CLI) run(ctx context.Context, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...) //nolint:gosec // G204: the test's own arguments
	cmd.Env, cmd.Stdin = d.env, strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Must is Run of what has to work.
func (d CLI) Must(args ...string) string {
	d.tb.Helper()
	out, err := d.Run("", args...)
	if err != nil {
		d.tb.Fatalf("docker %v: %v\n%s", args, err, out)
	}
	return out
}

// Fails is that docker is refused, in the registry's words.
func (d CLI) Fails(words string, args ...string) {
	d.tb.Helper()
	if out, err := d.Run("", args...); err == nil || !strings.Contains(out, words) {
		d.tb.Errorf("docker %v: %v, want %q\n%s", args, err, words, out)
	}
}

// Remove takes an image off the daemon.
func (d CLI) Remove(image string) {
	d.tb.Helper()
	d.Must("image", "rm", image)
}

// BuiltFor is what an image's one file says.
func BuiltFor(arch string) string { return "built for " + arch + "\n" }

// Image makes an image of one file, from nothing, and leaves the daemon without
// it when the test ends. docker import takes no base image and starts no builder,
// so nothing is fetched.
func (d CLI) Image(name, arch, source string) {
	d.tb.Helper()
	var fs bytes.Buffer
	w := tar.NewWriter(&fs)
	content := BuiltFor(arch)
	if err := w.WriteHeader(&tar.Header{Name: "platform", Mode: 0o644, Size: int64(len(content))}); err != nil {
		d.tb.Fatal(err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		d.tb.Fatal(err)
	}
	if err := w.Close(); err != nil {
		d.tb.Fatal(err)
	}
	d.Forget(name)
	if out, err := d.Run(fs.String(), "import", "--platform", "linux/"+arch,
		"--change", "LABEL org.opencontainers.image.source="+source, "-", name); err != nil {
		d.tb.Fatalf("docker import: %v\n%s", err, out)
	}
}

// Forget takes an image off the daemon at the test's end, if it is there.
func (d CLI) Forget(name string) {
	d.tb.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(d.tb.Context()), time.Minute)
		defer cancel()
		if out, err := d.run(ctx, "", "image", "rm", "--force", name); err != nil && !strings.Contains(out, "No such image") {
			d.tb.Errorf("docker image rm %s: %v\n%s", name, err, out)
		}
	})
}

// Digest is an image's, as the registry has it.
func (d CLI) Digest(name string) string {
	d.tb.Helper()
	_, digest, _ := strings.Cut(d.Must("image", "inspect", "--format", "{{index .RepoDigests 0}}", name), "@")
	return digest
}

// Content is the file of an image the daemon has for the platform, read from a
// container that is never started.
func (d CLI) Content(name, arch string) string {
	d.tb.Helper()
	id := d.Must("create", "--platform", "linux/"+arch, "--name", "twin-test-"+strings.NewReplacer("/", "-", ":", "-").Replace(name)+"-"+arch, name, "/platform")
	id = id[strings.LastIndex(id, "\n")+1:] // after a warning of another platform
	defer d.Must("rm", id)
	r := tar.NewReader(strings.NewReader(d.Must("cp", id+":/platform", "-")))
	if _, err := r.Next(); err != nil {
		d.tb.Fatal(err)
	}
	content, err := io.ReadAll(r)
	if err != nil {
		d.tb.Fatal(err)
	}
	return string(content)
}

// Imagetools makes the same index with buildx, if docker has it: that is another
// client, which looks for each image's attestations. It takes no builder.
func (d CLI) Imagetools(repository string) {
	d.tb.Helper()
	if out, err := d.Run("", "buildx", "version"); err != nil {
		d.tb.Logf("docker has no buildx, so imagetools isn't tried: %s", out)
		return
	}
	d.Must("buildx", "imagetools", "create", "--tag", repository+":2.0", repository+":arm64", repository+":amd64")
	var index struct {
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal([]byte(d.Must("buildx", "imagetools", "inspect", "--raw", repository+":2.0")), &index); err != nil || len(index.Manifests) != 2 {
		d.tb.Errorf("the index buildx made: %+v, %v", index, err)
	}
}
