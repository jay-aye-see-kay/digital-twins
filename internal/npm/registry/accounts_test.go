package registry

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// otherwise are the operations whose 401 isn't what a description has for them, and why it
// is what it is.
func otherwise() map[string]string {
	const (
		stage = "GET /-/stage has an error beside the message (O044), where npm's description has the message alone for all of staging: believed of the rest of it"
		trust = "GET of a package's trust has these words (O043), where npm's description has others for all three: believed of the other two"
		team  = "npm's client's address of an operation that npm's description has at another (Q23): believed to be refused alike"
	)
	return map[string]string{
		"stagePackageVersion": stage, "getStagePackageVersion": stage, "deleteStagePackageVersion": stage, "approveStagePackageVersion": stage, "getStagePackageTarball": stage,
		"configureTrustedPublisher": trust, "deleteTrustedPublisher": trust,
		"deleteTeamAsClient": team, "getTeamMembershipAsClient": team, "createTeamMembershipAsClient": team, "deleteTeamMembershipAsClient": team,
	}
}

// unknown are the operations that are for somebody and whose 401 nobody has the words of.
// The twin answers a 501, to nobody too, until a card serves them.
func unknown() []string {
	return []string{
		"createHook", "deleteHook", "deleteTarball", "exchangeOidcToken", "getHook", "listHooks", "logout",
		"putPackument", "setProfile", "unpublishPackage", "updateHook",
	}
}

// forSomebody is whether an operation has to have a token: as ours says, where it does, and
// npm's where it doesn't.
func forSomebody(op spec.Operation) bool {
	for _, d := range []*restdesc.Operation{op.Ours, op.NPM} {
		if d == nil {
			continue
		}
		if security, ok := d.Node["security"].([]any); ok {
			return len(security) > 0 && !slices.ContainsFunc(security, func(s any) bool { n, _ := s.(restdesc.Node); return len(n) == 0 })
		}
	}
	return false
}

// words are the bodies that the examples of an answer have.
func words(t *testing.T, desc *restdesc.Description, media restdesc.Node) []string {
	t.Helper()
	examples, _ := media["examples"].(restdesc.Node)
	bodies := append(make([]any, 0, 1+len(examples)), media["example"])
	for _, name := range slices.Sorted(maps.Keys(examples)) {
		e, _ := examples[name].(restdesc.Node)
		bodies = append(bodies, desc.Resolve(e)["value"])
	}
	var out []string
	for _, b := range bodies {
		if b == nil {
			continue
		}
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(raw))
	}
	return out
}

// TestWhoIsRefused holds the table of 401s against the descriptions: every operation that
// is for somebody is in it, with words that a source has, or is on a list here; and none
// that answers nobody is.
func TestWhoIsRefused(t *testing.T) {
	t.Parallel()
	api, err := spec.Load("../../../specs/npm")
	if err != nil {
		t.Fatal(err)
	}
	table, differs := accounts(), otherwise()
	var missing []string
	for _, op := range api.Operations {
		refused, known := table[op.ID]
		delete(table, op.ID)
		switch {
		case op.Origin != spec.Registry || !forSomebody(op):
			if known {
				t.Errorf("%s answers nobody, and is refused", op.ID)
			}
			continue
		case !known:
			missing = append(missing, op.ID)
			continue
		}
		desc, response := api.Response(op, "401")
		content, _ := response["content"].(restdesc.Node)
		media, _ := content["application/json"].(restdesc.Node)
		var described []string
		if response != nil {
			described = words(t, desc, media)
		}
		fits := slices.Contains(described, refused.nobody) || refused.nobody == noBody && response != nil && media == nil
		if _, declared := differs[op.ID]; fits == declared {
			t.Errorf("%s refuses nobody with %q, described as %q; declared as other words: %t", op.ID, refused.nobody, described, declared)
		}
		delete(differs, op.ID)
	}
	slices.Sort(missing)
	if want := unknown(); !slices.Equal(missing, want) {
		t.Errorf("for somebody, and not refused to nobody: %q, want %q", missing, want)
	}
	if len(table) > 0 || len(differs) > 0 {
		t.Errorf("of no operation: %v, %v", slices.Sorted(maps.Keys(table)), slices.Sorted(maps.Keys(differs)))
	}
}

// TestServedIsRouted: an operation that is served is in the table of routes.
func TestServedIsRouted(t *testing.T) {
	t.Parallel()
	h := New(nil, "")
	paths := map[string]string{
		"getDistTag": "/-/package/web/dist-tags/next",
		"getRoot":    "/", "ping": "/-/ping", "whoami": "/-/whoami",
		"getPackument": "/web", "getVersion": "/@acme/web/latest", "getTarball": "/web/-/web-1.0.0.tgz", "getDistTags": "/-/package/@acme%2fweb/dist-tags",
		"getPackageVisibility": "/-/package/web/visibility", "getPackageCollaborators": "/-/package/web/collaborators",
		"getUserPackages": "/-/user/alice/package", "getOrgPackages": "/-/org/acme/package",
	}
	for id, path := range paths {
		if m, ok := h.routes.Match(http.MethodGet, path); !ok || m.ID != id || h.serves[id] == nil {
			t.Errorf("%s is %v", path, m)
		}
	}
	for method, id := range map[string]string{http.MethodPut: "setDistTag", http.MethodDelete: "deleteDistTag"} {
		if m, ok := h.routes.Match(method, "/-/package/@acme%2fweb/dist-tags/next"); !ok || m.ID != id || h.serves[id] == nil {
			t.Errorf("%s is %v", method, m)
		}
	}
	if len(h.serves) != len(paths)+2 {
		t.Errorf("%d operations are served", len(h.serves))
	}
	if m, ok := h.routes.Match(http.MethodPut, "/@acme%2fweb"); !ok || m.ID != "publish" {
		t.Errorf("a publish is %v", m)
	}
}

func TestExact(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]bool{
		"1.0.0": true, "1.0.0-rc.1": true, "1.0.0+build": true,
		"^1.0.0": false, "latest": false, "1.0": false, "": false, "v1.0.0": false, "99999999999999999999.0.0": false,
	} {
		if got := exact(version); got != want {
			t.Errorf("%q: %t", version, got)
		}
	}
}
