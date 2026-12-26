package spec_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

// request is one that npm's client sent.
type request struct {
	Command string `json:"command"`
	Method  string `json:"method"`
	URL     string `json:"url"` // with no origin
	Body    any    `json:"body,omitempty"`
}

const sentFile = "testdata/sent.json"

// sent is what the pinned npm sent for each of commands(). TestNPMSends holds it to be so.
func sent(t *testing.T) []request {
	t.Helper()
	var all []request
	if err := json.Unmarshal([]byte(read(t, sentFile)), &all); err != nil {
		t.Fatal(err)
	}
	return all
}

// request holds one of the client's against its endpoint: there is one, it takes the
// query, and the body is as described.
func (c *comparison) request(r request) {
	what := "npm " + r.Command
	at, err := url.Parse(spec.Registry + r.URL)
	if err != nil {
		c.differf("%s: %v", what, err)
		return
	}
	op, _, ok := c.find(r.Method, at)
	if !ok {
		c.differf("%s: no operation for %s %s", what, r.Method, r.URL)
		return
	}
	parameters := c.parameters(op)
	for name := range at.Query() {
		if p, ok := parameters[name]; !ok || p["in"] != "query" {
			c.differf("%s: %s has no parameter %s", what, op.ID, name)
		}
	}
	desc, body := c.api.NPM, node(nil)
	if op.NPM != nil {
		body, _ = op.NPM.Node["requestBody"].(node)
	}
	if op.Ours != nil {
		if b, ok := op.Ours.Node["requestBody"].(node); ok {
			desc, body = c.api.Ours, b
		}
	}
	if (r.Body == nil) != (body == nil) {
		c.differf("%s: sends a body: %t, and %s takes one: %t", what, r.Body != nil, op.ID, body != nil)
		return
	}
	if body == nil {
		return
	}
	schema, _ := spec.Content(body, "application/json")
	for _, d := range desc.Check(schema, r.Body, func(component, name string, v any) {
		if desc == c.api.NPM {
			return
		}
		if object, ok := v.(map[string]any); name == "" && ok && !answered(component) {
			c.objects[component] = append(c.objects[component], object)
		}
		s := c.show(property{component, name})
		s.sent = true
		s.add(v)
	}) {
		c.differf("%s (%s): %s", what, op.ID, d)
	}
	if op.NPM == nil || desc == c.api.NPM {
		return
	}
	// Ours has another body than npm's. Whether that is needed is asked of the whole list.
	theirs, _ := op.NPM.Node["requestBody"].(node)
	schema, _ = spec.Content(theirs, "application/json")
	if theirs == nil || len(c.api.NPM.Check(schema, r.Body, nil)) > 0 {
		c.refused[op.ID] = true
	}
}

// answered is whether a component is of an answer, though the client sends one back: the
// whole packument, when it deprecates. What it sends there is what it was given.
func answered(component string) bool {
	return !slices.Contains([]string{
		"Publish", "SentManifest", "SentDist", "Attachment", "Star", "Owners", "Human", "AccessChange", "PackageNamed", "UserNamed", "TokenRequest", "Login",
	}, component) || component == "Human"
}

// command is a run of npm's client, in a directory with a package of its own.
type command struct {
	args string
	pkg  string // its package.json
}

const (
	web    = `{"name":"web","version":"1.1.0","description":"A site","license":"MIT","keywords":["site"],"bin":{"web":"web.js"}}`
	scoped = `{"name":"@acme/web","version":"1.1.0"}`
	stage  = "1de6f3db-2ed9-4d72-b3dd-8f0e2b474a2f"
	config = "12345678-1234-1234-1234-123456789abc"
)

