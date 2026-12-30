package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// bkModule pins Buildkite's own command line, bk: its version and the checksums of all that
// it is made of. It is a module of its own, so that nothing of bk's is in the twins'
// (docs/tools-and-shipping.md).
const bkModule = "testdata/bk"

// closed is a proxy that nothing listens on: what bk asks of anybody but the twin fails.
const closed = "http://127.0.0.1:1/"

// buildBK builds the bk that is pinned. Where its modules aren't on the machine and can't be
// fetched the test is skipped, or fails if TWIN_GH_REQUIRED is set, as for every tool.
func buildBK(t *testing.T) string {
	t.Helper()
	testinput.Files(t, filepath.Join(bkModule, "go.mod"), filepath.Join(bkModule, "go.sum"))
	bin := filepath.Join(t.TempDir(), "bk")
	for _, args := range [][]string{{"mod", "download", "github.com/buildkite/cli/v3"}, {"build", "-o", bin, "github.com/buildkite/cli/v3"}} {
		cmd := exec.CommandContext(t.Context(), "go", args...) //nolint:gosec // G204: the pinned module
		cmd.Dir = bkModule
		if out, err := cmd.CombinedOutput(); err != nil {
			if os.Getenv("TWIN_GH_REQUIRED") != "" {
				t.Fatalf("go %v: %v\n%s", args, err, out)
			}
			t.Skipf("go %v: %v\n%s (set TWIN_GH_REQUIRED to fail instead)", args, err, out)
		}
	}
	return bin
}

// bk is bk as one user has it, asking the twin through a proxy that notes what it is
// answered.
type bk struct {
	t        *testing.T
	bin, dir string
	env      []string

	mu      sync.Mutex
	refused []string // what the last command was refused, in the order it asked
	asked   int
}

func newBK(t *testing.T, s serving, token string) *bk {
	t.Helper()
	b := &bk{t: t, bin: buildBK(t), dir: t.TempDir()}
	to, err := url.Parse(s.url)
	if err != nil {
		t.Fatal(err)
	}
	proxy := &httputil.ReverseProxy{ // it keeps the Host, so the addresses in answers lead through it
		Rewrite:        func(r *httputil.ProxyRequest) { r.Out.URL.Scheme, r.Out.URL.Host = to.Scheme, to.Host },
		ModifyResponse: b.note,
	}
	at := httptest.NewServer(proxy)
	t.Cleanup(at.Close)
	home := t.TempDir()
	b.env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "TMPDIR=" + home,
		"BUILDKITE_REST_API_ENDPOINT=" + at.URL, "BUILDKITE_GRAPHQL_ENDPOINT=" + at.URL + "/v1",
		"BUILDKITE_API_TOKEN=" + token, "BUILDKITE_ORGANIZATION_SLUG=" + world.Org,
		"BUILDKITE_NO_KEYRING=1", "BUILDKITE_NO_INPUT=1", "BUILDKITE_NO_PAGER=1", "BK_TELEMETRY=false", "NO_COLOR=1", "TERM=dumb",
		"HTTP_PROXY=" + closed, "HTTPS_PROXY=" + closed, "NO_PROXY=127.0.0.1",
	}
	return b
}

// note keeps what an answer refuses.
func (b *bk) note(resp *http.Response) error {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err //nolint:wrapcheck // the proxy's to report
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked++
	if resp.StatusCode < http.StatusBadRequest {
		return nil
	}
	var refusal twinsRefusal
	_ = json.Unmarshal(body, &refusal) // what isn't JSON is told as it is
	why := fmt.Sprintf("%d %s %s, %s", resp.StatusCode, resp.Request.Method, resp.Request.URL.Path, body)
	switch {
	case resp.Request.URL.Path == "/v1":
		why = "GraphQL"
	case resp.StatusCode == http.StatusNotImplemented:
		why = strings.TrimSuffix(refusal.Operation+", "+strings.TrimPrefix(strings.TrimPrefix(refusal.Message, "not implemented"), ": "), ", ")
	}
	if !slices.Contains(b.refused, why) {
		b.refused = append(b.refused, why)
	}
	return nil
}

