package route

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/seen"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

var param = regexp.MustCompile(`\{[^}]*\}`)

type answer struct {
	Error     string `json:"error"`
	Message   string `json:"message"`
	Operation string `json:"operation"`
	Docs      string `json:"documentation_url"`
}

func ask(t *testing.T, h http.Handler, method, path string) (int, answer) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, nil))
	var body answer
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s %s: %v in %q", method, path, err, w.Body)
	}
	return w.Code, body
}

// Every endpoint of both origins is answered "not implemented" as itself, and not as another
// whose template also matches; and the more so with a name that has a scope.
func TestEveryEndpointAnswersAsItself(t *testing.T) {
	t.Parallel()
	for origin, h := range map[string]*Router{Registry: New(Registry), Downloads: New(Downloads)} {
		n := 0
		for _, op := range operations {
			if op.Origin != origin {
				continue
			}
			n++
			for _, value := range []string{"x", "@acme%2fx"} {
				path := param.ReplaceAllString(op.Path, value)
				status, body := ask(t, h, op.Method, path)
				if status != http.StatusNotImplemented || body.Operation != op.ID || body.Error != body.Message || !strings.HasPrefix(body.Error, "not implemented: "+op.ID) || body.Docs != op.Docs {
					t.Errorf("%s %s: %d %+v", op.Method, path, status, body)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s has none", origin)
		}
	}
}

// Which endpoint a request is for, and what its path says.
func TestMatch(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		origin, method, path, id string
		params                   map[string]string
	}{
		// A name with a scope, its slash as %2f or as it is, in either case (O019, O095).
		{Registry, "GET", "/web", "getPackument", map[string]string{"package": "web"}},
		{Registry, "GET", "/@acme%2fweb", "getPackument", map[string]string{"package": "@acme/web"}},
		{Registry, "GET", "/@acme%2Fweb", "getPackument", map[string]string{"package": "@acme/web"}},
		{Registry, "GET", "/@acme/web", "getPackument", map[string]string{"package": "@acme/web"}},
		{Registry, "GET", "/%40acme/web", "getPackument", map[string]string{"package": "@acme/web"}},
		{Registry, "PUT", "/@acme%2fweb", "publish", map[string]string{"package": "@acme/web"}},
		{Registry, "HEAD", "/web", "getPackument", map[string]string{"package": "web"}},
		{Registry, "GET", "/web/latest", "getVersion", map[string]string{"package": "web", "version": "latest"}},
		{Registry, "GET", "/web/%5E1.0.0", "getVersion", map[string]string{"package": "web", "version": "^1.0.0"}},
		{Registry, "GET", "/@acme/web/1.0.0", "getVersion", map[string]string{"package": "@acme/web", "version": "1.0.0"}},
		{Registry, "GET", "/@acme%2fweb/1.0.0", "getVersion", map[string]string{"package": "@acme/web", "version": "1.0.0"}},
		{Registry, "GET", "/@acme/web/-/web-1.0.0.tgz", "getTarball", map[string]string{"package": "@acme/web", "file": "web-1.0.0.tgz"}},
		{Registry, "DELETE", "/@acme/web/-/web-1.0.0.tgz/-rev/3-ab", "deleteTarball", map[string]string{"package": "@acme/web", "file": "web-1.0.0.tgz", "rev": "3-ab"}},
		{Registry, "PUT", "/@acme%2fweb/-rev/3-ab", "putPackument", map[string]string{"package": "@acme/web", "rev": "3-ab"}},
		// npm's own endpoints are no packages, though a template fits.
		{Registry, "GET", "/-/whoami", "whoami", nil},
		{Registry, "GET", "/-/nothing", "", nil},
		{Registry, "GET", "/-", "", nil},
		{Registry, "GET", "/@acme", "", nil},
		{Registry, "GET", "/", "getRoot", nil},
		{Registry, "POST", "/-/npm/v1/hooks/hook/", "createHook", nil},
		// A parameter with something before it, or two in a segment.
		{Registry, "GET", "/-/user/org.couchdb.user:ann", "getUser", map[string]string{"user": "ann"}},
		{Registry, "GET", "/-/user/org.couchdb.user%3Aann", "getUser", map[string]string{"user": "ann"}},
		{Registry, "GET", "/-/user/org.couchdb.user:", "", nil},
		{Registry, "GET", "/-/user/ann/package", "getUserPackages", map[string]string{"user": "ann"}},
		{Registry, "GET", "/-/npm/v1/attestations/semver@7.8.6", "getAttestations", map[string]string{"package": "semver", "version": "7.8.6"}},
		{Registry, "GET", "/-/npm/v1/attestations/@npm%2ftypes@2.1.0", "getAttestations", map[string]string{"package": "@npm/types", "version": "2.1.0"}},
		{Registry, "GET", "/-/npm/v1/attestations/@npm%2ftypes", "", nil},
		{Registry, "GET", "/-/npm/v1/attestations/semver", "", nil},
		// A literal before a parameter, where the literal has the method.
		{Registry, "GET", "/-/org/acme/team", "getScopeTeams", map[string]string{"org": "acme"}},
		{Registry, "DELETE", "/-/org/acme/team", "deleteTeam", map[string]string{"orgName": "acme", "teamName": "team"}},
		{Registry, "POST", "/-/stage/package/web", "stagePackageVersion", map[string]string{"package": "web"}},
		{Registry, "GET", "/-/stage/package", "getStagePackageVersion", map[string]string{"stage-id": "package"}},
		// Where the slash of a scope has to be escaped, as npm's description and R1 say.
		{Registry, "GET", "/-/package/@acme/web/dist-tags", "", nil},
		{Downloads, "GET", "/versions/@acme/web/last-week", "", nil},
		{Downloads, "GET", "/versions/@acme/web", "", nil},
		{Downloads, "GET", "/versions/@acme%2fweb/last-week", "getVersionDownloads", map[string]string{"package": "@acme/web", "period": "last-week"}},
		{Downloads, "GET", "/downloads/point/last-week", "getDownloads", map[string]string{"period": "last-week"}},
		{Downloads, "GET", "/downloads/point/last-week/@npm/types", "getPackageDownloads", map[string]string{"period": "last-week", "package": "@npm/types"}},
		{Downloads, "GET", "/downloads/point/last-week/semver,@npm/types", "getPackageDownloads", map[string]string{"period": "last-week", "package": "semver,@npm/types"}},
		{Downloads, "GET", "/downloads/range/last-week/@a/b,@c/d,e", "getPackageDownloadsByDay", map[string]string{"period": "last-week", "package": "@a/b,@c/d,e"}},
		{Downloads, "GET", "/downloads/range/2026-01-01:2026-01-31/web", "getPackageDownloadsByDay", map[string]string{"period": "2026-01-01:2026-01-31", "package": "web"}},
		// Another origin's, another method, and what can't be read.
		{Downloads, "GET", "/web", "", nil},
		{Registry, "GET", "/downloads/point/last-week/web", "", nil},
		{Registry, "PATCH", "/web", "", nil},
		{Registry, "GET", "/%zz", "", nil},
		{Registry, "GET", "/@acme/%zz", "", nil},
		{Registry, "GET", "//web", "", nil},
	} {
		m, ok := New(c.origin).Match(c.method, c.path)
		if ok != (c.id != "") || m.ID != c.id || ok && len(c.params) > 0 && !maps.Equal(m.Params, c.params) {
			t.Errorf("%s %s%s is %q %v, want %q %v", c.method, c.origin, c.path, m.ID, m.Params, c.id, c.params)
		}
	}
}

// What nobody has is refused by the twin in its own words, which claim nothing of npm's.
func TestWhatNobodyHas(t *testing.T) {
	t.Parallel()
	status, body := ask(t, New(Registry), http.MethodGet, "/-/nothing/<here>")
	if want := "not implemented: GET /-/nothing/%3Chere%3E is no endpoint of https://registry.npmjs.org that the twin knows"; status != http.StatusNotImplemented || body.Error != want || body.Operation != "" {
		t.Errorf("%d %+v, want %q", status, body, want)
	}
}

// A scoped name with its slash as it is, where npm's pages have it as %2f, is told so; and a
// page's script may read any refusal of the twin's.
func TestARefusalSaysWhatToDo(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ origin, path, hint string }{
		{Downloads, "/versions/@acme/web/last-week", "getVersionDownloads takes the slash of a scoped name as %2f, /versions/@acme%2fweb/last-week"},
		{Registry, "/-/package/@acme/web/dist-tags", "getDistTags takes the slash of a scoped name as %2f, /-/package/@acme%2fweb/dist-tags"},
		{Registry, "/-/package/@acme/web/nothing", ""},
		{Registry, "/-/nothing/@acme", ""},
	} {
		w := httptest.NewRecorder()
		New(c.origin).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.path, nil))
		var body refusal
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if _, hint, _ := strings.Cut(body.Error, " that the twin knows"); strings.TrimPrefix(hint, ": ") != c.hint {
			t.Errorf("%s: %s", c.path, body.Error)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); w.Code != http.StatusNotImplemented || got != "*" {
			t.Errorf("%s: %d, to be read by %q", c.path, w.Code, got)
		}
	}
}

