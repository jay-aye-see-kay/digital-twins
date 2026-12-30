package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReleasesWithGh drives the real CLI against a local twin through a
// release's life: `gh release create` with files and generated notes, which saves a
// draft, uploads and publishes; `list` and `view`, of a draft too, which gh finds over
// GraphQL; `upload`, with `--clobber` over a name that is taken; `download`, of one
// asset and of all; `edit`; and `delete` with its tag.
//
// Source: https://cli.github.com/manual/gh_release, and gh's own code
// (pkg/cmd/release). Nothing is captured.
func TestConsumerReleasesWithGh(t *testing.T) { //nolint:funlen // one release's life, step by step
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "--seed-file", "../../internal/world/base.jsonl", "--clock-step", "0")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	g := newGhViewer(t, gh, git, addr, world.Viewer{Login: world.Alice})
	dist := t.TempDir()
	file := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dist, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const repo = world.RepoAPI
	run := func(want string, args ...string) {
		t.Helper()
		ghCase{args: append(args, "-R", repo), check: func(g *ghViewer, out string) {
			if !strings.Contains(out, want) {
				g.t.Errorf("gh %s: no %q in\n%s", strings.Join(args, " "), want, out)
			}
		}}.verify(g)
	}

	run("https://github.com/"+repo+"/releases/tag/v1.0.0", "release", "create", "v1.0.0", file("hello.sh", "echo hello\n"), file("NOTES.txt", "notes\n")+"#Notes", "--title", "One", "--generate-notes")
	run("https://github.com/"+repo+"/releases/tag/untagged-", "release", "create", "v1.1.0", "--draft", "--notes", "Soon.", "--prerelease")
	ghCase{args: []string{"release", "list", "-R", repo, "--json", "tagName,isDraft,isLatest,isPrerelease,name"}, check: func(g *ghViewer, out string) {
		equal(g, "gh release list", strings.TrimSpace(out),
			`[{"isDraft":true,"isLatest":false,"isPrerelease":true,"name":"","tagName":"v1.1.0"},{"isDraft":false,"isLatest":true,"isPrerelease":false,"name":"One","tagName":"v1.0.0"}]`)
	}}.verify(g)
	ghCase{args: []string{"release", "view", "v1.0.0", "-R", repo, "--json", "tagName,name,isDraft,body,assets,author", "--jq", `[.tagName, .name, .isDraft, .author.login, (.body | split("\n") | last), ([.assets[].name] | sort | join(","))] | join(" | ")`}, check: func(g *ghViewer, out string) {
		equal(g, "gh release view", strings.TrimSpace(out), "v1.0.0 | One | false | alice | **Full Changelog**: https://github.com/"+repo+"/commits/v1.0.0 | NOTES.txt,hello.sh")
	}}.verify(g)
	run("v1.1.0", "release", "view", "v1.1.0", "--json", "tagName,isDraft") // a draft, by the tag it will have
	run("v1.0.0", "release", "view")                                        // the latest

	ghCase{args: []string{"release", "upload", "v1.0.0", file("hello.sh", "echo again\n"), "-R", repo}, fails: "asset under the same name already exists"}.verify(g)
	run("", "release", "upload", "v1.0.0", file("hello.sh", "echo again\n"), file("sums.txt", "0\n"), "--clobber")
	out := t.TempDir()
	run("", "release", "download", "v1.0.0", "-D", out, "-p", "hello.sh")
	if text, err := os.ReadFile(filepath.Join(out, "hello.sh")); err != nil || string(text) != "echo again\n" { //nolint:gosec // G304: the test's own directory
		t.Errorf("the downloaded file: %q %v", text, err)
	}
	all := t.TempDir()
	run("", "release", "download", "-D", all, "-p", "*") // every asset of the latest
	if files, err := filepath.Glob(filepath.Join(all, "*")); err != nil || len(files) != 3 {
		t.Errorf("all of the latest release's assets: %v %v", files, err)
	}
	source := t.TempDir()
	run("", "release", "download", "v1.0.0", "-D", source, "-A", "tar.gz") // the tag's source
	if files, err := filepath.Glob(filepath.Join(source, "*.tar.gz")); err != nil || len(files) != 1 {
		t.Errorf("the archive of the tag: %v %v", files, err)
	}
	run("", "release", "delete-asset", "v1.0.0", "sums.txt", "--yes")

	run("https://github.com/"+repo+"/releases/tag/v1.1.0", "release", "edit", "v1.1.0", "--draft=false", "--title", "Candidate")
	ghCase{args: []string{"release", "list", "-R", repo, "--exclude-drafts", "--json", "tagName,isLatest,isPrerelease"}, check: func(g *ghViewer, out string) {
		equal(g, "gh release list, once published", strings.TrimSpace(out),
			`[{"isLatest":false,"isPrerelease":true,"tagName":"v1.1.0"},{"isLatest":true,"isPrerelease":false,"tagName":"v1.0.0"}]`)
	}}.verify(g)
	run("", "release", "delete", "v1.1.0", "--yes", "--cleanup-tag")
	ghCase{args: []string{"release", "view", "v1.1.0", "-R", repo}, fails: "release not found"}.verify(g)
	var tag struct{ Message string }
	g.restJSON("/repos/"+repo+"/git/ref/tags/v1.0.0", &tag)
	if tag.Message != "" {
		t.Errorf("the tag of the release that is left: %s", tag.Message)
	}
}