// commands reach every endpoint that the client has a command for, but for signing in,
// which asks a person, and audits and signatures, which need an installed project.
func commands() []command {
	var out []command
	for _, args := range []string{
		"ping", "whoami", "logout",
		"view web", "view @acme/web@1.0.0 --json", "search site --searchlimit=3",
		"dist-tag ls web", "dist-tag add @acme/web@1.0.0 next", "dist-tag rm web beta",
		"deprecate web@1.0.0 old", "deprecate web@1.0.0 ",
		"unpublish web@1.0.0 --force", "unpublish @acme/web --force",
		"owner ls web", "owner add bo web", "owner rm ann @acme/web",
		"access list packages ann", "access list packages @acme", "access list packages @acme:dev", "access list collaborators @acme/web",
		"access get status @acme/web", "access set status=private @acme/web", "access set status=public @acme/web", "access set mfa=automation @acme/web",
		"access grant read-write @acme:dev @acme/web", "access revoke @acme:dev @acme/web",
		"org ls acme", "org set acme bo developer", "org rm acme bo",
		"team create @acme:ops", "team destroy @acme:ops", "team add @acme:ops bo", "team rm @acme:ops bo", "team ls @acme", "team ls @acme:ops",
		"token list", "token revoke a1b2c3",
		"token create --name=ci --password=secret --token-description=CI --packages=web --scopes=@acme --orgs=acme --packages-and-scopes-permission=read-write-stage-only --orgs-permission=read-only --expires=7 --cidr=192.0.2.0/24 --bypass-2fa",
		"token create --name=all --password=secret --packages-all --packages-and-scopes-permission=read-write",
		"profile get", "profile set fullname Ann",
		"star web", "unstar web", "stars ann",
		"stage list", "stage list web", "stage view " + stage, "stage approve " + stage, "stage reject " + stage, "stage download " + stage,
		"trust list web", "trust revoke web --id=" + config,
		"trust github web --file=release.yml --repository=acme/web --environment=production --allow-publish --allow-stage-publish --yes",
	} {
		out = append(out, command{args: args})
	}
	return append(out,
		command{"publish", web}, command{"publish --access=public --tag=next", scoped}, command{"publish --access=restricted", scoped}, command{"stage publish", web})
}

// given is what the client is given for its first requests, by operation, so that it goes on
// to the next. Each has to be as described: it is what the client takes for npm's.
func given() map[string]any {
	const at = "2026-01-02T03:04:05.000Z"
	person := map[string]any{"name": "ann", "email": "ann@example.org"}
	version := func(number string) map[string]any {
		return map[string]any{
			"_id": "web@" + number, "name": "web", "version": number, "_npmUser": person, "maintainers": []any{person},
			"dist": map[string]any{
				"tarball": "http://TWIN/web/-/web-" + number + ".tgz", "shasum": strings.Repeat("0", 40), "integrity": "sha512-" + strings.Repeat("A", 86) + "==",
				"signatures": []any{map[string]any{"keyid": "SHA256:" + strings.Repeat("A", 43), "sig": "x"}},
			},
		}
	}
	return map[string]any{
		"whoami": map[string]any{"username": "ann"},
		"getPackument": map[string]any{
			"_id": "web", "_rev": "3-" + strings.Repeat("0", 32), "name": "web", "dist-tags": map[string]any{"latest": "1.0.0", "beta": "0.9.0"},
			"versions": map[string]any{"0.9.0": version("0.9.0"), "1.0.0": version("1.0.0")}, "maintainers": []any{person, map[string]any{"name": "cy", "email": "cy@example.org"}},
			"time": map[string]any{"created": at, "modified": at, "0.9.0": at, "1.0.0": at},
		},
		"getDistTags":     map[string]any{"latest": "1.0.0", "beta": "0.9.0"},
		"getUser":         map[string]any{"name": "USER", "email": "user@example.org"},
		"getsearch":       map[string]any{"objects": []any{}, "total": 0.0, "time": at},
		"getOrgPackages":  map[string]any{"web": "write"},
		"getUserPackages": map[string]any{"web": "write"},
		"listTokens":      map[string]any{"objects": []any{map[string]any{"key": "a1b2c3-a-key-of-the-tests", "name": "ci", "token": "npm_aBcD...7890", "created": at}}, "total": 1.0, "urls": map[string]any{}},
		"getStageItems":   map[string]any{"items": []any{}, "page": 0.0, "perPage": 100.0, "total": 0.0},
	}
}