// Every address that npm put in an answer leads to an endpoint, so that a client that
// follows one is told what isn't implemented.
func TestAddressesInAnswersHaveAnEndpoint(t *testing.T) {
	t.Parallel()
	routers, ids := map[string]*Router{Registry: New(Registry), Downloads: New(Downloads)}, map[string]bool{}
	address := regexp.MustCompile(`^(https://(?:registry|api)\.npmjs\.org)(/.+)$`)
	var follow func(number int, v any)
	follow = func(number int, v any) {
		switch v := v.(type) {
		case []any:
			for _, x := range v {
				follow(number, x)
			}
		case map[string]any:
			for _, x := range v {
				follow(number, x)
			}
		case string:
			if m := address.FindStringSubmatch(v); m != nil {
				op, ok := routers[m[1]].Match(http.MethodGet, m[2])
				if !ok {
					t.Errorf("O%03d: no endpoint for %s", number, v)
				}
				ids[op.ID] = true
			}
		}
	}
	for _, a := range seen.Read(t, "../../..") {
		follow(a.Number, a.Body)
	}
	if got := slices.Sorted(maps.Keys(ids)); !slices.Equal(got, []string{"getAttestations", "getTarball"}) {
		t.Errorf("the addresses are of %q", got)
	}
}

// npm's own client shows the twin's words, so a person who runs it sees what isn't there.
func TestTheClientShowsWhatIsNotImplemented(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(New(Registry))
	defer srv.Close()
	c := npmtest.New(t, srv.URL, "a-token")
	for command, want := range map[string]string{
		"whoami":                "not implemented: whoami (GET /-/whoami)",
		"view @acme/web":        "not implemented: getPackument (GET /{package})",
		"dist-tag ls web":       "not implemented: getDistTags (GET /-/package/{package}/dist-tags)",
		"team destroy acme:ops": "not implemented: deleteTeamAsClient (DELETE /-/team/{org}/{team})",
	} {
		out, err := c.Run("npm", append(strings.Fields(command), "--fetch-retries=0")...)
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("npm %s: %v, %s; want %q in it", command, err, out, want)
		}
	}
}
