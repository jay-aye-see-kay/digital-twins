package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestPayloadBuildersAreWebhookEvents: a builder is for an event Apps can get.
func TestPayloadBuildersAreWebhookEvents(t *testing.T) {
	t.Parallel()
	known := map[string]bool{}
	for _, e := range orgdomain.WebhookEvents() {
		known[e.Name] = true
	}
	for name := range payloadBuilders() {
		if !known[name] {
			t.Errorf("a payload builder for %q, which isn't in orgdomain.WebhookEvents", name)
		}
	}
}

// TestPayloadEnvelope is the frame around an event about a repository, which no
// family uses until card 184: the repository and organisation fit GitHub's
// schemas, and are what a GET with the installation's token answers.
func TestPayloadEnvelope(t *testing.T) { //nolint:funlen // one payload, part by part
	t.Parallel()
	f, apps := newAppReviewer(t)
	token := apps.Token(world.Reviewer, world.Org, apptest.Ask{}).Token

	const origin = "http://twin.test" // where f's requests go
	var o *obj
	var in orgproj.Installation
	err := f.tw.Exclusive(func() error {
		ctx := t.Context()
		var err error
		if in, err = f.tw.Reader().AppInstallationOn(ctx, world.Reviewer, world.Org); err != nil {
			return err //nolint:wrapcheck // a test
		}
		c, err := f.tw.Reader().InstallationCredential(ctx, in.ID)
		if err != nil {
			return err //nolint:wrapcheck // a test
		}
		repo, err := f.tw.Reader().RepoID(ctx, world.RepoLedger)
		if err != nil {
			return err //nolint:wrapcheck // a test
		}
		p := webhook.Payload{Event: "test", Action: "made", Sender: world.Alice, Credential: c, Installation: &in, Repo: repo}
		x := &exchange{version: Version20221128, api: origin, viewer: c.Viewer, cred: c}
		s := &service{reader: f.tw.Reader(), pulls: f.tw.Pulls()}
		o, err = s.payload(orgproj.WithCredential(ctx, c), x, p, func(context.Context, *service, *exchange, webhook.Payload) (*obj, error) {
			return newObj().set("test", 1), nil
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"action", "test", "repository", "organization", "sender", "installation"}; !reflect.DeepEqual(o.keys, want) {
		t.Errorf("members %q, want %q", o.keys, want)
	}
	v := webhooktest.Load(t)
	part := func(key, schema string) map[string]any {
		t.Helper()
		body, err := json.Marshal(o.vals[key])
		if err != nil {
			t.Fatal(err)
		}
		if schema != "" {
			for _, problem := range v.Schema(schema, body) {
				t.Errorf("%s: %s", key, problem)
			}
		}
		var out map[string]any
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	list, _ := f.send(http.MethodGet, "token:"+token, "/installation/repositories", "").object(t)["repositories"].([]any)
	if len(list) != 1 {
		t.Fatalf("the installation's repositories: %v", list)
	}
	rest, _ := list[0].(map[string]any)
	delete(rest, "permissions")
	repo := part("repository", "repository-webhooks")
	if !reflect.DeepEqual(repo, rest) {
		t.Errorf("repository\n%v\nwant REST's\n%v", repo, rest)
	}
	part("organization", "organization-simple-webhooks")
	part("sender", "simple-user")
	if got, want := part("installation", ""), map[string]any{"id": float64(in.ID), "node_id": ids.InstallationNode(in.ID)}; !reflect.DeepEqual(got, want) {
		t.Errorf("installation %v, want %v", got, want)
	}
}

// TestHarnessSendsNoWebhook: an event with nobody behind it is withheld, saying
// so.
func TestHarnessSendsNoWebhook(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	err := f.tw.Exclusive(func() error {
		_, withheld, err := NewPayloads("http://twin.test").Render(t.Context(), webhook.World{Orgs: f.tw.Reader(), Pulls: f.tw.Pulls(), Packages: f.tw.Packages()},
			webhook.Payload{Event: "ping", Sender: "twin"})
		if withheld != "a webhook whose sender is twin, who has no account" {
			t.Errorf("withheld %q", withheld)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestInstallationReadsItsOwnReach: an App on two organisations reads, for one
// installation's payload, only what that installation covers, though its bot
// reaches both.
func TestInstallationReadsItsOwnReach(t *testing.T) {
	t.Parallel()
	clk, err := clock.NewStep(time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var seed bytes.Buffer
	for _, line := range []string{
		`"alice","type":"user_created","payload":{"login":"alice"}`,
		`"alice","type":"org_created","payload":{"login":"one"}`,
		`"alice","type":"org_created","payload":{"login":"two"}`,
		`"alice","type":"repo_created","payload":{"owner":"one","name":"a","visibility":"private"}`,
		`"alice","type":"repo_created","payload":{"owner":"two","name":"b","visibility":"private"}`,
		`"alice","type":"app_registered","payload":{"slug":"both","name":"Both","owner":"one","public":true,"permissions":{"metadata":"read"},"webhook":{"url":"http://127.0.0.1:1/","content_type":"json"}}`,
		`"alice","type":"app_installed","payload":{"app":"both","org":"one","repository_selection":"all","permissions":{"metadata":"read"}}`,
		`"alice","type":"app_installed","payload":{"app":"both","org":"two","repository_selection":"all","permissions":{"metadata":"read"}}`,
	} {
		seed.WriteString(`{"at":"2026-01-01T00:00:00Z","actor":` + line + "}\n")
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: &seed, Webhooks: webhooktest.Checked(t, NewPayloads("http://twin.test"))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	err = tw.Exclusive(func() error {
		r := tw.Reader()
		for org, want := range map[string][2]bool{"one": {true, false}, "two": {false, true}} {
			in, err := r.AppInstallationOn(t.Context(), "both", org)
			if err != nil {
				return err //nolint:wrapcheck // a test
			}
			c, err := r.InstallationCredential(t.Context(), in.ID)
			if err != nil {
				return err //nolint:wrapcheck // a test
			}
			for i, repo := range []string{"one/a", "two/b"} {
				_, err := r.Repo(orgproj.WithCredential(t.Context(), c), c.Viewer, repo)
				if (err == nil) != want[i] {
					t.Errorf("as %s's installation, %s: %v", org, repo, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestEveryTestsPayloadsAreChecked: no test makes a renderer outside
// webhooktest.Checked, so every payload a test renders is checked against
// GitHub's schema. (This file's Render of a ping that is withheld is the one
// exception.)
func TestEveryTestsPayloadsAreChecked(t *testing.T) {
	t.Parallel()
	unchecked := regexp.MustCompile(`(webhooktest\.Checked\([^()]*, )?\b(rest\.)?NewPayloads\(`)
	root := os.DirFS(filepath.Join("..", "..", ".."))
	seen := 0
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != "." && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") || path == "internal/github/rest/payloads_test.go" {
			return nil
		}
		data, err := fs.ReadFile(root, path)
		if err != nil {
			return err //nolint:wrapcheck // a test
		}
		for _, m := range unchecked.FindAllString(string(data), -1) {
			seen++
			if !strings.HasPrefix(m, "webhooktest.Checked(") {
				t.Errorf("%s renders webhook payloads unchecked: wrap rest.NewPayloads in webhooktest.Checked", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Error("found no test that renders webhook payloads: has NewPayloads been renamed?")
	}
}
