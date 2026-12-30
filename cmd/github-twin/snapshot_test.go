package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command/commandtest"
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
	control := func(c *commandtest.Consumer, path, body string) {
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

			var installed struct{ ID int64 }
			if err := json.Unmarshal([]byte(c.Must(api, http.MethodGet, ledger+"/installation", jwt(c), "").Body), &installed); err != nil {
				t.Fatal(err)
			}
			installation = installed.ID
			control(c, "events", `{"actor":"alice","type":"token_issued","payload":{"token":"packager","login":"alice","scopes":["repo","write:packages"]}}`)
			var signedIn struct{ Token string }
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
