package server_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/seen"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

// ofPackages are the files of the evidence that are answered from a package.
func ofPackages() []int {
	return []int{2, 3, 4, 6, 7, 8, 10, 11, 12, 13, 15, 24, 28, 29, 31, 38, 39, 41, 42, 78, 90, 95}
}

// object is some of a file's body: a packument's or a manifest's, whose members are all
// named, and some of them kept.
type object map[string]json.RawMessage

func parse(t *testing.T, raw string) object {
	t.Helper()
	var o object
	if err := json.Unmarshal([]byte(raw), &o); err != nil {
		t.Fatalf("%v in %.200s", err, raw)
	}
	return o
}

// members are the names of all that it had, in their order.
func (o object) members(t *testing.T) []string {
	t.Helper()
	var out []string
	if err := json.Unmarshal(o["members"], &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// names are the names of a JSON object's members, in their order.
func names(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	o, err := npmdoc.ReadObject(raw)
	if err != nil {
		t.Fatalf("%v in %.200s", err, raw)
	}
	out := make([]string, len(o))
	for i, m := range o {
		out[i] = m.Key
	}
	return out
}

// registrys are the members of a manifest that npm's registry adds or writes over, so a
// story's publisher doesn't send them.
func registrys(name string) bool {
	return slices.Contains([]string{"_id", "_npmUser", "maintainers", "dist", "_hasShrinkwrap", "_npmOperationalInternal", "directories", "deprecated"}, name)
}

// sent is a version as its publisher would have sent it to have what a file shows: the
// members that were seen, with the values that were kept and others in the place of those
// that weren't, in no order of the registry's, and beside them the readme and the files
// that npm's client always sends.
func sent(t *testing.T, name, version string, o object) npmpack.Package {
	t.Helper()
	p := npmpack.Package{Name: name, Version: version, Files: []npmpack.File{{Path: "index.js", Content: "// " + name}}}
	made := map[string]any{
		"scripts": map[string]string{"test": "x"}, "bugs": map[string]string{"url": "https://x.test"}, "keywords": []string{"x"},
		"repository": map[string]string{"type": "git", "url": "x"}, "dependencies": map[string]string{"x": "1"}, "devDependencies": map[string]string{"x": "1"},
	}
	all := o.members(t)
	slices.Sort(all)
	slices.Reverse(all)
	for _, m := range all {
		if registrys(m) || m == "name" || m == "version" || m == "files" {
			continue
		}
		var v any = o[m]
		if o[m] == nil {
			if v = made[m]; v == nil {
				v = "x"
			}
		}
		p.Fields = append(p.Fields, npmdoc.Member{Key: m, Value: v})
	}
	p.Fields = append(p.Fields, npmdoc.Member{Key: "files", Value: []string{"index.js"}}, npmdoc.Member{Key: "readme", Value: "# " + name})
	if !slices.Contains(all, "readmeFilename") {
		p.Fields = append(p.Fields, npmdoc.Member{Key: "readmeFilename", Value: "README.md"})
	}
	return p
}

// seenPackages is a story with the packages that the files are about, each with the
// versions that a file kept, published in their order and under the tags they had.
func seenPackages(t *testing.T) *story.World {
	t.Helper()
	w := story.New(newYear()).User("npm-cli-ops", "ops@acme.test")
	w.Org("npm", "npm-cli-ops")
	w.Org("npmcli", "npm-cli-ops")
	for _, number := range []int{90, 24, 29, 31, 95} {
		o := parse(t, body(t, number))
		var name string
		var versions map[string]object
		var tags map[string]string
		for key, into := range map[string]any{"name": &name, "versions": &versions, "dist-tags": &tags} {
			if err := json.Unmarshal(o[key], into); err != nil {
				t.Fatal(err)
			}
		}
		for _, v := range names(t, o["versions"]) {
			var under []string
			for _, tag := range slices.Sorted(maps.Keys(tags)) {
				if tags[tag] == v {
					under = append(under, tag)
				}
			}
			w.Publish("npm-cli-ops", sent(t, name, v, versions[v]), story.Public, story.Tagged(under...))
		}
	}
	request := parse(t, body(t, 28))
	var deprecated string
	if err := json.Unmarshal(request["deprecated"], &deprecated); err != nil {
		t.Fatal(err)
	}
	w.Publish("npm-cli-ops", sent(t, "request", "2.88.2", request)).Deprecate("npm-cli-ops", "request", deprecated, "2.88.2")
	return w.Publish("npm-cli-ops", npmpack.Package{Name: "@npmcli/redact", Version: "1.0.0"}, story.Public)
}

// differences are why the twin has other members than a file, or another order, by the file
// or for all of them. Nothing else may differ.
func differences(number int) (missing, more map[string]string, order string) {
	missing = map[string]string{
		"_npmOperationalInternal": "where npm keeps a tarball: the twin has no such place (Q2)",
		"signatures":              "npm card 11",
		"attestations":            "npm card 11",
		"npm-signature":           "of 2018 to 2023",
		"users":                   "who has starred it: left for later",
	}
	more = map[string]string{}
	if slices.Contains([]int{2, 3, 4, 7, 8, 10, 11, 24, 29, 31, 90}, number) { // of versions from before 2018
		for _, name := range []string{"directories", "_hasShrinkwrap", "fileCount", "unpackedSize"} {
			more[name] = "npm adds it to what is published since"
		}
	}
	if slices.Contains([]int{2, 8, 31}, number) {
		order = "a copy from before npm's registry had an order of its own, not made again since: O090 is O002 made anew"
	}
	return missing, more, order
}

// alike holds a list of members against what a file has.
func alike(t *testing.T, number int, what string, got, want []string) {
	t.Helper()
	missing, more, order := differences(number)
	got = slices.DeleteFunc(slices.Clone(got), func(m string) bool { return more[m] != "" && !slices.Contains(want, m) })
	want = slices.DeleteFunc(slices.Clone(want), func(m string) bool { return missing[m] != "" && !slices.Contains(got, m) })
	if number == 24 && what == "1.0.0" { // of 2011, when npm took nothing off, nor said who
		want = slices.DeleteFunc(want, func(m string) bool { return m == "files" })
		got = slices.DeleteFunc(got, func(m string) bool { return m == "maintainers" || m == "_npmUser" })
	}
	if number == 24 && what == "5.7.3" {
		order = "the newest version of all has another order than the rest, until the package changes again"
	}
	if order != "" {
		slices.Sort(got)
		slices.Sort(want)
	}
	if !slices.Equal(got, want) {
		t.Errorf("O%03d, %s:\n%v, want\n%v", number, what, got, want)
	}
}

// TestPackagesAsNpmWasSeenToHaveThem asks the twin, of packages told as the evidence has
// them, what the evidence asked npm: the status, the headers, and of the body the members,
// at every depth that a file has, and their order.
func TestPackagesAsNpmWasSeenToHaveThem(t *testing.T) {
	t.Parallel()
	f := serve(t, seenPackages(t), manual(t))
	etag := map[string]string{} // the twin's, for npm's
	for _, a := range seen.Read(t, root) {
		if !slices.Contains(ofPackages(), a.Number) {
			continue
		}
		req, err := http.NewRequestWithContext(t.Context(), a.Method, f.url+a.URL.RequestURI(), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header = a.Request.Clone()
		if tag := req.Header.Get("If-None-Match"); tag != "" {
			req.Header.Set("If-None-Match", etag[tag])
		}
		got := f.do(req)
		etag[a.Header.Get("ETag")] = got.header.Get("ETag")
		if got.status != a.Status {
			t.Errorf("O%03d, %s: %d %s, want %d", a.Number, a.URL, got.status, got.raw, a.Status)
			continue
		}
		sameHeaders(t, a, got)
		want := body(t, a.Number)
		switch a.Number {
		case 6:
			if got.raw != "" {
				t.Errorf("a 304 with %s", got.raw)
			}
		case 12, 13, 15, 38: // whole
			if got.raw != want {
				t.Errorf("O%03d: %s, want %s", a.Number, got.raw, want)
			}
		case 39, 41, 42:
			for name, access := range parse(t, got.raw) {
				if string(access) != `"write"` {
					t.Errorf("O%03d: %s has %s", a.Number, name, access)
				}
			}
			if !strings.Contains(got.raw, `"npm-cli-ops":"write"`) && !strings.Contains(got.raw, `"@npmcli/redact":"write"`) {
				t.Errorf("O%03d: %s", a.Number, got.raw)
			}
		case 78:
		default:
			sameMembers(t, a.Number, got.raw, want)
		}
	}
}

func sameMembers(t *testing.T, number int, raw, file string) {
	t.Helper()
	got, want := parse(t, raw), parse(t, file)
	alike(t, number, "it", names(t, json.RawMessage(raw)), want.members(t))
	if want["versions"] == nil {
		alike(t, number, "dist", names(t, got["dist"]), names(t, want["dist"]))
		return
	}
	shown, listed := parse(t, string(got["versions"])), parse(t, string(want["versions"]))
	if a, b := names(t, got["versions"]), names(t, want["versions"]); !slices.Equal(a, b) {
		t.Errorf("O%03d: versions %v, want %v", number, a, b)
	}
	for v, w := range listed {
		of := parse(t, string(w))
		alike(t, number, v, names(t, shown[v]), of.members(t))
		alike(t, number, v+"'s dist", names(t, parse(t, string(shown[v]))["dist"]), names(t, of["dist"]))
	}
	if want["time"] != nil && number != 2 && number != 8 && number != 31 { // whose order is of old
		a, b := names(t, got["time"]), names(t, want["time"])
		if !slices.Equal(a, b) {
			t.Errorf("O%03d: times of %v, want %v", number, a, b)
		}
	}
	if string(want["readmeFilename"]) != "" && string(got["readmeFilename"]) != `""` {
		t.Errorf("O%03d: readmeFilename %s", number, got["readmeFilename"])
	}
	var tags, tagged map[string]string
	if err := json.Unmarshal(got["dist-tags"], &tags); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want["dist-tags"], &tagged); err != nil || !maps.Equal(tags, tagged) {
		t.Errorf("O%03d: %v, %v, want %v", number, err, tags, tagged)
	}
}

// ofTheMoment are the headers whose values are a body's or a time's, by their forms.
func ofTheMoment() map[string]*regexp.Regexp {
	return map[string]*regexp.Regexp{
		"Etag":           regexp.MustCompile(`^"[0-9a-f]{32}"$`),
		"Content-Length": regexp.MustCompile(`^\d+$`),
		"Last-Modified":  regexp.MustCompile(`^\w{3}, \d\d \w{3} \d{4} \d\d:\d\d:\d\d GMT$`),
	}
}

func sameHeaders(t *testing.T, a seen.Answer, got answer) {
	t.Helper()
	of := func(h http.Header) string {
		out := []string{}
		for name := range h {
			value := h.Get(name)
			if form := ofTheMoment()[name]; form != nil && form.MatchString(value) {
				value = "<of the moment>"
			}
			// Cloudflare says ranges and an age of what is in its cache, and not of the rest.
			if !itsOwn(name) && name != "Accept-Ranges" && name != "Age" {
				out = append(out, fmt.Sprintf("%s: %s", name, value))
			}
		}
		slices.Sort(out)
		return strings.Join(out, "\n")
	}
	if g, w := of(got.header), of(a.Header); g != w {
		t.Errorf("O%03d: headers\n%s\nwant\n%s", a.Number, g, w)
	}
}

// TestTheRegistryTakesOffWhatNpmDoes: npm/node-semver's package.json has files, at the tags
// of three versions that O024 shows, and npm's client sends it. None of them has it there,
// nor a readme; and the one that was published as latest has no readmeFilename.
func TestTheRegistryTakesOffWhatNpmDoes(t *testing.T) {
	t.Parallel()
	pack := func(version string) npmpack.Package {
		return npmpack.Package{Name: "web", Version: version, Fields: []npmdoc.Member{
			{Key: "unknown", Value: json.RawMessage(`{"longer":1.50,"b":[{"zz":1,"y":2}],"a":"<&>"}`)}, {Key: "maintainers", Value: "nobody"}, {Key: "_npmUser", Value: "nobody"},
			{Key: "files", Value: []string{"x"}}, {Key: "readme", Value: "# " + version}, {Key: "readmeFilename", Value: "README.md"}, {Key: "directories", Value: map[string]string{"bin": "b"}},
		}, Files: []npmpack.File{{Path: "npm-shrinkwrap.json", Content: "{}"}}}
	}
	f := serve(t, base().Do("alice", orgdomain.TokenRevoked{Token: "alice-reads"}).Publish("alice", pack("1.0.0")).Publish("alice", pack("2.0.0"), story.Tagged("next")), manual(t))
	const person = `{"name":"alice","email":"alice@acme.test"}`
	raw := f.send(http.MethodGet, "/web", "", "").raw
	for version, filename := range map[string]string{"1.0.0": "", "2.0.0": `"readmeFilename":"README.md",`} {
		of := parse(t, string(parse(t, string(parse(t, raw)["versions"]))[version]))
		dist := of["dist"]
		all := string(parse(t, raw)["versions"])
		want := fmt.Sprintf(`"%s":{"name":"web","version":"%s","_id":"web@%s","maintainers":[%s],"dist":%s,"unknown":{"a":"<&>","b":[{"y":2,"zz":1}],"longer":1.50},"_npmUser":%s,"directories":{"bin":"b"},"_hasShrinkwrap":true%s}`,
			version, version, version, person, dist, person, strings.TrimSuffix(","+filename, ","))
		if !strings.Contains(all, want) {
			t.Errorf("%s:\n%s\nwant\n%s", version, all, want)
		}
	}
	if !strings.HasSuffix(raw, `"maintainers":[`+person+`],"readme":"# 1.0.0","readmeFilename":""}`) {
		t.Errorf("the package ends %s", raw[len(raw)-200:])
	}
}
