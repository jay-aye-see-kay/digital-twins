package main

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/blob/blobtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command/commandtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const onPush = `on: push
jobs:
  test:
    runs-on: ubuntu-latest
    steps: [{run: make test}]
`

// TestSnapshots: a job that a rule runs, webhooks owed and one that failed, a fault rule half
// used, a budget half spent, an image half pushed and repositories that git has asked for go on
// the same from each restore, and so do the tokens, the links and the requests' IDs.
func TestSnapshots(t *testing.T) {
	t.Parallel()
	commandtest.GoesOn(t, busy)
}

func busy(t *testing.T) commandtest.Story { //nolint:funlen // one story
	t.Helper()
	const (
		ledger  = "/repos/" + world.RepoLedger
		uploads = "/v2/alice/web/blobs/uploads/"
		api     = 0
		images  = 1
	)
	alice := "Bearer " + world.Token(world.Alice)
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:packager"))
	var (
		upload, pusher string // the image's, and who pushes it
		installation   int64
	)
	control := func(c *commandtest.Consumer, path string, body []eventlog.Draft) {
		c.Must(api, http.MethodPost, "/__control/"+path, "", body)
	}
	read := func(c *commandtest.Consumer, path string, into any) {
		if err := json.Unmarshal([]byte(c.Must(api, http.MethodGet, path, alice, "").Body), into); err != nil {
			t.Fatal(err)
		}
	}
	// jwt is the App's, at the twin's own time.
	jwt := func(c *commandtest.Consumer) string {
		var clock struct{ Now time.Time }
		read(c, "/__control/clock", &clock)
		token, err := auth.SignJWT(appkey.For(world.Reviewer), world.WriterClientID(world.Reviewer), clock.Now, clock.Now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + token
	}
	put := func(c *commandtest.Consumer, repo, path, content string) {
		c.Must(api, http.MethodPut, repo+"/contents/"+path, alice, fmt.Sprintf(`{"message":"Add %s","content":%q}`, path, base64.StdEncoding.EncodeToString([]byte(content))))
	}
	refs := func(c *commandtest.Consumer, repo string) {
		c.Must(api, http.MethodGet, "/"+repo+".git/info/refs?service=git-upload-pack", basic, "")
	}
	made := func(c *commandtest.Consumer, name, content string) {
		c.Must(api, http.MethodPost, "/user/repos", alice, fmt.Sprintf(`{"name":%q,"auto_init":true}`, name))
		put(c, "/repos/alice/"+name, "notes.md", content)
		refs(c, "alice/"+name)
	}
	return commandtest.Story{
		Start: func(t *testing.T, args ...string) []string {
			t.Helper()
			at, _, stop := runOrigins(t, append(args, "--api-url", "https://gh.test", "--container-addr", "127.0.0.1:0", "--container-url", "https://ghcr.test")...)
			t.Cleanup(func() {
				if err := stop(); err != nil {
					t.Error(err)
				}
			})
			return []string{"http://" + at.api, "http://" + at.container}
		},
		Seed:    func(c *commandtest.Consumer) []string { return []string{"--seed-file", reviewerSeed(t, c.Hook)} },
		Modules: domains.Modules(),
		SetUp: func(c *commandtest.Consumer) {
			control(c, "faults", `{"method":"GET","path":"/zen","after":1,"times":2,"effect":"bad_gateway"}`)
			c.Must(api, http.MethodGet, "/zen", alice, "")
			control(c, "runners", `{"times":2,"start_after":5,"run_for":60,"outcome":{"conclusion":"success","log":"fine\n"}}`)
			put(c, ledger, ".github/workflows/ci.yml", onPush)
			c.Must(api, http.MethodPost, ledger+"/issues/1/comments", alice, `{"body":"Ready?"}`)
			c.Fails = true
			control(c, "webhooks/deliver", `{"max":1}`)
			c.Fails = false
			control(c, "clock", `{"advance":"20s"}`)

			var installed struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal([]byte(c.Must(api, http.MethodGet, ledger+"/installation", jwt(c), "").Body), &installed); err != nil {
				t.Fatal(err)
			}
			installation = installed.ID
			control(c, "events", []eventlog.Draft{eventlog.By("alice", orgdomain.TokenIssued{Token: "packager", Login: "alice", Scopes: []string{"repo", "write:packages"}})})
			var signedIn struct {
				Token string `json:"token"`
			}
			if err := json.Unmarshal([]byte(c.Must(images, http.MethodGet, "/token?service=ghcr.io&scope=repository:alice/web:pull,push", basic, "").Body), &signedIn); err != nil {
				t.Fatal(err)
			}
			refs(c, world.RepoLedger)
			pusher = "Bearer " + signedIn.Token
			upload = c.PathOf(c.Must(images, http.MethodPost, uploads, pusher, "").Header.Get("Location"))
			c.Must(images, http.MethodPatch, upload, pusher, "half ")
		},
		Then: []func(c *commandtest.Consumer){
			func(c *commandtest.Consumer) { // all of it goes on
				for range 4 {
					c.Ask(api, http.MethodGet, "/zen", alice, "")
				}
				c.Must(images, http.MethodPut, upload+"?digest="+fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("half and half"))), pusher, "and half")
				c.Must(images, http.MethodPost, uploads, pusher, "")
				control(c, "clock", `{"advance":"90s"}`)
				var runs struct {
					WorkflowRuns []struct{ ID int64 } `json:"workflow_runs"`
				}
				read(c, ledger+"/actions/runs", &runs)
				if len(runs.WorkflowRuns) == 0 {
					t.Fatal("no workflow has run")
				}
				var jobs struct {
					Jobs []struct{ ID int64 }
				}
				read(c, fmt.Sprintf("%s/actions/runs/%d/jobs", ledger, runs.WorkflowRuns[0].ID), &jobs)
				log := c.Ask(api, http.MethodGet, fmt.Sprintf("%s/actions/jobs/%d/logs", ledger, jobs.Jobs[0].ID), alice, "").Header.Get("Location")
				if got := c.Must(api, http.MethodGet, c.PathOf(log), "", ""); !strings.Contains(got.Body, "fine") {
					t.Error(got)
				}
				c.Must(api, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", installation), jwt(c), "")
				made(c, "first", "one\n")
				control(c, "webhooks/deliver", "")
				refs(c, world.RepoLedger)
				c.Must(api, http.MethodPost, "/graphql", alice, `{"query":"{viewer{login repositories(first:5){nodes{nameWithOwner}}}}"}`)
				c.Must(api, http.MethodGet, "/users/alice/events", alice, "")
				c.Must(api, http.MethodGet, "/rate_limit", alice, "")
				c.Must(api, http.MethodGet, "/__control/webhooks", "", "")
				c.Must(api, http.MethodGet, "/__control/runners", "", "")
				c.Must(api, http.MethodGet, "/__control/status", "", "")
			},
			func(c *commandtest.Consumer) { // another repository gets the ID of the first
				made(c, "second", "two\n")
				put(c, ledger, "other.md", "other\n")
				refs(c, world.RepoLedger)
				c.Must(images, http.MethodDelete, upload, pusher, "")
				c.Must(images, http.MethodPost, uploads, pusher, "")
				c.Must(api, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", installation), jwt(c), "")
			},
			func(c *commandtest.Consumer) { // a month goes by, and nobody was told
				c.Must(api, http.MethodDelete, "/__control/faults", "", "")
				control(c, "clock", `{"advance":"720h"}`)
				c.Must(api, http.MethodGet, "/zen", alice, "")
				c.Must(api, http.MethodGet, ledger+"/actions/runs", alice, "")
				c.Ask(images, http.MethodPatch, upload, pusher, "more")
				control(c, "webhooks/deliver", "")
			},
		},
	}
}

// asProcess, if set, has the test's own executable be the command.
const asProcess = "GITHUB_TWIN_TEST_AS_PROCESS"

func TestMain(m *testing.M) {
	if os.Getenv(asProcess) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// process runs the command as a process of its own until the test ends, and is where its API and
// its container registry are. A limit is how many KiB of memory of its own it may have, 0 for any.
func process(t *testing.T, limit int, args ...string) (api, images string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := `exec "$0" "$@"`
	if limit > 0 {
		script = fmt.Sprintf("ulimit -d %d; %s", limit, script)
	}
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{"-c", script, self, "--addr", "127.0.0.1:0", "--container-addr", "127.0.0.1:0"}, args...)...) //nolint:gosec // G204: this very program
	cmd.Env = append(os.Environ(), asProcess+"=1")
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) } // so that it leaves nothing
	cmd.WaitDelay = 10 * time.Second
	said, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Wait() }) // the test's context has ended, and it with it
	lines := bufio.NewScanner(said)
	for images == "" {
		if !lines.Scan() {
			t.Fatalf("it ended: %v", lines.Err())
		}
		if _, at, ok := strings.Cut(lines.Text(), "listening on "); ok {
			at, _, _ = strings.Cut(at, " ")
			api, images = cmp.Or(api, at), at
			if api == images {
				images = ""
			}
		}
	}
	go func() { _, _ = io.Copy(io.Discard, said) }()
	return api, images
}

