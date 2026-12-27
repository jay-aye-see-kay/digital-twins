package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

// typed is a command line of npm's as somebody runs it, in a directory of its own. Several
// have " && " between them, and the last is what it is about.
type typed struct {
	token string // "" for nobody
	line  string
}

// reads are what npm is asked of the example world without changing it, but for its counts.
func reads() []typed {
	const a = world.AliceToken
	return []typed{
		{"", "npm ping"},
		{"", "npm view @acme/web"},
		{"", "npm view @acme/web@legacy version dist.tarball"},
		{"", "npm view @acme/web@^2 version deprecated --json"},
		{"", "npm view @acme/web time dist-tags maintainers --json"},
		{"", "npm view acme-charts deprecated"},
		{"", "npm view @acme/web@9"},
		{"", "npm view @acme/billing"},
		{world.DashboardToken, "npm view @acme/billing"},
		{world.EndedToken, "npm view @acme/web version"},
		{"", "npm view left-pad"},
		{"", "npm install @acme/charts acme-cli"},
		{"", "npm install acme-cli --audit"},
		{"", "npm install @acme/web@1.1.1 && npm outdated"},
		{"", "npm install @acme/web@1.1.1 && npm update"},
		{"", "npm install @acme/charts && npm ci"},
		{"", "npm install @acme/charts && npm ls --all"},
		{"", "npm install @acme/charts && npm sbom --sbom-format=cyclonedx"},
		{"", "npm install @acme/charts && npm audit"},
		{"", "npm install @acme/charts && npm audit signatures"},
		{"", "npm exec --yes -- acme-cli"},
		{"", "npm pack @acme/web@next"},
		{"", "npm diff --diff=@acme/web@2.1.0 --diff=@acme/web@2.2.0"},
		{"", "npm dist-tag ls @acme/web"},
		{"", "npm owner ls @acme/web"},
		{"", "npm repo @acme/web --browser=echo"}, // named, or npm asks the machine for one, --no-browser or not
		{"", "npm search acme"},
		{a, "npm whoami"},
		{world.EndedToken, "npm whoami"},
		{a, "npm access list packages @acme"},
		{a, "npm access list packages alice"},
		{a, "npm access list collaborators @acme/web"},
		{a, "npm access get status @acme/billing"},
		{a, "npm org ls acme"},
		{a, "npm team ls @acme"},
		{a, "npm team ls @acme:readers"},
		{a, "npm profile get"},
		{a, "npm token list"},
		{a, "npm stage list"},
		{a, "npm trust list @acme/web"},
		{a, "npm stars"},
	}
}

// writes are what changes it, one after another.
func writes() []typed {
	const ci = world.CIToken
	return []typed{
		{ci, "npm publish ./web --access=public --tag=next"},
		{ci, "npm publish ./web --access=public --tag=next"},
		{ci, "npm publish ./web --access=public --tag=next --force"},
		{ci, "npm publish ./new --access=public"},
		{ci, "npm publish ./restricted"},
		{ci, "npm publish ./other"},
		{ci, "npm dist-tag add @acme/web@2.3.0 latest"},
		{ci, "npm dist-tag rm @acme/web legacy"},
		{ci, "npm dist-tag rm @acme/web latest"},
		{ci, "npm deprecate @acme/web@2.1.x Old"},
		{ci, "npm deprecate @acme/web@2.1.x Old"},
		{ci, "npm undeprecate @acme/web@2.1.x"},
		{"", "npm publish ./later --access=public"},
		{world.EndedToken, "npm publish ./later --access=public"},
		{world.AliceToken, "npm publish ./later --access=public"},
		{world.AliceToken, "npm publish ./later --access=public --otp=123456"},
		{world.BobToken, "npm publish ./later --access=public"},
		{world.DashboardToken, "npm publish ./later --access=public"},
		{world.AliceToken, "npm dist-tag add @acme/web@2.3.0 stable"},
		{ci, "npm stage publish ./later --access=public"},
		{ci, "npm unpublish @acme/web@2.3.0"},
		{ci, "npm unpublish acme-cli --force"},
		{ci, "npm owner add bob acme-cli"},
		{ci, "npm access set status=private @acme/web"},
		{ci, "npm access grant read-only @acme:readers @acme/charts"},
		{ci, "npm team create @acme:ops"},
		{ci, "npm org set acme bob admin"},
		{ci, "npm trust github @acme/web --file=release.yml --repository=acme/web --allow-publish --yes"},
		{ci, "npm star acme-cli"},
		{world.AliceToken, "npm token revoke fake-to"},
		{world.AliceToken, "npm logout"},
	}
}