// run runs a command, and says what it printed and what came of it: it works, or it was
// refused something.
func (b *bk) run(args ...string) (stdout, outcome string) {
	b.t.Helper()
	b.mu.Lock()
	b.refused, b.asked = nil, 0
	b.mu.Unlock()
	cmd := exec.CommandContext(b.t.Context(), b.bin, args...) //nolint:gosec // G204: the pinned bk, against the test's own twin
	cmd.Dir, cmd.Env = b.dir, b.env
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case err == nil && b.asked > 0 && len(b.refused) == 0:
		return out.String(), "works"
	case err != nil && len(b.refused) > 0:
		return out.String(), "refused " + strings.Join(b.refused, "; ")
	}
	return out.String(), fmt.Sprintf("%v after %d requests, refused %q, saying %s", err, b.asked, b.refused, errs.String())
}

// works runs a command that has to work, and reads what it printed as JSON.
func works[T any](b *bk, args ...string) T {
	b.t.Helper()
	out, outcome := b.run(args...)
	var v T
	if err := json.Unmarshal([]byte(out), &v); err != nil || outcome != "works" {
		b.t.Fatalf("bk %s: %s, %v\n%s", strings.Join(args, " "), outcome, err, out)
	}
	return v
}

// uuid is what differs from one command's line to another's.
var uuid = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// TestBK runs bk's commands, at the version pinned, against the command with the example
// world, and holds what came of each against testdata/bk.txt: it works, or it is refused by
// name an endpoint that the twin doesn't serve. Run it with TWIN_BK_UPDATE=1 after an
// upgrade, or an operation more, and read what changed.
func TestBK(t *testing.T) { //nolint:funlen // a list
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-run=false")
	s.unlimited()
	s.tell("owen@acme.test", builddomain.AgentConnected{Organization: "acme", Name: "ci-1", Cluster: "Default cluster", Tags: []string{"os=linux"}})
	s.harness(http.MethodPost, "runners", `{"name":":book: Docs","run_for":0,"outcome":{"exit_status":0,"log":"--- Docs\nok\n","artifacts":[{"path":"site/index.html","mime_type":"text/html","content":"<h1>Docs</h1>"}]}}`)
	b := newBK(t, s, world.OwenToken)
	type named struct {
		ID, State string
		Jobs      []struct{ ID, State string }
	}

	cluster := works[[]named](b, "cluster", "list")[0].ID
	queue := works[[]named](b, "queue", "list", cluster)[0].ID
	agent := works[[]named](b, "agent", "list")[0].ID
	jobs := func(pipeline, build string) []struct{ ID, State string } {
		return works[named](b, "api", "pipelines/"+pipeline+"/builds/"+build).Jobs
	}

	var lines []string
	say := func(args ...string) string {
		t.Helper()
		out, outcome := b.run(args...)
		for i, arg := range args {
			if strings.ContainsAny(arg, " <{") {
				args[i] = "'" + arg + "'"
			}
		}
		if outcome != "works" && !strings.HasPrefix(outcome, "refused ") || strings.Contains(outcome, "refused 4") {
			t.Errorf("bk %s: %s", strings.Join(args, " "), outcome)
		}
		lines = append(lines, uuid.ReplaceAllString("bk "+strings.Join(args, " ")+": "+outcome, "<id>"))
		return out
	}
	for _, line := range []string{
		"auth status", "whoami",
		"pipeline list", "pipeline view web", "pipeline copy web -t web-two --yes",
		"pipeline create Nightly -r git@github.com:acme/api.git -d Nightly --cluster-uuid " + cluster,
		"cluster list", "cluster view " + cluster, "cluster create --name Other", "cluster update " + cluster + " --name Other", "cluster delete " + cluster + " --yes",
		"queue list " + cluster, "queue view " + cluster + " " + queue, "queue create " + cluster + " --key gpu", "queue pause " + cluster + " " + queue + " --note Moving",
		"queue resume " + cluster + " " + queue, "queue update " + cluster + " " + queue + " --description Main", "queue recommendations " + cluster,
		"agent list", "agent view " + agent, "agent pause " + agent + " --note Moving", "agent resume " + agent, "agent stop " + agent + " --yes",
		"build create -p docs -b main -c HEAD -m Docs --yes", "build create -p docs -b main -c HEAD -m Docs --yes -a bob@acme.test -e A=1 -M k=v",
		"build list", "build list -p docs --state passed --branch main --meta-data k=v", "build list --creator bob@acme.test", "build list -p docs --summary",
		"build view 3 -p docs", "build view 3 -p docs --summary", "build watch 3 -p docs", "build download 3 -p docs",
		"build rebuild 3 -p docs", "build cancel 7 -p api --yes", "build retry-failed-jobs acme/web/2 --yes", "build compare 2 --baseline 1 -p web",
		"build annotations acme/web/1", "build step-uploads acme/web/1", "build failed-tests acme/web/2",
		"artifacts list 3 -p docs", "artifacts download -b 3 -p docs",
		"job list -p docs --build 3", "job list --state running", "job list --queue default", "job log " + jobs("docs", "2")[0].ID, "job environment " + jobs("docs", "2")[0].ID,
		"job retry " + jobs("api", "2")[0].ID, "job reprioritize " + jobs("api", "7")[0].ID + " 5", "job cancel " + jobs("api", "6")[0].ID + " --yes",
		"job unblock " + jobs("release", "1")[1].ID, "job flaky-tests " + jobs("api", "2")[0].ID, "job ssh " + jobs("api", "6")[0].ID, "job vnc " + jobs("api", "6")[0].ID,
		"maintainer list " + cluster, "secret list --cluster-uuid " + cluster, "team list", "cache registry list " + cluster, "repository-connection list",
		"user invite someone@acme.test", "api pipelines/web", "api -X PUT pipelines/docs/builds/3/rebuild", "api --analytics suites",
	} {
		say(strings.Fields(line)...)
	}

	// What they print and write is what the build had.
	docs := jobs("docs", "3")[0].ID
	if got := say("job", "log", docs, "--tail", "3"); got != "ok\n" {
		t.Errorf("the log's end is %q", got)
	}
	for pattern, want := range map[string]string{"build-*/artifact-*-index.html": "<h1>Docs</h1>", "build-*/" + docs: "--- Docs\nok\n"} {
		files, err := filepath.Glob(filepath.Join(b.dir, pattern))
		if err != nil || len(files) != 1 {
			t.Errorf("%s: %q, %v", pattern, files, err)
			continue
		}
		if got, err := os.ReadFile(files[0]); err != nil || string(got) != want {
			t.Errorf("%s has %q, %v", files[0], got, err)
		}
	}

	pin, err := os.ReadFile(filepath.Join(bkModule, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	const file = "testdata/bk.txt"
	version := regexp.MustCompile(`buildkite/cli/v3 (v\S+)`).FindStringSubmatch(string(pin))
	got := "# What bk " + version[1] + " is answered with. Made by TestBK with TWIN_BK_UPDATE=1.\n" + strings.Join(lines, "\n") + "\n"
	if os.Getenv("TWIN_BK_UPDATE") != "" {
		if err := os.WriteFile(file, []byte(got), 0o600); err != nil { //nolint:gosec // G703: a file of this package's
			t.Fatal(err)
		}
	}
	if want, err := os.ReadFile(file); err != nil || string(want) != got {
		t.Errorf("%s isn't what bk is answered (%v), which is\n%s", file, err, got)
	}
}
