package capture

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

const npmRun = "20260101T000000Z-npm-public"

// askNPM runs public-npm.sh against a server on loopback, which stands in for
// npm and is evidence of nothing.
func askNPM(t *testing.T, srv *httptest.Server, dir string, steps ...string) (string, error) {
	t.Helper()
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	cmd := exec.CommandContext(t.Context(), "bash", append([]string{"public-npm.sh", npmRun}, steps...)...) //nolint:gosec // G204: the repository's own script
	cmd.Env = append(os.Environ(), "PUBLIC_NPM_GO=YES", "PUBLIC_RAW="+filepath.Join(dir, "raw"),
		"CAPTURE_ROOT="+filepath.Join(dir, "captures"), "CAPTURE_TWIN="+srv.URL, "CAPTURE_GH=false", "NPM_TOKEN=npm_never", "NODE_AUTH_TOKEN=npm_never")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Whoever published, maintains, wrote or starred a package is a number, wherever
// their name is, a machine keeps its own, and most versions are left out.
func TestPublicNPMTakesPeopleOut(t *testing.T) {
	testinput.Files(t, ".", "config")
	const packument = `{"_id":"box","_rev":"3-abc","name":"box","dist-tags":{"latest":"1.3.0"},
		"readme":"# box, by Ada L","homepage":"https://github.com/ada-l/box","users":{"ada-l":true,"bo.b":true},
		"maintainers":[{"name":"ada-l","email":"ada@example.org"}],"author":{"name":"Ada L","email":"ada@example.org","url":"https://ada.example.org"},
		"time":{"created":"2026-01-01T00:00:00.000Z","modified":"2026-01-02T00:00:00.000Z","1.0.0":"a","1.1.0":"b","1.2.0":"c","1.3.0":"d"},
		"versions":{
			"1.0.0":{"name":"box","version":"1.0.0","_npmUser":{"name":"ada-l","email":"ada@example.org"},"scripts":{"x":"y"}},
			"1.1.0":{"name":"box","version":"1.1.0","deprecated":"ask ada-l"},
			"1.2.0":{"name":"box","version":"1.2.0"},
			"1.3.0":{"name":"box","version":"1.3.0","_npmUser":{"name":"GitHub Actions","email":"npm-oidc-no-reply@github.com"},"author":"Bob Q <bob@example.org>"}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Github-Api-Version") != "" {
			t.Errorf("sent %v", r.Header)
		}
		w.Header().Set("Set-Cookie", "__cf_bm=x")
		_, _ = fmt.Fprint(w, packument)
	}))
	defer srv.Close()
	dir := t.TempDir()
	if out, err := askNPM(t, srv, dir, "note: a question", "accept: application/json", "/box"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "captures", npmRun, "002-*.json"))
	if len(files) != 1 {
		t.Fatalf("saved %v", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, not := range []string{"ada", "bob", "bo.b", "__cf_bm", `"1.2.0"`, `"scripts": {`} {
		if strings.Contains(strings.ToLower(string(b)), not) {
			t.Errorf("%s is in %s", not, b)
		}
	}
	for _, want := range []string{`"name": "<user 3>"`, `"deprecated": "ask <user 3>"`, `"name": "GitHub Actions"`, `"npm-oidc-no-reply@github.com"`, `"versions_count": 4`, `"reduced"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
}

// It stops when it is limited or blocked, and at 80 requests, and it sends
// nothing but paths and conditions.
func TestPublicNPMStops(t *testing.T) {
	testinput.Files(t, ".", "config")
	for _, c := range []struct {
		name         string
		status       int
		header, body string
		before, sent int
		steps        []string
	}{
		{"limited", http.StatusTooManyRequests, "", `{}`, 0, 1, []string{"/box", "/box"}},
		{"told to wait", http.StatusOK, "Retry-After", `{}`, 0, 1, []string{"/box", "/box"}},
		{"blocked", http.StatusForbidden, "", `error code: 1015`, 0, 1, []string{"api:/versions/box/last-week", "/box"}},
		{"80 sent already", http.StatusOK, "", `{}`, 80, 0, []string{"/box"}},
		{"a credential", http.StatusOK, "", `{}`, 0, 0, []string{"header: Authorization: Bearer x", "/box"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			sent := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				sent++
				if c.header != "" {
					w.Header().Set(c.header, "60")
				}
				w.WriteHeader(c.status)
				_, _ = fmt.Fprint(w, c.body)
			}))
			defer srv.Close()
			dir := t.TempDir()
			saved := filepath.Join(dir, "captures", npmRun)
			if err := os.MkdirAll(saved, 0o750); err != nil {
				t.Fatal(err)
			}
			for i := range c.before {
				if err := os.WriteFile(filepath.Join(saved, fmt.Sprintf("%03d-anon-GET-x.json", i+1)), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := askNPM(t, srv, dir, c.steps...); err == nil || sent != c.sent {
				t.Errorf("sent %d, want %d, and err %v\n%s", sent, c.sent, err, out)
			}
		})
	}
}

// What is kept of npm was asked by nobody, names nobody, and is no recording, so
// the replay never counts it.
func TestPublicNPMEvidence(t *testing.T) {
	root := filepath.Join("..", "..")
	dirs, err := filepath.Glob(filepath.Join(root, "captures", "*-npm-public"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("the evidence is %v: %v", dirs, err)
	}
	testinput.Files(t, dirs[0])
	files, _ := filepath.Glob(filepath.Join(dirs[0], "*.json"))
	sent := 0
	for _, f := range files {
		if checkNPMFile(t, f) {
			sent++
		}
	}
	if sent == 0 || sent > 80 {
		t.Errorf("%d requests", sent)
	}
	if made, _ := filepath.Glob(filepath.Join(root, "recordings", "*npm-public*")); len(made) > 0 {
		t.Errorf("it was made into %v", made)
	}
}

// checkNPMFile checks one file, and says whether it is a request.
func checkNPMFile(t *testing.T, f string) bool {
	t.Helper()
	b, err := os.ReadFile(f) //nolint:gosec // G304: the repository's own files
	if err != nil {
		t.Fatal(err)
	}
	if s := secret.FindString(strings.ReplaceAll(string(b), "npm-oidc-no-reply@github.com", "")); s != "" {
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
	ours := strings.HasPrefix(x.Request.URL, "https://registry.npmjs.org/") || strings.HasPrefix(x.Request.URL, "https://api.npmjs.org/")
	if x.Persona != "anon" || x.Reduced == "" || x.Request.Method != http.MethodGet || !ours {
		t.Errorf("%s: not an anonymous GET of npm's, reduced", f)
	}
	for _, h := range x.Request.Headers {
		if h[0] == "authorization" {
			t.Errorf("%s: sent a credential", f)
		}
	}
	eachNPMPerson(x.Response.Body, func(name string) {
		switch name {
		case "GitHub Actions", "npm", "npm-robot", "npm-cli-ops", "npm-support", "npmjs-security", "types": // public-npm.jq's robots
		default:
			if !person.MatchString(name) {
				t.Errorf("%s names %s", f, name)
			}
		}
	})
	return true
}

// eachNPMPerson finds the accounts in npm's shapes: one beside its address.
func eachNPMPerson(v any, f func(name string)) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			eachNPMPerson(e, f)
		}
	case map[string]any:
		if _, ok := v["email"]; ok {
			for _, key := range []string{"name", "username"} {
				if name, ok := v[key].(string); ok {
					f(name)
				}
			}
		}
		for _, e := range v {
			eachNPMPerson(e, f)
		}
	}
}