// files are the packages that the commands publish.
func files() map[string]string {
	return map[string]string{
		"package.json":            `{"name":"consumer","version":"1.0.0"}`,
		"web/package.json":        `{"name":"@acme/web","version":"2.3.0"}`,
		"later/package.json":      `{"name":"@acme/web","version":"2.4.0"}`,
		"new/package.json":        `{"name":"@acme/new","version":"1.0.0"}`,
		"restricted/package.json": `{"name":"@acme/inside","version":"1.0.0"}`,
		"other/package.json":      `{"name":"acme-charts","version":"1.1.0"}`,
	}
}

// outcome runs a command through a proxy that notes what is refused, and says what came of
// it: whether npm ends well, and each refusal of the twin's by the operation, and of npm's
// by its status and words.
func (s serving) outcome(cmd typed) string {
	s.t.Helper()
	var mu sync.Mutex
	var refused []string
	url := s.between(nil, func(resp *http.Response) error {
		if resp.StatusCode < http.StatusBadRequest {
			return nil
		}
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return err //nolint:wrapcheck // the proxy's to report
		}
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		why := fmt.Sprintf("%d to %s %s: %s", resp.StatusCode, resp.Request.Method, resp.Request.URL.EscapedPath(), raw)
		var own struct {
			Error     string `json:"error"`
			Operation string `json:"operation"`
		}
		if resp.StatusCode == http.StatusNotImplemented && json.Unmarshal(raw, &own) == nil {
			why = "501 " + strings.TrimPrefix(own.Error, "not implemented: ")
		}
		mu.Lock()
		defer mu.Unlock()
		if !slices.Contains(refused, why) {
			refused = append(refused, why)
		}
		return nil
	})
	c := npmtest.New(s.t, url, cmd.token)
	for name, content := range files() {
		c.Write(name, content)
	}
	var err error
	var out string
	for line := range strings.SplitSeq(cmd.line, " && ") {
		if err != nil {
			s.t.Errorf("%s: %v\n%s", cmd.line, err, out)
		}
		args := strings.Fields(line)
		out, err = c.Run(args[0], append(args[1:], "--fetch-retries=0")...)
	}
	got := "works"
	if err != nil {
		got = "fails"
	}
	mu.Lock()
	defer mu.Unlock()
	if len(refused) > 0 {
		return got + ", refused " + strings.Join(refused, "; ")
	}
	if err != nil { // npm's own doing: the last of what it says
		for line := range strings.Lines(out) {
			if said, ok := strings.CutPrefix(line, "npm error "); ok && !strings.Contains(said, "complete log") {
				return got + ", asking nothing that is refused: " + strings.TrimSpace(said)
			}
		}
		return got + ", asking nothing that is refused"
	}
	return got
}

// TestWhichRegistryNPMAsks is the table in docs/npm.md, "Pointing npm at it": where npm
// publishes to, when a package or an .npmrc names another registry than the twin.
func TestWhichRegistryNPMAsks(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "-seed-file", exampleWorld)
	const (
		other      = "http://127.0.0.1:1/"
		plain      = `{"registry":"` + other + `"}`
		scoped     = `{"@acme:registry":"` + other + `"}`
		forAll     = "--registry"
		forTheirs  = "--@acme:registry"
		otherScope = "@acme:registry=" + other
	)
	twin := s.registry + "/"
	for i, c := range []struct {
		publishConfig, npmrc string // the npmrc has registry too
		flags                []string
		toTheTwin            bool
	}{
		{"{}", "", nil, true},
		{plain, "", nil, false},
		{plain, "@acme:registry=" + twin, nil, true},
		{plain, "", []string{forAll}, true},
		{scoped, "", []string{forAll}, false},
		{scoped, "@acme:registry=" + twin, nil, false},
		{scoped, "", []string{forAll, forTheirs}, true},
		{"{}", otherScope, []string{forAll}, false},
		{"{}", otherScope, []string{forAll, forTheirs}, true},
	} {
		client := npmtest.New(t, s.registry, world.CIToken)
		client.Write("package.json", fmt.Sprintf(`{"name":"@acme/asks","version":"1.0.%d","publishConfig":%s}`, i, c.publishConfig))
		client.Write(".npmrc", "registry="+twin+"\n"+strings.TrimPrefix(twin, "http:")+":_authToken="+world.CIToken+"\n"+c.npmrc+"\n")
		args := append(make([]string, 0, 2+len(c.flags)), "publish", "--access=public")
		for _, flag := range c.flags {
			args = append(args, flag+"="+twin)
		}
		out, err := client.Run("npm", args...)
		if refused := strings.Contains(out, "logged in to "+other); (err == nil) != c.toTheTwin || refused == c.toTheTwin {
			t.Errorf("%s, %q and %v: %v\n%s", c.publishConfig, c.npmrc, c.flags, err, out)
		}
	}
}

