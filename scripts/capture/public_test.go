package capture

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

const publicRun = "20260101T000000Z-public-test"

// askPublic runs public.sh against a server on loopback, which stands in for
// GitHub and is evidence of nothing.
func askPublic(t *testing.T, srv *httptest.Server, dir string, steps ...string) (string, error) {
	t.Helper()
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	cmd := exec.CommandContext(t.Context(), "bash", append([]string{"public.sh", publicRun}, steps...)...) //nolint:gosec // G204: the repository's own script
	cmd.Env = append(os.Environ(), "PUBLIC_GO=YES", "PUBLIC_RAW="+filepath.Join(dir, "raw"),
		"CAPTURE_ROOT="+filepath.Join(dir, "captures"), "CAPTURE_TWIN="+srv.URL, "CAPTURE_GH=false", "GITHUB_TOKEN=ghp_never")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// A person in an answer is a number, wherever their name is, and what they
// wrote is left out. Nothing says who asked.
func TestPublicTakesPeopleOut(t *testing.T) {
	testinput.Files(t, ".", "config")
	const run = `{"id":7,"display_title":"Ada's fix","head_branch":"ada-l/fix","conclusion":"failure",
		"actor":{"login":"ada-l","id":9,"type":"User","avatar_url":"https://x/9"},
		"triggering_actor":{"login":"ci[bot]","id":3,"type":"Bot"},
		"head_commit":{"id":"c1","tree_id":"t1","message":"by Ada","timestamp":"2026-01-01T00:00:00Z","author":{"name":"Ada","email":"ada@example.org"}},
		"head_repository":{"full_name":"ada-l/repo","fork":true,"private":false,"owner":{"login":"ada-l","type":"User"}},
		"check_suite_url":"https://x/suites/1","logs_url":"https://x/logs"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("a credential was sent")
		}
		w.Header().Set("X-Ratelimit-Remaining", "50")
		_, _ = fmt.Fprint(w, run)
	}))
	defer srv.Close()
	dir := t.TempDir()
	if out, err := askPublic(t, srv, dir, "note: a question", "/repos/a/b/actions/runs/7"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "captures", publicRun, "002-*.json"))
	if len(files) != 1 {
		t.Fatalf("saved %v", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "ada") {
		t.Errorf("a person is in %s", b)
	}
	for _, want := range []string{`"login": "<user 1>"`, `"full_name": "<user 1>/repo"`, `"login": "ci[bot]"`, `"display_title": "<9 characters>"`, `"check_suite_url"`, `"reduced"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
}

// It stops when it is refused, when a limit is near, and at 60 requests.
func TestPublicStops(t *testing.T) {
	testinput.Files(t, ".", "config")
	for _, c := range []struct {
		name, left string
		status     int
		before     int
		sent       int
	}{
		{"refused", "20", http.StatusForbidden, 0, 1},
		{"near the limit", "3", http.StatusOK, 0, 1},
		{"60 sent already", "20", http.StatusOK, 60, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			sent := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				sent++
				w.Header().Set("X-Ratelimit-Remaining", c.left)
				w.WriteHeader(c.status)
				_, _ = fmt.Fprint(w, `{}`)
			}))
			defer srv.Close()
			dir := t.TempDir()
			saved := filepath.Join(dir, "captures", publicRun)
			if err := os.MkdirAll(saved, 0o750); err != nil {
				t.Fatal(err)
			}
			for i := range c.before {
				if err := os.WriteFile(filepath.Join(saved, fmt.Sprintf("%03d-anon-GET-x.json", i+1)), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := askPublic(t, srv, dir, "/zen", "/zen"); err == nil || sent != c.sent {
				t.Errorf("sent %d, want %d, and err %v\n%s", sent, c.sent, err, out)
			}
		})
	}
}

// What is kept of public repositories was asked by nobody, names nobody, and
// is no recording, so the replay never counts it.
func TestPublicEvidence(t *testing.T) {
	root := filepath.Join("..", "..")
	dirs, err := filepath.Glob(filepath.Join(root, "captures", "*-public-*"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no evidence: %v", err)
	}
	for _, dir := range dirs {
		testinput.Files(t, dir)
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		sent := 0
		for _, f := range files {
			if checkPublicFile(t, f) {
				sent++
			}
		}
		if sent == 0 || sent > 60 {
			t.Errorf("%s: %d requests", dir, sent)
		}
		_, name, _ := strings.Cut(filepath.Base(dir), "-")
		if made, _ := filepath.Glob(filepath.Join(root, "recordings", name+"*")); len(made) > 0 {
			t.Errorf("%s was made into %v", dir, made)
		}
	}
}

var (
	secret = regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_|eyJ[A-Za-z0-9_-]+\.eyJ|[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+\.[A-Za-z]{2,}`)
	person = regexp.MustCompile(`^<user \d+>$`)
)

// checkPublicFile checks one file, and says whether it is a request.
func checkPublicFile(t *testing.T, f string) bool {
	t.Helper()
	b, err := os.ReadFile(f) //nolint:gosec // G304: the repository's own files
	if err != nil {
		t.Fatal(err)
	}
	if s := secret.Find(b); s != nil {
		t.Errorf("%s has %q", f, s)
	}
	var x struct {
		Kind    string `json:"kind"`
		Persona string `json:"persona"`
		Reduced string `json:"reduced"`
		Request struct {
			Method  string      `json:"method"`
			URL     string      `json:"url"`
			Headers [][2]string `json:"headers"`
		} `json:"request"`
		Response struct {
			Body any `json:"body"`
		} `json:"response"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		t.Fatalf("%s: %v", f, err)
	}
	if x.Kind == "note" {
		return false
	}
	if x.Persona != "anon" || x.Reduced == "" || x.Request.Method != http.MethodGet || !strings.HasPrefix(x.Request.URL, "https://api.github.com/repos/") {
		t.Errorf("%s: not an anonymous GET of a repository, reduced", f)
	}
	for _, h := range x.Request.Headers {
		if h[0] == "authorization" {
			t.Errorf("%s: sent a credential", f)
		}
	}
	eachPerson(x.Response.Body, func(login string) {
		if !person.MatchString(login) {
			t.Errorf("%s names %s", f, login)
		}
	})
	return true
}

func eachPerson(v any, f func(login string)) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			eachPerson(e, f)
		}
	case map[string]any:
		if login, ok := v["login"].(string); ok && v["type"] == "User" {
			f(login)
		}
		for _, e := range v {
			eachPerson(e, f)
		}
	}
}
