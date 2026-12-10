package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// gh against the lab, GitHub's side and the twin's (card 045).
//
// testdata/gh-differential holds what the pinned gh printed against the real
// ghtwin-lab repositories as alpha, bravo, admin and charlie, saved raw by
// `scripts/gh-differential.sh github DIR` (the one step that needs the
// personas' logins). This test runs the same script's twin side, which serves
// the lab world on a free port and runs the same commands as the same
// accounts, and compares each command's stdout, stderr and exit status after
// normalising what GitHub and the twin may differ in without a divergence:
// timestamps (by format), commit SHAs, node IDs and the numeric part of a
// noreply email. A command either agrees or has a declared difference below,
// with its root cause. Like TestGhCLI it needs the flake's gh (skips outside
// `nix develop`; fails under TWIN_GH_REQUIRED) and never reaches GitHub.

// declaredGhDiffs are the commands that don't agree, by name (the recording's
// number is dropped; a PR number is the same on both sides). Each says what
// the twin answers instead, and why.
var declaredGhDiffs = []struct { //nolint:gochecknoglobals // a table of declarations
	name     *regexp.Regexp
	twinErr  string
	recorded string // what GitHub's side shows, to catch a stale declaration
	cause    string
}{
	{regexp.MustCompile(`^repo-view-default$`), "not implemented", "", "repos/get-readme (REST) is not implemented: backlog repository-contents-api"},
	{regexp.MustCompile(`^pr-status$`), "PullRequest.baseRef", "", "gh's PullRequestStatus query reads statusCheckRollup, baseRef { branchProtectionRule } and search(query: \"review-requested:...\"): checks and branch protection are not domains yet (backlog checks-domain), nor is the review-requested: qualifier. Recorded with gh 2.105.0, before card 098 implemented Query.search (the old declaration named it), and not re-recorded under gh 2.106.1 (card 104); the failure is the twin's, not a gh change. Re-record with the test org"},
	{regexp.MustCompile(`^pr-view-\d+-(default|comments)$`), "Commit.statusCheckRollup", "", "gh's default and --comments views read statusCheckRollup: checks are not a domain yet (backlog checks-domain)"},
	{regexp.MustCompile(`^pr-checks-\d+$`), "Commit.statusCheckRollup", "no checks reported", "checks are not a domain yet (backlog checks-domain); GitHub answers 'no checks reported' with exit 1, the twin 'not implemented' with exit 1"},
}

var (
	ghTimestamp = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ`)
	ghSHA       = regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	ghNodeID    = regexp.MustCompile(`"id":"[A-Za-z]+_[A-Za-z0-9_-]+"`)
	ghNoreply   = regexp.MustCompile(`\d+\+(ghtwin-[a-z]+@users)`)
	ghFragment  = regexp.MustCompile(`(issuecomment|discussion_r|pullrequestreview)-\d+`)
	ghMask      = regexp.MustCompile(`gho_\*+`)
	ghRedirect  = regexp.MustCompile(`(?m)^warning: redirecting to .*\n`)
)

// normaliseGh makes GitHub's output and the twin's comparable: the values the
// fidelity replay also compares by shape (docs/fidelity.md), and JSON by value
// with sorted keys.
func normaliseGh(t *testing.T, s string) string {
	t.Helper()
	s = strings.ReplaceAll(s, "github.localhost", "github.com")
	s = ghTimestamp.ReplaceAllString(s, "<time>")
	s = ghSHA.ReplaceAllString(s, "<sha>")
	s = ghNodeID.ReplaceAllString(s, `"id":"<node id>"`)
	s = ghNoreply.ReplaceAllString(s, "<id>+$1")
	s = ghFragment.ReplaceAllString(s, "$1-<id>")
	s = ghMask.ReplaceAllString(s, "gho_***")
	// git's note when a clone's URL carries the twin's token (the twin
	// answers 200, not a redirect: the harness's insteadOf URL, believed).
	s = ghRedirect.ReplaceAllString(s, "")
	if t := strings.TrimSpace(s); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		var v any
		dec := json.NewDecoder(strings.NewReader(t))
		dec.UseNumber()
		if dec.Decode(&v) == nil {
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", " ")
			if enc.Encode(v) == nil { //nolint:errchkjson // a value just decoded from JSON always encodes; on failure the text is compared as it is
				return b.String()
			}
		}
	}
	return s
}

func readGhFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: the test's own recording and output paths
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGhDifferential(t *testing.T) {
	gh, git := ghTools(t)
	for _, tool := range []string{"bash", "curl", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	recorded, err := filepath.Abs("testdata/gh-differential")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "bash", "scripts/gh-differential.sh", "twin", out) //nolint:gosec // G204: the repository's own script
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(gh)+string(os.PathListSeparator)+filepath.Dir(git)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("scripts/gh-differential.sh twin: %v\n%s", err, b)
	}
	exits, err := filepath.Glob(filepath.Join(recorded, "*", "*.exit"))
	if err != nil || len(exits) == 0 {
		t.Fatalf("no recording in %s: %v", recorded, err)
	}
	used := map[int]bool{}
	for _, exit := range exits {
		persona := filepath.Base(filepath.Dir(exit))
		base := strings.TrimSuffix(filepath.Base(exit), ".exit")
		name := base[strings.Index(base, "-")+1:]
		rec := strings.TrimSuffix(exit, ".exit")
		twin := filepath.Join(out, "twin", persona, base)
		t.Run(persona+"/"+name, func(t *testing.T) {
			if i := checkGhCommand(t, name, rec, twin); i >= 0 {
				used[i] = true
			}
		})
	}
	for i, d := range declaredGhDiffs {
		if !used[i] {
			t.Errorf("declaration %q matched no recorded command", d.name)
		}
	}
}

// checkGhCommand compares one command's recording with the twin's output. It
// returns the index of the declaration that covered it, or -1.
func checkGhCommand(t *testing.T, name, rec, twin string) int {
	t.Helper()
	recExit, twinExit := strings.TrimSpace(readGhFile(t, rec+".exit")), strings.TrimSpace(readGhFile(t, twin+".exit"))
	twinErr := readGhFile(t, twin+".err")
	for i, d := range declaredGhDiffs {
		if !d.name.MatchString(name) {
			continue
		}
		if !strings.Contains(twinErr, d.twinErr) {
			t.Errorf("declared (%s): twin stderr lacks %q:\n%s", d.cause, d.twinErr, twinErr)
		}
		if recErr := readGhFile(t, rec+".err"); !strings.Contains(recErr, d.recorded) {
			t.Errorf("declared (%s): GitHub's stderr lacks %q: a stale declaration or recording:\n%s", d.cause, d.recorded, recErr)
		}
		if twinExit == "0" {
			t.Errorf("declared (%s) but the twin now succeeds: remove the declaration and re-check", d.cause)
		}
		return i
	}
	if recExit != twinExit {
		t.Errorf("exit status: GitHub %s, twin %s\ntwin stderr: %s", recExit, twinExit, twinErr)
	}
	for _, ext := range []string{".out", ".err"} {
		want := normaliseGh(t, readGhFile(t, rec+ext))
		got := normaliseGh(t, readGhFile(t, twin+ext))
		if want != got {
			t.Errorf("%s differs after normalising.\nGitHub:\n%s\ntwin:\n%s", ext, want, got)
		}
	}
	return -1
}