// TestProcessesOfOneSnapshot: four start from one file at once, which none can write, and
// each goes on by itself.
func TestProcessesOfOneSnapshot(t *testing.T) {
	t.Parallel()
	first, _ := process(t, 0, "--seed-file", "../../internal/world/base.jsonl")
	_, base := get(t, first+commandtest.SnapshotPath)
	file := filepath.Join(t.TempDir(), "base.db")
	if err := os.WriteFile(file, []byte(base), 0o400); err != nil {
		t.Fatal(err)
	}
	const issues = "/repos/" + world.RepoAPI + "/issues"
	type issue struct{ Number, ID int }
	created := make([]issue, 4)
	var all sync.WaitGroup
	for i := range created {
		all.Go(func() {
			api, _ := process(t, 0, "--from-snapshot", file)
			request(t, http.MethodPost, api+issues, world.Token(world.Alice), fmt.Sprintf(`{"title":"%d"}`, i), http.StatusCreated, &created[i])
			var is struct{ Title string }
			request(t, http.MethodGet, fmt.Sprintf("%s%s/%d", api, issues, created[i].Number), world.Token(world.Alice), "", http.StatusOK, &is)
			if is.Title != strconv.Itoa(i) {
				t.Errorf("the %dth has issue %q", i, is.Title)
			}
		})
	}
	all.Wait()
	if created[0].ID == 0 || created[1] != created[0] || created[2] != created[0] || created[3] != created[0] {
		t.Errorf("they made %v", created)
	}
}