// ask runs a command against a server that answers with given, and is what it sent.
func ask(t *testing.T, cmd command) []request {
	t.Helper()
	var (
		mu     sync.Mutex
		all    []request
		router = route.New(route.Registry)
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		q := request{Command: cmd.args, Method: r.Method, URL: r.URL.RequestURI()}
		if len(data) > 0 {
			if err := json.Unmarshal(data, &q.Body); err != nil {
				t.Errorf("npm %s: %v in %s", cmd.args, err, data)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		all = append(all, q)
		m, _ := router.Match(r.Method, r.URL.EscapedPath())
		answer, ok := given()[m.ID]
		if !ok {
			answer = map[string]any{}
		}
		out, err := json.Marshal(answer)
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(bytes.ReplaceAll(bytes.ReplaceAll(out, []byte("TWIN"), []byte(r.Host)), []byte("USER"), []byte(m.Params["user"]))) //nolint:gosec // G705: to npm's client, in a test
	}))
	defer srv.Close()

	c := npmtest.New(t, srv.URL, "a-token")
	if cmd.pkg != "" {
		c.Write("package.json", cmd.pkg)
	}
	args := strings.Split(cmd.args, " ")
	out, err := c.Run("npm", append(args, "--fetch-retries=0")...)
	if err != nil {
		t.Logf("npm %s: %v\n%s", cmd.args, err, out)
	}
	mu.Lock()
	defer mu.Unlock()
	return madeSame(t, all, strings.TrimPrefix(srv.URL, "http://"))
}

// madeSame takes out what a run has of its own: the port, and the time.
func madeSame(t *testing.T, all []request, host string) []request {
	t.Helper()
	data, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(host), []byte("TWIN"))
	var out []request
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// npm itself sends what testdata/sent.json has, which the description is held against:
// every command, each to an endpoint. After another npm is pinned (npmtest.Pin), write it
// again with TWIN_NPM_SENT=1 and read what changed.
func TestNPMSends(t *testing.T) {
	t.Parallel()
	all := commands()
	got := make([][]request, len(all))
	t.Run("commands", func(t *testing.T) {
		t.Parallel()
		for i, cmd := range all {
			t.Run(cmd.args, func(t *testing.T) {
				t.Parallel()
				got[i] = ask(t, cmd)
				if len(got[i]) == 0 {
					t.Errorf("npm %s asked nothing", cmd.args)
				}
			})
		}
	})
	t.Cleanup(func() {
		if t.Skipped() || t.Failed() {
			return
		}
		joined := slices.Concat(got...)
		if len(joined) == 0 {
			return // skipped: no npm
		}
		if os.Getenv("TWIN_NPM_SENT") != "" {
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(joined); err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(sentFile, b.Bytes(), 0o600); err != nil {
				t.Error(err)
			}
			return
		}
		if want := sent(t); !reflect.DeepEqual(joined, want) {
			t.Errorf("npm sends otherwise than %s has it: %s", sentFile, firstDifference(joined, want))
		}
	})
}

func firstDifference(got, want []request) string {
	for i := range min(len(got), len(want)) {
		if !reflect.DeepEqual(got[i], want[i]) {
			return fmt.Sprintf("%+v, want %+v", got[i], want[i])
		}
	}
	return fmt.Sprintf("%d requests, want %d", len(got), len(want))
}

// What the client is given in place of npm's answers is as described, so the client takes
// what the description says.
func TestTheClientIsGivenWhatIsDescribed(t *testing.T) {
	t.Parallel()
	api := load(t)
	for id, body := range given() {
		op, ok := api.Find(id)
		if !ok {
			t.Errorf("no operation %s", id)
			continue
		}
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(bytes.ReplaceAll(data, []byte("TWIN"), []byte("127.0.0.1")), &v); err != nil {
			t.Fatal(err)
		}
		for _, d := range api.Check(op, http.StatusOK, "application/json", v, nil) {
			t.Errorf("%s: %s", id, d)
		}
	}
}