// TestNPMInActions: in a job of GitHub's with id-token: write, npm asks for a trusted
// publisher's token first, takes the twin's refusal as a no, and publishes with the token it
// has. The registry is the environment's, which a package's own would beat.
func TestNPMInActions(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "-seed-file", exampleWorld)
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"value":"an-identity-token"}`)
	}))
	t.Cleanup(identity.Close)
	c := npmtest.New(t, s.registry, world.CIToken)
	c.Write(".npmrc", strings.TrimPrefix(s.registry, "http:")+"/:_authToken=${NODE_AUTH_TOKEN}\n")
	publish := func(manifest string) (string, error) {
		c.Write("package.json", manifest)
		return c.Run("env", "npm_config_registry="+s.registry+"/", "NODE_AUTH_TOKEN="+world.CIToken, "CI=true", "GITHUB_ACTIONS=true",
			"ACTIONS_ID_TOKEN_REQUEST_URL="+identity.URL+"/?a=b", "ACTIONS_ID_TOKEN_REQUEST_TOKEN=a-token", "npm", "publish", "--access=public", "--loglevel=verbose")
	}
	out, err := publish(`{"name":"@acme/asks","version":"1.0.0"}`)
	if err != nil || !strings.Contains(out, "+ @acme/asks@1.0.0") || !strings.Contains(out, "not implemented: exchangeOidcToken") {
		t.Errorf("%v\n%s", err, out)
	}
	out, err = publish(`{"name":"@acme/asks","version":"1.0.1","publishConfig":{"registry":"http://127.0.0.1:1/"}}`)
	if err == nil || !strings.Contains(out, "logged in to http://127.0.0.1:1/") {
		t.Errorf("%v\n%s", err, out)
	}
}

const npmList = "testdata/npm.txt"

// TestNPM: what each command of npm's own client comes to on the example world is as
// testdata/npm.txt has it. After a change, write it again with TWIN_NPM_UPDATE=1, and read
// the difference.
func TestNPM(t *testing.T) {
	t.Parallel()
	npmtest.New(t, "http://127.0.0.1:1", "") // skips, or fails, without the pinned npm
	s := serveCommand(t, "-seed-file", exampleWorld)
	all, changing := reads(), writes()
	outcomes := make([]string, len(all)+len(changing))
	var running sync.WaitGroup
	places := make(chan struct{}, 4)
	for i, cmd := range all {
		running.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			outcomes[i] = s.outcome(cmd)
		})
	}
	running.Wait()
	for i, cmd := range changing {
		outcomes[len(all)+i] = s.outcome(cmd)
	}
	all = append(all, changing...)
	var b strings.Builder
	fmt.Fprintf(&b, "# What npm %s comes to on the example world, by whose token. Made by TestNPM with TWIN_NPM_UPDATE=1.\n", npmtest.Pin)
	for i, cmd := range all {
		who := strings.TrimPrefix(cmd.token, "fake-token-")
		if who == "" {
			who = "nobody"
		}
		fmt.Fprintf(&b, "%s: %s: %s\n", who, cmd.line, outcomes[i])
	}
	if os.Getenv("TWIN_NPM_UPDATE") != "" {
		if err := os.WriteFile(npmList, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(npmList)
	if err != nil {
		t.Fatal(err)
	}
	was := strings.Split(string(want), "\n")
	for i, line := range strings.Split(b.String(), "\n") {
		if i >= len(was) || line != was[i] {
			t.Errorf("%s has another line for\n%s", npmList, line)
		}
	}
}