// TestABlobLargerThanMemory goes in and comes out of a twin whose database is on disk.
func TestABlobLargerThanMemory(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" || testing.Short() {
		t.Skip("only Linux limits what a process may map, and it takes seconds")
	}
	const limit, size = 480 << 10, 640 << 20 // in KiB, and in bytes
	seed := filepath.Join(t.TempDir(), "seed.jsonl")
	if err := os.WriteFile(seed, []byte([]eventlog.Draft{
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.UserCreated{Login: "alice"}},
		eventlog.Draft{Actor: "alice", At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Payload: orgdomain.TokenIssued{Token: "packager", Login: "alice", Scopes: []string{"write:packages"}}},
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	_, images := process(t, limit, "--seed-file", seed, "--db-in-memory=false", "--db-dir", t.TempDir())
	send := func(method, url, auth string, body io.Reader, into io.Writer) http.Header {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, url, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", auth)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close() //nolint:errcheck // it is read whole
		if _, err := io.Copy(into, res.Body); err != nil || res.StatusCode >= http.StatusBadRequest {
			t.Fatalf("%s %s: %s, %v", method, url, res.Status, err)
		}
		return res.Header
	}
	var signedIn struct {
		Token string `json:"token"`
	}
	var answer bytes.Buffer
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:packager"))
	send(http.MethodGet, images+"/token?service=ghcr.io&scope=repository:alice/web:pull,push", basic, nil, &answer)
	if err := json.Unmarshal(answer.Bytes(), &signedIn); err != nil {
		t.Fatal(err)
	}
	bearer, blobs := "Bearer "+signedIn.Token, images+"/v2/alice/web/blobs/"
	digest := blobtest.PatternDigest(t, size).String()
	upload := send(http.MethodPost, blobs+"uploads/", bearer, nil, io.Discard).Get("Location")
	send(http.MethodPut, upload+"?digest="+digest, bearer, blobtest.NewPattern(size), io.Discard)
	want := blobtest.NewPattern(size)
	send(http.MethodGet, blobs+digest, bearer, nil, want) // which takes no others
	if n, err := want.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Errorf("less than all of it came out: %d, %v", n, err)
	}
}

// TestADeliveryOnItsWay: a twin whose clock runs is put back while the App still thinks about a
// webhook. The App is hung up on, and the new world, whose clock runs too, sends it that one
// again and has the one attempt at it.
func TestADeliveryOnItsWay(t *testing.T) {
	t.Parallel()
	guids, hungUp := make(chan string, 10), make(chan struct{})
	var heard atomic.Int32
	app := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // or net/http doesn't see the twin go
		guids <- r.Header.Get("X-Github-Delivery")
		if heard.Add(1) == 1 {
			<-r.Context().Done()
			close(hungUp)
		}
	}))
	defer app.Close()
	addr, _, stop := runInBackground(t, "--seed-file", reviewerSeed(t, app.URL), "--clock-run")
	api := "http://" + addr
	request(t, http.MethodPost, api+"/repos/"+world.RepoLedger+"/issues/1/comments", world.Token(world.Alice), `{"body":"Ready?"}`, http.StatusCreated, nil)
	first := <-guids
	_, base := get(t, api+commandtest.SnapshotPath)
	request(t, http.MethodPut, api+commandtest.SnapshotPath, "", base, http.StatusOK, nil)
	<-hungUp
	if again := <-guids; again != first {
		t.Errorf("it was sent %s, and then %s", first, again)
	}
	request(t, http.MethodPost, api+"/__control/webhooks/wait", "", "", http.StatusOK, nil)
	var all struct {
		Deliveries []struct {
			State string `json:"state"`
		} `json:"deliveries"`
	}
	request(t, http.MethodGet, api+"/__control/webhooks?state=attempted", "", "", http.StatusOK, &all)
	if len(all.Deliveries) != 1 || heard.Load() != 2 {
		t.Errorf("%d attempts, and the App heard %d times", len(all.Deliveries), heard.Load())
	}
	if err := stop(); err != nil {
		t.Error(err)
	}
}
