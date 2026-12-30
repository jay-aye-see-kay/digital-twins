package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command/commandtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

// publish publishes a version as npm's client does.
func publish(t *testing.T, c *commandtest.Consumer, version string) commandtest.Answer {
	t.Helper()
	packed, err := npmpack.Package{Name: world.Web, Version: version}.Pack("http://client.test")
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"_id": world.Web, "name": world.Web, "dist-tags": map[string]any{"latest": version}, "versions": map[string]any{version: packed.Manifest}, "access": nil,
		"_attachments": map[string]any{world.Web + "-" + version + ".tgz": map[string]any{
			"content_type": "application/octet-stream", "data": base64.StdEncoding.EncodeToString(packed.Tarball), "length": len(packed.Tarball),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c.Ask(0, http.MethodPut, "/"+strings.ReplaceAll(world.Web, "/", "%2f"), ci, string(body))
}

const ci = "Bearer " + world.CIToken

// TestSnapshots: a registry with a version that was just published and downloads of today, which
// are yet to be shown, goes on the same from each restore.
func TestSnapshots(t *testing.T) {
	t.Parallel()
	commandtest.GoesOn(t, busy)
}

func busy(t *testing.T) commandtest.Story {
	t.Helper()
	const (
		tarball = "/" + world.Web + "/-/web-"
		week    = "/downloads/range/last-week/" + world.Web
	)
	day := func(c *commandtest.Consumer) {
		c.Must(0, http.MethodPost, "/__control/clock", "", `{"advance":"24h"}`)
		c.Must(1, http.MethodGet, week, "", "")
	}
	return commandtest.Story{
		Start: func(t *testing.T, args ...string) []string {
			t.Helper()
			s := serveCommand(t, append(args, "--registry-url", "https://npm.test")...)
			return []string{s.registry, s.downloads}
		},
		Seed:    func(*commandtest.Consumer) []string { return []string{"--seed-file", exampleWorld} },
		Modules: twin.Modules(nil),
		SetUp: func(c *commandtest.Consumer) {
			if got := publish(t, c, "2.3.0"); got.Status != http.StatusOK {
				t.Fatal(got)
			}
			c.Must(0, http.MethodGet, tarball+"2.3.0.tgz", "", "")
			c.Must(0, http.MethodPost, "/__control/clock", "", `{"advance":"90s"}`)
		},
		Then: []func(c *commandtest.Consumer){
			func(c *commandtest.Consumer) { // the same version again, and the next
				publish(t, c, "2.3.0")
				publish(t, c, "2.4.0")
				c.Must(0, http.MethodGet, tarball+"2.3.0.tgz", "", "")
				c.Must(0, http.MethodGet, tarball+"2.4.0.tgz", "", "")
				c.Must(0, http.MethodGet, "/"+world.Web, "", "")
				day(c)
				day(c)
				c.Must(0, http.MethodGet, "/__control/status", "", "")
			},
			func(c *commandtest.Consumer) { // without them
				c.Must(0, http.MethodGet, "/"+world.Web+"/latest", "", "")
				c.Ask(0, http.MethodGet, tarball+"2.4.0.tgz", "", "")
				day(c)
			},
			func(c *commandtest.Consumer) { // and another in the place of that one
				publish(t, c, "3.0.0")
				c.Must(0, http.MethodGet, "/"+world.Web+"/latest", "", "")
				c.Must(0, http.MethodPost, "/__control/clock", "", `{"advance":"2400h"}`)
				publish(t, c, "3.0.1") // by a token that has ended
			},
		},
	}
}
