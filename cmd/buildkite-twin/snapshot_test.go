package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command/commandtest"
)

// TestSnapshots: builds that a rule runs, webhooks owed and one that failed, and a rate limit
// half spent go on the same from each restore.
func TestSnapshots(t *testing.T) {
	t.Parallel()
	commandtest.GoesOn(t, busy)
}

func busy(t *testing.T) commandtest.Story { //nolint:funlen // one story
	t.Helper()
	const (
		owen   = "Bearer " + world.OwenToken
		acme   = "/v2/organizations/" + world.Org
		builds = acme + "/pipelines/web/builds"
		commit = `{"commit":"HEAD","branch":"main","message":"More"}`
	)
	type build struct {
		Number int `json:"number"`
		Jobs   []struct {
			LogURL string `json:"raw_log_url"`
		} `json:"jobs"`
	}
	create := func(c *commandtest.Consumer) (b build) {
		if err := json.Unmarshal([]byte(c.Must(0, http.MethodPost, builds, owen, commit).Body), &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	control := func(c *commandtest.Consumer, path, body string) {
		c.Must(0, http.MethodPost, "/__control/"+path, "", body)
	}
	var log, number string // of a build that is running
	return commandtest.Story{
		Start: func(t *testing.T, args ...string) []string {
			t.Helper()
			return []string{serveCommand(t, append(args, "--api-url", "https://bk.test")...).url}
		},
		Seed: func(*commandtest.Consumer) []string {
			return []string{"--seed-file", exampleWorld, "--clock-run=false"}
		},
		Modules: twin.Modules(),
		SetUp: func(c *commandtest.Consumer) {
			c.Must(0, http.MethodPost, acme+"/services", owen, `{"provider":"webhook","settings":{"url":"`+c.Hook+`","token":"t","events":["ping","build.scheduled","build.running","build.finished","job.started","job.finished"]}}`)
			c.Fails = true
			control(c, "webhooks/deliver", "")
			c.Fails = false
			control(c, "runners", `{"times":30,"start_after":2,"run_for":60,"outcome":{"exit_status":0,"log":"fine\n","artifacts":[{"path":"a.txt","mime_type":"text/plain","content":"a"}]}}`)
			b := create(c)
			number = fmt.Sprint(builds, "/", b.Number)
			for _, j := range b.Jobs {
				if j.LogURL != "" {
					log = c.PathOf(j.LogURL)
				}
			}
			control(c, "clock", `{"advance":"20s"}`)
		},
		Then: []func(c *commandtest.Consumer){
			func(c *commandtest.Consumer) { // the rule's jobs end
				control(c, "webhooks/deliver", `{"max":2}`)
				control(c, "clock", `{"advance":"90s"}`)
				c.Must(0, http.MethodGet, log, owen, "")
				create(c)
				var artifacts []struct {
					DownloadURL string `json:"download_url"`
				}
				if err := json.Unmarshal([]byte(c.Must(0, http.MethodGet, number+"/artifacts", owen, "").Body), &artifacts); err != nil || len(artifacts) == 0 {
					t.Fatal(len(artifacts), err)
				}
				signed := c.Ask(0, http.MethodGet, c.PathOf(artifacts[0].DownloadURL), owen, "").Header.Get("Location")
				if got := c.Must(0, http.MethodGet, c.PathOf(signed), "", ""); got.Body != "a" {
					t.Error(got)
				}
				control(c, "clock", `{"advance":"2h"}`)
				control(c, "webhooks/deliver", "")
				c.Must(0, http.MethodGet, "/v2/builds?per_page=100", owen, "")
				c.Must(0, http.MethodGet, "/__control/runners", "", "")
				c.Must(0, http.MethodGet, "/__control/webhooks", "", "")
				c.Must(0, http.MethodGet, "/__control/status", "", "")
			},
			func(c *commandtest.Consumer) { // the limit is reached
				for range 50 {
					c.Ask(0, http.MethodGet, "/v2/user", owen, "")
				}
				c.Must(0, http.MethodGet, "/__control/status", "", "")
			},
			func(c *commandtest.Consumer) { // a month goes by, with nobody told
				create(c)
				control(c, "clock", `{"advance":"800h"}`)
				c.Must(0, http.MethodGet, builds, owen, "")
				c.Must(0, http.MethodGet, "/__control/webhooks", "", "")
			},
		},
	}
}
