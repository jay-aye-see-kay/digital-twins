package npmdoc_test

import (
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// What validate-npm-package-name (7.0) says of each as a new package's.
func TestParseName(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", npmdoc.MaxName)
	for s, want := range map[string]npmdoc.Name{
		"web": {Name: "web"}, "1st": {Name: "1st"}, "a.b_c-d": {Name: "a.b_c-d"}, long: {Name: long},
		"@acme/web": {Scope: "acme", Name: "web"}, "@acme/-web": {Scope: "acme", Name: "-web"}, "@acme/_web": {Scope: "acme", Name: "_web"},
		"@acme/node_modules": {Scope: "acme", Name: "node_modules"}, "@_/a": {Scope: "_", Name: "a"},
	} {
		if got, ok := npmdoc.ParseName(s); !ok || got != want || got.String() != s {
			t.Errorf("%q: %+v, %v", s, got, ok)
		}
	}
	for _, s := range []string{
		"", ".web", "-web", "_web", "Web", "we b", " web", "web\n", "w~b", "w!b", "acme/web", "node_modules", "favicon.ico", "é", long + "a",
		"@acme", "@acme/", "@/web", "@acme/.web", "@Acme/web", "@acme/Web", "@acme/a/b", "@acme/w'b", "@acme/" + long[6:] + "a",
	} {
		if got, ok := npmdoc.ParseName(s); ok {
			t.Errorf("%q is %+v", s, got)
		}
	}
}

func TestCheckVersion(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]npmdoc.VersionReason{
		"1.0.0": npmdoc.VersionGood, "0.0.0-0": npmdoc.VersionGood, "1.0.0-0a.b-c": npmdoc.VersionGood, "1.0.9007199254740991": npmdoc.VersionGood,
		"1.0.0+b.01": npmdoc.VersionBuild, "1.0.0-a+b": npmdoc.VersionBuild,
		"1.0": npmdoc.VersionNotSemantic, "v1.0.0": npmdoc.VersionNotSemantic, "01.0.0": npmdoc.VersionNotSemantic, "1.0.0-01": npmdoc.VersionNotSemantic,
		"1.0.0+": npmdoc.VersionNotSemantic, "": npmdoc.VersionNotSemantic, "1.0.0-" + strings.Repeat("a", 251): npmdoc.VersionNotSemantic,
		"1.0.9007199254740992": npmdoc.VersionNumber, "1.99999999999999999999.0": npmdoc.VersionNumber,
	} {
		if got := npmdoc.CheckVersion(s); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
}

// What node-semver's validRange (7.8) says of each, but for the last three, which
// npm-package-arg refuses.
func TestValidDistTag(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"latest", "next", "beta-1", "v", "version", "1st", "1.0.0.0", "01", "v1.x-rc", "1.2.03", "xx", "~", "-1", "1-beta"} {
		if !npmdoc.ValidDistTag(tag) {
			t.Errorf("%q isn't a tag", tag)
		}
	}
	for _, tag := range []string{"1", "v1.4", "1.x", "x", "X", "*", "1.2.3", "v1.2.3-beta.1", "~1", "~v1.2", "vv1", "", "a b", "a/b", "^1"} {
		if npmdoc.ValidDistTag(tag) {
			t.Errorf("%q is a tag", tag)
		}
	}
}
