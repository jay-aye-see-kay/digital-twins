package world_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func npmPackument(t *testing.T, name string) (p pkgproj.Packument, read string) {
	t.Helper()
	n, err := pkgdomain.ParseName(pkgdomain.NPM, name)
	if err != nil {
		t.Fatal(err)
	}
	tw := packagesTwin(t)
	if err := tw.Exclusive(func() error {
		if p, err = tw.Packages().Packument(t.Context(), orgproj.Viewer(world.Owner), n); err != nil {
			return err //nolint:wrapcheck // for the test to report
		}
		read, err = readers(t.Context(), tw, pkgdomain.NPM, name)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p, read
}

// The packages story's npm packages, as docs/base-world.md#packages has them.
func TestNPMPackagesStory(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name           string
		linked         bool
		versions, tags string
		// digest is the last version's tarball's: a literal, so that a change is
		// noticed.
		digest, read string
	}{
		{world.NPMLabel, false, "1.0.0 1.1.0 2.0.0-beta.1", "latest=1.1.0 next=2.0.0-beta.1 stable=1.0.0", "sha256:711d4e1bc153d8b872056228fcb875c90aa2509d1cddd13866101af616f220e5", "owen alice bob dana mia tom carol dave erin frank anonymous"},
		{world.NPMPallet, true, "0.1.0", "latest=0.1.0", "sha256:17a5a00310d661b3c5172e1aa296e2f2750435990b0fbe6d43d7ba8766993a1c", "owen alice bob dana mia tom"},
	} {
		p, read := npmPackument(t, c.name)
		versions, tags := make([]string, 0, len(p.Versions)), make([]string, 0, len(p.Tags))
		for _, v := range p.Versions {
			versions = append(versions, v.Name)
		}
		for _, tag := range p.Tags {
			tags = append(tags, tag.Name+"="+tag.Version)
		}
		if got := strings.Join(versions, " "); got != c.versions {
			t.Errorf("%s has versions %s, want %s", c.name, got, c.versions)
		}
		if got := strings.Join(tags, " "); got != c.tags || (p.Package.RepoID != nil) != c.linked {
			t.Errorf("%s has tags %s, want %s, and is linked to %v", c.name, got, c.tags, p.Package.RepoID)
		}
		if got := p.Versions[len(p.Versions)-1].Tarball.Digest.String(); got != c.digest {
			t.Errorf("%s: the last tarball is %s, want %s", c.name, got, c.digest)
		}
		if read != c.read {
			t.Errorf("%s is read by %s, want %s", c.name, read, c.read)
		}
	}
}

// tarballs writes the story's npm tarballs to files, by name and version.
func tarballs(t *testing.T) map[string]string {
	t.Helper()
	w, err := world.Tell(world.StoryPackages)
	if err != nil {
		t.Fatal(err)
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	dir, out := t.TempDir(), map[string]string{}
	for _, ev := range events {
		if p, ok := ev.Payload.(pkgdomain.NPMVersionPublished); ok {
			file := filepath.Join(dir, strings.NewReplacer("@", "", "/", "-").Replace(p.Package)+"-"+p.Version+".tgz")
			if err := os.WriteFile(file, p.Tarball.Data, 0o600); err != nil {
				t.Fatal(err)
			}
			out[p.Package+"@"+p.Version] = file
		}
	}
	return out
}

// tool runs a program that a machine may not have, in a directory.
func tool(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("no %s here", name)
	}
	cmd := exec.CommandContext(t.Context(), path, args...) //nolint:gosec // G204: the tests' own programs
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "npm_config_cache="+t.TempDir(), "npm_config_update_notifier=false")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

func TestNPMTarballsUnpackWithTar(t *testing.T) {
	t.Parallel()
	for version, file := range tarballs(t) {
		dir := t.TempDir()
		tool(t, dir, "tar", "-xzf", file)
		data, err := os.ReadFile(filepath.Join(dir, "package", "package.json")) //nolint:gosec // G304: the test's own directory
		if err != nil || !strings.HasPrefix(string(data), `{"name":"@acme/`) {
			t.Errorf("%s: package.json %q, %v", version, data, err)
		}
	}
}

// npm itself installs them, from their files and with no network, and node runs
// what it made.
func TestNPMInstallsTheTarballs(t *testing.T) {
	t.Parallel()
	files, dir := tarballs(t), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"consumer","version":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tool(t, dir, "npm", "install", "--offline", "--no-audit", "--no-fund", files[world.NPMLabel+"@1.1.0"], files[world.NPMPallet+"@0.1.0"])
	if got := tool(t, dir, "node", "-e", "console.log(require('@acme/pallet')(['a', 'b']))"); got != "[a]\n[b]\n" {
		t.Errorf("@acme/pallet says %q", got)
	}
	if got := tool(t, dir, filepath.Join(dir, "node_modules", ".bin", "label")); got != "[1.1.0]\n" {
		t.Errorf("label says %q", got)
	}
}
