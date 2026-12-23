package agreement

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgimage"
)

// TestPackageWritesReadBack (card 208): each owner's form of deleting and
// restoring a package and a version, read back over REST. GraphQL has no side to
// compare (packageRESTUnmatched says why).
func TestPackageWritesReadBack(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	cl := en.client(t, "", 100)
	for _, c := range []struct{ login, base, name string }{
		{"owen", "/orgs/acme/packages/container/web", "acme/web"},
		{"frank", "/users/frank/packages/container/web", "frank/web"},
		{"frank", "/user/packages/container/tool", "frank/tool"},
	} {
		token := strings.ReplaceAll(c.name, "/", "-")
		event := func(p eventlog.Payload) {
			t.Helper()
			line, err := json.Marshal(map[string]any{"actor": c.login, "type": p.EventType(), "payload": p})
			if err != nil {
				t.Fatal(err)
			}
			en.appendEvents(string(line))
		}
		event(orgdomain.TokenIssued{Token: token, Login: c.login, Scopes: []string{"write:packages", "delete:packages"}})
		for _, tag := range []string{"1", "2"} {
			push, err := pkgimage.Image{Layers: [][]byte{[]byte(tag)}}.Push(c.name, tag)
			if err != nil {
				t.Fatal(err)
			}
			event(push)
		}
		who := viewerNamed(c.login)
		who.Token = token
		count := func(path string) int {
			items, _ := cl.get(who, path).body.([]any)
			return len(items)
		}
		send := func(method, path string) {
			t.Helper()
			if r := cl.send(method, path, who.Token, "", ""); r.status != http.StatusNoContent {
				t.Fatalf("%s %s: %d %s", method, path, r.status, r.raw)
			}
		}
		items, _ := cl.get(who, c.base+"/versions").body.([]any)
		if len(items) != 2 {
			t.Fatalf("%s has %d versions", c.name, len(items))
		}
		version := fmt.Sprintf("%s/versions/%v", c.base, obj(items[0])["id"])
		for _, step := range []struct {
			method, path  string
			live, deleted int
		}{
			{http.MethodDelete, version, 1, 1},
			{http.MethodPost, version + "/restore", 2, 0},
			{http.MethodDelete, c.base, 0, 0},
			{http.MethodPost, c.base + "/restore", 2, 0},
		} {
			send(step.method, step.path)
			if live, deleted := count(c.base+"/versions"), count(c.base+"/versions?state=deleted"); live != step.live || deleted != step.deleted {
				t.Errorf("after %s %s: %d versions and %d deleted, want %d and %d", step.method, step.path, live, deleted, step.live, step.deleted)
			}
		}
	}
}
