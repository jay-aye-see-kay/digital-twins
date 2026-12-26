package spec_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

var params = regexp.MustCompile(`\{[^}]*\}`)

// Every endpoint that npm's client asks for has an operation; and one of ours that says it
// is known from the client is one the client asks for.
func TestWhatTheClientAsksForIsDescribed(t *testing.T) {
	t.Parallel()
	api := load(t)
	described := map[string]spec.Operation{}
	for _, op := range api.Operations {
		if op.Origin == spec.Registry {
			described[op.Method+" "+params.ReplaceAllString(op.Path, "{}")] = op
		}
	}
	wanted := map[string]bool{}
	for path, where := range asked() {
		for part := range strings.SplitSeq(where, "; ") {
			method, _, _ := strings.Cut(part, " ")
			wanted[method+" "+path] = true
			if _, ok := described[method+" "+path]; !ok {
				t.Errorf("no operation for %s %s, which the client asks for (%s)", method, path, part)
			}
		}
	}
	for route, op := range described {
		if op.Ours == nil || !strings.HasPrefix(text(op.Ours.Node, "x-from"), "C") {
			continue
		}
		if !wanted[route] {
			t.Errorf("%s says that the client asks for it, and asked() hasn't got it", route)
		}
	}
	// What it was seen to send is in the list too, which reads it from its source.
	c := &comparison{api: api, routers: routers()}
	for _, r := range sent(t) {
		op, _, ok := c.find(r.Method, parse(t, spec.Registry+r.URL))
		if route := r.Method + " " + params.ReplaceAllString(op.Path, "{}"); !ok || !wanted[route] {
			t.Errorf("npm %s asks for %s %s, and asked() hasn't got it", r.Command, r.Method, r.URL)
		}
	}
}

// address is a path of the registry's in the client's source, in any of its quotes.
var address = regexp.MustCompile("[`'\"](/-/[A-Za-z_$][^`'\"]*)[`'\"]")

// The source of the pinned npm has no address that asked() hasn't, and has all that it has
// under /-/ but those that are put together or are given by an answer.
func TestTheClientsSource(t *testing.T) {
	t.Parallel()
	npmtest.New(t, "http://127.0.0.1:1", "") // skips, or fails, without the pinned npm
	bin, err := exec.LookPath("npm")
	if err != nil {
		t.Fatal(err)
	}
	if bin, err = filepath.EvalSymlinks(bin); err != nil { // .../npm/bin/npm-cli.js
		t.Fatal(err)
	}
	found := map[string]bool{}
	npm := os.DirFS(filepath.Dir(filepath.Dir(bin)))
	err = fs.WalkDir(npm, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		data, err := fs.ReadFile(npm, path)
		if err != nil {
			return err //nolint:wrapcheck // a test's
		}
		for _, m := range address.FindAllStringSubmatch(string(data), -1) {
			found[templated(m[1])] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for path := range found {
		if _, ok := asked()[path]; !ok {
			t.Errorf("npm %s has the address %s, and asked() hasn't", npmtest.Pin, path)
		}
	}
	composed := []string{"/-/user/org.couchdb.user:{}/-rev/{}", "/-/npm/v1/attestations/{}@{}", "/-/v1/done"}
	for path := range asked() {
		if strings.HasPrefix(path, "/-/") && found[path] == slices.Contains(composed, path) {
			t.Errorf("%s: in the source of npm %s: %t", path, npmtest.Pin, found[path])
		}
	}
}

// templated is a JavaScript template with each of its ${…} as {}.
func templated(js string) string {
	var out strings.Builder
	for {
		before, rest, ok := strings.Cut(js, "${")
		out.WriteString(before)
		if !ok {
			return out.String()
		}
		depth := 1
		i := strings.IndexFunc(rest, func(r rune) bool {
			switch r {
			case '{':
				depth++
			case '}':
				depth--
			}
			return depth == 0
		})
		out.WriteString("{}")
		js = rest[i+1:]
	}
}
